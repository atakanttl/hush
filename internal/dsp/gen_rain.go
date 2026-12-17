package dsp

import "math"

const rainVoiceCount = 64

type rainVoice struct {
	active   bool
	amp      float64
	decayMul float64
	bp       Biquad
	body     Biquad
	bodyMix  float64
	panL     float64
	panR     float64

	hasPlink      bool
	plinkAmp      float64
	plinkDecayMul float64
	plinkOsc      Osc
	plinkFreq     float64
	plinkFreqStep float64
	plinkSweepRem int
}

func (v *rainVoice) energy() float64 {
	e := v.amp
	if v.hasPlink && v.plinkAmp > e {
		e = v.plinkAmp
	}
	return e
}

// RainGen synthesizes procedural rain: a filtered pink bed with gentle
// breathing, dense high-frequency micro-impacts, and sparse drops with
// occasional upward-chirp plinks.
type RainGen struct {
	rng RNG

	// Bed filters and modulator.
	pL, pR     pinkFilter
	hpL, hpR   Biquad
	lpL, lpR   Biquad
	width      StereoWidth
	bedMod     SmoothRand
	prevBedLin float64

	// Intensity and event schedulers.
	intensityMod SmoothRand
	microSched   PoissonScheduler
	dropSched    PoissonScheduler

	voices [rainVoiceCount]rainVoice
}

// NewRainGen creates a RainGen seeded from seed.
func NewRainGen(seed uint64) *RainGen {
	rng := NewRNG(seed)
	g := &RainGen{
		rng:          rng,
		width:        NewStereoWidth(320.0, 0.7, SampleRate),
		bedMod:       NewSmoothRand(8.0, 20.0, -2.0, 2.0, &rng),
		intensityMod: NewSmoothRand(20.0, 60.0, 0.7, 1.3, &rng),
	}
	g.rng = rng
	g.prevBedLin = DBToLin(g.bedMod.Value())
	const butterQ = math.Sqrt2 * 0.5
	g.hpL.SetHighPass(400.0, butterQ, SampleRate)
	g.hpR.SetHighPass(400.0, butterQ, SampleRate)
	g.lpL.SetLowPass(5000.0, butterQ, SampleRate)
	g.lpR.SetLowPass(5000.0, butterQ, SampleRate)
	return g
}

func (g *RainGen) Name() string { return "rain" }

func (g *RainGen) allocVoice() *rainVoice {
	quietIdx := 0
	quietAmp := math.MaxFloat64
	for i := 0; i < rainVoiceCount; i++ {
		if !g.voices[i].active {
			return &g.voices[i]
		}
		if e := g.voices[i].energy(); e < quietAmp {
			quietAmp = e
			quietIdx = i
		}
	}
	return &g.voices[quietIdx]
}

func (g *RainGen) triggerMicro() {
	v := g.allocVoice()
	tau := g.rng.Range(0.0005, 0.003)
	fc := g.rng.LogRange(2000.0, 8000.0)
	q := g.rng.Range(2.0, 3.5)
	// Log-uniform over 24 dB (ratio 10^(24/20) ≈ 15.85).
	amp := g.rng.LogRange(0.063, 1.0) * 0.35
	panL, panR := EqualPowerPan(g.rng.Float01())

	v.active = true
	v.amp = amp
	v.decayMul = math.Exp(-1.0 / (tau * SampleRate))
	v.bp.Reset()
	v.bp.SetBandPass(fc, q, SampleRate)
	v.panL = panL
	v.panR = panR
	v.hasPlink = false
	v.plinkAmp = 0
	v.bodyMix = 0
}

func (g *RainGen) triggerDrop() {
	v := g.allocVoice()
	tau := g.rng.Range(0.002, 0.006)
	fc := g.rng.LogRange(1000.0, 4000.0)
	q := g.rng.Range(2.0, 3.5)
	amp := g.rng.LogRange(0.25, 1.0) * 0.45
	panL, panR := EqualPowerPan(g.rng.Range(0.1, 0.9))

	v.active = true
	v.amp = amp
	v.decayMul = math.Exp(-1.0 / (tau * SampleRate))
	v.bp.Reset()
	v.bp.SetBandPass(fc, q, SampleRate)
	v.panL = panL
	v.panR = panR

	// Larger drops excite a lower, hollow impact under the initial splash.
	// Keep both components at the same position and drive them from the
	// same noise impulse. Only a minority of splashes get a pitched tail.
	size := (tau - 0.002) / 0.004
	v.body.Reset()
	v.body.SetBandPass(960-540*size, 1.6+size, SampleRate)
	v.bodyMix = 0.55 + 0.9*size
	if g.rng.Float01() < 0.22 {
		v.hasPlink = true
		v.plinkAmp = amp * 0.16 // -16 dB
		plinkTau := g.rng.Range(0.003, 0.008)
		v.plinkDecayMul = math.Exp(-1.0 / (plinkTau * SampleRate))
		v.plinkOsc.Phase = 0
		fStart := g.rng.LogRange(1500.0, 4000.0)
		rise := g.rng.Range(0.20, 0.40)
		sweepDur := g.rng.Range(0.005, 0.015)
		sweepSamples := int(sweepDur * SampleRate)
		if sweepSamples < 1 {
			sweepSamples = 1
		}
		v.plinkFreq = fStart
		v.plinkFreqStep = (fStart * rise) / float64(sweepSamples)
		v.plinkSweepRem = sweepSamples
	} else {
		v.hasPlink = false
		v.plinkAmp = 0
	}
}

// renderBed renders only the filtered stereo rain bed (used by stereo tests).
func (g *RainGen) renderBed(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate
	bedLinEnd := DBToLin(g.bedMod.Advance(dt, &g.rng))
	bedLin := g.prevBedLin
	bedStep := (bedLinEnd - bedLin) / float64(n)
	g.prevBedLin = bedLinEnd

	for i := 0; i < n; i++ {
		bedLin += bedStep
		xl := g.lpL.Process(g.hpL.Process(g.pL.process(g.rng.Float())))
		xr := g.lpR.Process(g.hpR.Process(g.pR.process(g.rng.Float())))
		xl, xr = g.width.Process(xl, xr)
		l[i] = float32(xl * bedLin)
		r[i] = float32(xr * bedLin)
	}
}

func (g *RainGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate
	bedLinEnd := DBToLin(g.bedMod.Advance(dt, &g.rng))
	bedLin := g.prevBedLin
	bedStep := (bedLinEnd - bedLin) / float64(n)
	g.prevBedLin = bedLinEnd

	intensity := g.intensityMod.Advance(dt, &g.rng)
	microRate := 400.0 * intensity
	dropRate := 7.0 * intensity

	for i := 0; i < n; i++ {
		bedLin += bedStep

		// Bed.
		xl := g.lpL.Process(g.hpL.Process(g.pL.process(g.rng.Float())))
		xr := g.lpR.Process(g.hpR.Process(g.pR.process(g.rng.Float())))
		xl, xr = g.width.Process(xl, xr)
		outL := xl * bedLin * 0.85
		outR := xr * bedLin * 0.85

		// Trigger new micro-impacts and drops.
		if g.microSched.Step(&g.rng, microRate, SampleRate) {
			g.triggerMicro()
		}
		if g.dropSched.Step(&g.rng, dropRate, SampleRate) {
			g.triggerDrop()
		}

		// Render active voices.
		for vi := 0; vi < rainVoiceCount; vi++ {
			v := &g.voices[vi]
			if !v.active {
				continue
			}
			var s float64
			if v.amp >= VoiceReleaseThreshold {
				w := g.rng.Float() * v.amp
				s += v.bp.Process(w)
				if v.bodyMix > 0 {
					s += v.bodyMix * v.body.Process(w)
				}
				v.amp *= v.decayMul
			} else {
				v.amp = 0
			}
			if v.hasPlink {
				if v.plinkAmp >= VoiceReleaseThreshold {
					s += v.plinkOsc.Step(v.plinkFreq, SampleRate) * v.plinkAmp
					v.plinkAmp *= v.plinkDecayMul
					if v.plinkSweepRem > 0 {
						v.plinkFreq += v.plinkFreqStep
						v.plinkSweepRem--
					}
				} else {
					v.hasPlink = false
					v.plinkAmp = 0
				}
			}
			outL += s * v.panL
			outR += s * v.panR
			if v.amp == 0 && !v.hasPlink {
				v.active = false
			}
		}

		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
