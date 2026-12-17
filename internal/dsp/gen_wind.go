package dsp

// WindGen synthesizes gusting, drifting resonant stereo wind using two
// independently modulated SVF band-pass filters plus a soft low-passed floor.
type WindGen struct {
	rng RNG

	pL, pR pinkFilter

	svf1, svf2   SVF
	q1, q2       float64
	pan1L, pan1R float64
	pan2L, pan2R float64

	freqMod1, freqMod2 SmoothRand
	gustMacro          SmoothRand
	gustMod1, gustMod2 SmoothRand
	prevGain1          float64
	prevGain2          float64

	floorL, floorR OnePoleLP
	rustle         airTexture
}

// NewWindGen creates a WindGen seeded from seed.
func NewWindGen(seed uint64) *WindGen {
	rng := NewRNG(seed)
	g := &WindGen{
		q1:        2.3,
		q2:        2.7,
		rustle:    newAirTexture(seed^0x71ab308d, 1250),
		freqMod1:  NewSmoothRand(4.0, 12.0, 150.0, 900.0, &rng),
		freqMod2:  NewSmoothRand(4.0, 12.0, 150.0, 900.0, &rng),
		gustMacro: NewSmoothRand(4.0, 10.0, 0.0, 1.0, &rng),
		gustMod1:  NewSmoothRand(3.0, 10.0, 0.0, 1.0, &rng),
		gustMod2:  NewSmoothRand(3.0, 10.0, 0.0, 1.0, &rng),
		floorL:    NewOnePoleLP(600.0, SampleRate),
		floorR:    NewOnePoleLP(600.0, SampleRate),
	}
	g.rng = rng
	g.pan1L, g.pan1R = EqualPowerPan(0.3)
	g.pan2L, g.pan2R = EqualPowerPan(0.7)

	gm := g.gustMacro.Value()
	g1DB := clampDB(-12.0+12.0*gm+4.0*(g.gustMod1.Value()-0.5), -12.0, 0.0)
	g2DB := clampDB(-12.0+12.0*gm+4.0*(g.gustMod2.Value()-0.5), -12.0, 0.0)
	g1 := (g1DB + 12.0) / 12.0
	g2 := (g2DB + 12.0) / 12.0
	g.prevGain1 = DBToLin(g1DB)
	g.prevGain2 = DBToLin(g2DB)
	const freqRange = 900.0 - 150.0
	g.svf1.Set(g.freqMod1.Value()+0.4*g1*freqRange, g.q1, SampleRate)
	g.svf2.Set(g.freqMod2.Value()+0.4*g2*freqRange, g.q2, SampleRate)
	return g
}

func clampDB(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (g *WindGen) Name() string { return "wind" }

func (g *WindGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate
	const freqRange = 900.0 - 150.0

	gm := g.gustMacro.Advance(dt, &g.rng)
	g1DB := clampDB(-12.0+12.0*gm+4.0*(g.gustMod1.Advance(dt, &g.rng)-0.5), -12.0, 0.0)
	g2DB := clampDB(-12.0+12.0*gm+4.0*(g.gustMod2.Advance(dt, &g.rng)-0.5), -12.0, 0.0)
	gust1 := (g1DB + 12.0) / 12.0
	gust2 := (g2DB + 12.0) / 12.0
	fc1 := g.freqMod1.Advance(dt, &g.rng) + 0.4*gust1*freqRange
	fc2 := g.freqMod2.Advance(dt, &g.rng) + 0.4*gust2*freqRange
	g.svf1.Set(fc1, g.q1, SampleRate)
	g.svf2.Set(fc2, g.q2, SampleRate)

	gain1End := DBToLin(g1DB)
	gain2End := DBToLin(g2DB)
	// Short, wide-band eddies ride over the slower resonant gusts.
	g.rustle.prepare(n, 0.055*gain1End*gust1, 0.055*gain2End*gust2)
	gain1 := g.prevGain1
	gain2 := g.prevGain2
	step1 := (gain1End - gain1) / float64(n)
	step2 := (gain2End - gain2) / float64(n)
	g.prevGain1 = gain1End
	g.prevGain2 = gain2End

	// True -20 dB noise floor relative to full-gust resonant band RMS.
	const floorGain = 0.035

	for i := 0; i < n; i++ {
		gain1 += step1
		gain2 += step2

		pkL := g.pL.process(g.rng.Float())
		pkR := g.pR.process(g.rng.Float())

		b1 := g.svf1.ProcessBP(pkL) * gain1
		b2 := g.svf2.ProcessBP(pkR) * gain2

		fl := g.floorL.Process(pkL) * floorGain
		fr := g.floorR.Process(pkR) * floorGain

		outL := b1*g.pan1L + b2*g.pan2L + fl + g.rustle.sample(0)
		outR := b1*g.pan1R + b2*g.pan2R + fr + g.rustle.sample(1)

		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
