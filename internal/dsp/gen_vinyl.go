package dsp

import "math"

// Vinyl crackle is impulsive, not noisy. A speck of dust lifts the stylus
// for tens of microseconds to a millisecond, so each defect is modelled as a
// displacement pulse rather than a burst of filtered noise:
//
//   - Fine dust: many faint, very short ticks with heavy-tailed amplitudes,
//     coming and going as dusty patches pass beneath the stylus.
//   - Scuffs: short clusters of ticks a few milliseconds apart.
//   - Pops: rare, wide, asymmetric pulses with a low thump.
//   - Scratches: a radial scratch crosses every groove at the same angle,
//     so it clicks once per revolution (1.8 s at 33⅓ rpm) for a while.
//
// The surface hiss stays well below the clicks so they read as discrete
// events instead of merging into noise.
const (
	vinylRPMHz     = 33.333333 / 60.0
	vinylRingSize  = 256 // power of two; longer than the widest pop
	vinylRingMask  = vinylRingSize - 1
	vinylScratches = 3
)

type vinylScratch struct {
	phase  float64 // position on the revolution, 0..1
	amp    float64
	width  int
	pan    float64
	turns  int // revolutions left; 0 means idle
	resume int // idle revolutions before a new scratch appears
}

type VinylGen struct {
	rng RNG

	// Surface hiss.
	pL, pR   pinkFilter
	hpL, hpR Biquad
	lpL, lpR Biquad
	width    StereoWidth
	rpmLFO   SineLFO
	rpmLFO2  SineLFO
	drift    SmoothRand
	prevBed  float64

	// Dust density drifts as cleaner and dirtier stretches of groove pass.
	dust     SmoothRand
	prevDust float64

	fine   PoissonScheduler
	scuffs ClusterScheduler
	pops   PoissonScheduler

	// Displacement pulses are written ahead into a ring and shaped by the
	// cartridge: no DC, warm top end.
	ringL, ringR [vinylRingSize]float64
	pos          int
	clickHPL     Biquad
	clickHPR     Biquad
	clickLPL     Biquad
	clickLPR     Biquad

	// Large defects also jolt the stylus assembly.
	thumpL, thumpR Biquad
	kickL, kickR   float64

	revolution float64
	scratches  [vinylScratches]vinylScratch
}

// NewVinylGen creates a VinylGen seeded from seed.
func NewVinylGen(seed uint64) *VinylGen {
	rng := NewRNG(seed)
	phase := rng.Float01()
	g := &VinylGen{
		width:      NewStereoWidth(180, .7, SampleRate),
		rpmLFO:     NewSineLFO(vinylRPMHz, phase),
		rpmLFO2:    NewSineLFO(2*vinylRPMHz, 2*phase+.17),
		scuffs:     NewClusterScheduler(.45, 2, 6, .004, .02),
		revolution: phase,
	}
	g.drift = NewSmoothRand(8, 20, -.8, .8, &rng)
	g.dust = NewSmoothRand(2.5, 8, .35, 1.6, &rng)
	g.rng = rng
	g.prevBed = DBToLin(g.drift.Value())
	g.prevDust = g.dust.Value()

	const butterQ = math.Sqrt2 / 2
	for _, f := range []*Biquad{&g.hpL, &g.hpR} {
		f.SetHighPass(120, butterQ, SampleRate)
	}
	for _, f := range []*Biquad{&g.lpL, &g.lpR} {
		f.SetLowPass(4500, butterQ, SampleRate)
	}
	for _, f := range []*Biquad{&g.clickHPL, &g.clickHPR} {
		f.SetHighPass(350, butterQ, SampleRate)
	}
	for _, f := range []*Biquad{&g.clickLPL, &g.clickLPR} {
		f.SetLowPass(6200, .8, SampleRate)
	}
	for _, f := range []*Biquad{&g.thumpL, &g.thumpR} {
		f.SetBandPass(170, 1.6, SampleRate)
	}
	for i := range g.scratches {
		g.scratches[i].resume = 1 + g.rng.Intn(4)
	}
	return g
}

func (g *VinylGen) Name() string { return "vinyl" }

// pulse writes a displacement of the given width into the ring. Most dust
// lifts and drops the stylus symmetrically; pops rise sharply and settle
// slowly. The sign follows which groove wall was hit.
func (g *VinylGen) pulse(amp float64, width int, pan, rise float64) {
	width = max(2, min(width, vinylRingSize-1))
	if g.rng.Float() < 0 {
		amp = -amp
	}
	gl, gr := EqualPowerPan(pan)
	top := max(1, int(rise*float64(width)))
	for k := 0; k < width; k++ {
		var s float64
		if k < top {
			s = math.Sin(.5 * math.Pi * (float64(k) + .5) / float64(top))
		} else {
			s = math.Cos(.5 * math.Pi * float64(k-top) / float64(width-top))
		}
		i := (g.pos + k) & vinylRingMask
		g.ringL[i] += amp * gl * s
		g.ringR[i] += amp * gr * s
	}
}

// Faint ticks vastly outnumber loud ones. Larger specks are also wider.
func (g *VinylGen) dustTick(scale float64) {
	db := min(18, g.rng.Exp(1/5))
	amp := .012 * scale * DBToLin(db)
	width := 2 + int(db/6) + g.rng.Intn(3)
	g.pulse(amp, width, g.rng.Range(.2, .8), .5)
}

func (g *VinylGen) pop() {
	amp := g.rng.LogRange(.12, .2)
	width := 18 + g.rng.Intn(48)
	pan := g.rng.Range(.25, .75)
	g.pulse(amp, width, pan, g.rng.Range(.15, .3))
	f := g.rng.LogRange(120, 240)
	g.thumpL.SetBandPass(f, 1.6, SampleRate)
	g.thumpR.SetBandPass(f, 1.6, SampleRate)
	gl, gr := EqualPowerPan(pan)
	kick := math.Copysign(amp*1.2, g.rng.Float())
	g.kickL += kick * gl
	g.kickR += kick * gr
}

// A new revolution: retire worn scratches and occasionally find a new one.
func (g *VinylGen) turn() {
	for i := range g.scratches {
		s := &g.scratches[i]
		if s.turns > 0 {
			s.turns--
			continue
		}
		if s.resume--; s.resume > 0 {
			continue
		}
		s.phase = g.rng.Float01()
		s.amp = g.rng.LogRange(.2, .3)
		s.width = 7 + g.rng.Intn(6)
		s.pan = g.rng.Range(.3, .7)
		s.turns = 5 + g.rng.Intn(20)
		s.resume = 1 + g.rng.Intn(8)
	}
}

func (g *VinylGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate

	rpm1 := g.rpmLFO.Advance(dt)
	rpm2 := g.rpmLFO2.Advance(dt)
	bedEnd := DBToLin(g.drift.Advance(dt, &g.rng) + 1.4*rpm1 + .4*rpm2)
	bed, bedStep := g.prevBed, (bedEnd-g.prevBed)/float64(n)
	g.prevBed = bedEnd
	dustEnd := g.dust.Advance(dt, &g.rng)
	dust, dustStep := g.prevDust, (dustEnd-g.prevDust)/float64(n)
	g.prevDust = dustEnd

	const step = vinylRPMHz / SampleRate
	for i := 0; i < n; i++ {
		bed += bedStep
		dust += dustStep

		// The dustiest part of the record passes once per revolution.
		if g.fine.Step(&g.rng, 110*dust*(1+.35*rpm1), SampleRate) {
			g.dustTick(1)
		}
		if g.scuffs.Step(&g.rng, SampleRate) {
			g.dustTick(1.2)
		}
		if g.pops.Step(&g.rng, .22, SampleRate) {
			g.pop()
		}

		prev := g.revolution
		g.revolution += step
		if g.revolution >= 1 {
			g.revolution--
			g.turn()
		}
		for j := range g.scratches {
			s := &g.scratches[j]
			crossed := prev < s.phase && g.revolution >= s.phase ||
				g.revolution < prev && (s.phase > prev || s.phase <= g.revolution)
			if s.turns > 0 && crossed {
				g.pulse(s.amp*g.rng.Range(.8, 1.1), s.width, s.pan, .5)
			}
		}

		el, er := g.ringL[g.pos], g.ringR[g.pos]
		g.ringL[g.pos], g.ringR[g.pos] = 0, 0
		g.pos = (g.pos + 1) & vinylRingMask

		hl := g.lpL.Process(g.hpL.Process(g.pL.process(g.rng.Float()))) * bed * .15
		hr := g.lpR.Process(g.hpR.Process(g.pR.process(g.rng.Float()))) * bed * .15
		hl, hr = g.width.Process(hl, hr)

		cl := g.clickLPL.Process(g.clickHPL.Process(el)) + g.thumpL.Process(g.kickL)
		cr := g.clickLPR.Process(g.clickHPR.Process(er)) + g.thumpR.Process(g.kickR)
		g.kickL, g.kickR = 0, 0
		// The preamp rounds off only the rare coincidences of a pop and a
		// loud tick. Ordinary ticks pass almost unchanged.
		const ceil = .17
		cl, cr = ceil*math.Tanh(cl/ceil), ceil*math.Tanh(cr/ceil)
		l[i] = float32(hl + cl)
		r[i] = float32(hr + cr)
	}
}
