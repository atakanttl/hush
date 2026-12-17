package dsp

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"hush/internal/dsp/analysis"
	"hush/internal/preset"
)

func renderStereo(m *Mixer, frames int) (l, r []float64) {
	raw := make([]byte, frames*8)
	n, err := m.Read(raw)
	if err != nil {
		panic(err)
	}
	if n != len(raw) {
		panic("short read from Mixer")
	}
	l = make([]float64, frames)
	r = make([]float64, frames)
	for i := 0; i < frames; i++ {
		off := i * 8
		l[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[off : off+4])))
		r[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[off+4 : off+8])))
	}
	return l, r
}

func renderChannel(ch Channel, seconds int, seed uint64, key Key) (l, r []float64) {
	var levels [NumChannels]float32
	levels[ch] = 1.0
	m := NewMixer(MixerConfig{
		Seed:   seed,
		Levels: levels,
		Master: 1.0,
		Fade:   1.0,
		Key:    key,
	})
	return renderStereo(m, seconds*SampleRate)
}

func monoMix(l, r []float64) []float64 {
	out := make([]float64, len(l))
	for i := range l {
		out[i] = 0.5 * (l[i] + r[i])
	}
	return out
}

// §7.1 #1: Sanity, per channel at 100%, 20 s render:
// - no NaN/Inf;
// - loudness -18 LKFS ±1.5 dB after calibration;
// - sample peak <= -1 dBFS.
func TestChannelSanityAndLoudness(t *testing.T) {
	const maxPeak = 0.891250938 // -1 dBFS = 10^(-1/20)
	for ch := Channel(0); ch < NumChannels; ch++ {
		ch := ch
		t.Run(ch.String(), func(t *testing.T) {
			l, r := renderChannel(ch, 20, 42, KeyC)
			for i := range l {
				if math.IsNaN(l[i]) || math.IsInf(l[i], 0) || math.IsNaN(r[i]) || math.IsInf(r[i], 0) {
					t.Fatalf("non-finite sample at %d: L=%v R=%v", i, l[i], r[i])
				}
			}
			lkfs := analysis.LoudnessLKFS(l, r, SampleRate)
			pk := math.Max(analysis.Peak(l), analysis.Peak(r))
			pkDB := 20.0 * math.Log10(math.Max(pk, 1e-12))
			t.Logf("%-6s: loudness = %6.2f LKFS, peak = %6.2f dBFS (%.4f)", ch.String(), lkfs, pkDB, pk)

			if math.Abs(lkfs-(-18.0)) > 1.5 {
				t.Errorf("%s loudness = %.2f LKFS, want -18.0 ±1.5 dB", ch.String(), lkfs)
			}
			if pk > maxPeak {
				t.Errorf("%s peak = %.2f dBFS (%.4f), want <= -1 dBFS (%.4f)", ch.String(), pkDB, pk, maxPeak)
			}
		})
	}
}

// §7.1 #2: Spectral shape tests for Pink, Brown, Drone (every key), Rain, Bell.
func TestSpectralShapePink(t *testing.T) {
	l, r := renderChannel(ChanPink, 20, 101, KeyC)
	freqs, psd := analysis.WelchPSD(monoMix(l, r), SampleRate, 8192)
	slope := analysis.SpectralSlopeDBPerOct(freqs, psd, 100, 5000)
	t.Logf("Pink PSD slope (100 Hz - 5 kHz) = %.3f dB/oct", slope)
	if math.Abs(slope-(-3.0)) > 0.75 {
		t.Errorf("Pink slope = %.3f dB/oct, want -3.0 ±0.75", slope)
	}
}

func TestSpectralShapeBrown(t *testing.T) {
	l, r := renderChannel(ChanBrown, 20, 102, KeyC)
	freqs, psd := analysis.WelchPSD(monoMix(l, r), SampleRate, 8192)
	slope := analysis.SpectralSlopeDBPerOct(freqs, psd, 80, 1000)
	subPower := analysis.BandPower(freqs, psd, 0, 15)
	refPower := analysis.BandPower(freqs, psd, 80, 120)
	dcRatioDB := 10.0 * math.Log10(math.Max(subPower, 1e-30)/math.Max(refPower, 1e-30))
	t.Logf("Brown PSD slope (80 Hz - 1 kHz) = %.3f dB/oct; <15 Hz vs 80-120 Hz = %.2f dB", slope, dcRatioDB)

	if math.Abs(slope-(-6.0)) > 1.0 {
		t.Errorf("Brown slope = %.3f dB/oct, want -6.0 ±1.0", slope)
	}
	if dcRatioDB > -20.0 {
		t.Errorf("Brown <15 Hz band = %.2f dB re 80-120 Hz, want <= -20 dB", dcRatioDB)
	}
}

func TestSpectralShapeDroneAllKeys(t *testing.T) {
	// Unique expected harmonic ratios: 1, 2, 3, 4, 5.
	ratios := []float64{1, 2, 3, 4, 5}
	for _, k := range AllKeys {
		k := k
		t.Run(k.String(), func(t *testing.T) {
			l, r := renderChannel(ChanDrone, 8, 200+uint64(k), k)
			mono := monoMix(l, r)
			f0 := k.RootFreq()

			rootPower := analysis.GoertzelPower(mono, SampleRate, f0)
			if rootPower <= 0 {
				t.Fatalf("root power is zero for key %s", k)
			}

			for i, ratio := range ratios {
				expected := f0 * ratio
				// Measure peak frequency within ±2% around expected.
				peakF, peakP := analysis.GoertzelPeakFreq(mono, SampleRate, expected*0.98, expected*1.02, 40)
				relErr := math.Abs(peakF-expected) / expected
				// Note: ratio 2 has a -6 dB chorus partial at +0.35 Hz, which can shift
				// the combined peak slightly (<0.1% at >=110 Hz -> ~0.11 Hz; let's check
				// exact expected vs chorus by verifying power at expected and peak).
				if ratio == 2 {
					// Verify exact ratio-2 peak on left channel (where ratio 2 is panned 0.35
					// and chorus is panned 0.65) or narrow window around expected.
					peakF, _ = analysis.GoertzelPeakFreq(l, SampleRate, expected-0.15, expected+0.15, 20)
					relErr = math.Abs(peakF-expected) / expected
				}
				if relErr > 0.001 {
					t.Errorf("key %s partial %.0fx: peakF=%.4f Hz, want %.4f Hz ±0.1%% (err=%.4f%%)",
						k, ratio, peakF, expected, relErr*100)
				}

				if i < len(ratios)-1 {
					midFreq := f0 * (ratio + 0.5)
					midP := analysis.GoertzelPower(mono, SampleRate, midFreq)
					snrDB := 10.0 * math.Log10(peakP/math.Max(midP, 1e-30))
					if snrDB < 30.0 {
						t.Errorf("key %s partial %.0fx vs midway %.1fx: SNR = %.2f dB, want >= 30 dB",
							k, ratio, ratio+0.5, snrDB)
					}
				}
			}

			// No component at ratio 9/4 above -40 dB re the root.
			p94 := analysis.GoertzelPower(mono, SampleRate, f0*9.0/4.0)
			ratio94DB := 10.0 * math.Log10(math.Max(p94, 1e-30)/rootPower)
			if ratio94DB > -40.0 {
				t.Errorf("key %s ratio 9/4 power = %.2f dB re root, want <= -40 dB", k, ratio94DB)
			}
		})
	}
}

func TestSpectralShapeRain(t *testing.T) {
	l, r := renderChannel(ChanRain, 20, 103, KeyC)
	freqs, psd := analysis.WelchPSD(monoMix(l, r), SampleRate, 8192)
	band := analysis.BandPower(freqs, psd, 300, 10000)
	total := analysis.BandPower(freqs, psd, 0, SampleRate/2)
	frac := band / total
	t.Logf("Rain energy in 300 Hz - 10 kHz = %.2f%%", frac*100)
	if frac < 0.80 {
		t.Errorf("Rain energy in 300 Hz - 10 kHz = %.2f%%, want >= 80%%", frac*100)
	}
}

func TestSpectralShapeBell(t *testing.T) {
	m := NewMixer(MixerConfig{
		Seed:   7,
		Master: 1.0,
		Fade:   0.0, // muted beds; bell bypasses fade
		Key:    KeyC,
	})
	m.RingBell()
	l, r := renderStereo(m, 11*SampleRate)
	mono := monoMix(l, r)

	// Measure peaks over the first 2 seconds where all 4 partials are strong.
	head := mono[:2*SampleRate]
	for _, sp := range bellPartialSpecs {
		expected := bellFundamentalHz * sp.ratio
		peakF, peakP := analysis.GoertzelPeakFreq(head, SampleRate, expected*0.97, expected*1.03, 60)
		relErr := math.Abs(peakF-expected) / expected
		t.Logf("Bell partial %.2fx: expected=%.2f Hz, measured=%.2f Hz (err=%.3f%%, power=%.2e)",
			sp.ratio, expected, peakF, relErr*100, peakP)
		if relErr > 0.005 {
			t.Errorf("Bell partial %.2fx: measured %.2f Hz, want %.2f Hz ±0.5%%", sp.ratio, peakF, expected)
		}
		if peakP <= 0 {
			t.Errorf("Bell partial %.2fx has zero power", sp.ratio)
		}
	}

	// Level < -60 dB re peak after 10 s.
	overallPeak := math.Max(analysis.Peak(l), analysis.Peak(r))
	tailStart := 10 * SampleRate
	tailPeak := math.Max(analysis.Peak(l[tailStart:]), analysis.Peak(r[tailStart:]))
	tailDB := 20.0 * math.Log10(math.Max(tailPeak, 1e-15)/overallPeak)
	t.Logf("Bell level after 10 s = %.2f dB re peak", tailDB)
	if tailDB >= -60.0 {
		t.Errorf("Bell level after 10 s = %.2f dB re peak, want < -60 dB", tailDB)
	}
}

// §7.1 #3: Motion tests (250 ms RMS envelope).
func TestMotionWaves(t *testing.T) {
	// Render 120 s so autocorrelation has plenty of wave cycles.
	l, r := renderChannel(ChanWaves, 120, 301, KeyC)
	mono := monoMix(l, r)
	winSamples := SampleRate / 4 // 250 ms
	env := analysis.RMSEnvelope(mono, winSamples)

	p90 := analysis.Percentile(env, 90)
	p10 := analysis.Percentile(env, 10)
	dynDB := 20.0 * math.Log10(p90/math.Max(p10, 1e-12))

	// Autocorrelation up to 20 s (80 lags of 250 ms).
	ac := analysis.Autocorrelation(env, 80)
	// Find first local peak after crossing zero / minimum (lag >= 4 s = 16).
	bestLag := -1
	bestVal := -2.0
	for lag := 16; lag <= 72; lag++ {
		if ac[lag] > ac[lag-1] && ac[lag] >= ac[lag+1] {
			if ac[lag] > bestVal {
				bestVal = ac[lag]
				bestLag = lag
			}
		}
	}
	peakLagSec := float64(bestLag) * 0.25
	t.Logf("Waves: p90/p10 = %.2f dB, autocorr peak lag = %.2f s (val=%.3f)", dynDB, peakLagSec, bestVal)

	if peakLagSec < 6.0 || peakLagSec > 12.0 {
		t.Errorf("Waves autocorrelation peak lag = %.2f s, want in [6, 12] s", peakLagSec)
	}
	if dynDB < 6.0 {
		t.Errorf("Waves envelope p90/p10 = %.2f dB, want >= 6 dB", dynDB)
	}
}

func TestMotionWind(t *testing.T) {
	l, r := renderChannel(ChanWind, 60, 302, KeyC)
	mono := monoMix(l, r)
	winSamples := SampleRate / 4 // 250 ms
	env := analysis.RMSEnvelope(mono, winSamples)

	p90 := analysis.Percentile(env, 90)
	p10 := analysis.Percentile(env, 10)
	dynDB := 20.0 * math.Log10(p90/math.Max(p10, 1e-12))

	// Per-second spectral centroid standard deviation.
	centroids := make([]float64, 60)
	for sec := 0; sec < 60; sec++ {
		seg := mono[sec*SampleRate : (sec+1)*SampleRate]
		centroids[sec] = analysis.SpectralCentroid(seg, SampleRate)
	}
	centStd := analysis.StdDev(centroids)
	t.Logf("Wind: p90/p10 = %.2f dB, spectral centroid stddev = %.2f Hz", dynDB, centStd)

	if dynDB < 4.0 {
		t.Errorf("Wind envelope p90/p10 = %.2f dB, want >= 4 dB", dynDB)
	}
	if centStd < 50.0 {
		t.Errorf("Wind spectral centroid stddev = %.2f Hz, want >= 50 Hz", centStd)
	}
}

// §7.1 #4: Stereo correlation tests for Brown, Pink, and the Rain bed.
func TestStereoCorrelation(t *testing.T) {
	check := func(name string, l, r []float64) {
		t.Helper()
		fullCorr := analysis.PearsonCorr(l, r)
		lpL := analysis.LowPassButterworth4(l, SampleRate, 150.0)
		lpR := analysis.LowPassButterworth4(r, SampleRate, 150.0)
		// Skip first 0.2 s filter settling.
		skip := SampleRate / 5
		lowCorr := analysis.PearsonCorr(lpL[skip:], lpR[skip:])
		t.Logf("%-8s: <150 Hz corr = %.4f, full-band corr = %.4f", name, lowCorr, fullCorr)
		if lowCorr < 0.9 {
			t.Errorf("%s <150 Hz L/R corr = %.4f, want >= 0.9", name, lowCorr)
		}
		if fullCorr < 0.2 || fullCorr > 0.8 {
			t.Errorf("%s full-band L/R corr = %.4f, want in [0.2, 0.8]", name, fullCorr)
		}
	}

	bL, bR := renderChannel(ChanBrown, 20, 401, KeyC)
	check("brown", bL, bR)

	pL, pR := renderChannel(ChanPink, 20, 402, KeyC)
	check("pink", pL, pR)

	// Rain bed directly.
	rg := NewRainGen(403)
	frames := 20 * SampleRate
	rbL := make([]float64, frames)
	rbR := make([]float64, frames)
	var bl [MaxBlock]float32
	var br [MaxBlock]float32
	for off := 0; off < frames; off += MaxBlock {
		n := MaxBlock
		if off+n > frames {
			n = frames - off
		}
		rg.renderBed(bl[:n], br[:n])
		for i := 0; i < n; i++ {
			rbL[off+i] = float64(bl[i])
			rbR[off+i] = float64(br[i])
		}
	}
	check("rain-bed", rbL, rbR)
}

// §7.1 #7: Bus tests:
// - All 10 channels at 100% with master at 100%: peak < 1.0, <= 1% above clipper threshold.
// - Every built-in preset at master 100%: <= 0.01% above clipper threshold, mean GR < 1 dB.
func TestBusAllChannelsAndPresets(t *testing.T) {
	t.Run("all_10_at_100", func(t *testing.T) {
		var levels [NumChannels]float32
		for i := range levels {
			levels[i] = 1.0
		}
		m := NewMixer(MixerConfig{
			Seed:   500,
			Levels: levels,
			Master: 1.0,
			Fade:   1.0,
			Key:    KeyC,
		})
		m.bus.recordStats = true
		renderStereo(m, 20*SampleRate)
		st := m.bus.stats
		t.Logf("All 10 @100%%: peak=%.4f, clipped=%.4f%%, meanGR=%.2f dB",
			st.MaxSampleAbsOut, st.ClippedFraction()*100, st.MeanGainReductionDB())
		if st.MaxSampleAbsOut >= 1.0 {
			t.Errorf("peak = %.6f, want < 1.0", st.MaxSampleAbsOut)
		}
		if st.ClippedFraction() > 0.01 {
			t.Errorf("clipped fraction = %.4f%%, want <= 1%%", st.ClippedFraction()*100)
		}
	})

	for i, pr := range preset.BuiltIns() {
		t.Run(pr.Name, func(t *testing.T) {
			var levels [NumChannels]float32
			for ch, pos := range pr.LevelArray() {
				levels[ch] = float32(pos) / 100
			}
			m := NewMixer(MixerConfig{
				Seed:   510 + uint64(i),
				Levels: levels,
				Master: 1.0,
				Fade:   1.0,
				Key:    KeyC,
			})
			m.bus.recordStats = true
			renderStereo(m, 20*SampleRate)
			st := m.bus.stats
			t.Logf("%-14s: peak=%.4f, clipped=%.5f%%, meanGR=%.3f dB",
				pr.Name, st.MaxSampleAbsOut, st.ClippedFraction()*100, st.MeanGainReductionDB())
			if st.ClippedFraction() > 0.0001 {
				t.Errorf("%s clipped = %.5f%%, want <= 0.01%%", pr.Name, st.ClippedFraction()*100)
			}
			if st.MeanGainReductionDB() >= 1.0 {
				t.Errorf("%s mean GR = %.3f dB, want < 1 dB", pr.Name, st.MeanGainReductionDB())
			}
		})
	}
}

// §7.1 #9: Determinism: same seed -> byte-identical output across two mixers.
func TestDeterminism(t *testing.T) {
	cfg := MixerConfig{
		Seed:   123456789,
		Levels: [NumChannels]float32{0.8, 0.7, 0.9, 0.6, 0.85, 0.75, 0.8, 0.75, 0.7, 0.65},
		Master: 0.85,
		Fade:   1.0,
		Key:    KeyD,
	}
	m1 := NewMixer(cfg)
	m2 := NewMixer(cfg)
	m1.SetDroneBinaural(7.0)
	m2.SetDroneBinaural(7.0)
	m1.SetWarmth(0.5)
	m2.SetWarmth(0.5)
	buf1 := make([]byte, 5*SampleRate*8)
	buf2 := make([]byte, 5*SampleRate*8)
	_, _ = m1.Read(buf1)
	_, _ = m2.Read(buf2)
	if !bytes.Equal(buf1, buf2) {
		t.Fatal("two mixers with identical seed and config produced different bytes")
	}
}

// §7.1 #10: Long-run oscillator stability: 1e8 steps (~38 min), phase stays in [0, 1)
// and frequency measured over the last second is within 0.01 Hz.
func TestOscillatorLongRunStability(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 1e8-step oscillator stability test in -short mode")
	}
	const (
		totalSteps = 100_000_000
		testFreq   = 440.0
	)
	var osc Osc
	lastSec := make([]float64, SampleRate)
	tailStart := totalSteps - SampleRate
	for i := 0; i < totalSteps; i++ {
		v := osc.Step(testFreq, SampleRate)
		if osc.Phase < 0 || osc.Phase >= 1.0 || math.IsNaN(osc.Phase) {
			t.Fatalf("phase out of [0, 1) at step %d: %v", i, osc.Phase)
		}
		if i >= tailStart {
			lastSec[i-tailStart] = v
		}
	}
	measFreq, _ := analysis.GoertzelPeakFreq(lastSec, SampleRate, testFreq-1.0, testFreq+1.0, 40)
	t.Logf("After 1e8 steps: phase=%.6f, measured freq=%.6f Hz (err=%.6f Hz)",
		osc.Phase, measFreq, math.Abs(measFreq-testFreq))
	if math.Abs(measFreq-testFreq) > 0.01 {
		t.Errorf("measured frequency = %.6f Hz, want %.2f ±0.01 Hz", measFreq, testFreq)
	}
}

func TestFireCracklePeaks(t *testing.T) {
	// §4.8.7: Crackle peaks must stay <= -6 dBFS at level 100%.
	// Exercise the same impulse, resonance and decay as the live renderer.
	rng := NewRNG(777)
	maxCrackle := 0.0
	for iter := 0; iter < 500; iter++ {
		p := newFirePop(&rng, rng.Float01(), rng.Range(.1, .9))
		gain := max(p.panL, p.panR) * ChannelCalibration[ChanFire]
		for p.amp >= VoiceReleaseThreshold {
			maxCrackle = max(maxCrackle, math.Abs(p.sample(rng.Float()))*gain)
		}
	}
	pkDB := 20.0 * math.Log10(math.Max(maxCrackle, 1e-12))
	t.Logf("Fire isolated crackle peak = %.2f dBFS (%.4f)", pkDB, maxCrackle)
	if pkDB > -6.0 {
		t.Errorf("Fire crackle peak = %.2f dBFS, want <= -6 dBFS", pkDB)
	}
}

func TestFireTexture(t *testing.T) {
	const seconds = 8
	l, r := renderChannel(ChanFire, seconds, 42, KeyC)
	mono := monoMix(l, r)
	freqs, psd := analysis.WelchPSD(mono, SampleRate, 4096)
	sub := analysis.BandPower(freqs, psd, 0, 60)
	total := analysis.BandPower(freqs, psd, 0, SampleRate/2)
	if sub > .15*total {
		t.Errorf("sub-bass dominates the hearth: %.1f%% below 60 Hz", 100*sub/total)
	}

	// Count distinct bright attacks above the hiss, ignoring the quieter
	// ticks. A sustained noise bed must not pass just by getting brighter.
	var hp Biquad
	hp.SetHighPass(4000, math.Sqrt2/2, SampleRate)
	last, attacks, rapid := -SampleRate, 0, 0
	for i, x := range mono {
		if math.Abs(hp.Process(x)) > .12 {
			if gap := i - last; gap > SampleRate/100 {
				attacks++
				// Frequent loud hits within 35 ms fuse into a dry crunch.
				if gap < 35*SampleRate/1000 {
					rapid++
				}
			}
			last = i
		}
	}
	if attacks < seconds*2 || attacks > seconds*25 {
		t.Errorf("got %d distinct fire crackles in %d s", attacks, seconds)
	}
	if rapid > attacks/4 {
		t.Errorf("%d of %d fire crackles landed too close together", rapid, attacks)
	}
}

func TestChannelKeyAndTaperAPI(t *testing.T) {
	for ch := Channel(0); ch < NumChannels; ch++ {
		parsed, ok := ParseChannel(ch.String())
		if !ok || parsed != ch {
			t.Errorf("ParseChannel(%q) = (%v, %v), want (%v, true)", ch.String(), parsed, ok, ch)
		}
		if ch.DisplayName() == "" || ch.DisplayName() == "Unknown" {
			t.Errorf("bad DisplayName for %v", ch)
		}
	}
	if _, ok := ParseChannel("invalid"); ok {
		t.Error("ParseChannel(invalid) should fail")
	}

	for _, k := range AllKeys {
		parsed, ok := ParseKey(k.String())
		if !ok || parsed != k {
			t.Errorf("ParseKey(%q) = (%v, %v), want (%v, true)", k.String(), parsed, ok, k)
		}
		if k.RootFreq() < 55.0 || k.RootFreq() > 100.0 {
			t.Errorf("key %s root freq %.2f outside [55, 100] Hz", k, k.RootFreq())
		}
	}
	if k, ok := ParseKey("eb"); !ok || k != KeyEb {
		t.Errorf("case-insensitive ParseKey(eb) = (%v, %v), want (Eb, true)", k, ok)
	}
	if _, ok := ParseKey("H"); ok {
		t.Error("ParseKey(H) should fail")
	}

	// Taper checks (§4.2).
	if Taper(0) != 0 {
		t.Errorf("Taper(0) = %v, want 0", Taper(0))
	}
	if Taper(1) != 1 {
		t.Errorf("Taper(1) = %v, want 1", Taper(1))
	}
	if math.Abs(Taper(0.5)-0.1) > 1e-9 {
		t.Errorf("Taper(0.5) = %v, want 0.1 (-20 dB)", Taper(0.5))
	}
	if math.Abs(20*math.Log10(Taper(0.75))-(-10.0)) > 1e-6 {
		t.Errorf("Taper(0.75) = %.4f dB, want -10 dB", 20*math.Log10(Taper(0.75)))
	}
	// Continuity at knee 0.05.
	if math.Abs(Taper(0.05)-Taper(0.049999999)) > 1e-6 {
		t.Errorf("Taper discontinuous at 0.05")
	}
}

func TestNewChannelsCharacteristics(t *testing.T) {
	t.Run("thunder_low_freq_and_motion", func(t *testing.T) {
		l, r := renderChannel(ChanThunder, 20, 42, KeyC)
		mono := monoMix(l, r)
		freqs, psd := analysis.WelchPSD(mono, SampleRate, 8192)
		low := analysis.BandPower(freqs, psd, 20, 400)
		total := analysis.BandPower(freqs, psd, 0, SampleRate/2)
		frac := low / total
		env := analysis.RMSEnvelope(mono, SampleRate/4)
		dynDB := 20.0 * math.Log10(analysis.Percentile(env, 90)/math.Max(analysis.Percentile(env, 10), 1e-12))
		t.Logf("Thunder: <400 Hz energy = %.2f%%, p90/p10 = %.2f dB", frac*100, dynDB)
		if frac < 0.85 {
			t.Errorf("Thunder <400 Hz energy = %.2f%%, want >= 85%%", frac*100)
		}
		if dynDB < 6.0 {
			t.Errorf("Thunder p90/p10 = %.2f dB, want >= 6 dB", dynDB)
		}
	})

	t.Run("vinyl_band_limited", func(t *testing.T) {
		l, r := renderChannel(ChanVinyl, 20, 43, KeyC)
		freqs, psd := analysis.WelchPSD(monoMix(l, r), SampleRate, 8192)
		band := analysis.BandPower(freqs, psd, 100, 6000)
		total := analysis.BandPower(freqs, psd, 0, SampleRate/2)
		frac := band / total
		t.Logf("Vinyl: 100 Hz - 6 kHz energy = %.2f%%", frac*100)
		if frac < 0.85 {
			t.Errorf("Vinyl 100 Hz - 6 kHz energy = %.2f%%, want >= 85%%", frac*100)
		}
	})

	t.Run("crickets_carrier_band", func(t *testing.T) {
		l, r := renderChannel(ChanCrickets, 20, 44, KeyC)
		freqs, psd := analysis.WelchPSD(monoMix(l, r), SampleRate, 8192)
		carrier := analysis.BandPower(freqs, psd, 3800, 4900)
		total := analysis.BandPower(freqs, psd, 0, SampleRate/2)
		frac := carrier / total
		t.Logf("Crickets: 3.8-4.9 kHz energy = %.2f%%", frac*100)
		if frac < 0.70 {
			t.Errorf("Crickets 3.8-4.9 kHz energy = %.2f%%, want >= 70%%", frac*100)
		}
	})
}

func TestDroneBinaural(t *testing.T) {
	for _, hz := range []float64{4.0, 7.0, 10.0} {
		hz := hz
		t.Run("split_"+keyNameOrHz(hz), func(t *testing.T) {
			m := NewMixer(MixerConfig{
				Seed:   700,
				Levels: [NumChannels]float32{ChanDrone: 1.0},
				Master: 1.0,
				Fade:   1.0,
				Key:    KeyC,
			})
			m.SetDroneBinaural(hz)
			if got := m.DroneBinaural(); got != hz {
				t.Fatalf("DroneBinaural() = %v, want %v", got, hz)
			}

			// Settle past the 300 ms binaural glide, then measure over 6 s.
			renderStereo(m, SampleRate)
			l, r := renderStereo(m, 6*SampleRate)

			f0 := KeyC.RootFreq()
			wantL := f0 - hz*0.5
			wantR := f0 + hz*0.5

			peakL, _ := analysis.GoertzelPeakFreq(l, SampleRate, wantL-2.0, wantL+2.0, 80)
			peakR, _ := analysis.GoertzelPeakFreq(r, SampleRate, wantR-2.0, wantR+2.0, 80)
			sep := peakR - peakL
			t.Logf("Binaural %.1f Hz (root %.2f): L=%.3f Hz (want %.3f), R=%.3f Hz (want %.3f), sep=%.3f Hz",
				hz, f0, peakL, wantL, peakR, wantR, sep)

			if math.Abs(peakL-wantL) > 0.15 {
				t.Errorf("L fundamental = %.3f Hz, want %.3f ±0.15 Hz", peakL, wantL)
			}
			if math.Abs(peakR-wantR) > 0.15 {
				t.Errorf("R fundamental = %.3f Hz, want %.3f ±0.15 Hz", peakR, wantR)
			}
			if math.Abs(sep-hz) > 0.20 {
				t.Errorf("L/R separation = %.3f Hz, want %.2f ±0.20 Hz", sep, hz)
			}

			// Also verify octave (ratio 2) is split L/R by ±hz/2.
			wantOctL := 2*f0 - hz*0.5
			wantOctR := 2*f0 + hz*0.5
			octL, _ := analysis.GoertzelPeakFreq(l, SampleRate, wantOctL-1.5, wantOctL+1.5, 60)
			octR, _ := analysis.GoertzelPeakFreq(r, SampleRate, wantOctR-1.5, wantOctR+1.5, 60)
			t.Logf("Binaural %.1f Hz (octave): L=%.3f Hz (want %.3f), R=%.3f Hz (want %.3f)",
				hz, octL, wantOctL, octR, wantOctR)
			if math.Abs(octL-wantOctL) > 0.5 {
				t.Errorf("L octave = %.3f Hz, want %.3f ±0.5 Hz", octL, wantOctL)
			}
			if math.Abs(octR-wantOctR) > 0.5 {
				t.Errorf("R octave = %.3f Hz, want %.3f ±0.5 Hz", octR, wantOctR)
			}
		})
	}

	t.Run("zero_clicks_on_toggle", func(t *testing.T) {
		m := NewMixer(MixerConfig{
			Seed:   705,
			Levels: [NumChannels]float32{ChanDrone: 0.9},
			Master: 0.9,
			Fade:   1.0,
			Key:    KeyC,
		})
		var allL, allR []float64
		appendSec := func(sec float64) {
			l, r := renderStereo(m, int(sec*SampleRate))
			allL = append(allL, l...)
			allR = append(allR, r...)
		}

		appendSec(1.0)
		m.SetDroneBinaural(7.0)
		appendSec(1.0)
		m.SetDroneBinaural(10.0)
		appendSec(1.0)
		m.SetDroneBinaural(0.0)
		appendSec(1.0)
		m.SetDroneBinaural(4.0)
		appendSec(1.0)

		flagsL := analysis.DetectClicks(allL, SampleRate)
		flagsR := analysis.DetectClicks(allR, SampleRate)
		if len(flagsL) != 0 || len(flagsR) != 0 {
			t.Errorf("binaural toggle flagged clicks: L=%d R=%d", len(flagsL), len(flagsR))
		}
	})

	t.Run("clamping", func(t *testing.T) {
		m := NewMixer(MixerConfig{Seed: 706, Master: 1.0, Fade: 1.0, Key: KeyC})
		m.SetDroneBinaural(-5.0)
		if m.DroneBinaural() != 0 {
			t.Errorf("negative hz = %v, want 0", m.DroneBinaural())
		}
		m.SetDroneBinaural(math.NaN())
		if m.DroneBinaural() != 0 {
			t.Errorf("NaN hz = %v, want 0", m.DroneBinaural())
		}
		m.SetDroneBinaural(100.0)
		if m.DroneBinaural() != 40.0 {
			t.Errorf("excessive hz = %v, want 40.0", m.DroneBinaural())
		}
	})
}

func keyNameOrHz(hz float64) string {
	switch hz {
	case 4.0:
		return "4Hz"
	case 7.0:
		return "7Hz"
	case 10.0:
		return "10Hz"
	default:
		return "custom"
	}
}

func TestMasterWarmthTilt(t *testing.T) {
	measureRatioDB := func(warmth float32) float64 {
		m := NewMixer(MixerConfig{
			Seed:   720,
			Levels: [NumChannels]float32{ChanPink: 1.0},
			Master: 1.0,
			Fade:   1.0,
			Key:    KeyC,
		})
		m.SetWarmth(warmth)
		// Skip first 0.2 s so 50 ms warmth ramp is completely settled.
		renderStereo(m, SampleRate/5)
		l, r := renderStereo(m, 10*SampleRate)
		freqs, psd := analysis.WelchPSD(monoMix(l, r), SampleRate, 8192)
		low := analysis.BandPower(freqs, psd, 80, 400)
		high := analysis.BandPower(freqs, psd, 2500, 8000)
		return 10.0 * math.Log10(high/low)
	}

	neutral := measureRatioDB(0.0)
	warm := measureRatioDB(1.0)
	bright := measureRatioDB(-1.0)
	t.Logf("HF/LF ratio (dB): warm(+1.0)=%.2f, neutral(0.0)=%.2f, bright(-1.0)=%.2f",
		warm, neutral, bright)

	if warm >= neutral-4.0 {
		t.Errorf("warm (+1.0) HF/LF = %.2f dB, want at least 4 dB below neutral (%.2f dB)", warm, neutral)
	}
	if bright <= neutral+4.0 {
		t.Errorf("bright (-1.0) HF/LF = %.2f dB, want at least 4 dB above neutral (%.2f dB)", bright, neutral)
	}

	// Verify 0.0 is exact unity pass-through.
	t.Run("zero_unity_passthrough", func(t *testing.T) {
		cfg := MixerConfig{
			Seed:   721,
			Levels: [NumChannels]float32{ChanPink: 0.9, ChanBrown: 0.8},
			Master: 0.9,
			Fade:   1.0,
			Key:    KeyC,
		}
		m1 := NewMixer(cfg)
		m2 := NewMixer(cfg)
		m2.SetWarmth(0.0)
		buf1 := make([]byte, SampleRate*8)
		buf2 := make([]byte, SampleRate*8)
		_, _ = m1.Read(buf1)
		_, _ = m2.Read(buf2)
		if !bytes.Equal(buf1, buf2) {
			t.Fatal("SetWarmth(0.0) was not bit-identical unity pass-through")
		}
	})

	// Verify zero clicks when sweeping warmth on Brown + Drone.
	t.Run("zero_clicks_on_sweep", func(t *testing.T) {
		m := NewMixer(MixerConfig{
			Seed:   722,
			Levels: [NumChannels]float32{ChanBrown: 0.85, ChanDrone: 0.75},
			Master: 0.85,
			Fade:   1.0,
			Key:    KeyC,
		})
		var allL, allR []float64
		appendSec := func(sec float64) {
			l, r := renderStereo(m, int(sec*SampleRate))
			allL = append(allL, l...)
			allR = append(allR, r...)
		}
		appendSec(1.0)
		m.SetWarmth(1.0)
		appendSec(1.0)
		m.SetWarmth(-1.0)
		appendSec(1.0)
		m.SetWarmth(0.0)
		appendSec(1.0)

		flagsL := analysis.DetectClicks(allL, SampleRate)
		flagsR := analysis.DetectClicks(allR, SampleRate)
		if len(flagsL) != 0 || len(flagsR) != 0 {
			t.Errorf("warmth sweep flagged clicks: L=%d R=%d", len(flagsL), len(flagsR))
		}
	})

	// Verify clamping and getter.
	t.Run("clamping", func(t *testing.T) {
		m := NewMixer(MixerConfig{Seed: 723, Master: 1.0, Fade: 1.0, Key: KeyC})
		m.SetWarmth(2.5)
		if m.Warmth() != 1.0 {
			t.Errorf("Warmth(2.5) = %v, want 1.0", m.Warmth())
		}
		m.SetWarmth(-3.0)
		if m.Warmth() != -1.0 {
			t.Errorf("Warmth(-3.0) = %v, want -1.0", m.Warmth())
		}
		m.SetWarmth(float32(math.NaN()))
		if m.Warmth() != 0 {
			t.Errorf("Warmth(NaN) = %v, want 0", m.Warmth())
		}
	})

	// Verify all 10 channels at 100% with extreme warmth never clips >= 1.0.
	t.Run("no_clip_at_extremes", func(t *testing.T) {
		for _, w := range []float32{1.0, -1.0} {
			var levels [NumChannels]float32
			for i := range levels {
				levels[i] = 1.0
			}
			m := NewMixer(MixerConfig{
				Seed:   724,
				Levels: levels,
				Master: 1.0,
				Fade:   1.0,
				Key:    KeyC,
			})
			m.SetWarmth(w)
			l, r := renderStereo(m, 5*SampleRate)
			pk := math.Max(analysis.Peak(l), analysis.Peak(r))
			if pk >= 1.0 {
				t.Errorf("warmth=%+.1f peak=%.6f, want < 1.0", w, pk)
			}
		}
	})
}
