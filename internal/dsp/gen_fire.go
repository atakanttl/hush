package dsp

import "math"

const fireVoiceCount = 32

type fireVoiceKind uint8

const (
	fireVoiceCrackle fireVoiceKind = iota
	fireVoiceEmber
)

type fireVoice struct {
	active   bool
	kind     fireVoiceKind
	amp      float64
	decayMul float64
	panL     float64
	panR     float64

	// Crackle pop state.
	bp Biquad

	// Ember thump state.
	osc  Osc
	freq float64
}

// FireGen synthesizes a warm hearth roar + hiss modulated by flicker,
// clustered crackle pops, and occasional low ember thumps.
type FireGen struct {
	rng RNG

	// Hearth rumble (brown -> DC block -> LP 300 Hz) + soft hiss (pink -> BP 1-4 kHz).
	bL, bR      float64
	dcL, dcR    DCBlocker
	lpL, lpR    Biquad
	pL, pR      pinkFilter
	hissL, hissR Biquad
	width       StereoWidth
	flickerMod  SmoothRand
	prevFlicker float64

	// Clustered crackle + ember schedulers.
	crackleSched ClusterScheduler
	emberSched   PoissonScheduler
	voices       [fireVoiceCount]fireVoice
}

// NewFireGen creates a FireGen seeded from seed.
func NewFireGen(seed uint64) *FireGen {
	rng := NewRNG(seed)
	g := &FireGen{
		dcL:          NewDCBlocker(25.0, SampleRate),
		dcR:          NewDCBlocker(25.0, SampleRate),
		width:        NewStereoWidth(250.0, 0.7, SampleRate),
		flickerMod:   NewSmoothRand(0.8, 3.0, -4.0, 4.0, &rng),
		crackleSched: NewClusterScheduler(2.0, 1, 6, 0.005, 0.060),
	}
	g.rng = rng
	g.prevFlicker = DBToLin(g.flickerMod.Value())
	const butterQ = math.Sqrt2 * 0.5
	g.lpL.SetLowPass(300.0, butterQ, SampleRate)
	g.lpR.SetLowPass(300.0, butterQ, SampleRate)
	// Band-pass spanning ~1-4 kHz (geometric center 2 kHz, Q=0.7).
	g.hissL.SetBandPass(2000.0, 0.7, SampleRate)
	g.hissR.SetBandPass(2000.0, 0.7, SampleRate)
	return g
}

func (g *FireGen) Name() string { return "fire" }

func (g *FireGen) allocVoice() *fireVoice {
	quietIdx := 0
	quietAmp := math.MaxFloat64
	for i := 0; i < fireVoiceCount; i++ {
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

func (g *FireGen) triggerCrackle() {
	v := g.allocVoice()
	tau := g.rng.Range(0.001, 0.006)
	fc := g.rng.LogRange(800.0, 3500.0)
	q := g.rng.Range(1.5, 4.0)
	// Log-uniform over 18 dB (ratio 10^(18/20) ≈ 7.943), scaled so crackle peaks
	// are crisp yet remain well below -6 dBFS after channel calibration.
	amp := g.rng.LogRange(0.126, 1.0) * 0.45
	panL, panR := EqualPowerPan(g.rng.Range(0.15, 0.85))

	v.active = true
	v.kind = fireVoiceCrackle
	v.amp = amp
	v.decayMul = math.Exp(-1.0 / (tau * SampleRate))
	v.bp.Reset()
	v.bp.SetBandPass(fc, q, SampleRate)
	v.panL = panL
	v.panR = panR
}

func (g *FireGen) triggerEmber() {
	v := g.allocVoice()
	tau := g.rng.Range(0.015, 0.030)
	freq := g.rng.Range(150.0, 250.0)
	amp := g.rng.Range(0.12, 0.22)
	panL, panR := EqualPowerPan(g.rng.Range(0.2, 0.8))

	v.active = true
	v.kind = fireVoiceEmber
	v.amp = amp
	v.decayMul = math.Exp(-1.0 / (tau * SampleRate))
	v.osc.Phase = 0
	v.freq = freq
	v.panL = panL
	v.panR = panR
}

func (g *FireGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate
	flickerEnd := DBToLin(g.flickerMod.Advance(dt, &g.rng))
	flicker := g.prevFlicker
	flickerStep := (flickerEnd - flicker) / float64(n)
	g.prevFlicker = flickerEnd

	const hissGain = 0.12589254 // -18 dB

	for i := 0; i < n; i++ {
		flicker += flickerStep

		// Hearth roar (brown -> LP 300 Hz) + soft hiss (pink -> BP 1-4 kHz at -18 dB).
		wl := g.rng.Float()
		wr := g.rng.Float()
		g.bL = 0.996*g.bL + 0.045*wl
		g.bR = 0.996*g.bR + 0.045*wr

		roarL := g.lpL.Process(g.dcL.Process(g.bL))
		roarR := g.lpR.Process(g.dcR.Process(g.bR))
		hissL := g.hissL.Process(g.pL.process(g.rng.Float())) * hissGain
		hissR := g.hissR.Process(g.pR.process(g.rng.Float())) * hissGain

		hearthL, hearthR := g.width.Process(roarL+hissL, roarR+hissR)
		outL := hearthL * flicker
		outR := hearthR * flicker

		// Clustered crackle pops and ember thumps.
		if g.crackleSched.Step(&g.rng, SampleRate) {
			g.triggerCrackle()
		}
		if g.emberSched.Step(&g.rng, 0.35, SampleRate) {
			g.triggerEmber()
		}

		for vi := 0; vi < fireVoiceCount; vi++ {
			v := &g.voices[vi]
			if !v.active {
				continue
			}
			var s float64
			if v.kind == fireVoiceCrackle {
				s = v.bp.Process(g.rng.Float() * v.amp)
			} else {
				s = v.osc.Step(v.freq, SampleRate) * v.amp
			}
			outL += s * v.panL
			outR += s * v.panR
			v.amp *= v.decayMul
			if v.amp < VoiceReleaseThreshold {
				v.active = false
				v.amp = 0
			}
		}

		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
