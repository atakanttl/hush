package dsp

import "math"

const thunderVoiceCount = 8

type thunderVoice struct {
	active bool

	amp        float64
	decayMul   float64
	attackEnv  float64
	attackStep float64
	attackRem  int

	fc      float64
	fcEnd   float64
	fcRate  float64 // exponential decay rate per second for cutoff sweep
	q       float64
	svf     SVF
	bState  float64
	pState  pinkFilter
	dc      DCBlocker
	panL    float64
	panR    float64
}

// ThunderGen synthesizes distant rolling storm rumbles: sparse Poisson storm
// clusters exciting low-passed brown/pink noise bursts whose SVF LP cutoff
// sweeps down over 2-5 s with exponential decay, over a subtle continuous
// distant storm bed (-22 dB LP 180 Hz) and a stereo width stage.
type ThunderGen struct {
	rng RNG

	// Continuous distant storm bed (-22 dB, LP 180 Hz).
	bedBL, bedBR float64
	bedPL, bedPR pinkFilter
	bedDCL       DCBlocker
	bedDCR       DCBlocker
	bedLPL       Biquad
	bedLPR       Biquad
	bedMod       SmoothRand
	prevBedLin   float64

	// Stereo width stage.
	width StereoWidth

	// Sparse Poisson cluster scheduler and fixed voice pool.
	sched  ClusterScheduler
	voices [thunderVoiceCount]thunderVoice
}

// NewThunderGen creates a ThunderGen seeded from seed.
func NewThunderGen(seed uint64) *ThunderGen {
	rng := NewRNG(seed)
	g := &ThunderGen{
		bedDCL: NewDCBlocker(25.0, SampleRate),
		bedDCR: NewDCBlocker(25.0, SampleRate),
		bedMod: NewSmoothRand(6.0, 15.0, -2.0, 2.0, &rng),
		width:  NewStereoWidth(150.0, 0.75, SampleRate),
		sched:  NewClusterScheduler(0.16, 2, 3, 0.40, 1.10),
	}
	// Seed the first distant cluster shortly after start so a 20 s render
	// reliably captures rolling storm energy without unnatural initial silence.
	g.sched.inited = true
	g.sched.remaining = rng.Range(0.4, 2.0) * SampleRate

	g.rng = rng
	g.prevBedLin = DBToLin(g.bedMod.Value())
	const butterQ = math.Sqrt2 * 0.5
	g.bedLPL.SetLowPass(180.0, butterQ, SampleRate)
	g.bedLPR.SetLowPass(180.0, butterQ, SampleRate)
	for i := range g.voices {
		g.voices[i].dc = NewDCBlocker(25.0, SampleRate)
	}
	return g
}

func (g *ThunderGen) Name() string { return "thunder" }

func (g *ThunderGen) allocVoice() *thunderVoice {
	quietIdx := 0
	quietAmp := math.MaxFloat64
	for i := 0; i < thunderVoiceCount; i++ {
		if !g.voices[i].active {
			return &g.voices[i]
		}
		if g.voices[i].amp < quietAmp {
			quietAmp = g.voices[i].amp
			quietIdx = i
		}
	}
	return &g.voices[quietIdx]
}

func (g *ThunderGen) triggerRumble() {
	v := g.allocVoice()
	dur := g.rng.Range(2.2, 5.0)
	tau := dur * 0.50
	fcStart := g.rng.Range(230.0, 350.0)
	fcEnd := g.rng.Range(80.0, 115.0)
	q := g.rng.Range(0.75, 1.05)
	amp := g.rng.LogRange(0.65, 1.00)
	panL, panR := EqualPowerPan(g.rng.Range(0.20, 0.80))

	attDur := g.rng.Range(0.08, 0.22)
	attSamples := int(attDur * SampleRate)
	if attSamples < 1 {
		attSamples = 1
	}

	v.active = true
	v.amp = amp
	v.decayMul = math.Exp(-1.0 / (tau * SampleRate))
	v.attackEnv = 0.0
	v.attackStep = 1.0 / float64(attSamples)
	v.attackRem = attSamples

	v.fc = fcStart
	v.fcEnd = fcEnd
	v.fcRate = math.Log(fcStart/fcEnd) / dur
	v.q = q
	v.svf = SVF{}
	v.svf.Set(fcStart, q, SampleRate)
	v.bState = 0
	v.pState = pinkFilter{}
	v.dc = NewDCBlocker(25.0, SampleRate)
	v.panL = panL
	v.panR = panR
}

func (g *ThunderGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate

	bedLinEnd := DBToLin(g.bedMod.Advance(dt, &g.rng))
	bedLin := g.prevBedLin
	bedStep := (bedLinEnd - bedLin) / float64(n)
	g.prevBedLin = bedLinEnd

	// Update active voice SVF cutoffs once per block (downward sweep).
	for vi := 0; vi < thunderVoiceCount; vi++ {
		v := &g.voices[vi]
		if !v.active {
			continue
		}
		if v.fc > v.fcEnd {
			v.fc *= math.Exp(-v.fcRate * dt)
			if v.fc < v.fcEnd {
				v.fc = v.fcEnd
			}
		}
		v.svf.Set(v.fc, v.q, SampleRate)
	}

	const bedGain = 0.07943282 // -22 dB

	for i := 0; i < n; i++ {
		bedLin += bedStep

		// Distant continuous storm bed (brown + pink -> DC block -> LP 180 Hz at -22 dB).
		wl := g.rng.Float()
		wr := g.rng.Float()
		g.bedBL = 0.996*g.bedBL + 0.045*wl
		g.bedBR = 0.996*g.bedBR + 0.045*wr
		srcL := 0.70*g.bedBL + 0.30*g.bedPL.process(g.rng.Float())
		srcR := 0.70*g.bedBR + 0.30*g.bedPR.process(g.rng.Float())
		outL := g.bedLPL.Process(g.bedDCL.Process(srcL)) * bedGain * bedLin
		outR := g.bedLPR.Process(g.bedDCR.Process(srcR)) * bedGain * bedLin

		// Schedule rolling thunder cluster events.
		if g.sched.Step(&g.rng, SampleRate) {
			g.triggerRumble()
		}

		// Render active rolling thunder voices.
		var rumL, rumR float64
		for vi := 0; vi < thunderVoiceCount; vi++ {
			v := &g.voices[vi]
			if !v.active {
				continue
			}
			w := g.rng.Float()
			v.bState = 0.996*v.bState + 0.045*w
			noise := 0.65*v.bState + 0.35*v.pState.process(g.rng.Float())
			filtered := v.svf.ProcessLP(v.dc.Process(noise))

			env := v.amp
			if v.attackRem > 0 {
				v.attackEnv += v.attackStep
				v.attackRem--
				if v.attackRem == 0 {
					v.attackEnv = 1.0
				}
				env *= v.attackEnv
			}
			s := filtered * env
			rumL += s * v.panL
			rumR += s * v.panR

			v.amp *= v.decayMul
			if v.amp < VoiceReleaseThreshold {
				v.active = false
				v.amp = 0
			}
		}

		// Gentle atmospheric rounding on overlapping rumbles so distant thunder
		// stays warm and lush with controlled crest factor.
		const sat = 0.22
		outL += sat * math.Tanh(rumL/sat)
		outR += sat * math.Tanh(rumR/sat)

		outL, outR = g.width.Process(outL, outR)
		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
