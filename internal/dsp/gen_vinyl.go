package dsp

import "math"

const vinylVoiceCount = 24

type vinylVoiceKind uint8

const (
	vinylVoiceTick vinylVoiceKind = iota
	vinylVoicePop
)

type vinylVoice struct {
	active   bool
	kind     vinylVoiceKind
	amp      float64
	decayMul float64
	panL     float64
	panR     float64

	hp OnePoleHP
	bp Biquad
}

// VinylGen synthesizes cozy analog vinyl/tape ambience: warm band-limited
// surface noise (pink -> HP 120 Hz -> LP 4.5 kHz) with subtle 33.33 RPM
// (0.556 Hz) cyclical surface texture, dense tiny dust ticks (Poisson ~30/s,
// 0.5-1.5 ms HP bursts), and sparse soft vinyl pops (Poisson ~1.5/s, 1-3 ms
// BP 1.5-4 kHz), finished with a stereo width stage.
type VinylGen struct {
	rng RNG

	// Warm band-limited surface noise bed.
	pL, pR     pinkFilter
	hpL, hpR   Biquad
	lpL, lpR   Biquad
	width      StereoWidth
	rpmLFO     SineLFO
	rpmLFO2    SineLFO
	driftMod   SmoothRand
	prevBedLin float64

	// Dust tick and pop schedulers + fixed voice pool.
	tickSched PoissonScheduler
	popSched  PoissonScheduler
	voices    [vinylVoiceCount]vinylVoice
}

// NewVinylGen creates a VinylGen seeded from seed.
func NewVinylGen(seed uint64) *VinylGen {
	rng := NewRNG(seed)
	const rpmHz = 33.333333 / 60.0 // 0.5556 Hz (33.33 RPM)
	initPhase := rng.Float01()
	g := &VinylGen{
		width:    NewStereoWidth(180.0, 0.7, SampleRate),
		rpmLFO:   NewSineLFO(rpmHz, initPhase),
		rpmLFO2:  NewSineLFO(rpmHz*2.0, initPhase*2.0+0.17),
		driftMod: NewSmoothRand(8.0, 20.0, -0.8, 0.8, &rng),
	}
	g.rng = rng
	g.prevBedLin = DBToLin(g.driftMod.Value())
	const butterQ = math.Sqrt2 * 0.5
	g.hpL.SetHighPass(120.0, butterQ, SampleRate)
	g.hpR.SetHighPass(120.0, butterQ, SampleRate)
	g.lpL.SetLowPass(4500.0, butterQ, SampleRate)
	g.lpR.SetLowPass(4500.0, butterQ, SampleRate)
	return g
}

func (g *VinylGen) Name() string { return "vinyl" }

func (g *VinylGen) allocVoice() *vinylVoice {
	quietIdx := 0
	quietAmp := math.MaxFloat64
	for i := 0; i < vinylVoiceCount; i++ {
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

func (g *VinylGen) triggerTick() {
	v := g.allocVoice()
	tau := g.rng.Range(0.0005, 0.0015)
	fc := g.rng.LogRange(2500.0, 6000.0)
	amp := g.rng.LogRange(0.04, 0.22)
	panL, panR := EqualPowerPan(g.rng.Range(0.15, 0.85))

	v.active = true
	v.kind = vinylVoiceTick
	v.amp = amp
	v.decayMul = math.Exp(-1.0 / (tau * SampleRate))
	v.hp = NewOnePoleHP(fc, SampleRate)
	v.panL = panL
	v.panR = panR
}

func (g *VinylGen) triggerPop() {
	v := g.allocVoice()
	tau := g.rng.Range(0.001, 0.003)
	fc := g.rng.LogRange(1500.0, 4000.0)
	q := g.rng.Range(1.5, 3.0)
	amp := g.rng.LogRange(0.18, 0.50)
	panL, panR := EqualPowerPan(g.rng.Range(0.15, 0.85))

	v.active = true
	v.kind = vinylVoicePop
	v.amp = amp
	v.decayMul = math.Exp(-1.0 / (tau * SampleRate))
	v.bp.Reset()
	v.bp.SetBandPass(fc, q, SampleRate)
	v.panL = panL
	v.panR = panR
}

func (g *VinylGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	dt := float64(n) / SampleRate

	// Subtle 33.33 RPM cyclical surface texture (±1.5 dB fundamental + gentle 2nd harmonic)
	// combined with slow organic drift.
	rpm1 := g.rpmLFO.Advance(dt)
	rpm2 := g.rpmLFO2.Advance(dt)
	driftDB := g.driftMod.Advance(dt, &g.rng)
	bedDB := driftDB + 1.4*rpm1 + 0.4*rpm2
	bedLinEnd := DBToLin(bedDB)
	bedLin := g.prevBedLin
	bedStep := (bedLinEnd - bedLin) / float64(n)
	g.prevBedLin = bedLinEnd

	// Subtle revolution modulation on dust tick density around 30/s.
	tickRate := 30.0 * (1.0 + 0.15*rpm1)
	const popRate = 1.5

	for i := 0; i < n; i++ {
		bedLin += bedStep

		// Warm band-limited surface noise (pink -> HP 120 Hz -> LP 4.5 kHz).
		xl := g.lpL.Process(g.hpL.Process(g.pL.process(g.rng.Float()))) * bedLin
		xr := g.lpR.Process(g.hpR.Process(g.pR.process(g.rng.Float()))) * bedLin
		outL := xl
		outR := xr

		if g.tickSched.Step(&g.rng, tickRate, SampleRate) {
			g.triggerTick()
		}
		if g.popSched.Step(&g.rng, popRate, SampleRate) {
			g.triggerPop()
		}

		for vi := 0; vi < vinylVoiceCount; vi++ {
			v := &g.voices[vi]
			if !v.active {
				continue
			}
			w := g.rng.Float() * v.amp
			var s float64
			if v.kind == vinylVoiceTick {
				s = v.hp.Process(w)
			} else {
				s = v.bp.Process(w)
			}
			outL += s * v.panL
			outR += s * v.panR
			v.amp *= v.decayMul
			if v.amp < VoiceReleaseThreshold {
				v.active = false
				v.amp = 0
			}
		}

		outL, outR = g.width.Process(outL, outR)
		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
