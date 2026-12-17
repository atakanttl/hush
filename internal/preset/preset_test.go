package preset

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConfigPathResolution(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir()

	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)

	got, err := ConfigPath()
	if err != nil {
		t.Fatalf("ConfigPath with XDG failed: %v", err)
	}
	wantXDG := filepath.Join(xdg, "hush", "config.json")
	if got != wantXDG {
		t.Fatalf("ConfigPath with XDG = %q, want %q", got, wantXDG)
	}

	// Fallback when XDG_CONFIG_HOME is unset.
	t.Setenv("XDG_CONFIG_HOME", "")
	gotFallback, err := ConfigPath()
	if err != nil {
		t.Fatalf("ConfigPath fallback failed: %v", err)
	}
	if runtime.GOOS != "windows" {
		wantFallback := filepath.Join(home, ".config", "hush", "config.json")
		if gotFallback != wantFallback {
			t.Fatalf("ConfigPath fallback = %q, want %q", gotFallback, wantFallback)
		}
	}
}

func TestLoadMissingCreatesNothing(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)

	store, warnings, err := Load()
	if err != nil {
		t.Fatalf("Load on missing file returned error: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("expected no warnings on missing file, got %v", warnings)
	}
	if store.Master != 75 || store.Version != CurrentVersion {
		t.Fatalf("unexpected defaults: %+v", store.Config)
	}
	if store.ReadOnly() {
		t.Fatal("missing file store should not be read-only")
	}

	cfgPath := filepath.Join(xdg, "hush", "config.json")
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("Load must not create config file, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Dir(cfgPath)); !os.IsNotExist(err) {
		t.Fatalf("Load must not create config dir, stat err = %v", err)
	}
}

func TestSavePermsAndAtomicWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file permissions test")
	}
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("HOME", t.TempDir())

	store, _, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	store.Theme = "dusk"
	store.Master = 60
	store.LastPreset = "Rainy Night"
	if err := store.UpsertCustom(Preset{
		Name:   "Late Rain",
		Key:    "D",
		Levels: LevelsMapFromArray([NumChannels]int{70, 0, 95, 60, 0, 40, 0, 50, 0, 0}),
	}); err != nil {
		t.Fatalf("UpsertCustom failed: %v", err)
	}

	if err := store.Save(); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	cfgPath := filepath.Join(xdg, "hush", "config.json")
	dirInfo, err := os.Stat(filepath.Dir(cfgPath))
	if err != nil {
		t.Fatalf("Stat config dir failed: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("config dir perm = %o, want 0700", perm)
	}

	fileInfo, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("Stat config file failed: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("config file perm = %o, want 0600", perm)
	}

	// Ensure no leftover temp files remain in the config directory.
	entries, err := os.ReadDir(filepath.Dir(cfgPath))
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("unexpected entries after atomic save: %v", entries)
	}

	// Reload and verify round-trip.
	reloaded, warnings, err := LoadFromPath(cfgPath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings on reload: %v", warnings)
	}
	if reloaded.Theme != "dusk" || reloaded.Master != 60 || reloaded.LastPreset != "Rainy Night" {
		t.Fatalf("reloaded config mismatch: %+v", reloaded.Config)
	}
	p, ok := reloaded.Find("  LATE   rain ")
	if !ok || p.BuiltIn || p.Key != "D" || p.LevelArray() != [NumChannels]int{70, 0, 95, 60, 0, 40, 0, 50, 0, 0} {
		t.Fatalf("reloaded custom preset mismatch: ok=%v p=%+v", ok, p)
	}
}

func TestCorruptBackupOnFirstSave(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("HOME", t.TempDir())

	cfgDir := filepath.Join(xdg, "hush")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	corruptBody := []byte("{bad json!!")
	if err := os.WriteFile(cfgPath, corruptBody, 0o600); err != nil {
		t.Fatal(err)
	}

	store, warnings, err := LoadFromPath(cfgPath)
	if err != nil {
		t.Fatalf("LoadFromPath failed on corrupt JSON: %v", err)
	}
	if len(warnings) == 0 {
		t.Fatal("expected warning for corrupt JSON")
	}
	if store.Master != 75 || store.Version != CurrentVersion {
		t.Fatalf("expected defaults on corrupt JSON, got %+v", store.Config)
	}

	// Load must not move the file yet.
	entries, err := os.ReadDir(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("Load must not create backup yet, entries = %v", entries)
	}

	// First Save moves corrupt file to config.json.corrupt-<unix> and writes valid config.
	if err := store.Save(); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	entries, err = os.ReadDir(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	var foundBackup bool
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "config.json.corrupt-") {
			foundBackup = true
			got, err := os.ReadFile(filepath.Join(cfgDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(corruptBody) {
				t.Fatalf("backup content = %q, want %q", got, corruptBody)
			}
		}
	}
	if !foundBackup {
		t.Fatalf("expected corrupt backup file after first Save, entries=%v", entries)
	}

	// Second Save does not create another backup.
	if err := store.Save(); err != nil {
		t.Fatalf("second Save failed: %v", err)
	}
	entries2, err := os.ReadDir(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries2) != len(entries) {
		t.Fatalf("second Save created unexpected extra files: %v vs %v", entries2, entries)
	}
}

func TestReadOnlyOnFutureVersion(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("HOME", t.TempDir())

	cfgDir := filepath.Join(xdg, "hush")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	futureJSON := `{
  "version": 99,
  "theme": "paper",
  "master": 140,
  "future_field": true,
  "presets": [
    { "name": "Space", "levels": { "drone": 80, "rain": -10 } }
  ]
}
`
	if err := os.WriteFile(cfgPath, []byte(futureJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	store, warnings, err := LoadFromPath(cfgPath)
	if err != nil {
		t.Fatalf("LoadFromPath failed: %v", err)
	}
	if !store.ReadOnly() {
		t.Fatal("expected ReadOnly() == true for future version")
	}
	if len(warnings) == 0 {
		t.Fatal("expected warning for future version")
	}
	if store.Theme != "paper" || store.Master != 100 {
		t.Fatalf("expected understood fields loaded and clamped, got theme=%q master=%d", store.Theme, store.Master)
	}
	p, ok := store.Find("space")
	if !ok || p.LevelArray() != [NumChannels]int{0, 0, 0, 0, 0, 80, 0, 0, 0, 0} {
		t.Fatalf("expected clamped preset loaded, got ok=%v %+v", ok, p)
	}

	// Mutate and call Save -> must be a no-op and leave disk untouched.
	store.Master = 10
	if err := store.Save(); err != nil {
		t.Fatalf("Save on read-only store returned error: %v", err)
	}
	diskAfter, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(diskAfter) != futureJSON {
		t.Fatalf("read-only Save modified disk file:\ngot:\n%s\nwant:\n%s", diskAfter, futureJSON)
	}
}

func TestNameValidationReservedAndMatching(t *testing.T) {
	if err := ValidateName("   "); err == nil {
		t.Fatal("expected empty name to fail validation")
	}
	if err := ValidateName(strings.Repeat("a", 33)); err == nil {
		t.Fatal("expected 33-rune name to fail validation")
	}
	// 32 multi-byte UTF-8 runes must be allowed.
	if err := ValidateName(strings.Repeat("★", 32)); err != nil {
		t.Fatalf("expected 32-rune name to pass validation, got: %v", err)
	}

	reserved := []string{"Deep Work", "  deep   work ", "RAINY NIGHT", "Cabin Fire", "midnight drone", "ocean"}
	for _, r := range reserved {
		if err := ValidateName(r); err == nil {
			t.Fatalf("expected built-in name %q to be rejected", r)
		}
	}

	store, _, err := LoadFromPath(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !store.IsBuiltIn("  deep   WORK ") {
		t.Fatal("IsBuiltIn should match case-insensitively with collapsed whitespace")
	}
	if p, ok := store.Find("deep   work"); !ok || !p.BuiltIn || p.Name != "Deep Work" || p.ShortName() != "Deep" {
		t.Fatalf("Find built-in failed: ok=%v p=%+v", ok, p)
	}

	// Upsert and case-insensitive update & delete.
	if err := store.UpsertCustom(Preset{Name: "Deep Work"}); err == nil {
		t.Fatal("UpsertCustom must reject built-in name")
	}
	if err := store.UpsertCustom(Preset{
		Name:   "Study Rain",
		Levels: LevelsMapFromArray([NumChannels]int{50, 50, 80, 0, 0, 0, 0, 0, 0, 0}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertCustom(Preset{
		Name:   "  STUDY   rain ",
		Levels: LevelsMapFromArray([NumChannels]int{60, 0, 90, 0, 0, 0, 0, 0, 0, 0}),
	}); err != nil {
		t.Fatal(err)
	}
	if len(store.CustomPresets()) != 1 {
		t.Fatalf("expected upsert to update in place, got %d custom presets", len(store.CustomPresets()))
	}
	if p, ok := store.Find("study rain"); !ok || p.LevelArray() != [NumChannels]int{60, 0, 90, 0, 0, 0, 0, 0, 0, 0} {
		t.Fatalf("updated preset mismatch: ok=%v %+v", ok, p)
	}
	if store.DeleteCustom("Deep Work") {
		t.Fatal("DeleteCustom must not delete built-in preset")
	}
	if !store.DeleteCustom("STUDY   RAIN") {
		t.Fatal("DeleteCustom should match case-insensitively with collapsed whitespace")
	}
	if len(store.CustomPresets()) != 0 {
		t.Fatal("expected 0 custom presets after delete")
	}
}

func TestNewBuiltInPreservesOldCustomMix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{"version":1,"last_preset":"Side B","presets":[{"name":"Side B","levels":{"fire":75}},{"name":"Side B (custom)","levels":{"rain":80}}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	store, warnings, err := LoadFromPath(path)
	if err != nil || len(warnings) != 1 || len(store.CustomPresets()) != 2 {
		t.Fatalf("load: %v, %v", err, warnings)
	}
	if p, ok := store.Find(store.LastPreset); !ok || p.BuiltIn || p.Levels["fire"] != 75 {
		t.Fatal("lost custom startup preset")
	}
}

func TestEffectiveLevelsMuteSolo(t *testing.T) {
	levels := [NumChannels]int{80, 70, 60, 50, 40, 30, 20, 15, 10, 5}

	// No mute, no solo: all audible.
	got := EffectiveLevels(levels, [NumChannels]bool{}, [NumChannels]bool{})
	if got != levels {
		t.Fatalf("no mute/solo = %v, want %v", got, levels)
	}

	// Muted channels zeroed.
	got = EffectiveLevels(levels, [NumChannels]bool{true, false, false, false, false, false, true, false, false, true}, [NumChannels]bool{})
	want := [NumChannels]int{0, 70, 60, 50, 40, 30, 0, 15, 10, 0}
	if got != want {
		t.Fatalf("muted = %v, want %v", got, want)
	}

	// Multiple solos: only soloed channels audible; mute beats solo.
	muted := [NumChannels]bool{false, true, false, false, false, false, false, false, false, false}
	soloed := [NumChannels]bool{false, true, true, false, false, true, false, true, false, false}
	got = EffectiveLevels(levels, muted, soloed)
	want = [NumChannels]int{0, 0, 60, 0, 0, 30, 0, 15, 0, 0}
	if got != want {
		t.Fatalf("mute+solo = %v, want %v", got, want)
	}
}

func TestParseAndFormatMixString(t *testing.T) {
	got, err := ParseMixString("brown:85, RAIN:95 , thunder:60, vinyl:30, crickets:45")
	if err != nil {
		t.Fatalf("ParseMixString failed: %v", err)
	}
	want := [NumChannels]int{85, 0, 95, 0, 0, 0, 0, 60, 30, 45}
	if got != want {
		t.Fatalf("ParseMixString = %v, want %v", got, want)
	}
	formatted := FormatMixString(got)
	if formatted != "brown:85,rain:95,thunder:60,vinyl:30,crickets:45" {
		t.Fatalf("FormatMixString = %q", formatted)
	}
	if _, err := ParseMixString(""); err == nil {
		t.Fatal("expected error for empty mix")
	}
	if _, err := ParseMixString("unknown:50"); err == nil {
		t.Fatal("expected error for unknown channel")
	}
	if _, err := ParseMixString("brown:101"); err == nil {
		t.Fatal("expected error for out-of-range level")
	}
	if _, err := ParseMixString("brown"); err == nil {
		t.Fatal("expected error for malformed entry")
	}
}
