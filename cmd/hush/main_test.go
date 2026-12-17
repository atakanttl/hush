package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hush/internal/ctl"
	"hush/internal/dsp"
	"hush/internal/hooks"
	"hush/internal/preset"
	"hush/internal/timer"
)

func isolateConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	return dir
}

func testSocketPath(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if len(p) < 100 {
		return p
	}
	dir, err := os.MkdirTemp("/tmp", "hush-test-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, name)
}

func TestParseDuration(t *testing.T) {
	valid := []struct {
		in   string
		want time.Duration
	}{
		{"25", 25 * time.Minute},
		{"1", time.Minute},
		{"1440", 24 * time.Hour},
		{" 30 ", 30 * time.Minute},
		{"25m", 25 * time.Minute},
		{"1h30m", 90 * time.Minute},
		{"5s", 5 * time.Second},
		{"24h", 24 * time.Hour},
		{"500ms", 500 * time.Millisecond},
	}
	for _, tc := range valid {
		got, err := parseDuration(tc.in)
		if err != nil {
			t.Errorf("parseDuration(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseDuration(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"0",
		"-5",
		"1441",
		"999999999999999999999999",
		"0s",
		"-10m",
		"24h1s",
		"25h",
		"abc",
		"1.5",
		"+25",
	}
	for _, in := range invalid {
		if got, err := parseDuration(in); err == nil {
			t.Errorf("parseDuration(%q) = %v, want error", in, got)
		}
	}
}

func TestMainFlagValidation(t *testing.T) {
	isolateConfig(t)

	exit2Cases := []struct {
		name string
		args []string
	}{
		{"unknown flag", []string{"--bogus"}},
		{"unexpected arg", []string{"extra"}},
		{"volume negative", []string{"--volume", "-1"}},
		{"volume over 100", []string{"--volume", "101"}},
		{"volume non-int", []string{"--volume", "loud"}},
		{"invalid key", []string{"--key", "C#"}},
		{"invalid key X", []string{"--key", "X"}},
		{"invalid focus zero", []string{"--focus", "0"}},
		{"invalid focus negative", []string{"--focus", "-5m"}},
		{"invalid focus over 24h", []string{"--focus", "25h"}},
		{"invalid focus bare over 24h", []string{"--focus", "1441"}},
		{"invalid focus garbage", []string{"--focus", "soon"}},
		{"invalid break", []string{"--break", "0m"}},
		{"invalid sleep", []string{"--sleep", "-1"}},
		{"invalid theme", []string{"--theme", "neon"}},
		{"invalid mix empty", []string{"--mix", ""}},
		{"invalid mix format", []string{"--mix", "brown"}},
		{"invalid mix unknown channel", []string{"--mix", "laser:50"}},
		{"invalid mix level over 100", []string{"--mix", "rain:120"}},
		{"invalid mix level negative", []string{"--mix", "rain:-5"}},
		{"invalid binaural 5", []string{"--binaural", "5"}},
		{"invalid binaural negative", []string{"--binaural", "-4"}},
		{"invalid binaural non-number", []string{"--binaural", "theta"}},
		{"invalid warmth low", []string{"--warmth", "-3"}},
		{"invalid warmth high", []string{"--warmth", "3"}},
		{"invalid warmth non-int", []string{"--warmth", "cozy"}},
		{"empty socket path", []string{"--socket", "   "}},
	}

	for _, tc := range exit2Cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := run(tc.args, &out, &errBuf)
			if code != 2 {
				t.Fatalf("run(%v) exit = %d, want 2 (stderr: %s)", tc.args, code, errBuf.String())
			}
			if !strings.Contains(errBuf.String(), "Usage:") {
				t.Errorf("expected usage on stderr for %v, got:\n%s", tc.args, errBuf.String())
			}
		})
	}
}

func TestUnknownPresetAndBreakPresetExit1(t *testing.T) {
	isolateConfig(t)

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"unknown preset", []string{"--no-tui", "--preset", "No Such Preset"}},
		{"unknown break preset", []string{"--no-tui", "--break-preset", "No Such Break"}},
		{"valid mix with unknown break preset", []string{"--no-tui", "--mix", "brown:80,thunder:40", "--break-preset", "Missing"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := run(tc.args, &out, &errBuf)
			if code != 1 {
				t.Fatalf("exit = %d, want 1 (stderr: %s)", code, errBuf.String())
			}
			stderr := errBuf.String()
			for _, want := range []string{"unknown preset", "Deep Work", "Rainy Night", "Cabin Fire", "Midnight Drone", "Ocean"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr missing %q:\n%s", want, stderr)
				}
			}
		})
	}
}

func TestHelpFlags(t *testing.T) {
	cases := [][]string{
		{"-h"},
		{"--help"},
		{"render", "-h"},
		{"render", "--help"},
		{"ctl", "-h"},
		{"ctl", "--help"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		code := run(args, &out, &errBuf)
		if code != 0 {
			t.Errorf("run(%v) exit = %d, want 0 (stderr: %s)", args, code, errBuf.String())
		}
		if !strings.Contains(out.String(), "Usage:") {
			t.Errorf("run(%v) missing Usage on stdout: %q", args, out.String())
		}
	}
}

func TestListPresets(t *testing.T) {
	isolateConfig(t)

	// Built-ins only (missing config file should not fail or create a file).
	var out, errBuf bytes.Buffer
	code := run([]string{"--list-presets"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	got := out.String()
	for _, name := range []string{"Deep Work", "Rainy Night", "Cabin Fire", "Midnight Drone", "Ocean"} {
		if !strings.Contains(got, name) {
			t.Errorf("--list-presets missing built-in %q:\n%s", name, got)
		}
	}

	// Add a custom preset using all 10 channels and confirm it is listed as well.
	store, _, err := preset.Load()
	if err != nil {
		t.Fatalf("preset.Load: %v", err)
	}
	err = store.UpsertCustom(preset.Preset{
		Name:   "Late Storm",
		Key:    "Eb",
		Levels: preset.LevelsMapFromArray([preset.NumChannels]int{70, 0, 95, 60, 0, 40, 0, 55, 25, 30}),
	})
	if err != nil {
		t.Fatalf("UpsertCustom: %v", err)
	}
	if err := store.Save(); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"--list-presets"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	got = out.String()
	for _, want := range []string{"Late Storm", "key Eb", "thunder 55%", "vinyl 25%", "crickets 30%", "Deep Work"} {
		if !strings.Contains(got, want) {
			t.Errorf("--list-presets missing %q:\n%s", want, got)
		}
	}
}

func TestRenderFlagValidation(t *testing.T) {
	isolateConfig(t)
	outPath := filepath.Join(t.TempDir(), "test.wav")

	exit2Cases := []struct {
		name string
		args []string
	}{
		{"missing output", []string{"render"}},
		{"too many args", []string{"render", outPath, outPath}},
		{"unknown flag", []string{"render", "--nope", outPath}},
		{"seconds zero", []string{"render", "--seconds", "0", outPath}},
		{"seconds negative", []string{"render", "--seconds", "-2", outPath}},
		{"volume negative", []string{"render", "--volume", "-1", outPath}},
		{"volume over 100", []string{"render", "--volume", "101", outPath}},
		{"invalid key", []string{"render", "--key", "H", outPath}},
		{"invalid channel", []string{"render", "--channel", "laser", outPath}},
		{"invalid mix", []string{"render", "--mix", "bad:999", outPath}},
		{"invalid binaural", []string{"render", "--binaural", "6", outPath}},
		{"invalid warmth low", []string{"render", "--warmth", "-3", outPath}},
		{"invalid warmth high", []string{"render", "--warmth", "3", outPath}},
	}

	for _, tc := range exit2Cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := run(tc.args, &out, &errBuf)
			if code != 2 {
				t.Fatalf("run(%v) exit = %d, want 2 (stderr: %s)", tc.args, code, errBuf.String())
			}
		})
	}

	// Unknown preset -> exit 1
	var out, errBuf bytes.Buffer
	code := run([]string{"render", "--preset", "Nonexistent", "--seconds", "1", outPath}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("unknown render preset exit = %d, want 1 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "Deep Work") {
		t.Errorf("expected available presets in stderr:\n%s", errBuf.String())
	}
}

func TestRenderSmokeAndDeterminism(t *testing.T) {
	isolateConfig(t)
	tmp := t.TempDir()
	wav1 := filepath.Join(tmp, "sub", "a.wav")
	wav2 := filepath.Join(tmp, "b.wav")
	wav3 := filepath.Join(tmp, "c.wav")

	const seconds = 2
	var out, errBuf bytes.Buffer

	if code := run([]string{"render", "--preset", "  deep   work ", "--seconds", "2", "--key", "eb", "--seed", "42", "--volume", "90", wav1}, &out, &errBuf); code != 0 {
		t.Fatalf("render 1 failed: exit %d, stderr: %s", code, errBuf.String())
	}
	if code := run([]string{"render", "--preset", "Deep Work", "--seconds", "2", "--key", "Eb", "--seed", "42", "--volume", "90", wav2}, &out, &errBuf); code != 0 {
		t.Fatalf("render 2 failed: exit %d, stderr: %s", code, errBuf.String())
	}
	if code := run([]string{"render", "--preset", "Deep Work", "--seconds", "2", "--key", "Eb", "--seed", "43", "--volume", "90", wav3}, &out, &errBuf); code != 0 {
		t.Fatalf("render 3 failed: exit %d, stderr: %s", code, errBuf.String())
	}

	b1, err := os.ReadFile(wav1)
	if err != nil {
		t.Fatalf("read wav1: %v", err)
	}
	b2, err := os.ReadFile(wav2)
	if err != nil {
		t.Fatalf("read wav2: %v", err)
	}
	b3, err := os.ReadFile(wav3)
	if err != nil {
		t.Fatalf("read wav3: %v", err)
	}

	// Determinism: identical flags + seed -> byte-identical WAV.
	if !bytes.Equal(b1, b2) {
		t.Fatalf("same seed produced different WAV files (%d vs %d bytes)", len(b1), len(b2))
	}
	if bytes.Equal(b1, b3) {
		t.Fatalf("different seeds produced identical WAV files")
	}

	// Verify 32-bit float WAV header (58 bytes) + exact frame count.
	const headerLen = 58
	wantFrames := seconds * dsp.SampleRate
	wantDataBytes := wantFrames * 8
	if len(b1) != headerLen+wantDataBytes {
		t.Fatalf("wav length = %d, want %d", len(b1), headerLen+wantDataBytes)
	}
	if string(b1[0:4]) != "RIFF" || string(b1[8:12]) != "WAVE" {
		t.Fatalf("invalid RIFF/WAVE header")
	}
	if string(b1[12:16]) != "fmt " {
		t.Fatalf("missing fmt chunk")
	}
	if got := binary.LittleEndian.Uint16(b1[20:22]); got != 3 {
		t.Fatalf("audio format tag = %d, want 3 (IEEE float)", got)
	}
	if got := binary.LittleEndian.Uint16(b1[22:24]); got != 2 {
		t.Fatalf("channels = %d, want 2", got)
	}
	if got := binary.LittleEndian.Uint32(b1[24:28]); got != dsp.SampleRate {
		t.Fatalf("sample rate = %d, want %d", got, dsp.SampleRate)
	}
	if got := binary.LittleEndian.Uint16(b1[34:36]); got != 32 {
		t.Fatalf("bits per sample = %d, want 32", got)
	}
	if string(b1[38:42]) != "fact" {
		t.Fatalf("missing fact chunk")
	}
	if got := binary.LittleEndian.Uint32(b1[46:50]); got != uint32(wantFrames) {
		t.Fatalf("fact sample length = %d, want %d", got, wantFrames)
	}
	if string(b1[50:54]) != "data" {
		t.Fatalf("missing data chunk")
	}
	if got := binary.LittleEndian.Uint32(b1[54:58]); got != uint32(wantDataBytes) {
		t.Fatalf("data size = %d, want %d", got, wantDataBytes)
	}

	// Verify samples are finite, non-silent in middle, and fade to ~0 at the end.
	pcm := b1[headerLen:]
	sampleAt := func(frame, ch int) float32 {
		off := frame*8 + ch*4
		return math.Float32frombits(binary.LittleEndian.Uint32(pcm[off : off+4]))
	}

	var midEnergy float64
	midStart := int(1.0 * dsp.SampleRate)
	midEnd := int(1.5 * dsp.SampleRate)
	for f := midStart; f < midEnd; f++ {
		l := float64(sampleAt(f, 0))
		r := float64(sampleAt(f, 1))
		if math.IsNaN(l) || math.IsInf(l, 0) || math.IsNaN(r) || math.IsInf(r, 0) {
			t.Fatalf("non-finite sample at frame %d", f)
		}
		midEnergy += l*l + r*r
	}
	midRMS := math.Sqrt(midEnergy / float64(2*(midEnd-midStart)))
	if midRMS < 1e-3 {
		t.Errorf("middle RMS too quiet: %g", midRMS)
	}

	// Last 10 frames should be effectively silent after the 200ms quit fade.
	var tailPeak float64
	for f := wantFrames - 10; f < wantFrames; f++ {
		l := math.Abs(float64(sampleAt(f, 0)))
		r := math.Abs(float64(sampleAt(f, 1)))
		if l > tailPeak {
			tailPeak = l
		}
		if r > tailPeak {
			tailPeak = r
		}
	}
	if tailPeak > 1e-3 {
		t.Errorf("tail peak after quit fade = %g, want <= 1e-3", tailPeak)
	}
}

func TestRenderChannelOverridesPreset(t *testing.T) {
	isolateConfig(t)
	tmp := t.TempDir()
	wavA := filepath.Join(tmp, "a.wav")
	wavB := filepath.Join(tmp, "b.wav")

	var out, errBuf bytes.Buffer
	// --channel should override --preset (even if --preset is given or omitted).
	if code := run([]string{"render", "--preset", "Ocean", "--channel", "rain", "--channel", "wind", "--seconds", "1", "--seed", "7", wavA}, &out, &errBuf); code != 0 {
		t.Fatalf("render A failed: exit %d, stderr: %s", code, errBuf.String())
	}
	if code := run([]string{"render", "--channel", "RAIN", "--channel", "Wind", "--seconds", "1", "--seed", "7", wavB}, &out, &errBuf); code != 0 {
		t.Fatalf("render B failed: exit %d, stderr: %s", code, errBuf.String())
	}

	bA, err := os.ReadFile(wavA)
	if err != nil {
		t.Fatalf("read wavA: %v", err)
	}
	bB, err := os.ReadFile(wavB)
	if err != nil {
		t.Fatalf("read wavB: %v", err)
	}
	if !bytes.Equal(bA, bB) {
		t.Fatalf("--channel did not override --preset identically")
	}
}

func TestRenderMixBinauralWarmthAndNewChannels(t *testing.T) {
	isolateConfig(t)
	tmp := t.TempDir()

	// 1. Render with --mix, --binaural 4, --warmth 1 and verify it differs from flat/non-binaural.
	wavMixFlat := filepath.Join(tmp, "mix-flat.wav")
	wavMixWarm := filepath.Join(tmp, "mix-warm.wav")
	wavMixWarm2 := filepath.Join(tmp, "mix-warm-2.wav")

	var out, errBuf bytes.Buffer
	if code := run([]string{"render", "--mix", "drone:80,rain:70,thunder:50", "--seconds", "1", "--seed", "99", wavMixFlat}, &out, &errBuf); code != 0 {
		t.Fatalf("render mix flat failed: exit %d, stderr: %s", code, errBuf.String())
	}
	if code := run([]string{"render", "--mix", "drone:80,rain:70,thunder:50", "--binaural", "4", "--warmth", "1", "--seconds", "1", "--seed", "99", wavMixWarm}, &out, &errBuf); code != 0 {
		t.Fatalf("render mix warm+binaural failed: exit %d, stderr: %s", code, errBuf.String())
	}
	if code := run([]string{"render", "--preset", "Ocean", "--mix", "drone:80,rain:70,thunder:50", "--binaural", "4", "--warmth", "1", "--seconds", "1", "--seed", "99", wavMixWarm2}, &out, &errBuf); code != 0 {
		t.Fatalf("render mix override preset failed: exit %d, stderr: %s", code, errBuf.String())
	}

	bFlat, err := os.ReadFile(wavMixFlat)
	if err != nil {
		t.Fatalf("read wavMixFlat: %v", err)
	}
	bWarm, err := os.ReadFile(wavMixWarm)
	if err != nil {
		t.Fatalf("read wavMixWarm: %v", err)
	}
	bWarm2, err := os.ReadFile(wavMixWarm2)
	if err != nil {
		t.Fatalf("read wavMixWarm2: %v", err)
	}

	if bytes.Equal(bFlat, bWarm) {
		t.Fatal("expected --binaural 4 --warmth 1 to produce different audio than default")
	}
	if !bytes.Equal(bWarm, bWarm2) {
		t.Fatal("expected --mix to override --preset deterministically")
	}

	// 2. Render each new v2 channel individually: thunder, vinyl, crickets.
	for _, ch := range []string{"thunder", "vinyl", "crickets"} {
		t.Run("channel-"+ch, func(t *testing.T) {
			outPath := filepath.Join(tmp, ch+".wav")
			var o, e bytes.Buffer
			code := run([]string{"render", "--channel", ch, "--seconds", "1", "--seed", "11", outPath}, &o, &e)
			if code != 0 {
				t.Fatalf("render --channel %s exit = %d, stderr: %s", ch, code, e.String())
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("read %s: %v", outPath, err)
			}
			wantBytes := 58 + dsp.SampleRate*8
			if len(data) != wantBytes {
				t.Fatalf("channel %s wav size = %d, want %d", ch, len(data), wantBytes)
			}
		})
	}
}

func TestCtlEndToEnd(t *testing.T) {
	isolateConfig(t)
	sockPath := testSocketPath(t, "ctl-e2e.sock")

	store, _, err := preset.Load()
	if err != nil {
		t.Fatalf("preset.Load: %v", err)
	}
	initPreset, _ := store.Find("Deep Work")
	var levels [dsp.NumChannels]float32
	for i, v := range initPreset.LevelArray() {
		levels[i] = float32(v) / 100.0
	}
	mixer := dsp.NewMixer(dsp.MixerConfig{
		Seed:   1,
		Levels: levels,
		Master: 0.75,
		Fade:   1.0,
		Key:    dsp.KeyC,
	})
	tm := timer.NewManager(nil)

	hc := newHeadlessController(headlessConfig{
		mixer:  mixer,
		store:  store,
		timer:  tm,
		preset: initPreset,
		master: 75,
		key:    dsp.KeyC,
	})

	srv, err := ctl.Listen(sockPath, hc)
	if err != nil {
		t.Fatalf("ctl.Listen: %v", err)
	}
	defer srv.Close()

	runCtlCmd := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		full := append([]string{"ctl", "--socket", sockPath}, args...)
		code := run(full, &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	// 1. status (human-readable)
	code, outStr, errStr := runCtlCmd("status")
	if code != 0 {
		t.Fatalf("ctl status failed: exit=%d stderr=%s", code, errStr)
	}
	for _, want := range []string{"playing", "Deep Work", "75%", "brown 85"} {
		if !strings.Contains(outStr, want) {
			t.Errorf("ctl status output missing %q:\n%s", want, outStr)
		}
	}

	// 2. status --json
	var jOut, jErr bytes.Buffer
	if code := run([]string{"ctl", "--socket", sockPath, "--json", "status"}, &jOut, &jErr); code != 0 {
		t.Fatalf("ctl --json status failed: exit=%d stderr=%s", code, jErr.String())
	}
	var st ctl.Status
	if err := json.Unmarshal(jOut.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal --json status failed: %v\nraw:\n%s", err, jOut.String())
	}
	if st.State != "playing" || st.Preset != "Deep Work" || st.Master != 75 || st.Key != "C" {
		t.Fatalf("unexpected json status: %+v", st)
	}

	// 3. vol (absolute & relative)
	code, outStr, errStr = runCtlCmd("vol", "80")
	if code != 0 || !strings.Contains(outStr, "80%") {
		t.Fatalf("ctl vol 80: code=%d out=%q err=%q", code, outStr, errStr)
	}
	code, outStr, errStr = runCtlCmd("vol", "-15")
	if code != 0 || !strings.Contains(outStr, "65%") {
		t.Fatalf("ctl vol -15: code=%d out=%q err=%q", code, outStr, errStr)
	}
	code, outStr, errStr = runCtlCmd("vol", "+5")
	if code != 0 || !strings.Contains(outStr, "70%") {
		t.Fatalf("ctl vol +5: code=%d out=%q err=%q", code, outStr, errStr)
	}

	// 4. pause / resume / toggle
	code, outStr, errStr = runCtlCmd("pause")
	if code != 0 || strings.TrimSpace(outStr) != "paused" {
		t.Fatalf("ctl pause: code=%d out=%q err=%q", code, outStr, errStr)
	}
	code, outStr, _ = runCtlCmd("status")
	if code != 0 || !strings.Contains(outStr, "paused") {
		t.Fatalf("status after pause: code=%d out=%q", code, outStr)
	}
	code, outStr, errStr = runCtlCmd("resume")
	if code != 0 || strings.TrimSpace(outStr) != "playing" {
		t.Fatalf("ctl resume: code=%d out=%q err=%q", code, outStr, errStr)
	}
	code, outStr, _ = runCtlCmd("toggle")
	if code != 0 || strings.TrimSpace(outStr) != "paused" {
		t.Fatalf("ctl toggle 1: code=%d out=%q", code, outStr)
	}
	code, outStr, _ = runCtlCmd("toggle")
	if code != 0 || strings.TrimSpace(outStr) != "playing" {
		t.Fatalf("ctl toggle 2: code=%d out=%q", code, outStr)
	}

	// 5. preset
	code, outStr, errStr = runCtlCmd("preset", "Rainy Night")
	if code != 0 || !strings.Contains(outStr, "Rainy Night") {
		t.Fatalf("ctl preset: code=%d out=%q err=%q", code, outStr, errStr)
	}

	// 6. set new v2 channels, key, binaural, warmth, bell
	if code, _, errStr = runCtlCmd("set", "thunder", "60"); code != 0 {
		t.Fatalf("ctl set thunder: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("set", "vinyl", "30"); code != 0 {
		t.Fatalf("ctl set vinyl: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("set", "crickets", "45"); code != 0 {
		t.Fatalf("ctl set crickets: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("key", "Eb"); code != 0 {
		t.Fatalf("ctl key Eb: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("binaural", "7"); code != 0 {
		t.Fatalf("ctl binaural 7: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("warmth", "-1"); code != 0 {
		t.Fatalf("ctl warmth -1: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("bell"); code != 0 {
		t.Fatalf("ctl bell: code=%d err=%q", code, errStr)
	}

	jOut.Reset()
	jErr.Reset()
	if code := run([]string{"ctl", "--socket", sockPath, "--json", "status"}, &jOut, &jErr); code != 0 {
		t.Fatalf("ctl --json status 2 failed: exit=%d stderr=%s", code, jErr.String())
	}
	st = ctl.Status{}
	if err := json.Unmarshal(jOut.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal status 2: %v", err)
	}
	if st.Preset != "Rainy Night" || !st.Modified || st.Master != 70 || st.Key != "Eb" || st.Binaural != 7 || st.Warmth != -1 {
		t.Fatalf("unexpected updated status: %+v", st)
	}
	if st.Levels["thunder"] != 60 || st.Levels["vinyl"] != 30 || st.Levels["crickets"] != 45 {
		t.Fatalf("unexpected channel levels: %+v", st.Levels)
	}
	if mixer.DroneBinaural() != 7 {
		t.Errorf("mixer.DroneBinaural() = %g, want 7", mixer.DroneBinaural())
	}
	if mixer.Warmth() != -0.5 {
		t.Errorf("mixer.Warmth() = %g, want -0.5", mixer.Warmth())
	}

	// 7. mix, focus, sleep
	if code, _, errStr = runCtlCmd("mix", "brown:80,thunder:40,crickets:20"); code != 0 {
		t.Fatalf("ctl mix: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("focus", "25m"); code != 0 {
		t.Fatalf("ctl focus 25m: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("sleep", "30m"); code != 0 {
		t.Fatalf("ctl sleep 30m: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("sleep", "off"); code != 0 {
		t.Fatalf("ctl sleep off: code=%d err=%q", code, errStr)
	}
	if code, _, errStr = runCtlCmd("focus", "stop"); code != 0 {
		t.Fatalf("ctl focus stop: code=%d err=%q", code, errStr)
	}

	// 8. Error on unknown command -> exit 1
	code, _, errStr = runCtlCmd("bogus")
	if code != 1 || !strings.Contains(errStr, "unknown command") {
		t.Fatalf("ctl bogus: code=%d err=%q, want exit 1", code, errStr)
	}

	// 9. quit closes hc.quitCh
	code, outStr, errStr = runCtlCmd("quit")
	if code != 0 || !strings.Contains(outStr, "quitting") {
		t.Fatalf("ctl quit: code=%d out=%q err=%q", code, outStr, errStr)
	}
	select {
	case <-hc.quitCh:
	case <-time.After(time.Second):
		t.Fatal("expected hc.quitCh to close after ctl quit")
	}

	// 10. Error on missing socket -> exit 1 with clear stderr error.
	missingSock := testSocketPath(t, "does-not-exist.sock")
	var mOut, mErr bytes.Buffer
	code = run([]string{"ctl", "--socket", missingSock, "status"}, &mOut, &mErr)
	if code != 1 {
		t.Fatalf("ctl missing socket exit = %d, want 1", code)
	}
	if !strings.Contains(mErr.String(), "no running hush instance") {
		t.Errorf("expected clear missing socket error on stderr, got: %q", mErr.String())
	}

	// 11. Missing command -> exit 2.
	mOut.Reset()
	mErr.Reset()
	code = run([]string{"ctl", "--socket", sockPath}, &mOut, &mErr)
	if code != 2 {
		t.Fatalf("ctl missing cmd exit = %d, want 2", code)
	}
}

func TestHeadlessBreakPresetHooksAndStats(t *testing.T) {
	isolateConfig(t)

	store, _, err := preset.Load()
	if err != nil {
		t.Fatalf("preset.Load: %v", err)
	}
	focusP, _ := store.Find("Deep Work")
	breakP, _ := store.Find("Ocean")

	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	tm := timer.NewManager(clock)
	tm.SetFocusDurations(25*time.Minute, 5*time.Minute)
	tm.StartFocus()

	mixer := dsp.NewMixer(dsp.MixerConfig{Seed: 1, Master: 0.75, Fade: 1.0, Key: dsp.KeyC})

	var mu sync.Mutex
	var notifyCount int
	notifier := hooks.NewNotifier(true)
	notifier.ExecFn = func(name string, args ...string) error {
		mu.Lock()
		notifyCount++
		mu.Unlock()
		return nil
	}

	hookEvents := make(chan string, 4)
	runner := hooks.NewRunner("echo test")
	runner.ExecFn = func(ctx context.Context, cmd string, env []string) error {
		for _, e := range env {
			if strings.HasPrefix(e, "HUSH_EVENT=") {
				hookEvents <- strings.TrimPrefix(e, "HUSH_EVENT=")
			}
		}
		return nil
	}

	stats, err := hooks.LoadStatsFromPath(filepath.Join(t.TempDir(), "stats.json"))
	if err != nil {
		t.Fatalf("LoadStatsFromPath: %v", err)
	}

	var stderr bytes.Buffer
	hc := newHeadlessController(headlessConfig{
		mixer:       mixer,
		store:       store,
		timer:       tm,
		preset:      focusP,
		breakPreset: &breakP,
		master:      75,
		key:         dsp.KeyC,
		notifier:    notifier,
		hookRunner:  runner,
		stats:       stats,
		stderr:      &stderr,
	})

	// Advance past focus duration -> transition to break (switches to Ocean).
	advance(25 * time.Minute)
	if hc.tick() {
		t.Fatal("unexpected quit on focus transition")
	}

	resp := hc.HandleCtl(ctl.Request{Cmd: "status"})
	if !resp.OK || resp.Status.Preset != "Ocean" {
		t.Fatalf("expected break preset Ocean, got %+v", resp.Status)
	}
	if st := stats.Today(time.Now()); st.Cycles != 1 || st.Minutes != 25 {
		t.Fatalf("expected 1 focus cycle / 25m recorded, got %+v", st)
	}

	select {
	case ev := <-hookEvents:
		if ev != "focus_done" {
			t.Fatalf("hook event 1 = %q, want focus_done", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for focus_done hook")
	}

	// Advance past break duration -> transition back to focus (restores Deep Work).
	advance(5 * time.Minute)
	if hc.tick() {
		t.Fatal("unexpected quit on break transition")
	}

	resp = hc.HandleCtl(ctl.Request{Cmd: "status"})
	if !resp.OK || resp.Status.Preset != "Deep Work" {
		t.Fatalf("expected focus preset Deep Work restored, got %+v", resp.Status)
	}

	select {
	case ev := <-hookEvents:
		if ev != "break_done" {
			t.Fatalf("hook event 2 = %q, want break_done", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for break_done hook")
	}

	// Verify sleep completion returns quit=true and fires sleep_done hook.
	tm.StartSleep(10 * time.Second)
	advance(10 * time.Second)
	if !hc.tick() {
		t.Fatal("expected tick() == true when sleep timer finishes")
	}
	select {
	case ev := <-hookEvents:
		if ev != "sleep_done" {
			t.Fatalf("hook event 3 = %q, want sleep_done", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sleep_done hook")
	}
}
