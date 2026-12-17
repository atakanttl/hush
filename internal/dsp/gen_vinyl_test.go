package dsp

import (
	"math"
	"sort"
	"testing"
)

type vinylClick struct {
	at     int
	height float64
}

// vinylClicks returns the high-passed vinyl signal's distinct transients
// (at least 4 ms apart) above thr times the median rectified level.
func vinylClicks(t *testing.T, seconds int, thr float64) ([]vinylClick, []float64, float64) {
	t.Helper()
	l, r := renderChannel(ChanVinyl, seconds, 42, KeyC)
	var hp Biquad
	hp.SetHighPass(800, math.Sqrt2/2, SampleRate)
	x := make([]float64, len(l))
	abs := make([]float64, len(l))
	for i := range l {
		x[i] = hp.Process(.5 * (l[i] + r[i]))
		abs[i] = math.Abs(x[i])
	}
	sorted := append([]float64(nil), abs...)
	sort.Float64s(sorted)
	median := sorted[len(sorted)/2]

	gap := SampleRate * 4 / 1000
	var clicks []vinylClick
	for i := 0; i < len(abs); i++ {
		if abs[i] < thr*median {
			continue
		}
		best := i
		for j := i; j < min(len(abs), i+gap); j++ {
			if abs[j] > abs[best] {
				best = j
			}
		}
		clicks = append(clicks, vinylClick{best, abs[best] / median})
		i = best + gap
	}
	return clicks, x, median
}

// Crackle must be discrete clicks standing well clear of the surface hiss,
// not filtered noise. The previous noise-burst design measured a kurtosis
// of 3.3 (Gaussian is 3) and no transients 20 dB above the hiss.
func TestVinylCrackleIsImpulsive(t *testing.T) {
	const seconds = 20
	clicks, x, median := vinylClicks(t, seconds, 10)
	var m2, m4 float64
	loud := 0
	for _, v := range x {
		m2 += v * v
		m4 += v * v * v * v
		if math.Abs(v) > 10*median {
			loud++
		}
	}
	kurtosis := m4 * float64(len(x)) / (m2 * m2)
	rate := float64(len(clicks)) / seconds
	duty := float64(loud) / float64(len(x))
	t.Logf("kurtosis %.1f, clicks 20 dB over hiss %.1f/s, duty %.3f%%", kurtosis, rate, 100*duty)
	if kurtosis < 6 {
		t.Errorf("kurtosis = %.1f, want >= 6: crackle is merging into noise", kurtosis)
	}
	if rate < 3 || rate > 12 {
		t.Errorf("%.1f clicks/s 20 dB over the hiss, want 3-12: too sparse or too dense", rate)
	}
	// Each click lasts well under a millisecond.
	if duty > .002 {
		t.Errorf("signal spends %.3f%% of the time 20 dB over the hiss, want brief clicks", 100*duty)
	}
}

// A radial scratch crosses every groove at the same angle, so the loudest
// clicks recur once per revolution (1.8 s at 33⅓ rpm).
func TestVinylScratchesRecurEachRevolution(t *testing.T) {
	clicks, _, _ := vinylClicks(t, 20, 4)
	sort.Slice(clicks, func(i, j int) bool { return clicks[i].height > clicks[j].height })
	clicks = clicks[:min(40, len(clicks))]
	pairs := func(period float64) int {
		n := 0
		for _, a := range clicks {
			for _, b := range clicks {
				d := float64(b.at-a.at) / SampleRate
				if math.Abs(d-period) < .005 {
					n++
				}
			}
		}
		return n
	}
	rev, other := pairs(1/vinylRPMHz), pairs(1.3)+pairs(2.5)
	t.Logf("loudest 40 clicks: %d pairs one revolution apart, %d at unrelated spacings", rev, other)
	if rev < 10 || other > 3 {
		t.Errorf("revolution pairs = %d (want >= 10), unrelated = %d (want <= 3)", rev, other)
	}
}
