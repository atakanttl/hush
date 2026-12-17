package dsp

import "math"

// A short pressure release trails off into a much quieter hiss. Keep the
// low mids in the continuous flame, not in the individual pops.
type firePop struct {
	snap, hiss      Biquad
	amp, decay      float64
	edge, edgeDecay float64
	impulse         float64
	panL, panR      float64
}

func newFirePop(rng *RNG, size, pan float64) firePop {
	var p firePop
	p.panL, p.panR = EqualPowerPan(pan)
	p.amp = (.04 + .43*size) * rng.Range(.80, 1)
	p.impulse = math.Copysign(rng.Range(1.5, 3), rng.Float())
	p.snap.SetBandPass(rng.Range(5600, 9300)-1700*size, rng.Range(.65, 1.2), SampleRate)
	p.hiss.SetBandPass(rng.Range(2200, 4800), .65, SampleRate)
	p.edge = 1
	p.edgeDecay = math.Exp(-1 / (SampleRate * rng.Range(.0005, .0015)))
	p.decay = math.Exp(-1 / (SampleRate * (.002 + .018*size*size)))
	return p
}

func (p *firePop) sample(noise float64) float64 {
	x := noise + p.impulse
	p.impulse = 0
	snap := p.snap.Process(x) * p.edge
	tail := p.hiss.Process(noise)
	s := p.amp * SoftClip(2.2*snap+.12*tail)
	p.edge *= p.edgeDecay
	p.amp *= p.decay
	return s
}

type flame struct {
	roar, lick, lowpass, hiss Biquad
}

func (f *flame) sample(air, sparks, flicker float64) float64 {
	// Keep the flame in the low mids rather than letting sub-bass mask
	// the wood. The bright hiss swells faster than the underlying roar.
	body := 2.1*f.roar.Process(air) + .66*flicker*f.lick.Process(air)
	return f.lowpass.Process(body) + .052*flicker*f.hiss.Process(sparks)
}

// FireGen combines moving flames, fine ember ticks and occasional pops.
// A fixed pool keeps the render path allocation-free.
type FireGen struct {
	rng            RNG
	left, right    flame
	width          StereoWidth
	draft, flicker SmoothRand

	crackles ClusterScheduler
	sparks   PoissonScheduler
	burstPan float64
	pops     [32]firePop
	active   int
}

func NewFireGen(seed uint64) *FireGen {
	g := &FireGen{
		rng:      NewRNG(seed),
		width:    NewStereoWidth(180, .8, SampleRate),
		crackles: NewClusterScheduler(2.8, 1, 3, .035, .120),
	}
	g.draft = NewSmoothRand(.7, 2.6, .78, 1.22, &g.rng)
	g.flicker = NewSmoothRand(.08, .32, .62, 1.45, &g.rng)
	for _, f := range []*flame{&g.left, &g.right} {
		f.roar.SetBandPass(115, .85, SampleRate)
		f.lick.SetBandPass(315, 1.1, SampleRate)
		f.lowpass.SetLowPass(640, math.Sqrt2/2, SampleRate)
		f.hiss.SetBandPass(3800, .72, SampleRate)
	}
	return g
}

func (g *FireGen) Name() string { return "fire" }

func (g *FireGen) addPop(size, pan float64) {
	i := g.active
	if i < len(g.pops) {
		g.active++
	} else {
		i = 0
		for j := range g.pops {
			if g.pops[j].amp < g.pops[i].amp {
				i = j
			}
		}
	}
	g.pops[i] = newFirePop(&g.rng, size, pan)
}

func (g *FireGen) Render(l, r []float32) {
	if len(l) == 0 {
		return
	}
	n := float64(len(l))
	draft, flicker := g.draft.Value(), g.flicker.Value()
	draftStep := (g.draft.Advance(n/SampleRate, &g.rng) - draft) / n
	flickerStep := (g.flicker.Advance(n/SampleRate, &g.rng) - flicker) / n
	for i := range l {
		draft += draftStep
		flicker += flickerStep
		left := g.left.sample(g.rng.Float(), g.rng.Float(), flicker)
		right := g.right.sample(g.rng.Float(), g.rng.Float(), flicker)
		outL, outR := g.width.Process(left*draft, right*draft)

		// Space out the softer ticks so they don't merge into a crunch.
		first := g.crackles.burstLeft == 0
		if g.crackles.Step(&g.rng, SampleRate) {
			if first {
				g.burstPan = g.rng.Range(.18, .82)
				g.addPop(g.rng.Range(.65, 1), g.burstPan)
			} else {
				g.addPop(g.rng.Range(.18, .48), g.burstPan+g.rng.Range(-.06, .06))
			}
		}
		if g.sparks.Step(&g.rng, 20*flicker, SampleRate) {
			g.addPop(g.rng.Range(.02, .18), g.rng.Range(.1, .9))
		}

		// Iterate backwards so a finished pop can be replaced by the last
		// active one without processing the replacement twice.
		for j := g.active - 1; j >= 0; j-- {
			p := &g.pops[j]
			s := p.sample(g.rng.Float())
			outL += s * p.panL
			outR += s * p.panR
			if p.amp < VoiceReleaseThreshold {
				g.active--
				g.pops[j] = g.pops[g.active]
			}
		}
		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
