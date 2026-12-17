package dsp

import "math"

const taperKnee = 0.05

var taperAtKnee = math.Pow(10.0, 2.0*(taperKnee-1.0))

// Taper maps a slider position x in [0, 1] to linear gain using a 40 dB
// perceptual curve with a linear ramp to true zero below 0.05.
func Taper(x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	if x < taperKnee {
		return taperAtKnee * (x / taperKnee)
	}
	return math.Pow(10.0, 2.0*(x-1.0))
}
