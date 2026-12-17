package dsp

import "math"

// EqualPowerPan maps pan p in [0, 1] (0 = left, 0.5 = center, 1 = right)
// to equal-power left/right gains.
func EqualPowerPan(p float64) (l, r float64) {
	if p <= 0 {
		return 1, 0
	}
	if p >= 1 {
		return 0, 1
	}
	angle := p * (math.Pi * 0.5)
	return math.Cos(angle), math.Sin(angle)
}

// StereoWidth computes M=(L+R)/2, S=(L-R)/2, high-passes S to keep lows
// near-mono, scales S by width, and reconstructs L=M+S, R=M-S.
type StereoWidth struct {
	hpSide Biquad
	width  float64
}

// NewStereoWidth creates a stereo width stage with a 2nd-order Butterworth
// high-pass on the side channel and the given width scaling.
func NewStereoWidth(hpFreq, width, sampleRate float64) StereoWidth {
	var sw StereoWidth
	sw.hpSide.SetHighPass(hpFreq, math.Sqrt2*0.5, sampleRate)
	sw.width = width
	return sw
}

// Process applies the M/S width stage to a stereo frame.
func (w *StereoWidth) Process(l, r float64) (float64, float64) {
	m := 0.5 * (l + r)
	s := 0.5 * (l - r)
	s = w.hpSide.Process(s) * w.width
	return m + s, m - s
}
