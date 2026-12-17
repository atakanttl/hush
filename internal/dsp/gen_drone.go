package dsp

import "math"

const droneNumPartials = 6

type dronePartialSpec struct {
	ratio   float64
	detune  float64 // Hz offset
	levelDB float64
	pan     float64
	lfoHz   float64
}

var dronePartialSpecs = [droneNumPartials]dronePartialSpec{
	{ratio: 1.0, detune: 0.0, levelDB: 0.0, pan: 0.50, lfoHz: 0.0313},
	{ratio: 2.0, detune: 0.0, levelDB: -3.0, pan: 0.35, lfoHz: 0.0389},
	{ratio: 2.0, detune: 0.35, levelDB: -6.0, pan: 0.65, lfoHz: 0.0461},
	{ratio: 3.0, detune: 0.0, levelDB: -8.0, pan: 0.40, lfoHz: 0.0527},
	{ratio: 4.0, detune: 0.0, levelDB: -14.0, pan: 0.60, lfoHz: 0.0607},
	{ratio: 5.0, detune: 0.0, levelDB: -20.0, pan: 0.50, lfoHz: 0.0683},
}

type dronePartial struct {
	oscL          Osc
	oscR          Osc
	lfo           SineLFO
	ratio         float64
	detune        float64
	baseGain      float64
	panL          float64
	panR          float64
	prevAmp       float64
	binauralSplit bool
}

// DroneGen synthesizes a warm harmonic pad with pure harmonic ratios,
// mutually incommensurate slow amplitude LFOs, a 2-second log-frequency
// key glide, and optional binaural L/R frequency splitting.
type DroneGen struct {
	curFreq    float64
	targetFreq float64
	glideMul   float64
	glideRem   int

	curBinaural    float64
	targetBinaural float64
	binauralStep   float64
	binauralRem    int

	partials [droneNumPartials]dronePartial
}

// NewDroneGen creates a DroneGen rooted at rootFreq and seeded from seed.
func NewDroneGen(seed uint64, rootFreq float64) *DroneGen {
	rng := NewRNG(seed)
	if rootFreq <= 0 {
		rootFreq = KeyC.RootFreq()
	}
	g := &DroneGen{
		curFreq:    rootFreq,
		targetFreq: rootFreq,
		glideMul:   1.0,
	}
	for i, sp := range dronePartialSpecs {
		panL, panR := EqualPowerPan(sp.pan)
		lfo := NewSineLFO(sp.lfoHz, rng.Float01())
		base := DBToLin(sp.levelDB)
		// Initial amplitude at current LFO phase (±3 dB).
		initAmp := base * math.Pow(10.0, 0.15*LookupSin(lfo.phase))
		initPhase := rng.Float01()
		g.partials[i] = dronePartial{
			oscL:          Osc{Phase: initPhase},
			oscR:          Osc{Phase: initPhase},
			lfo:           lfo,
			ratio:         sp.ratio,
			detune:        sp.detune,
			baseGain:      base,
			panL:          panL,
			panR:          panR,
			prevAmp:       initAmp,
			binauralSplit: sp.ratio == 1.0 || sp.ratio == 2.0,
		}
	}
	return g
}

func (g *DroneGen) Name() string { return "drone" }

// SetTargetFreq starts a 2-second linear log-frequency glide to freq.
// Must only be called on the audio thread.
func (g *DroneGen) SetTargetFreq(freq float64) {
	if freq <= 0 || freq == g.targetFreq {
		return
	}
	g.targetFreq = freq
	const glideSamples = 2 * SampleRate
	g.glideRem = glideSamples
	g.glideMul = math.Exp((math.Log(freq) - math.Log(g.curFreq)) / float64(glideSamples))
}

// SetTargetBinaural starts a smooth 300 ms glide of the binaural beat split
// (hz == 0 disables binaural mode; hz > 0 splits fundamental & octave by
// -hz/2 on Left and +hz/2 on Right). Must only be called on the audio thread.
func (g *DroneGen) SetTargetBinaural(hz float64) {
	if math.IsNaN(hz) || math.IsInf(hz, 0) || hz < 0 {
		hz = 0
	} else if hz > 40.0 {
		hz = 40.0
	}
	if hz == g.targetBinaural {
		return
	}
	g.targetBinaural = hz
	const glideSamples = (300 * SampleRate) / 1000 // 300 ms smooth glide
	g.binauralRem = glideSamples
	g.binauralStep = (hz - g.curBinaural) / float64(glideSamples)
}

func (g *DroneGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate
	invN := 1.0 / float64(n)

	var ampStart [droneNumPartials]float64
	var ampStep [droneNumPartials]float64
	for p := 0; p < droneNumPartials; p++ {
		pt := &g.partials[p]
		lfoVal := pt.lfo.Advance(dt)
		endAmp := pt.baseGain * math.Pow(10.0, 0.15*lfoVal) // ±3 dB
		ampStart[p] = pt.prevAmp
		ampStep[p] = (endAmp - pt.prevAmp) * invN
		pt.prevAmp = endAmp
	}

	freq := g.curFreq
	glideRem := g.glideRem
	glideMul := g.glideMul

	binaural := g.curBinaural
	binauralRem := g.binauralRem
	binauralStep := g.binauralStep

	for i := 0; i < n; i++ {
		if glideRem > 0 {
			freq *= glideMul
			glideRem--
			if glideRem == 0 {
				freq = g.targetFreq
				glideMul = 1.0
			}
		}
		if binauralRem > 0 {
			binaural += binauralStep
			binauralRem--
			if binauralRem == 0 {
				binaural = g.targetBinaural
				binauralStep = 0
			}
		}
		halfBin := 0.5 * binaural

		var outL, outR float64
		for p := 0; p < droneNumPartials; p++ {
			pt := &g.partials[p]
			ampStart[p] += ampStep[p]
			pf := freq*pt.ratio + pt.detune
			if pt.binauralSplit {
				sL := pt.oscL.Step(pf-halfBin, SampleRate) * ampStart[p]
				sR := pt.oscR.Step(pf+halfBin, SampleRate) * ampStart[p]
				outL += sL * pt.panL
				outR += sR * pt.panR
			} else {
				s := pt.oscL.Step(pf, SampleRate) * ampStart[p]
				outL += s * pt.panL
				outR += s * pt.panR
			}
		}
		l[i] = float32(outL)
		r[i] = float32(outR)
	}

	g.curFreq = freq
	g.glideRem = glideRem
	g.glideMul = glideMul
	g.curBinaural = binaural
	g.binauralRem = binauralRem
	g.binauralStep = binauralStep
}
