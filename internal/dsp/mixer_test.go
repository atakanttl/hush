package dsp

import (
	"math"
	"testing"
	"time"

	"hush/internal/dsp/analysis"
)

// dcGen outputs a constant DC value of 0.25 on both L and R for envelope tests (§7.1 #5).
type dcGen struct {
	val float32
}

func (g *dcGen) Name() string { return "dc" }
func (g *dcGen) Render(l, r []float32) {
	for i := range l {
		l[i] = g.val
		r[i] = g.val
	}
}

func newDCMixer(levels [NumChannels]float32, master, fade float32) *Mixer {
	var gens [NumChannels]Generator
	for i := range gens {
		gens[i] = &dcGen{val: 0.25}
	}
	return newMixerWithGenerators(MixerConfig{
		Seed:   1,
		Levels: levels,
		Master: master,
		Fade:   fade,
		Key:    KeyC,
	}, gens, true)
}

func checkEnvelope(t *testing.T, name string, sig []float64, wantStart, wantEnd float64, rampDur time.Duration) {
	t.Helper()
	if len(sig) < 10 {
		t.Fatalf("%s: signal too short", name)
	}
	const eps = 1e-6

	// Check endpoints.
	if math.Abs(sig[0]-wantStart) > 0.002 {
		t.Errorf("%s: start sample = %.6f, want ~%.6f", name, sig[0], wantStart)
	}
	if math.Abs(sig[len(sig)-1]-wantEnd) > 1e-5 {
		t.Errorf("%s: end sample = %.6f, want exact %.6f", name, sig[len(sig)-1], wantEnd)
	}
	if wantEnd == 0 && sig[len(sig)-1] != 0 {
		t.Errorf("%s: fade end sample = %g, want true 0", name, sig[len(sig)-1])
	}

	rising := wantEnd > wantStart
	maxStep := 0.0
	firstMove := -1
	lastMove := -1
	for i := 1; i < len(sig); i++ {
		d := sig[i] - sig[i-1]
		if rising && d < -eps {
			t.Errorf("%s: non-monotonic (drop of %g) at sample %d", name, d, i)
			break
		}
		if !rising && d > eps {
			t.Errorf("%s: non-monotonic (rise of %g) at sample %d", name, d, i)
			break
		}
		ad := math.Abs(d)
		if ad > maxStep {
			maxStep = ad
		}
		if ad > 1e-7 {
			if firstMove < 0 {
				firstMove = i - 1
			}
			lastMove = i
		}
	}

	// Max per-sample step: <= 0.001 for 50 ms ramps, scaled proportionally for longer ramps.
	maxAllowedStep := 0.001 * (50.0 / float64(rampDur.Milliseconds()))
	if maxStep > maxAllowedStep {
		t.Errorf("%s: max per-sample step = %.6f, want <= %.6f", name, maxStep, maxAllowedStep)
	}

	// Duration within ±1 block of expected ramp frames.
	wantFrames := int(math.Round(rampDur.Seconds() * SampleRate))
	gotFrames := 0
	if firstMove >= 0 {
		gotFrames = lastMove - firstMove
	}
	diff := gotFrames - wantFrames
	if diff < 0 {
		diff = -diff
	}
	if diff > MaxBlock {
		t.Errorf("%s: ramp duration = %d frames, want %d ± %d", name, gotFrames, wantFrames, MaxBlock)
	}
	t.Logf("%-16s: frames=%d (want %d), maxStep=%.6f (limit %.6f), end=%.6f",
		name, gotFrames, wantFrames, maxStep, maxAllowedStep, sig[len(sig)-1])
}

// §7.1 #5: Gain envelopes with constant-DC test generator at 0.25.
func TestGainEnvelopes(t *testing.T) {
	// 1. Slider nudge (50 ms): 0.5 -> 0.55
	t.Run("slider_nudge", func(t *testing.T) {
		m := newDCMixer([NumChannels]float32{ChanBrown: 0.5}, 1.0, 1.0)
		// Prime 1 block at initial value.
		l0, _ := renderStereo(m, MaxBlock)
		m.SetLevel(ChanBrown, 0.55, 50*time.Millisecond)
		l1, _ := renderStereo(m, SampleRate/5)
		sig := append(l0[len(l0)-1:], l1...)
		checkEnvelope(t, "slider_nudge", sig, 0.25*Taper(0.5), 0.25*Taper(0.55), 50*time.Millisecond)
	})

	// 2. Mute & unmute (50 ms): 1.0 -> 0.0 -> 1.0
	t.Run("mute_unmute", func(t *testing.T) {
		m := newDCMixer([NumChannels]float32{ChanBrown: 1.0}, 1.0, 1.0)
		l0, _ := renderStereo(m, MaxBlock)
		m.SetLevel(ChanBrown, 0.0, 50*time.Millisecond)
		lMute, _ := renderStereo(m, SampleRate/5)
		checkEnvelope(t, "mute", append(l0[len(l0)-1:], lMute...), 0.25, 0.0, 50*time.Millisecond)

		m.SetLevel(ChanBrown, 1.0, 50*time.Millisecond)
		lUnmute, _ := renderStereo(m, SampleRate/5)
		checkEnvelope(t, "unmute", append(lMute[len(lMute)-1:], lUnmute...), 0.0, 0.25, 50*time.Millisecond)
	})

	// 3. Preset switch (1500 ms): channel 0 ramps 1.0 -> 0.0 while channel 1 stays 0.
	t.Run("preset_switch", func(t *testing.T) {
		m := newDCMixer([NumChannels]float32{ChanBrown: 1.0}, 1.0, 1.0)
		l0, _ := renderStereo(m, MaxBlock)
		m.SetLevel(ChanBrown, 0.0, 1500*time.Millisecond)
		l1, _ := renderStereo(m, 2*SampleRate)
		checkEnvelope(t, "preset_switch", append(l0[len(l0)-1:], l1...), 0.25, 0.0, 1500*time.Millisecond)
	})

	// 4. Pause & resume (300 ms): fade 1.0 -> 0.0 -> 1.0
	t.Run("pause_resume", func(t *testing.T) {
		m := newDCMixer([NumChannels]float32{ChanBrown: 1.0}, 1.0, 1.0)
		l0, _ := renderStereo(m, MaxBlock)
		m.SetFade(0.0, 300*time.Millisecond)
		lPause, _ := renderStereo(m, SampleRate)
		checkEnvelope(t, "pause", append(l0[len(l0)-1:], lPause...), 0.25, 0.0, 300*time.Millisecond)
		if !m.Silent() {
			t.Errorf("mixer should report Silent() == true after pause fade completes")
		}

		m.SetFade(1.0, 300*time.Millisecond)
		lRes, _ := renderStereo(m, SampleRate)
		checkEnvelope(t, "resume", append(lPause[len(lPause)-1:], lRes...), 0.0, 0.25, 300*time.Millisecond)
	})

	// 5. Sleep fade (2 s test duration): fade 1.0 -> 0.0
	t.Run("sleep_fade", func(t *testing.T) {
		m := newDCMixer([NumChannels]float32{ChanBrown: 1.0}, 1.0, 1.0)
		l0, _ := renderStereo(m, MaxBlock)
		m.SetFade(0.0, 2*time.Second)
		lSleep, _ := renderStereo(m, 3*SampleRate)
		checkEnvelope(t, "sleep_fade", append(l0[len(l0)-1:], lSleep...), 0.25, 0.0, 2*time.Second)
		if !m.Silent() {
			t.Errorf("mixer should report Silent() == true after sleep fade")
		}
	})

	// 6. Quit fade (200 ms): BeginQuit(200ms)
	t.Run("quit_fade", func(t *testing.T) {
		m := newDCMixer([NumChannels]float32{ChanBrown: 1.0}, 1.0, 1.0)
		l0, _ := renderStereo(m, MaxBlock)
		m.BeginQuit(200 * time.Millisecond)
		lQuit, _ := renderStereo(m, SampleRate/2)
		checkEnvelope(t, "quit_fade", append(l0[len(l0)-1:], lQuit...), 0.25, 0.0, 200*time.Millisecond)
		if !m.Silent() {
			t.Errorf("mixer should report Silent() == true after quit fade")
		}
	})
}

// §7.1 #6: Click detector self-test + event script on Brown + Drone.
func TestClickDetectorSelfTestAndEventScript(t *testing.T) {
	// Self-test part 1: injected instant mute on Brown must be flagged.
	t.Run("self_test_instant_mute_brown", func(t *testing.T) {
		l, _ := renderChannel(ChanBrown, 4, 600, KeyC)
		// Find a non-tiny sample near 2.0 s to guarantee a real step discontinuity.
		cut := 2 * SampleRate
		for cut < 2*SampleRate+2000 && math.Abs(l[cut]) < 0.05 {
			cut++
		}
		for i := cut; i < len(l); i++ {
			l[i] = 0
		}
		flags := analysis.DetectClicks(l, SampleRate)
		if len(flags) == 0 {
			t.Fatalf("click detector failed to flag instant mute on Brown (cut sample val was non-zero)")
		}
		t.Logf("Instant mute on Brown flagged %d window(s), first ratio=%.1f", len(flags), flags[0].Ratio)
	})

	// Self-test part 2: zero flags on 20 s of unmodified Brown, Drone, and Waves.
	for _, ch := range []Channel{ChanBrown, ChanDrone, ChanWaves} {
		ch := ch
		t.Run("self_test_clean_"+ch.String(), func(t *testing.T) {
			l, r := renderChannel(ch, 20, 610+uint64(ch), KeyC)
			flagsL := analysis.DetectClicks(l, SampleRate)
			flagsR := analysis.DetectClicks(r, SampleRate)
			if len(flagsL) != 0 || len(flagsR) != 0 {
				t.Errorf("%s clean 20s flagged clicks: L=%d R=%d", ch.String(), len(flagsL), len(flagsR))
			}
		})
	}

	// Event script on Brown + Drone: mute, unmute, 1.5 s crossfade, key change, pause, resume, quit.
	t.Run("event_script_brown_drone", func(t *testing.T) {
		m := NewMixer(MixerConfig{
			Seed:   650,
			Levels: [NumChannels]float32{ChanBrown: 0.85, ChanDrone: 0.75},
			Master: 0.85,
			Fade:   1.0,
			Key:    KeyC,
		})

		var allL, allR []float64
		appendSeg := func(dur time.Duration) {
			frames := int(math.Round(dur.Seconds() * SampleRate))
			l, r := renderStereo(m, frames)
			allL = append(allL, l...)
			allR = append(allR, r...)
		}

		// Warm steady playback.
		appendSeg(1 * time.Second)
		// Mute Drone (50 ms).
		m.SetLevel(ChanDrone, 0.0, 50*time.Millisecond)
		appendSeg(600 * time.Millisecond)
		// Unmute Drone (50 ms).
		m.SetLevel(ChanDrone, 0.75, 50*time.Millisecond)
		appendSeg(600 * time.Millisecond)
		// 1.5 s crossfade between two Brown + Drone mixes.
		m.SetLevel(ChanBrown, 0.50, 1500*time.Millisecond)
		m.SetLevel(ChanDrone, 0.95, 1500*time.Millisecond)
		appendSeg(2 * time.Second)
		// Key change (2 s glide C -> G).
		m.SetDroneKey(KeyG)
		appendSeg(2500 * time.Millisecond)
		// Pause (300 ms).
		m.SetFade(0.0, 300*time.Millisecond)
		appendSeg(800 * time.Millisecond)
		// Resume (300 ms).
		m.SetFade(1.0, 300*time.Millisecond)
		appendSeg(800 * time.Millisecond)
		// Quit (200 ms).
		m.BeginQuit(200 * time.Millisecond)
		appendSeg(600 * time.Millisecond)

		flagsL := analysis.DetectClicks(allL, SampleRate)
		flagsR := analysis.DetectClicks(allR, SampleRate)
		if len(flagsL) != 0 || len(flagsR) != 0 {
			for _, f := range flagsL {
				t.Errorf("click flag L at sample %d (%.3fs): E=%.3e med=%.3e ratio=%.1f",
					f.SampleIdx, float64(f.SampleIdx)/SampleRate, f.Energy, f.Median, f.Ratio)
			}
			for _, f := range flagsR {
				t.Errorf("click flag R at sample %d (%.3fs): E=%.3e med=%.3e ratio=%.1f",
					f.SampleIdx, float64(f.SampleIdx)/SampleRate, f.Energy, f.Median, f.Ratio)
			}
		}
	})
}

// §7.1 #8: Zero heap allocations in Mixer.Read across all 4 required scenarios.
func TestMixerReadZeroAllocs(t *testing.T) {
	buf := make([]byte, MaxBlock*8)

	runZeroAlloc := func(name string, setup func(*Mixer)) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			var levels [NumChannels]float32
			for i := range levels {
				levels[i] = 0.8
			}
			m := NewMixer(MixerConfig{
				Seed:   800,
				Levels: levels,
				Master: 0.8,
				Fade:   1.0,
				Key:    KeyC,
			})
			setup(m)
			// Warm-up read.
			_, _ = m.Read(buf)

			allocs := testing.AllocsPerRun(50, func() {
				_, _ = m.Read(buf)
			})
			if allocs != 0 {
				t.Errorf("%s: AllocsPerRun = %.2f, want 0", name, allocs)
			}
		})
	}

	runZeroAlloc("all_channels_active", func(m *Mixer) {})
	runZeroAlloc("binaural_active", func(m *Mixer) { m.SetDroneBinaural(7.0) })
	runZeroAlloc("warmth_active", func(m *Mixer) { m.SetWarmth(0.8) })
	runZeroAlloc("bell_ringing", func(m *Mixer) { m.RingBell() })
	runZeroAlloc("key_glide", func(m *Mixer) { m.SetDroneKey(KeyG) })
	runZeroAlloc("sleep_fade", func(m *Mixer) { m.SetFade(0.0, 15*time.Second) })
	runZeroAlloc("all_features_combined", func(m *Mixer) {
		m.SetDroneBinaural(7.0)
		m.SetWarmth(0.75)
		m.RingBell()
		m.SetDroneKey(KeyG)
		m.SetFade(0.0, 15*time.Second)
	})
}

func TestBellBypassPauseAndFollowQuit(t *testing.T) {
	m := NewMixer(MixerConfig{
		Seed:   900,
		Levels: [NumChannels]float32{ChanBrown: 0.8},
		Master: 0.8,
		Fade:   0.0, // paused
		Key:    KeyC,
	})
	// Emit silent block -> Silent() should become true.
	buf := make([]byte, MaxBlock*8)
	_, _ = m.Read(buf)
	if !m.Silent() {
		t.Fatal("expected Silent() == true when paused and no bell")
	}

	// Ring bell while paused -> audio should be non-zero and Silent() == false.
	m.RingBell()
	if m.Silent() {
		t.Fatal("expected Silent() == false immediately after RingBell()")
	}
	l, r := renderStereo(m, SampleRate/10)
	if analysis.Peak(l) < 0.01 || analysis.Peak(r) < 0.01 {
		t.Fatalf("bell should sound while paused; got peak L=%.4f R=%.4f", analysis.Peak(l), analysis.Peak(r))
	}

	// BeginQuit(200ms) while bell is ringing -> fades smoothly to silence and Silent() becomes true.
	m.BeginQuit(200 * time.Millisecond)
	lQuit, _ := renderStereo(m, SampleRate/2)
	if !m.Silent() {
		t.Fatal("expected Silent() == true after BeginQuit(200ms) completes")
	}
	// Last 100 ms must be exact zeros.
	for i := len(lQuit) - SampleRate/10; i < len(lQuit); i++ {
		if lQuit[i] != 0 {
			t.Fatalf("expected exact 0 after quit fade at sample %d, got %v", i, lQuit[i])
		}
	}
}

func TestMetersActiveAndSilent(t *testing.T) {
	m := NewMixer(MixerConfig{
		Seed:   901,
		Levels: [NumChannels]float32{ChanPink: 1.0},
		Master: 1.0,
		Fade:   1.0,
		Key:    KeyC,
	})
	renderStereo(m, SampleRate/2)
	mt := m.Meters()
	if mt.Channels[ChanPink] <= 0.01 {
		t.Errorf("Pink meter = %v, want > 0.01", mt.Channels[ChanPink])
	}
	if mt.Channels[ChanBrown] != 0 {
		t.Errorf("inactive Brown meter = %v, want 0", mt.Channels[ChanBrown])
	}
	if mt.MasterL <= 0.01 || mt.MasterR <= 0.01 {
		t.Errorf("master meters L=%v R=%v, want > 0.01", mt.MasterL, mt.MasterR)
	}
}

// §7.1 #11: Benchmarks against §1 budgets (<= 25 ms/s all 7, <= 12 ms/s typical 3-channel preset).
func BenchmarkMixerAll(b *testing.B) {
	var levels [NumChannels]float32
	for i := range levels {
		levels[i] = 1.0
	}
	m := NewMixer(MixerConfig{
		Seed:   1,
		Levels: levels,
		Master: 1.0,
		Fade:   1.0,
		Key:    KeyC,
	})
	// 1 second of stereo float32 PCM = 44100 * 8 bytes.
	buf := make([]byte, SampleRate*8)
	_, _ = m.Read(buf) // warm-up

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = m.Read(buf)
	}
}

func BenchmarkMixerPreset(b *testing.B) {
	// Typical 3-channel preset: Rainy Night (Rain 95, Brown 75, Wind 70).
	m := NewMixer(MixerConfig{
		Seed:   2,
		Levels: [NumChannels]float32{ChanRain: 0.95, ChanBrown: 0.75, ChanWind: 0.70},
		Master: 0.75,
		Fade:   1.0,
		Key:    KeyC,
	})
	buf := make([]byte, SampleRate*8)
	_, _ = m.Read(buf) // warm-up

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = m.Read(buf)
	}
}
