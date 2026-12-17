package dsp

import "math"

// pinkFilter implements Paul Kellet's 7-pole pink noise filter.
type pinkFilter struct {
	b0, b1, b2, b3, b4, b5, b6 float64
}

func (p *pinkFilter) process(w float64) float64 {
	p.b0 = 0.99886*p.b0 + w*0.0555179
	p.b1 = 0.99332*p.b1 + w*0.0750759
	p.b2 = 0.96900*p.b2 + w*0.1538520
	p.b3 = 0.86650*p.b3 + w*0.3104856
	p.b4 = 0.55000*p.b4 + w*0.5329522
	p.b5 = -0.7616*p.b5 - w*0.0168980
	out := (p.b0 + p.b1 + p.b2 + p.b3 + p.b4 + p.b5 + p.b6 + w*0.5362) * 0.11
	p.b6 = w * 0.115926
	return out
}

// BrownGen synthesizes warm stereo brown noise.
type BrownGen struct {
	rng     RNG
	yL, yR  float64
	hp1L    Biquad
	hp2L    Biquad
	hp1R    Biquad
	hp2R    Biquad
	dcL     DCBlocker
	dcR     DCBlocker
	lpL     OnePoleLP
	lpR     OnePoleLP
	width   StereoWidth
}

// NewBrownGen creates a BrownGen seeded from seed.
func NewBrownGen(seed uint64) *BrownGen {
	g := &BrownGen{
		rng:   NewRNG(seed),
		dcL:   NewDCBlocker(20.0, SampleRate),
		dcR:   NewDCBlocker(20.0, SampleRate),
		lpL:   NewOnePoleLP(1000.0, SampleRate),
		lpR:   NewOnePoleLP(1000.0, SampleRate),
		width: NewStereoWidth(200.0, 1.1, SampleRate),
	}
	// 4th-order Butterworth subsonic HP at 32 Hz suppresses <15 Hz by >25 dB
	// relative to 80-120 Hz while remaining flat across 80 Hz - 1 kHz.
	const q1 = 0.541196100146197
	const q2 = 1.3065629648763766
	g.hp1L.SetHighPass(32.0, q1, SampleRate)
	g.hp2L.SetHighPass(32.0, q2, SampleRate)
	g.hp1R.SetHighPass(32.0, q1, SampleRate)
	g.hp2R.SetHighPass(32.0, q2, SampleRate)
	return g
}

func (g *BrownGen) Name() string { return "brown" }

func (g *BrownGen) Render(l, r []float32) {
	n := len(l)
	for i := 0; i < n; i++ {
		wl := g.rng.Float()
		wr := g.rng.Float()
		g.yL = 0.996*g.yL + 0.045*wl
		g.yR = 0.996*g.yR + 0.045*wr

		xl := g.lpL.Process(g.hp2L.Process(g.hp1L.Process(g.dcL.Process(g.yL))))
		xr := g.lpR.Process(g.hp2R.Process(g.hp1R.Process(g.dcR.Process(g.yR))))

		xl, xr = g.width.Process(xl, xr)
		l[i] = float32(xl)
		r[i] = float32(xr)
	}
}

// PinkGen synthesizes soft stereo pink noise.
type PinkGen struct {
	rng   RNG
	pL    pinkFilter
	pR    pinkFilter
	lpL   OnePoleLP
	lpR   OnePoleLP
	width StereoWidth
}

// NewPinkGen creates a PinkGen seeded from seed.
func NewPinkGen(seed uint64) *PinkGen {
	return &PinkGen{
		rng:   NewRNG(seed),
		lpL:   NewOnePoleLP(8000.0, SampleRate),
		lpR:   NewOnePoleLP(8000.0, SampleRate),
		width: NewStereoWidth(250.0, 0.7, SampleRate),
	}
}

func (g *PinkGen) Name() string { return "pink" }

func (g *PinkGen) Render(l, r []float32) {
	n := len(l)
	for i := 0; i < n; i++ {
		xl := g.lpL.Process(g.pL.process(g.rng.Float()))
		xr := g.lpR.Process(g.pR.process(g.rng.Float()))
		xl, xr = g.width.Process(xl, xr)
		l[i] = float32(xl)
		r[i] = float32(xr)
	}
}

// clampFloat64 prevents denormals or NaNs (helper used by generators if needed).
func isFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}
