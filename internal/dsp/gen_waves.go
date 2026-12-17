package dsp

import "math"

// WavesGen synthesizes slow ocean surf swells with variable wave periods,
// occasional sets of larger waves, envelope-tracked low-pass filtering, and
// gently drifting stereo panning.
type WavesGen struct {
	rng RNG

	// Noise sources (brown + pink mix per side).
	bL, bR   float64
	hpL, hpR Biquad
	pL, pR   pinkFilter

	// Envelope-tracked low-pass SVFs and stereo width.
	svfL, svfR SVF
	width      StereoWidth
	foam       airTexture

	// Wave surge state machine.
	wavePeriod   float64
	waveElapsed  float64
	riseStart    float64
	wavePeak     float64
	waveFloor    float64
	setRemaining int

	// Pan drift across each wave.
	panStart float64
	panEnd   float64

	// Block-edge interpolation.
	prevEnv  float64
	prevPanL float64
	prevPanR float64
}

// NewWavesGen creates a WavesGen seeded from seed.
func NewWavesGen(seed uint64) *WavesGen {
	rng := NewRNG(seed)
	g := &WavesGen{
		width:     NewStereoWidth(250.0, 0.7, SampleRate),
		foam:      newAirTexture(seed^0xf349e157, 1650),
		waveFloor: 0.20, // never below -24 dB re peak
	}
	g.hpL.SetHighPass(35.0, math.Sqrt2*0.5, SampleRate)
	g.hpR.SetHighPass(35.0, math.Sqrt2*0.5, SampleRate)
	g.rng = rng
	g.panEnd = g.rng.Range(0.3, 0.7)
	g.startWave(g.waveFloor)
	// Start at a random phase into the first wave so audio is immediately in motion.
	g.waveElapsed = g.rng.Range(0, g.wavePeriod)
	env := g.evalEnv()
	g.prevEnv = env
	pan := g.evalPan()
	g.prevPanL, g.prevPanR = EqualPowerPan(pan)
	fc := wavesCutoff(env)
	g.svfL.Set(fc, 0.707, SampleRate)
	g.svfR.Set(fc, 0.707, SampleRate)
	return g
}

func (g *WavesGen) Name() string { return "waves" }

func (g *WavesGen) startWave(curEnv float64) {
	g.wavePeriod = g.rng.Range(7.0, 11.0)
	g.waveElapsed = 0
	g.riseStart = curEnv

	if g.setRemaining > 0 {
		g.setRemaining--
		// Larger wave inside a set: -1.5 to 0 dB.
		g.wavePeak = DBToLin(g.rng.Range(-1.5, 0.0))
	} else {
		// 15% of waves initiate a set of 2-3 larger waves.
		if g.rng.Float01() < 0.15 {
			g.setRemaining = 1 + g.rng.Intn(2) // 1 or 2 more => 2-3 total
			g.wavePeak = DBToLin(g.rng.Range(-1.0, 0.0))
		} else {
			g.wavePeak = DBToLin(g.rng.Range(-4.0, -0.5))
		}
	}
	// Floor never more than 24 dB below peak (0.0631 * peak); keep at ~-13 dB below peak
	// for full-bodied surf with strong dynamic motion and clean peak headroom.
	g.waveFloor = g.wavePeak * 0.22

	g.panStart = g.panEnd
	g.panEnd = g.rng.Range(0.3, 0.7)
}

func (g *WavesGen) evalEnv() float64 {
	u := g.waveElapsed / g.wavePeriod
	if u < 0 {
		u = 0
	}
	if u > 1 {
		u = 1
	}
	const riseFrac = 0.35
	if u < riseFrac {
		r := u / riseFrac
		return g.riseStart + (g.wavePeak-g.riseStart)*RaisedCosine(r)
	}
	// Exponential decay over remaining 65% from wavePeak toward waveFloor.
	d := (u - riseFrac) / (1.0 - riseFrac)
	expVal := math.Exp(-1.8 * d)
	const expEnd = 0.16529888822158656 // exp(-1.8)
	norm := (expVal - expEnd) / (1.0 - expEnd)
	return g.waveFloor + (g.wavePeak-g.waveFloor)*norm
}

func (g *WavesGen) evalPan() float64 {
	u := g.waveElapsed / g.wavePeriod
	return g.panStart + (g.panEnd-g.panStart)*RaisedCosine(u)
}

func wavesCutoff(env float64) float64 {
	// Map env in [0.06, 1.0] smoothly to cutoff [400 Hz, 3000 Hz].
	norm := (env - 0.06) / (1.0 - 0.06)
	if norm < 0 {
		norm = 0
	}
	if norm > 1 {
		norm = 1
	}
	return 400.0 * math.Pow(3000.0/400.0, norm)
}

// Whitewater arrives after the main swell (phase .35), then recedes
// more slowly. Both ends are zero so consecutive waves join smoothly.
func foamEnvelope(phase float64) float64 {
	return RaisedCosine((phase-0.22)/0.23) * RaisedCosine((0.94-phase)/0.49)
}

func (g *WavesGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate
	g.waveElapsed += dt
	if g.waveElapsed >= g.wavePeriod {
		cur := g.evalEnv()
		rem := g.waveElapsed - g.wavePeriod
		g.startWave(cur)
		g.waveElapsed = rem
		if g.waveElapsed > g.wavePeriod {
			g.waveElapsed = 0
		}
	}

	// Let the breaking edge reach one side of the shore slightly earlier.
	phase := g.waveElapsed / g.wavePeriod
	skew := 0.12 * (g.panEnd - g.panStart)
	foam := 0.118 * g.wavePeak
	g.foam.prepare(n, foam*foamEnvelope(phase-skew), foam*foamEnvelope(phase+skew))
	envEnd := g.evalEnv()
	panEnd := g.evalPan()
	panLEnd, panREnd := EqualPowerPan(panEnd)

	fc := wavesCutoff(envEnd)
	g.svfL.Set(fc, 0.707, SampleRate)
	g.svfR.Set(fc, 0.707, SampleRate)

	env := g.prevEnv
	envStep := (envEnd - env) / float64(n)
	g.prevEnv = envEnd

	panL := g.prevPanL
	panR := g.prevPanR
	panLStep := (panLEnd - panL) / float64(n)
	panRStep := (panREnd - panR) / float64(n)
	g.prevPanL = panLEnd
	g.prevPanR = panREnd

	for i := 0; i < n; i++ {
		env += envStep
		panL += panLStep
		panR += panRStep

		wl := g.rng.Float()
		wr := g.rng.Float()
		g.bL = 0.996*g.bL + 0.045*wl
		g.bR = 0.996*g.bR + 0.045*wr

		brownL := g.hpL.Process(g.bL)
		brownR := g.hpR.Process(g.bR)
		pinkL := g.pL.process(g.rng.Float())
		pinkR := g.pR.process(g.rng.Float())

		// Brown + pink mix for deep body + surf hiss at crests.
		srcL := 0.40*brownL + 0.65*pinkL
		srcR := 0.40*brownR + 0.65*pinkR

		fl := g.svfL.ProcessLP(srcL) * env
		fr := g.svfR.ProcessLP(srcR) * env

		// Apply gentle stereo pan drift (centered around equal-power 0.707).
		fl *= panL * math.Sqrt2
		fr *= panR * math.Sqrt2

		fl, fr = g.width.Process(fl+g.foam.sample(0), fr+g.foam.sample(1))
		l[i] = float32(fl)
		r[i] = float32(fr)
	}
}
