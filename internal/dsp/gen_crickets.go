package dsp

import "math"

type cricketVoice struct {
	rng        RNG
	panL, panR float64
	level      float64
	baseHz     float64
	period     float64 // seconds between the strongest wing strokes
	pause      float64 // typical gap between calls, in seconds

	// A call consists of a few separate wing closures, not a continuous trill.
	strokesLeft int
	next        int // samples until the next stroke
	callHz      float64
	callGain    float64

	osc            Osc
	age, duration  int
	hz, drop, gain float64
	flutter        float64
}

func (v *cricketVoice) startStroke() {
	// Fall field cricket calls (Gryllus pennsylvanicus) typically build
	// to two strong strokes about 50 ms apart: orthsoc.org/sina/489a.htm.
	strengths := [...]float64{.24, .46, .73, .96, 1}
	if v.strokesLeft == 0 {
		v.strokesLeft = len(strengths) - v.rng.Intn(2)
		v.callHz = v.baseHz + v.rng.Range(-28, 28)
		v.callGain = v.level * v.rng.Range(.78, 1)
	}

	// Shorter calls skip the weakest stroke. Stronger strokes are longer,
	// higher in pitch and spaced farther apart.
	strength := strengths[len(strengths)-v.strokesLeft]
	v.strokesLeft--
	v.gain = v.callGain * strength * v.rng.Range(.94, 1.06)
	v.hz = v.callHz - 260*(1-strength) + v.rng.Range(-16, 16)
	v.drop = v.rng.Range(480, 610)
	v.age = 0
	v.duration = int(SampleRate * v.period * (.38 + .39*strength) * v.rng.Range(.95, 1.05))

	var interval float64
	if v.strokesLeft > 0 {
		interval = v.period * (.64 + .38*strength) * v.rng.Range(.95, 1.05)
	} else {
		interval = v.pause * v.rng.Range(.82, 1.18)
		if v.rng.Intn(6) == 0 {
			interval += v.pause * v.rng.Range(.5, 1.3)
		}
	}
	v.next = int(interval * SampleRate)
}

func (v *cricketVoice) sample() float64 {
	if v.next == 0 {
		v.startStroke()
	}
	v.next--
	if v.age >= v.duration {
		return 0
	}

	// The wing resonates at nearly constant pitch before bending down as
	// it closes. Small irregularities in tooth spacing roughen the tone.
	t := float64(v.age) / float64(v.duration)
	v.age++
	bend := max(0, (t-.30)/.70)
	v.flutter += .12 * (v.rng.Float() - v.flutter)
	hz := v.hz - v.drop*bend*bend + 100*v.flutter
	harmonic := 2 * v.osc.Phase
	carrier := v.osc.Step(hz, SampleRate) + .027*LookupSin(harmonic-math.Floor(harmonic))
	env := LookupSin(.5 * t)
	return v.gain * env * env * carrier
}

// CricketsGen places one close field cricket against two more distant callers
// and a quiet bed of band-limited pink noise.
type CricketsGen struct {
	rng    RNG
	voices [3]cricketVoice

	pL, pR   pinkFilter
	hpL, hpR Biquad
	lpL, lpR Biquad
	width    StereoWidth
}

func NewCricketsGen(seed uint64) *CricketsGen {
	g := &CricketsGen{
		rng:   NewRNG(seed),
		width: NewStereoWidth(200, .7, SampleRate),
	}
	const butterQ = math.Sqrt2 * .5
	g.hpL.SetHighPass(300, butterQ, SampleRate)
	g.hpR.SetHighPass(300, butterQ, SampleRate)
	g.lpL.SetLowPass(2500, butterQ, SampleRate)
	g.lpR.SetLowPass(2500, butterQ, SampleRate)

	// Stagger the calls and give each individual a stable position, pitch
	// and cadence. Only the quieter background caller sings at a fast pace.
	for i, c := range [...]struct{ hz, period, pause, level, pan, delay float64 }{
		{4650, .050, .56, 1, .39, 0},
		{4390, .047, .66, .52, .79, .28},
		{4790, .037, .35, .25, .15, .12},
	} {
		v := &g.voices[i]
		v.rng = NewRNG(SplitMix64(&seed))
		v.panL, v.panR = EqualPowerPan(c.pan)
		v.baseHz = c.hz + v.rng.Range(-48, 48)
		v.period = c.period * v.rng.Range(.96, 1.04)
		v.pause = c.pause
		v.level = c.level
		v.next = int(SampleRate * c.delay * v.rng.Range(.8, 1.2))
	}
	return g
}

func (g *CricketsGen) Name() string { return "crickets" }

func (g *CricketsGen) Render(l, r []float32) {
	const bedGain, strokeGain = .063, .55
	for i := range l {
		bl := g.lpL.Process(g.hpL.Process(g.pL.process(g.rng.Float()))) * bedGain
		br := g.lpR.Process(g.hpR.Process(g.pR.process(g.rng.Float()))) * bedGain
		outL, outR := g.width.Process(bl, br)
		for j := range g.voices {
			v := &g.voices[j]
			s := strokeGain * v.sample()
			outL += s * v.panL
			outR += s * v.panR
		}
		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
