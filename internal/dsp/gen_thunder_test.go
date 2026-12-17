package dsp

import (
	"math"
	"testing"
)

// thunderEnvelope returns the slow (<1.5 Hz) and grumble (3-15 Hz) parts of
// the amplitude envelope, sampled at 441 Hz.
func thunderEnvelope(seconds int, seed uint64) (slow, grumble []float64) {
	l, r := renderChannel(ChanThunder, seconds, seed, KeyC)
	const decim, rate = 100, SampleRate / 100
	var smooth, slowLP Biquad
	var band [2]Biquad
	smooth.SetLowPass(30, math.Sqrt2/2, SampleRate)
	slowLP.SetLowPass(1.5, math.Sqrt2/2, rate)
	band[0].SetHighPass(3, math.Sqrt2/2, rate)
	band[1].SetLowPass(15, math.Sqrt2/2, rate)
	for i := range l {
		e := smooth.Process(math.Abs(.5 * (l[i] + r[i])))
		if i%decim == 0 {
			slow = append(slow, slowLP.Process(e))
			grumble = append(grumble, band[1].Process(band[0].Process(e)))
		}
	}
	return slow, grumble
}

// Distant thunder grumbles as rough segments of the channel arrive, rather
// than fading as one smooth burst. Seeds 1-42 measure 0.21-0.22; the
// previous smooth-decay design measured 0.186.
func TestThunderGrumbles(t *testing.T) {
	slow, grumble := thunderEnvelope(60, 42)
	peak := 0.0
	for _, v := range slow {
		peak = math.Max(peak, v)
	}
	var sum float64
	n := 0
	for i, v := range slow {
		if i > 441 && v > peak*math.Pow(10, -15.0/20) {
			sum += (grumble[i] / v) * (grumble[i] / v)
			n++
		}
	}
	depth := math.Sqrt(sum / float64(n))
	t.Logf("grumble depth %.3f", depth)
	if depth < .2 {
		t.Errorf("grumble depth = %.3f, want >= .2", depth)
	}
}

// Strikes come at irregular intervals, but a storm never goes quiet for
// half a minute.
func TestThunderStrikeSpacing(t *testing.T) {
	slow, _ := thunderEnvelope(120, 7)
	peak := 0.0
	for _, v := range slow {
		peak = math.Max(peak, v)
	}
	quiet, longest := 0, 0
	for _, v := range slow {
		if v < peak*math.Pow(10, -18.0/20) {
			quiet++
			longest = max(longest, quiet)
		} else {
			quiet = 0
		}
	}
	gap := float64(longest) / (SampleRate / 100)
	t.Logf("longest lull %.1f s", gap)
	if gap > 20 {
		t.Errorf("longest lull = %.1f s, want <= 20 s", gap)
	}
}
