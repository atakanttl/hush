package dsp

import "math"

const cricketVoiceCount = 4

type cricketVoice struct {
	carrier1 Osc
	carrier2 Osc
	pulseOsc Osc

	baseFreq  float64
	pulseHz   float64
	panL      float64
	panR      float64
	level     float64

	// Slow rhythmic chirp burst gating (0.3-0.8 s on, 0.4-1.4 s off).
	chirping   bool
	gateRem    int // samples remaining in current on/off phase
	gateEnv    float64
	gateTarget float64
	gateAlpha  float64
}

// CricketsGen synthesizes a warm night cricket chorus: 4 independent
// stereo-panned voices (spread across 0.2..0.8) with harmonic-rich sine
// carriers (~4.0-4.7 kHz + faint 2nd harmonic at -18 dB), amplitude-modulated
// by smooth ~18-24 Hz pulse trains and gated by randomized slow rhythmic chirp
// bursts, over a very soft night air bed (HP 300 Hz, LP 2.5 kHz at -24 dB).
type CricketsGen struct {
	rng RNG

	voices [cricketVoiceCount]cricketVoice

	// Very soft night air bed (pink -> HP 300 Hz -> LP 2.5 kHz at -24 dB).
	pL, pR   pinkFilter
	hpL, hpR Biquad
	lpL, lpR Biquad
	width    StereoWidth
}

// NewCricketsGen creates a CricketsGen seeded from seed.
func NewCricketsGen(seed uint64) *CricketsGen {
	rng := NewRNG(seed)
	g := &CricketsGen{
		width: NewStereoWidth(200.0, 0.7, SampleRate),
	}

	const butterQ = math.Sqrt2 * 0.5
	g.hpL.SetHighPass(300.0, butterQ, SampleRate)
	g.hpR.SetHighPass(300.0, butterQ, SampleRate)
	g.lpL.SetLowPass(2500.0, butterQ, SampleRate)
	g.lpR.SetLowPass(2500.0, butterQ, SampleRate)

	// Spread 4 voices across stereo 0.2..0.8 and across distinct carrier sub-bands
	// in 4.0-4.7 kHz so voices form a warm natural chorus without harsh beating.
	panPositions := [cricketVoiceCount]float64{0.20, 0.40, 0.60, 0.80}
	freqBands := [cricketVoiceCount][2]float64{
		{4020.0, 4160.0},
		{4190.0, 4330.0},
		{4360.0, 4500.0},
		{4530.0, 4680.0},
	}
	gateAlpha := 1.0 - math.Exp(-1.0/(0.015*SampleRate))

	for i := 0; i < cricketVoiceCount; i++ {
		pan := panPositions[i]
		panL, panR := EqualPowerPan(pan)
		f := rng.Range(freqBands[i][0], freqBands[i][1])
		pulse := rng.Range(18.0, 24.0)
		level := rng.Range(0.75, 1.0)
		startOn := i%2 == 0
		var dur float64
		var initEnv, target float64
		if startOn {
			dur = rng.Range(0.15, 0.70)
			initEnv = level
			target = level
		} else {
			dur = rng.Range(0.20, 1.10)
			initEnv = 0.0
			target = 0.0
		}
		g.voices[i] = cricketVoice{
			carrier1:   Osc{Phase: rng.Float01()},
			carrier2:   Osc{Phase: rng.Float01()},
			pulseOsc:   Osc{Phase: rng.Float01()},
			baseFreq:   f,
			pulseHz:    pulse,
			panL:       panL,
			panR:       panR,
			level:      level,
			chirping:   startOn,
			gateRem:    int(dur * SampleRate),
			gateEnv:    initEnv,
			gateTarget: target,
			gateAlpha:  gateAlpha,
		}
	}

	g.rng = rng
	return g
}

func (g *CricketsGen) Name() string { return "crickets" }

func (g *CricketsGen) Render(l, r []float32) {
	n := len(l)
	if n == 0 {
		return
	}
	const (
		harm2Gain = 0.12589254 // -18 dB 2nd harmonic
		bedGain   = 0.06309573 // -24 dB night air bed
	)

	for i := 0; i < n; i++ {
		// Soft night air bed (pink -> HP 300 Hz -> LP 2.5 kHz at -24 dB).
		bl := g.lpL.Process(g.hpL.Process(g.pL.process(g.rng.Float()))) * bedGain
		br := g.lpR.Process(g.hpR.Process(g.pR.process(g.rng.Float()))) * bedGain
		outL, outR := g.width.Process(bl, br)

		// 4 independent cricket voices.
		for vi := 0; vi < cricketVoiceCount; vi++ {
			v := &g.voices[vi]

			v.gateRem--
			if v.gateRem <= 0 {
				v.chirping = !v.chirping
				if v.chirping {
					dur := g.rng.Range(0.30, 0.80)
					v.gateRem = int(dur * SampleRate)
					v.gateTarget = v.level * g.rng.Range(0.80, 1.0)
				} else {
					dur := g.rng.Range(0.40, 1.40)
					v.gateRem = int(dur * SampleRate)
					v.gateTarget = 0.0
				}
				if v.gateRem < 1 {
					v.gateRem = 1
				}
			}

			v.gateEnv += v.gateAlpha * (v.gateTarget - v.gateEnv)

			if v.gateEnv < VoiceReleaseThreshold && !v.chirping {
				// Advance pulse phase cleanly even while silent so syllables stay organic.
				v.pulseOsc.Phase += v.pulseHz / SampleRate
				if v.pulseOsc.Phase >= 1.0 {
					v.pulseOsc.Phase -= 1.0
				}
				continue
			}

			// Smooth pulse train AM (~18-24 Hz): squared raised sine in [0, 1].
			p := 0.5 * (1.0 + v.pulseOsc.Step(v.pulseHz, SampleRate))
			pulseEnv := p * p

			// Harmonic-rich sine carrier (~4.0-4.7 kHz + 2nd harmonic at -18 dB).
			c := v.carrier1.Step(v.baseFreq, SampleRate) +
				harm2Gain*v.carrier2.Step(v.baseFreq*2.0, SampleRate)

			s := c * pulseEnv * v.gateEnv * 0.25
			outL += s * v.panL
			outR += s * v.panR
		}

		l[i] = float32(outL)
		r[i] = float32(outR)
	}
}
