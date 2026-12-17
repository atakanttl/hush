package analysis

import (
	"math"
	"testing"
)

func TestKWeighting48kHzMatchesBS1770(t *testing.T) {
	s1, s2 := KWeightingBiquads(48000)

	// Official ITU-R BS.1770-4 Table 1 & Table 2 coefficients for 48 kHz.
	wantS1 := []struct {
		name string
		got  float64
		want float64
	}{
		{"s1.b0", s1.b0, 1.53512485958697},
		{"s1.b1", s1.b1, -2.69169618940638},
		{"s1.b2", s1.b2, 1.19839281085285},
		{"s1.a1", s1.a1, -1.69065929318241},
		{"s1.a2", s1.a2, 0.73248077421585},
		{"s2.b0", s2.b0, 1.0},
		{"s2.b1", s2.b1, -2.0},
		{"s2.b2", s2.b2, 1.0},
		{"s2.a1", s2.a1, -1.99004745483398},
		{"s2.a2", s2.a2, 0.99007225036621},
	}
	for _, tc := range wantS1 {
		if math.Abs(tc.got-tc.want) > 1e-10 {
			t.Errorf("%s = %.15f, want %.15f (diff %.3e)", tc.name, tc.got, tc.want, math.Abs(tc.got-tc.want))
		}
	}
}

func TestLoudnessLKFS1kHzSine(t *testing.T) {
	const fs = 44100.0
	n := 44100 * 2
	l := make([]float64, n)
	r := make([]float64, n)
	for i := 0; i < n; i++ {
		v := math.Sin(2.0 * math.Pi * 1000.0 * float64(i) / fs)
		l[i] = v
		r[i] = v
	}
	// A 0 dBFS 1 kHz sine on both L and R should measure ~0.0 LKFS (±0.1 dB).
	lkfs := LoudnessLKFS(l, r, fs)
	if math.Abs(lkfs-0.0) > 0.15 {
		t.Errorf("1 kHz stereo full-scale sine = %.3f LKFS, want ~0.0 ±0.15", lkfs)
	}
}

func TestFFTSinePeakAndGoertzel(t *testing.T) {
	const fs = 44100.0
	n := 44100
	sig := make([]float64, n)
	const freq = 528.0
	for i := 0; i < n; i++ {
		sig[i] = math.Sin(2.0 * math.Pi * freq * float64(i) / fs)
	}

	pOn := GoertzelPower(sig, fs, freq)
	pOff := GoertzelPower(sig, fs, freq+50.0)
	if pOn < 0.45 || pOn > 0.55 {
		t.Errorf("GoertzelPower at %.1f Hz = %.4f, want ~0.5", freq, pOn)
	}
	ratioDB := 10.0 * math.Log10(pOn/pOff)
	if ratioDB < 60 {
		t.Errorf("Goertzel selectivity = %.1f dB, want >= 60 dB", ratioDB)
	}

	pf, _ := GoertzelPeakFreq(sig, fs, 500, 560, 40)
	if math.Abs(pf-freq) > 0.05 {
		t.Errorf("GoertzelPeakFreq = %.4f Hz, want %.4f Hz", pf, freq)
	}

	freqs, psd := WelchPSD(sig, fs, 8192)
	maxIdx := 0
	for i := range psd {
		if psd[i] > psd[maxIdx] {
			maxIdx = i
		}
	}
	if math.Abs(freqs[maxIdx]-freq) > fs/8192.0 {
		t.Errorf("WelchPSD peak at %.2f Hz, want ~%.2f Hz", freqs[maxIdx], freq)
	}
}

func TestPearsonCorr(t *testing.T) {
	x := []float64{1, 2, 3, 4, 5}
	y := []float64{2, 4, 6, 8, 10}
	z := []float64{-1, -2, -3, -4, -5}
	if c := PearsonCorr(x, y); math.Abs(c-1.0) > 1e-12 {
		t.Errorf("corr(x, 2x) = %v, want 1", c)
	}
	if c := PearsonCorr(x, z); math.Abs(c+1.0) > 1e-12 {
		t.Errorf("corr(x, -x) = %v, want -1", c)
	}
}

func TestDetectClicksSynthetic(t *testing.T) {
	const fs = 44100.0
	n := 44100 * 2
	sig := make([]float64, n)
	for i := 0; i < n; i++ {
		sig[i] = 0.25 * math.Sin(2.0*math.Pi*110.0*float64(i)/fs)
	}
	if flags := DetectClicks(sig, fs); len(flags) != 0 {
		t.Errorf("clean sine flagged %d clicks, want 0", len(flags))
	}
	// Inject instant mute at 1.0 s (choose a point where sine is non-zero).
	cut := 44100 + 100 // sin(2*pi*110*100/44100) ≈ 0.999
	for i := cut; i < n; i++ {
		sig[i] = 0
	}
	flags := DetectClicks(sig, fs)
	if len(flags) == 0 {
		t.Errorf("instant mute on sine was not detected")
	}
}
