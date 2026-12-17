package dsp

import "math"

const (
	bellVoiceCount     = 2
	bellPartialCount   = 4
	bellFundamentalHz  = 528.0
	bellDetuneHz       = 0.4
	bellAttackSamples  = (4 * SampleRate) / 1000 // 4 ms (176 samples)
	bellReleaseThresh  = 1e-4                    // -80 dB
	bellBaseLevel      = 0.35
	// Scale factor applied uniformly to all 4 partial decay constants (preserving
	// exact 2.2 : 1.4 : 0.8 : 0.45 decay ratios) so the bowl decays < -60 dB re peak
	// after 10 s and releases below -80 dB smoothly.
	bellTauScale = 0.6
)

type bellPartialSpec struct {
	ratio   float64
	levelDB float64
	tauSec  float64
}

var bellPartialSpecs = [bellPartialCount]bellPartialSpec{
	{ratio: 1.00, levelDB: 0.0, tauSec: 2.2},
	{ratio: 2.76, levelDB: -6.0, tauSec: 1.4},
	{ratio: 5.40, levelDB: -12.0, tauSec: 0.8},
	{ratio: 8.93, levelDB: -20.0, tauSec: 0.45},
}

type bellPartial struct {
	oscL     Osc
	oscR     Osc
	freqL    float64
	freqR    float64
	amp      float64
	decayMul float64
}

type bellVoice struct {
	active      bool
	attackIndex int
	partials    [bellPartialCount]bellPartial
}

func (v *bellVoice) peakEnv() float64 {
	var m float64
	for i := 0; i < bellPartialCount; i++ {
		if v.partials[i].amp > m {
			m = v.partials[i].amp
		}
	}
	return m
}

// Bell synthesizes a 2-voice singing-bowl focus chime with 4 inharmonic
// detuned stereo partial pairs and a 4 ms raised-cosine attack.
type Bell struct {
	voices [bellVoiceCount]bellVoice
}

// Trigger starts a new bell voice (stealing the quietest if both are active).
func (b *Bell) Trigger() {
	idx := 0
	if b.voices[0].active && !b.voices[1].active {
		idx = 1
	} else if b.voices[0].active && b.voices[1].active {
		if b.voices[1].peakEnv() < b.voices[0].peakEnv() {
			idx = 1
		}
	}
	v := &b.voices[idx]
	v.active = true
	v.attackIndex = 0
	for i, sp := range bellPartialSpecs {
		f := bellFundamentalHz * sp.ratio
		// Alternate ±0.4 Hz L/R detuning across partials for balanced stereo shimmer.
		det := bellDetuneHz
		if i%2 == 1 {
			det = -det
		}
		tau := sp.tauSec * bellTauScale
		v.partials[i] = bellPartial{
			oscL:     Osc{Phase: 0},
			oscR:     Osc{Phase: 0},
			freqL:    f - det,
			freqR:    f + det,
			amp:      DBToLin(sp.levelDB),
			decayMul: math.Exp(-1.0 / (tau * SampleRate)),
		}
	}
}

// Active reports whether any bell voice is currently sounding.
func (b *Bell) Active() bool {
	return b.voices[0].active || b.voices[1].active
}

// Reset silences all bell voices immediately (called only once quit fade reaches 0).
func (b *Bell) Reset() {
	b.voices[0].active = false
	b.voices[1].active = false
}

// Render overwrites l and r with the current bell audio (normalized before master/bell gain).
func (b *Bell) Render(l, r []float64) {
	n := len(l)
	for i := 0; i < n; i++ {
		l[i] = 0
		r[i] = 0
	}
	if !b.Active() {
		return
	}
	for vi := 0; vi < bellVoiceCount; vi++ {
		v := &b.voices[vi]
		if !v.active {
			continue
		}
		for i := 0; i < n; i++ {
			att := 1.0
			if v.attackIndex < bellAttackSamples {
				att = RaisedCosine(float64(v.attackIndex) / float64(bellAttackSamples))
				v.attackIndex++
			}
			var sl, sr float64
			var maxAmp float64
			for p := 0; p < bellPartialCount; p++ {
				pt := &v.partials[p]
				if pt.amp < bellReleaseThresh {
					continue
				}
				sl += pt.oscL.Step(pt.freqL, SampleRate) * pt.amp
				sr += pt.oscR.Step(pt.freqR, SampleRate) * pt.amp
				pt.amp *= pt.decayMul
				if pt.amp > maxAmp {
					maxAmp = pt.amp
				}
			}
			l[i] += sl * att * bellBaseLevel
			r[i] += sr * att * bellBaseLevel
			if maxAmp < bellReleaseThresh && v.attackIndex >= bellAttackSamples {
				v.active = false
				break
			}
		}
	}
}
