package dsp

import (
	"math"
	"testing"
)

func TestCricketCall(t *testing.T) {
	// Inspect the foreground caller alone: other crickets can fill its rests.
	// Use short peak windows to distinguish strokes from carrier cycles.
	const window = SampleRate / 500
	for _, seed := range []uint64{1, 42, 123} {
		v := NewCricketsGen(seed).voices[0]
		var peaks []float64
		var active bool
		for i := 0; i < 200; i++ { // first 400 ms
			var peak float64
			for range window {
				peak = max(peak, math.Abs(v.sample()))
			}
			if peak > .04 {
				if !active {
					peaks = append(peaks, 0)
				}
				last := len(peaks) - 1
				peaks[last] = max(peaks[last], peak)
				if i >= 125 {
					t.Fatalf("seed %d: expected a rest after 250 ms", seed)
				}
			}
			active = peak > .04
		}
		if len(peaks) < 4 || len(peaks) > 5 || peaks[len(peaks)-1] < 1.5*peaks[0] {
			t.Errorf("seed %d: expected 4–5 strokes building in strength, got %v", seed, peaks)
		}
	}
}

func TestCricketStrokePitchFalls(t *testing.T) {
	v := NewCricketsGen(42).voices[0]
	v.startStroke()
	// Count cycles in two equal windows, away from the silent endpoints.
	var cycles [2]int
	var prev float64
	n := v.duration / 10
	for i := 0; i < 9*n; i++ {
		x := v.sample()
		if i >= n && prev <= 0 && x > 0 {
			cycles[(i-n)/(4*n)]++
		}
		prev = x
	}
	if cycles[0] <= cycles[1] {
		t.Errorf("expected falling pitch, got %d early and %d late cycles", cycles[0], cycles[1])
	}
}
