package dsp

import "math"

// Distant thunder rolls. Sound from different parts of a lightning channel
// arrives at different times, so a single strike is heard as several
// overlapping rolls over 5-15 seconds instead of one decaying burst.
// Each roll swells in softly (no crack at this distance), grumbles as the
// rough channel segments arrive, and darkens as it fades. Later rolls are
// a little quieter and duller than the first ones.
const thunderVoiceCount = 12

type thunderVoice struct {
	active bool

	amp        float64
	decayMul   float64
	attackEnv  float64
	attackStep float64

	fc, fcEnd, fcRate float64
	svf               SVF
	bState            float64
	pState            pinkFilter
	dc                DCBlocker
	panL, panR        float64
}

// A storm strike in progress: the remaining rolls and where they come from.
type thunderStrike struct {
	rollsLeft, rolls int
	untilNext        float64
	center, bright   float64
}

// ThunderGen synthesizes distant rolling thunder over a faint storm bed.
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

	width StereoWidth

	untilStrike float64 // seconds until the next strike starts
	strike      thunderStrike
	voices      [thunderVoiceCount]thunderVoice

	// 4-14 Hz grumble shared by all rolls: they come from the same channel,
	// so independent wobbles per roll would average out.
	growl SmoothRand
	grain float64
}

// NewThunderGen creates a ThunderGen seeded from seed.
func NewThunderGen(seed uint64) *ThunderGen {
	rng := NewRNG(seed)
	g := &ThunderGen{
		bedDCL: NewDCBlocker(25, SampleRate),
		bedDCR: NewDCBlocker(25, SampleRate),
		bedMod: NewSmoothRand(6, 15, -2, 2, &rng),
		width:  NewStereoWidth(150, .75, SampleRate),
	}
	// Start the first strike shortly after launch rather than leaving the
	// storm silent for its first quarter minute.
	g.untilStrike = rng.Range(.4, 2)

	g.growl = NewSmoothRand(.04, .12, 0, 1, &rng)
	g.grain = grumble(g.growl.Value())
	g.rng = rng
	g.prevBedLin = DBToLin(g.bedMod.Value())
	const butterQ = math.Sqrt2 / 2
	g.bedLPL.SetLowPass(180, butterQ, SampleRate)
	g.bedLPR.SetLowPass(180, butterQ, SampleRate)
	return g
}

func (g *ThunderGen) Name() string { return "thunder" }

func (g *ThunderGen) allocVoice() *thunderVoice {
	quiet := 0
	for i := range g.voices {
		if !g.voices[i].active {
			return &g.voices[i]
		}
		if g.voices[i].amp < g.voices[quiet].amp {
			quiet = i
		}
	}
	return &g.voices[quiet]
}

func (g *ThunderGen) startStrike() {
	n := 3 + g.rng.Intn(5)
	g.strike = thunderStrike{
		rollsLeft: n,
		rolls:     n,
		center:    g.rng.Range(.25, .75),
		bright:    g.rng.Range(.8, 1.2),
	}
}

func (g *ThunderGen) roll() {
	s := &g.strike
	k := s.rolls - s.rollsLeft
	s.rollsLeft--
	s.untilNext = g.rng.Range(.25, 1.6)

	v := g.allocVoice()
	// The second or third roll is often the loudest; after that they fade.
	amp := g.rng.LogRange(.55, 1) * math.Pow(.86, math.Max(0, float64(k)-1))
	if k == 0 {
		amp *= .8
	}
	fcStart := g.rng.Range(320, 560) * s.bright * math.Pow(.9, float64(k))
	fcEnd := g.rng.Range(70, 110)
	life := g.rng.Range(2.5, 6)
	attack := g.rng.Range(.12, .45)

	*v = thunderVoice{
		active:     true,
		amp:        amp,
		decayMul:   math.Exp(-1 / (g.rng.Range(.7, 2.2) * SampleRate)),
		attackStep: 1 / (attack * SampleRate),
		fc:         fcStart,
		fcEnd:      fcEnd,
		fcRate:     math.Log(fcStart/fcEnd) / life,
		dc:         NewDCBlocker(25, SampleRate),
	}
	v.panL, v.panR = EqualPowerPan(s.center + g.rng.Range(-.15, .15))
	v.svf.Set(fcStart, .9, SampleRate)
}

// Square the grumble so brief swells stand out of a quieter rumble.
func grumble(m float64) float64 { return .45 + m*m }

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

	grainStep := (grumble(g.growl.Advance(dt, &g.rng)) - g.grain) / float64(n)
	for i := range g.voices {
		v := &g.voices[i]
		if !v.active {
			continue
		}
		if v.fc > v.fcEnd {
			v.fc = math.Max(v.fcEnd, v.fc*math.Exp(-v.fcRate*dt))
		}
		v.svf.Set(v.fc, .9, SampleRate)
	}

	const bedGain = .07943282 // -22 dB
	for i := 0; i < n; i++ {
		bedLin += bedStep

		// Distant continuous storm bed (brown + pink -> DC block -> LP 180 Hz).
		g.bedBL = .996*g.bedBL + .045*g.rng.Float()
		g.bedBR = .996*g.bedBR + .045*g.rng.Float()
		srcL := .7*g.bedBL + .3*g.bedPL.process(g.rng.Float())
		srcR := .7*g.bedBR + .3*g.bedPR.process(g.rng.Float())
		outL := g.bedLPL.Process(g.bedDCL.Process(srcL)) * bedGain * bedLin
		outR := g.bedLPR.Process(g.bedDCR.Process(srcR)) * bedGain * bedLin

		// Strikes follow each other at irregular but not erratic intervals.
		if g.strike.rollsLeft > 0 {
			if g.strike.untilNext -= 1.0 / SampleRate; g.strike.untilNext <= 0 {
				g.roll()
				if g.strike.rollsLeft == 0 {
					g.untilStrike = g.rng.Range(4, 12)
				}
			}
		} else if g.untilStrike -= 1.0 / SampleRate; g.untilStrike <= 0 {
			g.startStrike()
		}

		var rumL, rumR float64
		for vi := range g.voices {
			v := &g.voices[vi]
			if !v.active {
				continue
			}
			v.bState = .996*v.bState + .045*g.rng.Float()
			noise := .65*v.bState + .35*v.pState.process(g.rng.Float())
			// Raised-cosine swell: distant thunder has no crack.
			swell := 1.0
			if v.attackEnv < 1 {
				v.attackEnv = math.Min(1, v.attackEnv+v.attackStep)
				swell = .5 - .5*math.Cos(math.Pi*v.attackEnv)
			}
			s := v.svf.ProcessLP(v.dc.Process(noise)) * v.amp * swell
			rumL += s * v.panL
			rumR += s * v.panR
			if v.attackEnv >= 1 {
				v.amp *= v.decayMul
			}
			if v.amp < VoiceReleaseThreshold {
				v.active = false
			}
		}

		// Gentle rounding where rolls overlap keeps the crest factor in
		// check. Grumble afterwards, or the rounding would flatten it.
		const sat = .1
		g.grain += grainStep
		outL += sat * math.Tanh(rumL/sat) * g.grain
		outR += sat * math.Tanh(rumR/sat) * g.grain

		outL, outR = g.width.Process(outL, outR)
		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
