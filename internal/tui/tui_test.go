package tui

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"hush/internal/ctl"
	"hush/internal/dsp"
	"hush/internal/hooks"
	"hush/internal/preset"
	"hush/internal/timer"
)

func newTestModel(t *testing.T, withStore bool) (Model, *preset.Store) {
	t.Helper()
	var store *preset.Store
	if withStore {
		cfgPath := filepath.Join(t.TempDir(), "config.json")
		var err error
		store, _, err = preset.LoadFromPath(cfgPath)
		if err != nil {
			t.Fatalf("LoadFromPath: %v", err)
		}
	}
	builtIns := preset.BuiltIns()
	clk := func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }
	tmr := timer.NewManager(clk)
	m := New(Options{
		Mixer:         dsp.NewMixer(dsp.MixerConfig{Seed: 1, Master: 0.75, Fade: 1.0, Key: dsp.KeyC}),
		Store:         store,
		Timer:         tmr,
		InitialPreset: builtIns[0],
		InitialMaster: 75,
		InitialKey:    dsp.KeyC,
		ThemeName:     "dusk",
	})
	return m, store
}

func sendKey(m Model, k string) (Model, tea.Cmd) {
	var msg tea.KeyMsg
	switch k {
	case "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "backspace":
		msg = tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+c":
		msg = tea.KeyMsg{Type: tea.KeyCtrlC}
	case "ctrl+z":
		msg = tea.KeyMsg{Type: tea.KeyCtrlZ}
	case " ":
		msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func sendWindow(m Model, w, h int) Model {
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model)
}

func TestBindingTableNoDuplicates(t *testing.T) {
	if err := ValidateBindings(); err != nil {
		t.Fatalf("ValidateBindings failed: %v", err)
	}
}

func TestLevelNudgingFineAndMaster(t *testing.T) {
	m, store := newTestModel(t, true)
	// Deep Work starts with Brown = 85, Master = 75.
	if m.levels[dsp.ChanBrown] != 85 {
		t.Fatalf("initial Brown level = %d, want 85", m.levels[dsp.ChanBrown])
	}

	// Coarse -5% via left, +5% via l
	m, _ = sendKey(m, "left")
	if m.levels[dsp.ChanBrown] != 80 {
		t.Fatalf("after left Brown = %d, want 80", m.levels[dsp.ChanBrown])
	}
	m, _ = sendKey(m, "l")
	if m.levels[dsp.ChanBrown] != 85 {
		t.Fatalf("after l Brown = %d, want 85", m.levels[dsp.ChanBrown])
	}

	// Fine ±1% via H / L
	m, _ = sendKey(m, "H")
	if m.levels[dsp.ChanBrown] != 84 {
		t.Fatalf("after H Brown = %d, want 84", m.levels[dsp.ChanBrown])
	}
	m, _ = sendKey(m, "L")
	m, _ = sendKey(m, "L")
	if m.levels[dsp.ChanBrown] != 86 {
		t.Fatalf("after two L Brown = %d, want 86", m.levels[dsp.ChanBrown])
	}

	// Channel selection j / down / up / k
	m, _ = sendKey(m, "j")
	if m.selected != 1 {
		t.Fatalf("selected after j = %d, want 1", m.selected)
	}
	m, _ = sendKey(m, "up")
	if m.selected != 0 {
		t.Fatalf("selected after up = %d, want 0", m.selected)
	}

	// Master volume -, [, +, =, ]
	m, _ = sendKey(m, "-")
	if m.master != 70 {
		t.Fatalf("master after - = %d, want 70", m.master)
	}
	m, _ = sendKey(m, "[")
	if m.master != 65 {
		t.Fatalf("master after [ = %d, want 65", m.master)
	}
	m, _ = sendKey(m, "=")
	if m.master != 70 {
		t.Fatalf("master after = = %d, want 70", m.master)
	}
	m, _ = sendKey(m, "]")
	if m.master != 75 {
		t.Fatalf("master after ] = %d, want 75", m.master)
	}
	m, _ = sendKey(m, "+")
	if m.master != 80 {
		t.Fatalf("master after + = %d, want 80", m.master)
	}
	if store.Master != 80 {
		t.Fatalf("persisted store.Master = %d, want 80", store.Master)
	}
}

func TestMuteSoloSemanticsAndClear(t *testing.T) {
	m, _ := newTestModel(t, false)
	// Deep Work: Brown 85, Pink 65, Drone 70.
	// Mute Brown (selected 0)
	m, _ = sendKey(m, "m")
	eff := preset.EffectiveLevels(m.levels, m.muted, m.soloed)
	if eff[dsp.ChanBrown] != 0 || eff[dsp.ChanPink] != 65 || eff[dsp.ChanDrone] != 70 {
		t.Fatalf("unexpected effective levels after mute Brown: %v", eff)
	}

	// Solo Pink (index 1) and Drone (index 5) -> multiple solos allowed
	m, _ = sendKey(m, "j") // Pink
	m, _ = sendKey(m, "s")
	m.selected = int(dsp.ChanDrone)
	m, _ = sendKey(m, "s")
	eff = preset.EffectiveLevels(m.levels, m.muted, m.soloed)
	if eff[dsp.ChanPink] != 65 || eff[dsp.ChanDrone] != 70 || eff[dsp.ChanBrown] != 0 {
		t.Fatalf("unexpected effective levels with multi-solo: %v", eff)
	}

	// Mute beats solo on Pink
	m.selected = int(dsp.ChanPink)
	m, _ = sendKey(m, "m")
	eff = preset.EffectiveLevels(m.levels, m.muted, m.soloed)
	if eff[dsp.ChanPink] != 0 || eff[dsp.ChanDrone] != 70 {
		t.Fatalf("mute must beat solo: %v", eff)
	}

	// u clears all mutes and solos
	m, _ = sendKey(m, "u")
	for i := 0; i < dsp.NumChannels; i++ {
		if m.muted[i] || m.soloed[i] {
			t.Fatalf("channel %d still muted/soloed after u", i)
		}
	}
	eff = preset.EffectiveLevels(m.levels, m.muted, m.soloed)
	if eff[dsp.ChanBrown] != 85 || eff[dsp.ChanPink] != 65 || eff[dsp.ChanDrone] != 70 {
		t.Fatalf("after u effective levels = %v", eff)
	}
}

func TestPresetSwitchingAndModifiedIndicator(t *testing.T) {
	m, store := newTestModel(t, true)
	if m.modified {
		t.Fatal("initial preset should not be marked modified")
	}

	// Nudge Brown -> modified becomes true and * appears in view
	m, _ = sendKey(m, "right")
	if !m.modified {
		t.Fatal("expected modified = true after nudging channel")
	}
	if !strings.Contains(m.View(), "Deep Work*") {
		t.Fatalf("expected modified '*' in view, got:\n%s", m.View())
	}

	// Nudge back -> modified clears
	m, _ = sendKey(m, "left")
	if m.modified {
		t.Fatal("expected modified = false when restored to preset levels")
	}

	// Mute Brown, then switch preset via 2 -> clears mute/solo and loads Rainy Night
	m, _ = sendKey(m, "m")
	m, _ = sendKey(m, "2")
	if m.activePreset.Name != "Rainy Night" {
		t.Fatalf("activePreset = %q, want Rainy Night", m.activePreset.Name)
	}
	if m.muted[dsp.ChanBrown] {
		t.Fatal("preset switch must clear mute state")
	}
	if m.modified {
		t.Fatal("freshly loaded preset must not be modified")
	}
	if store.LastPreset != "Rainy Night" {
		t.Fatalf("store.LastPreset = %q, want Rainy Night", store.LastPreset)
	}
}

func TestPickerLoadAndDeleteWithConfirm(t *testing.T) {
	m, store := newTestModel(t, true)
	err := store.UpsertCustom(preset.Preset{
		Name:   "Late Study",
		Key:    "Eb",
		Levels: preset.LevelsMapFromArray([dsp.NumChannels]int{50, 40, 60, 0, 0, 30, 0, 0, 0, 0}),
	})
	if err != nil {
		t.Fatalf("UpsertCustom: %v", err)
	}
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Open picker
	m, _ = sendKey(m, "p")
	if m.mode != ModePicker {
		t.Fatalf("mode = %v, want ModePicker", m.mode)
	}

	// Trying to delete built-in 0 should stay in picker with error
	m.pickerIdx = 0
	m, _ = sendKey(m, "d")
	if m.mode != ModePicker || m.pickerErr == "" {
		t.Fatalf("expected refusal deleting built-in, mode=%v err=%q", m.mode, m.pickerErr)
	}

	// Move past all the built-ins to the first custom preset.
	firstCustom := len(preset.BuiltIns())
	for i := 0; i < firstCustom; i++ {
		m, _ = sendKey(m, "down")
	}
	if m.pickerIdx != firstCustom {
		t.Fatalf("pickerIdx = %d, want %d", m.pickerIdx, firstCustom)
	}

	// Load custom preset
	m, _ = sendKey(m, "enter")
	if m.mode != ModeNormal || m.activePreset.Name != "Late Study" || m.droneKey != dsp.KeyEb {
		t.Fatalf("after enter load: mode=%v preset=%q key=%v", m.mode, m.activePreset.Name, m.droneKey)
	}

	// Re-open picker, press d -> confirm, press n -> cancel, press d -> y -> deleted
	m, _ = sendKey(m, "p")
	m, _ = sendKey(m, "d")
	if m.mode != ModeConfirm {
		t.Fatalf("expected ModeConfirm, got %v", m.mode)
	}
	m, _ = sendKey(m, "n")
	if m.mode != ModePicker {
		t.Fatalf("expected ModePicker after n, got %v", m.mode)
	}
	if _, ok := store.Find("Late Study"); !ok {
		t.Fatal("preset should still exist after canceling delete")
	}

	m, _ = sendKey(m, "d")
	m, _ = sendKey(m, "y")
	if m.mode != ModePicker {
		t.Fatalf("expected ModePicker after confirm delete, got %v", m.mode)
	}
	if _, ok := store.Find("Late Study"); ok {
		t.Fatal("preset should be deleted after confirming y")
	}

	// Esc closes picker
	m, _ = sendKey(m, "esc")
	if m.mode != ModeNormal {
		t.Fatalf("expected ModeNormal after esc, got %v", m.mode)
	}
}

func TestDroneKeyCycling(t *testing.T) {
	m, _ := newTestModel(t, false)
	expected := []dsp.Key{dsp.KeyD, dsp.KeyEb, dsp.KeyF, dsp.KeyG, dsp.KeyA, dsp.KeyBb, dsp.KeyC}
	for _, want := range expected {
		m, _ = sendKey(m, "n")
		if m.droneKey != want {
			t.Fatalf("after n got %v, want %v", m.droneKey, want)
		}
	}
	m, _ = sendKey(m, "N")
	if m.droneKey != dsp.KeyBb {
		t.Fatalf("after N from C got %v, want Bb", m.droneKey)
	}
}

func TestThemeCyclingAndNoColor(t *testing.T) {
	names := ThemeNames()
	if len(names) != 6 {
		t.Fatalf("ThemeNames len = %d, want 6", len(names))
	}
	for _, n := range names {
		if _, ok := GetTheme(n); !ok {
			t.Fatalf("GetTheme(%q) returned false", n)
		}
	}

	m, store := newTestModel(t, true)
	start := m.theme.Name
	m, _ = sendKey(m, "t")
	if m.theme.Name == start {
		t.Fatalf("theme did not cycle from %q", start)
	}
	if store.Theme != m.theme.Name {
		t.Fatalf("store.Theme = %q, want %q", store.Theme, m.theme.Name)
	}

	// Reload from disk and verify theme persisted
	reloaded, _, err := preset.LoadFromPath(store.Path())
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	if reloaded.Theme != m.theme.Name {
		t.Fatalf("reloaded.Theme = %q, want %q", reloaded.Theme, m.theme.Name)
	}

	// NO_COLOR check
	t.Setenv("NO_COLOR", "1")
	th, ok := GetTheme("dusk")
	if !ok {
		t.Fatal("GetTheme(dusk) failed with NO_COLOR")
	}
	if th.Accent.GetForeground() != (lipgloss.NoColor{}) {
		t.Fatalf("expected NoColor foreground under NO_COLOR, got %v", th.Accent.GetForeground())
	}
}

func TestPasteSafeNamingAndSaveWhatYouHear(t *testing.T) {
	m, store := newTestModel(t, true)
	// Mute Brown (85) so save-what-you-hear writes Brown = 0 while Pink = 65, Drone = 70.
	m, _ = sendKey(m, "m")

	// Open save prompt
	m, _ = sendKey(m, "P")
	if m.mode != ModeSaveInput {
		t.Fatalf("mode = %v, want ModeSaveInput", m.mode)
	}

	// Paste with control chars and UTF-8 runes
	next, _ := m.Update(tea.KeyMsg{
		Type:  tea.KeyRunes,
		Paste: true,
		Runes: []rune{'C', 'a', 'f', '\n', 'é', '\t', '!'},
	})
	m = next.(Model)
	if string(m.saveInput) != "Café!" {
		t.Fatalf("saveInput after paste = %q, want %q", string(m.saveInput), "Café!")
	}

	// Backspace removes one UTF-8 rune ('!') then ('é')
	m, _ = sendKey(m, "backspace")
	m, _ = sendKey(m, "backspace")
	if string(m.saveInput) != "Caf" {
		t.Fatalf("saveInput after rune backspaces = %q, want %q", string(m.saveInput), "Caf")
	}

	// Too long (> 32 runes) shows inline error
	m.saveInput = []rune(strings.Repeat("a", 33))
	m, _ = sendKey(m, "enter")
	if m.mode != ModeSaveInput || m.saveErr == "" {
		t.Fatalf("expected inline length error, mode=%v err=%q", m.mode, m.saveErr)
	}

	// Built-in reserved name shows inline error
	m.saveInput = []rune("Deep Work")
	m, _ = sendKey(m, "enter")
	if m.mode != ModeSaveInput || !strings.Contains(m.saveErr, "reserved") {
		t.Fatalf("expected reserved-name error, mode=%v err=%q", m.mode, m.saveErr)
	}

	// Valid name saves with muted Brown = 0
	m.saveInput = []rune("Calm Focus")
	m, _ = sendKey(m, "enter")
	if m.mode != ModeNormal {
		t.Fatalf("expected ModeNormal after valid save, got %v (err=%q)", m.mode, m.saveErr)
	}
	saved, ok := store.Find("Calm Focus")
	if !ok {
		t.Fatal("saved preset not found in store")
	}
	if lv := saved.LevelArray(); lv[dsp.ChanBrown] != 0 || lv[dsp.ChanPink] != 65 || lv[dsp.ChanDrone] != 70 {
		t.Fatalf("save-what-you-hear levels = %v, want brown=0 pink=65 drone=70", lv)
	}

	// Saving again with same name prompts overwrite? y/n
	m, _ = sendKey(m, "P")
	m.saveInput = []rune("Calm Focus")
	m, _ = sendKey(m, "enter")
	if m.mode != ModeConfirm || m.confirmKind != confirmOverwritePreset {
		t.Fatalf("expected overwrite confirm, got mode=%v kind=%v", m.mode, m.confirmKind)
	}
	m, _ = sendKey(m, "n")
	if m.mode != ModeSaveInput {
		t.Fatalf("expected return to ModeSaveInput after n, got %v", m.mode)
	}
	m, _ = sendKey(m, "enter")
	m, _ = sendKey(m, "y")
	if m.mode != ModeNormal {
		t.Fatalf("expected ModeNormal after overwrite y, got %v", m.mode)
	}
}

func TestHelpToggleAndTimers(t *testing.T) {
	m, _ := newTestModel(t, false)
	m, _ = sendKey(m, "?")
	if !m.showHelp {
		t.Fatal("expected showHelp = true after ?")
	}
	m, _ = sendKey(m, "?")
	if m.showHelp {
		t.Fatal("expected showHelp = false after second ?")
	}
	m, _ = sendKey(m, "?")
	m, _ = sendKey(m, "esc")
	if m.showHelp {
		t.Fatal("expected showHelp = false after esc")
	}

	// Focus length cycling, start/pause, stop
	m, _ = sendKey(m, "g")
	if m.timer.FocusState().FocusDuration != 50*time.Minute {
		t.Fatalf("focus duration after g = %v, want 50m", m.timer.FocusState().FocusDuration)
	}
	m, _ = sendKey(m, "f")
	if m.timer.FocusState().Phase != timer.PhaseFocus {
		t.Fatalf("focus phase after f = %v, want PhaseFocus", m.timer.FocusState().Phase)
	}
	m, _ = sendKey(m, "F")
	if m.timer.FocusState().Phase != timer.PhaseStopped {
		t.Fatalf("focus phase after F = %v, want PhaseStopped", m.timer.FocusState().Phase)
	}

	// Pause/resume and sleep cycle
	m, _ = sendKey(m, " ")
	if !m.paused {
		t.Fatal("expected paused = true after space")
	}
	m, _ = sendKey(m, " ")
	if m.paused {
		t.Fatal("expected paused = false after second space")
	}
	m, _ = sendKey(m, "z")
	if !m.timer.SleepState().Active || m.timer.SleepState().Duration != 15*time.Minute {
		t.Fatalf("unexpected sleep state after z: %+v", m.timer.SleepState())
	}

	// Slept state wake via space clears sleep timer
	m.slept = true
	m, _ = sendKey(m, " ")
	if m.slept || m.timer.SleepState().Active {
		t.Fatal("space from slept state should wake and clear sleep timer")
	}
}

func TestFooterWidthsAndRequiredItems(t *testing.T) {
	items := FooterItems()
	widths := []int{40, 60, 80, 120}
	for _, w := range widths {
		footer := renderFooterLine(items, w, lipgloss.NewStyle())
		if strings.Contains(footer, "\n") {
			t.Fatalf("width %d: footer wrapped to multiple lines: %q", w, footer)
		}
		if gw := lipgloss.Width(footer); gw > w {
			t.Fatalf("width %d: footer width %d > %d: %q", w, gw, w, footer)
		}
		if !strings.Contains(footer, "? help") {
			t.Fatalf("width %d: footer missing '? help': %q", w, footer)
		}
		if !strings.Contains(footer, "q quit") {
			t.Fatalf("width %d: footer missing 'q quit': %q", w, footer)
		}
	}

	got80 := renderFooterLine(items, 80, lipgloss.NewStyle())
	want80 := "↑↓ channel  ←→ level  space pause  1-9 preset  f focus  m mute  ? help  q quit"
	if got80 != want80 {
		t.Fatalf("80-col footer:\n got: %q\nwant: %q", got80, want80)
	}
}

func TestSingleWidthSymbols(t *testing.T) {
	symbols := []string{"♪", "▶", "⏸", "☾", "›", "█", "░", "★", "●", "·", "…"}
	for _, sym := range channelSymbols {
		symbols = append(symbols, sym)
	}
	for _, r := range sparkBlocks {
		symbols = append(symbols, string(r))
	}
	for _, sym := range symbols {
		if w := lipgloss.Width(sym); w != 1 {
			t.Fatalf("symbol %q has width %d, want 1", sym, w)
		}
	}
}

func TestTickLoopSleepAndVisualizer(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clk := func() time.Time { return now }
	tmr := timer.NewManager(clk)
	mx := dsp.NewMixer(dsp.MixerConfig{
		Seed:   1,
		Levels: [dsp.NumChannels]float32{0.8, 0, 0, 0, 0, 0, 0},
		Master: 0.75,
		Fade:   1.0,
		Key:    dsp.KeyC,
	})
	m := New(Options{
		Mixer:         mx,
		Timer:         tmr,
		InitialPreset: preset.BuiltIns()[0],
		InitialMaster: 75,
		InitialKey:    dsp.KeyC,
		ThemeName:     "dusk",
	})

	// Render a few audio blocks so Meters() are non-zero.
	buf := make([]byte, 2048*8)
	_, _ = mx.Read(buf)

	// Start a 10s sleep timer and advance ticks into fade & completion.
	tmr.StartSleep(10 * time.Second)
	next, _ := m.Update(tickMsg{at: now, seq: m.tickSeq})
	m = next.(Model)
	if len(m.history) != 1 {
		t.Fatalf("expected 1 sparkline history sample, got %d", len(m.history))
	}

	now = now.Add(5 * time.Second)
	next, _ = m.Update(tickMsg{at: now, seq: m.tickSeq})
	m = next.(Model)
	if !tmr.SleepState().Fading {
		t.Fatal("expected sleep timer to be fading at +5s")
	}

	// Cancel sleep during fade via z (5 cycles: 15->30->45->60->off)
	// First test completion at +10s:
	now = now.Add(5 * time.Second)
	next, _ = m.Update(tickMsg{at: now, seq: m.tickSeq})
	m = next.(Model)
	if !m.slept {
		t.Fatal("expected slept = true after sleep deadline")
	}
	if !strings.Contains(m.View(), "☾ slept") {
		t.Fatalf("expected '☾ slept' pill in view, got:\n%s", m.View())
	}

	// Toggle visualizer off with v
	m, _ = sendKey(m, "v")
	if m.showViz {
		t.Fatal("expected showViz = false after v")
	}
}

func TestLayoutFitsDimensionsAcrossModes(t *testing.T) {
	sizes := [][2]int{{80, 24}, {120, 30}}

	checkView := func(t *testing.T, label string, m Model, w, h int) {
		t.Helper()
		m = sendWindow(m, w, h)
		out := m.View()
		lines := strings.Split(out, "\n")
		if len(lines) != h || lipgloss.Width(out) != w {
			t.Fatalf("%s: expected %dx%d, got %dx%d\n%s", label, w, h, lipgloss.Width(out), len(lines), out)
		}
		for i, ln := range lines {
			if lw := lipgloss.Width(ln); lw > w {
				t.Fatalf("%s (%dx%d): line %d width %d > %d: %q", label, w, h, i+1, lw, w, ln)
			}
		}
	}

	for _, sz := range sizes {
		w, h := sz[0], sz[1]

		// 1. Normal mode
		m, _ := newTestModel(t, true)
		checkView(t, "normal", m, w, h)

		// 2. Normal mode with active focus & sleep timers + statusMsg + stats
		stats, _ := hooks.LoadStatsFromPath(filepath.Join(t.TempDir(), "stats.json"))
		_ = stats.RecordFocus(time.Now(), 25*time.Minute)
		m.stats = stats
		m.setStatusMsg("mix: brown:85,pink:65,drone:70")
		m, _ = sendKey(m, "f")
		m, _ = sendKey(m, "z")
		checkView(t, "full+timers+stats+msg", m, w, h)
		for key, prompt := range map[string]string{"?": "SHORTCUTS", "p": "PRESETS", "P": "Save as:", "G": "Duration:"} {
			overlay, _ := sendKey(sendWindow(m, w, h), key)
			checkView(t, "full+"+key, overlay, w, h)
			if !strings.Contains(overlay.View(), prompt) {
				t.Fatalf("%dx%d: %q hidden behind full scene", w, h, prompt)
			}
			closed, _ := sendKey(overlay, "esc")
			if !closed.fullScene || closed.mode != ModeNormal || closed.showHelp {
				t.Fatalf("closing %q didn't return to the full scene", key)
			}
		}
		m, _ = sendKey(m, "tab")
		checkView(t, "normal+timers+stats+msg", m, w, h)

		// 3. Help sheet open
		mHelp, _ := newTestModel(t, true)
		mHelp, _ = sendKey(mHelp, "?")
		checkView(t, "help", mHelp, w, h)

		// 4. Picker open (with custom presets and delete confirm)
		mPick, store := newTestModel(t, true)
		_ = store.UpsertCustom(preset.Preset{
			Name:   "My Rainy Mix",
			Key:    "D",
			Levels: preset.LevelsMapFromArray([dsp.NumChannels]int{60, 0, 90, 50, 0, 0, 0, 0, 0, 0}),
		})
		mPick, _ = sendKey(mPick, "p")
		checkView(t, "picker", mPick, w, h)
		mPick, _ = sendKey(mPick, "down")
		mPick.pickerIdx = len(preset.BuiltIns())
		mPick, _ = sendKey(mPick, "d")
		checkView(t, "picker+confirm", mPick, w, h)

		// 5. Save prompt open (and overwrite confirm)
		mSave, _ := newTestModel(t, true)
		mSave, _ = sendKey(mSave, "P")
		mSave.saveInput = []rune("Evening Study")
		mSave.saveErr = "preset name must be 32 characters or fewer"
		checkView(t, "save-prompt", mSave, w, h)
	}
}

func TestTenChannelsRendered(t *testing.T) {
	m, _ := newTestModel(t, false)
	out := m.View()
	for i := 0; i < dsp.NumChannels; i++ {
		ch := dsp.Channel(i)
		if !strings.Contains(out, ch.DisplayName()) {
			t.Fatalf("View missing channel %q:\n%s", ch.DisplayName(), out)
		}
		if !strings.Contains(out, channelSymbols[i]) {
			t.Fatalf("View missing symbol %q for channel %q", channelSymbols[i], ch.DisplayName())
		}
	}
}

func TestUndoRedoMixMuteSoloPresetAndCap(t *testing.T) {
	m, _ := newTestModel(t, false)

	// Initial: Deep Work (Brown 85, Pink 65, Drone 70), modified=false
	m, _ = sendKey(m, "right") // Brown -> 90, modified=true
	m, _ = sendKey(m, "m")     // Mute Brown
	m, _ = sendKey(m, "j")     // Select Pink
	m, _ = sendKey(m, "s")     // Solo Pink
	m, _ = sendKey(m, "2")     // Switch to Rainy Night

	if m.activePreset.Name != "Rainy Night" || m.muted[dsp.ChanBrown] || m.soloed[dsp.ChanPink] {
		t.Fatalf("unexpected state before undo: preset=%q muted=%v soloed=%v", m.activePreset.Name, m.muted, m.soloed)
	}

	// Undo 1 (U): restores Deep Work*, Brown muted, Pink soloed
	m, _ = sendKey(m, "U")
	if m.activePreset.Name != "Deep Work" || !m.modified || m.levels[dsp.ChanBrown] != 90 || !m.muted[dsp.ChanBrown] || !m.soloed[dsp.ChanPink] {
		t.Fatalf("after undo 1: preset=%q mod=%v brown=%d muted=%v soloed=%v",
			m.activePreset.Name, m.modified, m.levels[dsp.ChanBrown], m.muted[dsp.ChanBrown], m.soloed[dsp.ChanPink])
	}

	// Undo 2 (ctrl+z): clears Solo Pink
	m, _ = sendKey(m, "ctrl+z")
	if m.soloed[dsp.ChanPink] || !m.muted[dsp.ChanBrown] {
		t.Fatalf("after undo 2: soloed=%v muted=%v", m.soloed[dsp.ChanPink], m.muted[dsp.ChanBrown])
	}

	// Undo 3 (U): clears Mute Brown
	m, _ = sendKey(m, "U")
	if m.muted[dsp.ChanBrown] || m.levels[dsp.ChanBrown] != 90 {
		t.Fatalf("after undo 3: muted=%v brown=%d", m.muted[dsp.ChanBrown], m.levels[dsp.ChanBrown])
	}

	// Undo 4 (ctrl+z): restores Brown 85 and modified=false
	m, _ = sendKey(m, "ctrl+z")
	if m.levels[dsp.ChanBrown] != 85 || m.modified {
		t.Fatalf("after undo 4: brown=%d modified=%v", m.levels[dsp.ChanBrown], m.modified)
	}

	// Empty undo stack is a safe no-op
	m, _ = sendKey(m, "U")
	if m.levels[dsp.ChanBrown] != 85 {
		t.Fatalf("undo on empty stack changed brown to %d", m.levels[dsp.ChanBrown])
	}

	// Verify 32-snapshot cap
	m.selected = int(dsp.ChanThunder)
	for i := 0; i < 40; i++ {
		if i%2 == 0 {
			m, _ = sendKey(m, "L")
		} else {
			m, _ = sendKey(m, "H")
		}
	}
	if len(m.undoStack) != maxUndoSnapshots {
		t.Fatalf("undoStack len = %d, want %d", len(m.undoStack), maxUndoSnapshots)
	}
}

func TestBinauralWarmthAndCopyMix(t *testing.T) {
	m, _ := newTestModel(t, false)

	// Binaural cycling: 0 -> 4 -> 7 -> 10 -> 0
	for _, want := range []float64{4, 7, 10, 0} {
		m, _ = sendKey(m, "B")
		if m.binaural != want {
			t.Fatalf("binaural = %v, want %v", m.binaural, want)
		}
		if got := m.mixer.DroneBinaural(); got != want {
			t.Fatalf("mixer.DroneBinaural() = %v, want %v", got, want)
		}
	}

	// Warmth w (+1) and W (-1) clamped to [-2, +2]
	m, _ = sendKey(m, "w")
	if m.warmth != 1 || m.mixer.Warmth() != 0.5 {
		t.Fatalf("after w: warmth=%d mixer=%v", m.warmth, m.mixer.Warmth())
	}
	m, _ = sendKey(m, "w")
	m, _ = sendKey(m, "w") // clamp at +2
	if m.warmth != 2 || m.mixer.Warmth() != 1.0 {
		t.Fatalf("after 3x w: warmth=%d mixer=%v", m.warmth, m.mixer.Warmth())
	}
	m, _ = sendKey(m, "W")
	m, _ = sendKey(m, "W")
	m, _ = sendKey(m, "W")
	m, _ = sendKey(m, "W")
	m, _ = sendKey(m, "W") // clamp at -2
	if m.warmth != -2 || m.mixer.Warmth() != -1.0 {
		t.Fatalf("after 5x W: warmth=%d mixer=%v", m.warmth, m.mixer.Warmth())
	}

	// Copy mix (c)
	m, _ = sendKey(m, "c")
	wantMix := "mix: brown:85,pink:65,drone:70"
	if m.statusMsg != wantMix {
		t.Fatalf("statusMsg = %q, want %q", m.statusMsg, wantMix)
	}
	if !strings.Contains(m.View(), wantMix) {
		t.Fatalf("View missing %q:\n%s", wantMix, m.View())
	}
}

func TestMouseInteractions(t *testing.T) {
	m, _ := newTestModel(t, false)
	m = sendWindow(m, 80, 24)
	lay := computeLayout(m.width, m.height, m.showViz, m.showAnim)

	// 1. Click on Thunder row (channel 7) name area -> selects Thunder without changing level
	thunderY := lay.chCardY + 1 + int(dsp.ChanThunder)
	next, _ := m.Update(tea.MouseMsg{
		X:      lay.chCardX + 5,
		Y:      thunderY,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = next.(Model)
	if m.selected != int(dsp.ChanThunder) {
		t.Fatalf("selected = %d, want %d (Thunder)", m.selected, dsp.ChanThunder)
	}
	if m.levels[dsp.ChanThunder] != 0 {
		t.Fatalf("clicking name changed Thunder level to %d", m.levels[dsp.ChanThunder])
	}

	// 2. Click on slider bar of Vinyl (channel 8) at right edge -> sets 100% and pushes undo
	vinylY := lay.chCardY + 1 + int(dsp.ChanVinyl)
	next, _ = m.Update(tea.MouseMsg{
		X:      lay.sliderX + lay.sliderW - 1,
		Y:      vinylY,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = next.(Model)
	if m.selected != int(dsp.ChanVinyl) || m.levels[dsp.ChanVinyl] != 100 {
		t.Fatalf("after slider right click: selected=%d level=%d, want 8 and 100", m.selected, m.levels[dsp.ChanVinyl])
	}

	// Drag to middle of slider -> updates level without adding extra undo snapshot
	undoBeforeDrag := len(m.undoStack)
	next, _ = m.Update(tea.MouseMsg{
		X:      lay.sliderX + (lay.sliderW-1)/2,
		Y:      vinylY,
		Action: tea.MouseActionMotion,
		Button: tea.MouseButtonLeft,
	})
	m = next.(Model)
	if m.levels[dsp.ChanVinyl] < 45 || m.levels[dsp.ChanVinyl] > 55 {
		t.Fatalf("after drag to middle: Vinyl level = %d, want ~50", m.levels[dsp.ChanVinyl])
	}
	if len(m.undoStack) != undoBeforeDrag {
		t.Fatalf("drag pushed extra undo snapshot (%d -> %d)", undoBeforeDrag, len(m.undoStack))
	}

	// Release drag
	next, _ = m.Update(tea.MouseMsg{
		Action: tea.MouseActionRelease,
		Button: tea.MouseButtonLeft,
	})
	m = next.(Model)

	// Undo restores Vinyl back to 0
	m, _ = sendKey(m, "U")
	if m.levels[dsp.ChanVinyl] != 0 {
		t.Fatalf("after undo of mouse press: Vinyl = %d, want 0", m.levels[dsp.ChanVinyl])
	}

	// 3. Mouse wheel up/down on channels area nudges selected channel ±5%
	m.selected = int(dsp.ChanCrickets)
	next, _ = m.Update(tea.MouseMsg{
		X:      lay.chCardX + 10,
		Y:      lay.chCardY + 3,
		Button: tea.MouseButtonWheelUp,
	})
	m = next.(Model)
	if m.levels[dsp.ChanCrickets] != 5 {
		t.Fatalf("after wheel up: Crickets = %d, want 5", m.levels[dsp.ChanCrickets])
	}
	next, _ = m.Update(tea.MouseMsg{
		X:      lay.chCardX + 10,
		Y:      lay.chCardY + 3,
		Button: tea.MouseButtonWheelDown,
	})
	m = next.(Model)
	if m.levels[dsp.ChanCrickets] != 0 {
		t.Fatalf("after wheel down: Crickets = %d, want 0", m.levels[dsp.ChanCrickets])
	}

	// 4. Click on built-in preset pill #2 (Rainy Night) in status card (both narrow and wide)
	for _, sz := range [][2]int{{80, 24}, {120, 30}} {
		m = sendWindow(m, sz[0], sz[1])
		m, _ = sendKey(m, "1") // Reset to Deep Work
		l := computeLayout(m.width, m.height, m.showViz, m.showAnim)
		_, spans := m.presetPillLayout(l.statusCardW - 4)
		pill2 := spans[1]
		clickX := l.statusCardX + 2 + pill2.startX + 1
		clickY := l.statusCardY + 1 + l.pad
		next, _ = m.Update(tea.MouseMsg{
			X:      clickX,
			Y:      clickY,
			Action: tea.MouseActionPress,
			Button: tea.MouseButtonLeft,
		})
		m = next.(Model)
		if m.activePreset.Name != "Rainy Night" {
			t.Fatalf("%dx%d preset pill click: activePreset = %q, want Rainy Night", sz[0], sz[1], m.activePreset.Name)
		}
	}
}

// Read positions from the rendered frame, independently of computeLayout.
// This catches drift when a border, spacer, meter or pill label changes.
func TestRenderedMouseTargets(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {120, 30}, {160, 40}} {
		for _, flags := range [][2]bool{{true, true}, {true, false}, {false, true}} {
			m, _ := newTestModel(t, false)
			m = sendWindow(m, sz[0], sz[1])
			m.showAnim, m.showViz = flags[0], flags[1]
			find := func(text string) (int, int, string) {
				t.Helper()
				for y, row := range strings.Split(ansi.Strip(m.View()), "\n") {
					if before, _, ok := strings.Cut(row, text); ok {
						return lipgloss.Width(before), y, row
					}
				}
				t.Fatalf("%v: missing %q in view", sz, text)
				return 0, 0, ""
			}
			mouse := func(x, y int, action tea.MouseAction) {
				next, _ := m.Update(tea.MouseMsg{X: x, Y: y, Action: action, Button: tea.MouseButtonLeft})
				m = next.(Model)
			}
			_, y, row := find("Crickets")
			before, rest, ok := strings.Cut(row, "─")
			if !ok {
				t.Fatalf("no slider in %q", row)
			}
			start := lipgloss.Width(before)
			restOfBar, _, _ := strings.Cut(rest, " ")
			end := start + lipgloss.Width(restOfBar)
			mouse(end, y, tea.MouseActionPress)
			if m.levels[dsp.ChanCrickets] != 100 || !m.mouseDragging {
				t.Fatalf("%v %v: missed visible slider end (%d,%d): %s", sz, flags, end, y, row)
			}
			mouse(start, y, tea.MouseActionMotion)
			if m.levels[dsp.ChanCrickets] != 0 {
				t.Fatalf("%v %v: drag didn't reach zero", sz, flags)
			}
			mouse((start+end)/2, y, tea.MouseActionMotion)
			if level := m.levels[dsp.ChanCrickets]; level < 47 || level > 51 {
				t.Fatalf("%v %v: midpoint level = %d", sz, flags, level)
			}
			mouse(start, y, tea.MouseActionRelease)
			// The modified marker after the first pill shifts every following pill.
			x, y, row := find("2 Rain")
			mouse(x-1, y, tea.MouseActionPress)
			if m.activePreset.Name != "Deep Work" {
				t.Fatalf("gap was clickable: %s", row)
			}
			mouse(x, y, tea.MouseActionPress)
			if m.activePreset.Name != "Rainy Night" {
				t.Fatalf("%v %v: missed first cell of pill: %s", sz, flags, row)
			}
			x, y, row = find("5 Ocean")
			mouse(x+6, y, tea.MouseActionPress)
			if m.activePreset.Name != "Ocean" {
				t.Fatalf("%v %v: missed last cell of pill: %s", sz, flags, row)
			}
		}
	}
}

func TestFocusBreakAutomationStatsHooksAndNotifications(t *testing.T) {
	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	clk := func() time.Time { return now }
	tmr := timer.NewManager(clk)
	tmr.SetFocusDurations(10*time.Minute, 2*time.Minute)

	stats, err := hooks.LoadStatsFromPath(filepath.Join(t.TempDir(), "stats.json"))
	if err != nil {
		t.Fatalf("LoadStatsFromPath: %v", err)
	}

	hookEventsCh := make(chan string, 8)
	runner := hooks.NewRunner("echo hook")
	runner.ExecFn = func(ctx context.Context, cmd string, env []string) error {
		for _, e := range env {
			if strings.HasPrefix(e, "HUSH_EVENT=") {
				hookEventsCh <- strings.TrimPrefix(e, "HUSH_EVENT=")
			}
		}
		return nil
	}

	notifyCh := make(chan string, 8)
	notifier := hooks.NewNotifier(true)
	notifier.ExecFn = func(name string, args ...string) error {
		notifyCh <- name + ":" + strings.Join(args, " ")
		return nil
	}

	builtIns := preset.BuiltIns()
	breakPreset := builtIns[1] // Rainy Night

	m := New(Options{
		Mixer:         dsp.NewMixer(dsp.MixerConfig{Seed: 1, Master: 0.75, Fade: 1.0, Key: dsp.KeyC}),
		Timer:         tmr,
		InitialPreset: builtIns[0], // Deep Work
		BreakPreset:   &breakPreset,
		InitialMaster: 75,
		InitialKey:    dsp.KeyC,
		ThemeName:     "dusk",
		Notifier:      notifier,
		HookRunner:    runner,
		Stats:         stats,
	})

	// Customize focus mix slightly (Brown 85 -> 90) so we verify saved focus mix restores.
	m, _ = sendKey(m, "right")
	if m.levels[dsp.ChanBrown] != 90 || !m.modified {
		t.Fatalf("expected modified focus mix Brown=90, got %d mod=%v", m.levels[dsp.ChanBrown], m.modified)
	}

	// Start focus timer
	tmr.StartFocus()

	// Advance 10m -> Focus -> Break transition
	now = now.Add(10 * time.Minute)
	next, _ := m.Update(tickMsg{at: now, seq: m.tickSeq})
	m = next.(Model)

	if m.activePreset.Name != "Rainy Night" || m.levels[dsp.ChanRain] != 95 {
		t.Fatalf("expected crossfade to BreakPreset Rainy Night, got %q levels=%v", m.activePreset.Name, m.levels)
	}
	if got := stats.Today(time.Now()).Cycles; got != 1 {
		t.Fatalf("stats Today cycles = %d, want 1", got)
	}
	if !strings.Contains(m.View(), "today: 1") {
		t.Fatalf("expected 'today: 1' in View:\n%s", m.View())
	}

	select {
	case ev := <-hookEventsCh:
		if ev != "focus_done" {
			t.Fatalf("hook event = %q, want focus_done", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for focus_done hook")
	}

	// Advance 2m -> Break -> Focus transition (restores Deep Work* with Brown=90)
	now = now.Add(2 * time.Minute)
	next, _ = m.Update(tickMsg{at: now, seq: m.tickSeq})
	m = next.(Model)

	if m.activePreset.Name != "Deep Work" || !m.modified || m.levels[dsp.ChanBrown] != 90 {
		t.Fatalf("expected restored focus mix Deep Work* Brown=90, got %q mod=%v brown=%d",
			m.activePreset.Name, m.modified, m.levels[dsp.ChanBrown])
	}

	select {
	case ev := <-hookEventsCh:
		if ev != "break_done" {
			t.Fatalf("hook event = %q, want break_done", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for break_done hook")
	}

	// Sleep timer completion fires sleep_done hook and notification
	tmr.StartSleep(5 * time.Second)
	now = now.Add(5 * time.Second)
	next, _ = m.Update(tickMsg{at: now, seq: m.tickSeq})
	m = next.(Model)

	select {
	case ev := <-hookEventsCh:
		if ev != "sleep_done" {
			t.Fatalf("hook event = %q, want sleep_done", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sleep_done hook")
	}

	// Verify notifications were dispatched on supported OSes (focus_done, break_done, sleep_done)
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		for i := 0; i < 3; i++ {
			select {
			case <-notifyCh:
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for notification #%d", i+1)
			}
		}
	}
}

func TestCtlCommandsAndCtlMsg(t *testing.T) {
	m, store := newTestModel(t, true)
	stats, _ := hooks.LoadStatsFromPath(filepath.Join(t.TempDir(), "stats.json"))
	_ = stats.RecordFocus(time.Now(), 25*time.Minute)
	m.stats = stats

	// 1. status
	resp := m.HandleCtl(ctl.Request{Cmd: "status"})
	if !resp.OK || resp.Status == nil || resp.Status.State != "playing" || resp.Status.Master != 75 || resp.Status.TodayCycles != 1 {
		t.Fatalf("status resp = %+v", resp)
	}

	// 2. pause / resume / toggle
	resp = m.HandleCtl(ctl.Request{Cmd: "pause"})
	if !resp.OK || !m.paused || resp.Status.State != "paused" {
		t.Fatalf("pause resp = %+v", resp)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "resume"})
	if !resp.OK || m.paused || resp.Status.State != "playing" {
		t.Fatalf("resume resp = %+v", resp)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "toggle"})
	if !resp.OK || !m.paused {
		t.Fatalf("toggle 1 resp = %+v", resp)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "toggle"})
	if !resp.OK || m.paused {
		t.Fatalf("toggle 2 resp = %+v", resp)
	}

	// 3. preset
	resp = m.HandleCtl(ctl.Request{Cmd: "preset", Args: []string{"Ocean"}})
	if !resp.OK || m.activePreset.Name != "Ocean" || store.LastPreset != "Ocean" {
		t.Fatalf("preset resp = %+v active=%q", resp, m.activePreset.Name)
	}
	if errResp := m.HandleCtl(ctl.Request{Cmd: "preset", Args: []string{"Nope"}}); errResp.OK {
		t.Fatalf("expected error for unknown preset, got %+v", errResp)
	}

	// 4. vol
	resp = m.HandleCtl(ctl.Request{Cmd: "vol", Args: []string{"60"}})
	if !resp.OK || m.master != 60 {
		t.Fatalf("vol 60 resp = %+v master=%d", resp, m.master)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "vol", Args: []string{"+15"}})
	if !resp.OK || m.master != 75 {
		t.Fatalf("vol +15 resp = %+v master=%d", resp, m.master)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "vol", Args: []string{"-25"}})
	if !resp.OK || m.master != 50 {
		t.Fatalf("vol -25 resp = %+v master=%d", resp, m.master)
	}
	if errResp := m.HandleCtl(ctl.Request{Cmd: "vol", Args: []string{"150"}}); errResp.OK {
		t.Fatalf("expected error for vol 150, got %+v", errResp)
	}

	// 5. set <channel> <0-100>
	resp = m.HandleCtl(ctl.Request{Cmd: "set", Args: []string{"thunder", "42"}})
	if !resp.OK || m.levels[dsp.ChanThunder] != 42 || !m.modified {
		t.Fatalf("set thunder 42 resp = %+v level=%d", resp, m.levels[dsp.ChanThunder])
	}
	if errResp := m.HandleCtl(ctl.Request{Cmd: "set", Args: []string{"bogus", "10"}}); errResp.OK {
		t.Fatalf("expected error for unknown channel")
	}

	// 6. mix <spec>
	resp = m.HandleCtl(ctl.Request{Cmd: "mix", Args: []string{"vinyl:55,crickets:30"}})
	if !resp.OK || m.levels[dsp.ChanVinyl] != 55 || m.levels[dsp.ChanCrickets] != 30 || m.levels[dsp.ChanWaves] != 0 {
		t.Fatalf("mix resp = %+v levels=%v", resp, m.levels)
	}

	// 7. key <note>
	resp = m.HandleCtl(ctl.Request{Cmd: "key", Args: []string{"Eb"}})
	if !resp.OK || m.droneKey != dsp.KeyEb {
		t.Fatalf("key resp = %+v key=%v", resp, m.droneKey)
	}

	// 8. binaural <off|0|4|7|10>
	resp = m.HandleCtl(ctl.Request{Cmd: "binaural", Args: []string{"7"}})
	if !resp.OK || m.binaural != 7 || m.mixer.DroneBinaural() != 7 {
		t.Fatalf("binaural 7 resp = %+v bin=%v", resp, m.binaural)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "binaural", Args: []string{"off"}})
	if !resp.OK || m.binaural != 0 || m.mixer.DroneBinaural() != 0 {
		t.Fatalf("binaural off resp = %+v bin=%v", resp, m.binaural)
	}
	if errResp := m.HandleCtl(ctl.Request{Cmd: "binaural", Args: []string{"99"}}); errResp.OK {
		t.Fatalf("expected error for invalid binaural")
	}

	// 9. warmth <-2..+2>
	resp = m.HandleCtl(ctl.Request{Cmd: "warmth", Args: []string{"-2"}})
	if !resp.OK || m.warmth != -2 || m.mixer.Warmth() != -1.0 {
		t.Fatalf("warmth -2 resp = %+v warmth=%d", resp, m.warmth)
	}
	if errResp := m.HandleCtl(ctl.Request{Cmd: "warmth", Args: []string{"5"}}); errResp.OK {
		t.Fatalf("expected error for out-of-range warmth")
	}

	// 10. bell
	if resp := m.HandleCtl(ctl.Request{Cmd: "bell"}); !resp.OK {
		t.Fatalf("bell resp = %+v", resp)
	}

	// 11. focus <start|pause|stop>
	resp = m.HandleCtl(ctl.Request{Cmd: "focus", Args: []string{"start"}})
	if !resp.OK || m.timer.FocusState().Phase != timer.PhaseFocus {
		t.Fatalf("focus start resp = %+v phase=%v", resp, m.timer.FocusState().Phase)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "focus", Args: []string{"pause"}})
	if !resp.OK || !m.timer.FocusState().Paused {
		t.Fatalf("focus pause resp = %+v", resp)
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "focus", Args: []string{"stop"}})
	if !resp.OK || m.timer.FocusState().Phase != timer.PhaseStopped {
		t.Fatalf("focus stop resp = %+v", resp)
	}

	// 12. sleep <dur|off>
	resp = m.HandleCtl(ctl.Request{Cmd: "sleep", Args: []string{"20m"}})
	if !resp.OK || !m.timer.SleepState().Active || m.timer.SleepState().Duration != 20*time.Minute {
		t.Fatalf("sleep 20m resp = %+v sleep=%+v", resp, m.timer.SleepState())
	}
	resp = m.HandleCtl(ctl.Request{Cmd: "sleep", Args: []string{"off"}})
	if !resp.OK || m.timer.SleepState().Active {
		t.Fatalf("sleep off resp = %+v", resp)
	}

	// 13. quit via ctlMsg returns tea.Quit
	replyCh := make(chan ctl.Response, 1)
	next, cmd := m.Update(ctlMsg{req: ctl.Request{Cmd: "quit"}, reply: replyCh})
	_ = next
	qResp := <-replyCh
	if !qResp.OK {
		t.Fatalf("quit resp = %+v", qResp)
	}
	if cmd == nil {
		t.Fatal("expected tea.Quit cmd on ctl quit")
	}

	// 14. unknown command
	if errResp := m.HandleCtl(ctl.Request{Cmd: "frobnicate"}); errResp.OK {
		t.Fatalf("expected error for unknown command")
	}
}

func sendText(m Model, s string, paste bool) (Model, tea.Cmd) {
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: paste})
	return next.(Model), cmd
}

func TestFocusCustomDurationInput(t *testing.T) {
	m, _ := newTestModel(t, false)
	m = sendWindow(m, 80, 24)

	// Press G to open focus duration prompt
	m, _ = sendKey(m, "G")
	if m.mode != ModeFocusInput {
		t.Fatalf("mode = %v, want ModeFocusInput", m.mode)
	}
	// Verify layout fits 80x24 and 120x30 while open
	for _, sz := range [][2]int{{80, 24}, {120, 30}} {
		m = sendWindow(m, sz[0], sz[1])
		v := m.View()
		lines := strings.Split(v, "\n")
		if len(lines) > sz[1] {
			t.Fatalf("ModeFocusInput at %dx%d: %d lines > %d", sz[0], sz[1], len(lines), sz[1])
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > sz[0] {
				t.Fatalf("ModeFocusInput at %dx%d line %d width %d > %d: %q", sz[0], sz[1], i, w, sz[0], line)
			}
		}
	}

	// Invalid input stays in ModeFocusInput with error
	m, _ = sendText(m, "abc", false)
	m, _ = sendKey(m, "enter")
	if m.mode != ModeFocusInput || m.focusErr == "" {
		t.Fatalf("expected inline error for invalid duration, mode=%v err=%q", m.mode, m.focusErr)
	}

	// Clear via backspace and enter bare integer minutes ("45")
	for range 3 {
		m, _ = sendKey(m, "backspace")
	}
	m, _ = sendText(m, "45", false)
	m, _ = sendKey(m, "enter")
	if m.mode != ModeNormal {
		t.Fatalf("mode = %v, want ModeNormal", m.mode)
	}
	fs := m.timer.FocusState()
	if fs.FocusDuration != 45*time.Minute || fs.BreakDuration != 5*time.Minute {
		t.Fatalf("got %v/%v, want 45m/5m", fs.FocusDuration, fs.BreakDuration)
	}

	// Paste "1h15m/15m" sets both focus and break
	m, _ = sendKey(m, "G")
	m, _ = sendText(m, "1h15m/15m", true)
	m, _ = sendKey(m, "enter")
	fs = m.timer.FocusState()
	if fs.FocusDuration != 75*time.Minute || fs.BreakDuration != 15*time.Minute {
		t.Fatalf("got %v/%v, want 75m/15m", fs.FocusDuration, fs.BreakDuration)
	}

	// Start timer, then press G and set "30/7" -> restarts running with new duration
	m, _ = sendKey(m, "f")
	if m.timer.FocusState().Phase != timer.PhaseFocus {
		t.Fatalf("expected running focus timer")
	}
	m, _ = sendKey(m, "G")
	m, _ = sendText(m, "30/7", false)
	m, _ = sendKey(m, "enter")
	fs = m.timer.FocusState()
	if fs.Phase != timer.PhaseFocus || fs.FocusDuration != 30*time.Minute || fs.BreakDuration != 7*time.Minute {
		t.Fatalf("live update while running got phase=%v dur=%v/%v", fs.Phase, fs.FocusDuration, fs.BreakDuration)
	}

	// Escape cancels without changing durations
	m, _ = sendKey(m, "G")
	m, _ = sendText(m, "99", false)
	m, _ = sendKey(m, "esc")
	if m.mode != ModeNormal {
		t.Fatalf("expected ModeNormal after esc, got %v", m.mode)
	}
	if m.timer.FocusState().FocusDuration != 30*time.Minute {
		t.Fatalf("esc should not change focus duration")
	}
}

func TestNewPresetShortcuts(t *testing.T) {
	m, _ := newTestModel(t, false)
	m = sendWindow(m, 120, 30)
	for key, name := range map[string]string{"6": "Stormwatch", "7": "Porch Light", "8": "Side B", "9": "Last Ferry"} {
		m, _ = sendKey(m, key)
		if m.activePreset.Name != name || !strings.Contains(m.View(), name) {
			t.Fatalf("%s: expected %s, got %s", key, name, m.activePreset.Name)
		}
	}
}

func TestWideLayoutAndUntitledScene(t *testing.T) {
	m, _ := newTestModel(t, false)
	for _, size := range [][2]int{{100, 24}, {120, 30}, {160, 40}} {
		w, h := size[0], size[1]
		m = sendWindow(m, w, h)
		out := ansi.Strip(m.View())
		rows := strings.Split(out, "\n")
		if strings.Contains(strings.ToUpper(out), "LOFI WINDOW") || !strings.HasPrefix(rows[1], "╭─ MIXER ") || !strings.Contains(out, "\n╭─ SESSION ") {
			t.Fatalf("expected stacked mixer and session on the left:\n%s", out)
		}
		left, top, ok := strings.Cut(rows[1], " ╭")
		lw := lipgloss.Width(left)
		if !ok || lw*100 < 52*w || lw*100 > 56*w || top != strings.Repeat("─", w-lw-3)+"╮" {
			t.Fatalf("%dx%d: wrong split or titled right border: %s", w, h, rows[1])
		}
		for _, row := range rows[2 : h-2] {
			if !strings.HasPrefix(ansi.Cut(row, lw+1, w), "│ ") || !strings.HasSuffix(row, " │") {
				t.Fatalf("scene didn't span right column: %q", row)
			}
		}
		if !strings.HasSuffix(rows[h-2], "╰"+strings.Repeat("─", w-lw-3)+"╯") || !strings.ContainsAny(out, "▀▄") {
			t.Fatalf("missing scene or lower border:\n%s", out)
		}
	}
}

func TestFullSceneControls(t *testing.T) {
	m, _ := newTestModel(t, false)
	m, _ = sendKey(m, "a")
	m, _ = sendKey(m, "tab")
	if !m.fullScene || !m.showAnim {
		t.Fatal("tab did not enable the scene")
	}
	for _, sz := range [][2]int{{80, 24}, {120, 30}} {
		m = sendWindow(m, sz[0], sz[1])
		out := ansi.Strip(m.View())
		rows := strings.Split(out, "\n")
		border := strings.Repeat("─", sz[0]-2)
		if len(rows) != sz[1] || rows[1] != "╭"+border+"╮" || rows[sz[1]-2] != "╰"+border+"╯" ||
			strings.Contains(out, "MIXER") || strings.Contains(out, "SESSION") || !strings.ContainsAny(out, "▀▄") {
			t.Fatalf("full scene doesn't fill the main area:\n%s", out)
		}
		lay := computeLayout(m.width, m.height, m.showViz, m.showAnim)
		before := m.levels
		for _, msg := range []tea.MouseMsg{
			{X: lay.sliderX, Y: lay.chCardY + lay.pad + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress},
			{X: lay.sliderX + 2, Y: lay.chCardY + lay.pad + 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion},
			{X: 10, Y: 4, Button: tea.MouseButtonWheelDown},
			{X: 15, Y: lay.statusCardY + lay.pad + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress},
		} {
			next, _ := m.Update(msg)
			m = next.(Model)
		}
		if m.levels != before || m.mouseDragging || m.selected != 0 {
			t.Fatal("hidden mixer accepted a mouse event")
		}
	}
	for _, key := range []string{"2", "+", "t", " "} {
		m, _ = sendKey(m, key)
	}
	if !m.fullScene || m.activePreset.Name != "Rainy Night" || m.master != 80 || m.theme.Name == "dusk" || !m.paused {
		t.Fatal("normal controls did not work in full scene")
	}
	if _, cmd := sendKey(m, "q"); cmd == nil {
		t.Fatal("quit unavailable in full scene")
	}
	for _, key := range []string{"tab", "esc", "a"} {
		m, _ = sendKey(m, key)
		if m.fullScene || !strings.Contains(m.View(), "MIXER") || m.showAnim != (key != "a") {
			t.Fatalf("%q did not return to mixer", key)
		}
		m, _ = sendKey(m, "tab")
	}
}

func TestFocusSceneSwitching(t *testing.T) {
	m, _ := newTestModel(t, false)
	m, _ = sendKey(m, "a")
	m, _ = sendKey(m, "f")
	if !m.fullScene || !m.showAnim || !strings.Contains(m.View(), "Focus 25:00") {
		t.Fatal("f didn't open the scene with a countdown")
	}
	m, _ = sendKey(m, "tab")
	m, _ = sendKey(m, "f")
	m, _ = sendKey(m, "f")
	m.handleTick(time.Now())
	if m.fullScene {
		t.Fatal("pause/resume or tick overrode the user's view choice")
	}
	m, _ = sendKey(m, "tab")
	m, _ = sendKey(m, "F")
	if m.fullScene || m.timer.FocusState().Phase != timer.PhaseStopped {
		t.Fatal("F didn't stop focus and restore the mixer")
	}
	m, _ = sendKey(m, "a")
	for _, sub := range []string{"start", "stop"} {
		resp := m.HandleCtl(ctl.Request{Cmd: "focus", Args: []string{sub}})
		if !resp.OK || m.fullScene != (sub == "start") || !m.showAnim {
			t.Fatalf("ctl focus %s: full=%t anim=%t", sub, m.fullScene, m.showAnim)
		}
	}
	m.timer.StartFocus()
	initial := New(Options{Timer: m.timer, ThemeName: "dusk"})
	if !initial.fullScene || !initial.showAnim {
		t.Fatal("an already-running --focus timer didn't start in full scene")
	}
}

func TestAnimToggleAndTickCadence(t *testing.T) {
	m, _ := newTestModel(t, false)
	m = sendWindow(m, 120, 30)

	if !m.showAnim {
		t.Fatal("expected showAnim = true by default")
	}
	if !strings.ContainsAny(m.View(), "▀▄") {
		t.Fatalf("expected preset art when showAnim=true:\n%s", m.View())
	}

	// Toggle off with 'a'
	m, cmd := sendKey(m, "a")
	if m.showAnim {
		t.Fatal("expected showAnim = false after a")
	}
	if cmd == nil {
		t.Fatal("expected tick reschedule cmd when toggling showAnim")
	}
	if strings.ContainsAny(m.View(), "▀▄") {
		t.Fatalf("did not expect preset art when showAnim=false:\n%s", m.View())
	}

	// Toggle back on with 'a'
	m, _ = sendKey(m, "a")
	if !m.showAnim {
		t.Fatal("expected showAnim = true after second a")
	}

	// Advance ticks across time and verify animFrame increments & rendered frames differ.
	m.levels[dsp.ChanRain] = 80
	m.levels[dsp.ChanVinyl] = 50
	t0 := time.Date(2026, 1, 1, 22, 0, 0, 0, time.UTC)
	next, _ := m.Update(tickMsg{at: t0, seq: m.tickSeq})
	m = next.(Model)
	frame0 := m.View()

	next, _ = m.Update(tickMsg{at: t0.Add(250 * time.Millisecond), seq: m.tickSeq})
	m = next.(Model)
	if m.animFrame != 1 {
		t.Fatalf("animFrame after +250ms = %d, want 1", m.animFrame)
	}
	frame1 := m.View()

	next, _ = m.Update(tickMsg{at: t0.Add(500 * time.Millisecond), seq: m.tickSeq})
	m = next.(Model)
	if m.animFrame != 2 {
		t.Fatalf("animFrame after +500ms = %d, want 2", m.animFrame)
	}
	frame2 := m.View()

	if frame0 == frame1 && frame1 == frame2 {
		t.Fatal("expected animation frames to change visually across ticks")
	}

	// Resting cadence when paused: +250ms does not advance, +650ms does.
	m.paused = true
	baseFrame := m.animFrame
	t1 := t0.Add(500 * time.Millisecond)
	next, _ = m.Update(tickMsg{at: t1.Add(250 * time.Millisecond), seq: m.tickSeq})
	m = next.(Model)
	if m.animFrame != baseFrame {
		t.Fatalf("paused animFrame advanced too fast at +250ms: %d -> %d", baseFrame, m.animFrame)
	}
	next, _ = m.Update(tickMsg{at: t1.Add(650 * time.Millisecond), seq: m.tickSeq})
	m = next.(Model)
	if m.animFrame != baseFrame+1 {
		t.Fatalf("paused animFrame did not advance at +650ms: got %d, want %d", m.animFrame, baseFrame+1)
	}

	// Disabling viz while keeping anim enabled still advances animFrame.
	m.paused = false
	m, _ = sendKey(m, "v")
	if m.showViz || !m.showAnim {
		t.Fatalf("expected showViz=false showAnim=true, got viz=%v anim=%v", m.showViz, m.showAnim)
	}
	before := m.animFrame
	next, _ = m.Update(tickMsg{at: t1.Add(1000 * time.Millisecond), seq: m.tickSeq})
	m = next.(Model)
	if m.animFrame != before+1 {
		t.Fatalf("animFrame should advance when showViz=false and showAnim=true: got %d, want %d", m.animFrame, before+1)
	}
}

func TestCustomMixCoastReactivity(t *testing.T) {
	renderPlain := func(m Model, w, h int) string {
		m.activePreset = preset.Preset{Name: "Custom"}
		lines := m.renderLofiScene(w, h)
		plain := make([]string, len(lines))
		for i, ln := range lines {
			plain[i] = ansi.Strip(ln)
		}
		return strings.Join(plain, "\n")
	}

	// 1. Rain increases streaks and reacts to mute.
	m, _ := newTestModel(t, false)
	m.levels = [dsp.NumChannels]int{}
	dry := renderPlain(m, 62, 7)
	m.levels[dsp.ChanRain] = 90
	rainy := renderPlain(m, 62, 7)
	if !strings.Contains(rainy, "/") && !strings.Contains(rainy, "'") && !strings.Contains(rainy, ",") {
		t.Fatalf("expected rain streaks when Rain=90:\n%s", rainy)
	}
	if strings.Count(rainy, "/")+strings.Count(rainy, "'")+strings.Count(rainy, ",") <= strings.Count(dry, "/")+strings.Count(dry, "'")+strings.Count(dry, ",") {
		t.Fatalf("expected more rain glyphs when Rain=90 vs dry:\ndry:\n%s\nrainy:\n%s", dry, rainy)
	}
	// Muting rain restores dry window.
	m.muted[dsp.ChanRain] = true
	mutedRain := renderPlain(m, 62, 7)
	if mutedRain != dry {
		t.Fatalf("muted Rain should match dry scene:\nmuted:\n%s\ndry:\n%s", mutedRain, dry)
	}

	// Rain follows the effective mix, not just the slider. The foreground
	// stays dry, and a stronger storm puts more near-field drops on the coast.
	m.muted[dsp.ChanRain] = false
	m.soloed[dsp.ChanDrone] = true
	if renderPlain(m, 62, 7) != dry {
		t.Fatal("rain visible through another channel's solo")
	}
	m.soloed[dsp.ChanDrone] = false
	m.activePreset = preset.Preset{Name: "Custom"}
	stormRows := m.renderLofiScene(80, 22)
	m.levels[dsp.ChanRain] = 10
	drizzle := m.renderLofiScene(80, 22)
	if strings.Count(strings.Join(stormRows, ""), "/") <= strings.Count(strings.Join(drizzle, ""), "/") {
		t.Fatal("more rain should give denser streaks")
	}
	if strings.Join(stormRows[16:], "\n") != strings.Join(drizzle[16:], "\n") {
		t.Fatal("rain leaked below the horizon")
	}

	// 2. Fire lights the keeper's window in both layouts.
	m, _ = newTestModel(t, false)
	m.levels = [dsp.NumChannels]int{}
	noFire := renderPlain(m, 116, 26)
	m.levels[dsp.ChanFire] = 75
	withFireFull := renderPlain(m, 116, 26)
	withFireCompact := renderPlain(m, 42, 18)
	if !strings.Contains(withFireFull, "▪") || !strings.Contains(withFireCompact, "▪") || strings.Contains(noFire, "▪") {
		t.Fatal("window should glow only with Fire")
	}

	// 3. Waves show ocean ripples, Wind shows wisps, Thunder flashes lightning glint.
	m, _ = newTestModel(t, false)
	m.levels = [dsp.NumChannels]int{}
	m.levels[dsp.ChanWaves] = 70
	m.levels[dsp.ChanWind] = 60
	m.levels[dsp.ChanThunder] = 80
	m.animFrame = 3 // flash frame
	storm := renderPlain(m, 62, 24)
	if !strings.ContainsAny(storm, "~≈∿") {
		t.Fatalf("expected horizon waves when Waves=70:\n%s", storm)
	}
	if !strings.Contains(storm, "▁▂▂▂▁") {
		t.Fatalf("expected drifting clouds when Wind=60:\n%s", storm)
	}
	if !strings.Contains(storm, "↯") {
		t.Fatalf("expected lightning glint '↯' when Thunder=80 on flash frame:\n%s", storm)
	}

	m.levels = [dsp.NumChannels]int{}
	m.levels[dsp.ChanCrickets] = 95
	m.animFrame = 4
	if out := renderPlain(m, 116, 26); !strings.Contains(out, "✧") {
		t.Fatalf("missing night glints:\n%s", out)
	}

	// Vinyl speeds up the sweep. Drone brings out the gulls.
	m, _ = newTestModel(t, false)
	m.animFrame = 25
	slow := renderPlain(m, 62, 24)
	m.levels[dsp.ChanVinyl] = 80
	fast := renderPlain(m, 62, 24)
	if fast == slow || !strings.Contains(fast, "⌣⌣") {
		t.Fatal("missing sweep or gulls")
	}

	// The light stops sweeping during pauses and breaks.
	for _, tc := range []struct {
		name  string
		setup func(*Model)
	}{
		{"paused", func(m *Model) { m.paused = true }},
		{"slept", func(m *Model) { m.slept = true }},
		{"break", func(m *Model) {
			now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
			tmr := timer.NewManager(func() time.Time { return now })
			tmr.SetFocusDurations(1*time.Minute, 5*time.Minute)
			tmr.StartFocus()
			now = now.Add(1 * time.Minute)
			tmr.Tick()
			m.timer = tmr
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := newTestModel(t, false)
			m.levels[dsp.ChanDrone] = 70
			tc.setup(&m)
			m.animFrame = 0
			out := renderPlain(m, 62, 24)
			if !strings.Contains(out, "└┬─────┬┘") || strings.ContainsAny(out, "░⌣") {
				t.Fatalf("expected quiet headland:\n%s", out)
			}
		})
	}

	// Focus keeps the beacon moving.
	m, _ = newTestModel(t, false)
	m.timer.StartFocus()
	first := renderPlain(m, 62, 24)
	m.animFrame = 40
	focusOut := renderPlain(m, 62, 24)
	if strings.Count(first, "░") <= strings.Count(focusOut, "░") || !strings.Contains(focusOut, "░") {
		t.Fatalf("expected a moving beam:\n%s", focusOut)
	}
}

func TestLofiSceneSingleWidthAndBounds(t *testing.T) {
	checkScene := func(t *testing.T, label string, m Model, w, h int) {
		t.Helper()
		lines := m.renderLofiScene(w, h)
		if len(lines) != h {
			t.Fatalf("%s: got %d lines, want %d", label, len(lines), h)
		}
		for li, ln := range lines {
			if lw := lipgloss.Width(ln); lw != w {
				t.Fatalf("%s line %d: width %d != %d: %q", label, li, lw, w, ln)
			}
			stripped := ansi.Strip(ln)
			for _, r := range stripped {
				if rw := lipgloss.Width(string(r)); rw != 1 {
					t.Fatalf("%s line %d: rune %q (U+%04X) has width %d, want 1", label, li, r, r, rw)
				}
			}
		}
	}

	dims := [][2]int{
		{42, 18}, {45, 22}, {52, 26}, {60, 24}, {80, 22}, {120, 28}, {160, 40},
		{46, 6}, {51, 6}, {62, 7}, {76, 6}, {76, 7},
		{30, 2}, {50, 3}, {76, 2}, {76, 3}, // compact scenes
	}

	// Test across all 6 themes + NO_COLOR.
	for _, themeName := range ThemeNames() {
		th, ok := GetTheme(themeName)
		if !ok {
			t.Fatalf("GetTheme(%q) failed", themeName)
		}
		m, _ := newTestModel(t, false)
		m.theme = th
		// Activate all channels to exercise every glyph.
		for i := 0; i < dsp.NumChannels; i++ {
			m.levels[i] = 85
		}
		for _, d := range dims {
			for _, frame := range []int{0, 1, 2, 3, 5, 7} {
				m.animFrame = frame
				m.paused = false
				m.slept = false
				checkScene(t, themeName+"/playing", m, d[0], d[1])

				m.timer.StartFocus()
				checkScene(t, themeName+"/focus", m, d[0], d[1])
				m.timer.StopFocus()

				m.paused = true
				m.levels[dsp.ChanWaves] = 0
				m.levels[dsp.ChanFire] = 0
				m.levels[dsp.ChanVinyl] = 0
				checkScene(t, themeName+"/paused", m, d[0], d[1])
				m.levels[dsp.ChanWaves] = 85
				m.levels[dsp.ChanFire] = 85
				m.levels[dsp.ChanVinyl] = 85

				m.paused = false
				m.slept = true
				checkScene(t, themeName+"/slept", m, d[0], d[1])
			}
		}
	}

	// Verify NO_COLOR mode as well.
	t.Setenv("NO_COLOR", "1")
	th, _ := GetTheme("dusk")
	m, _ := newTestModel(t, false)
	m.theme = th
	for i := 0; i < dsp.NumChannels; i++ {
		m.levels[i] = 80
	}
	for _, d := range dims {
		checkScene(t, "NO_COLOR", m, d[0], d[1])
	}
}

func TestSceneThemeWashes(t *testing.T) {
	defer lipgloss.SetColorProfile(lipgloss.ColorProfile())
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Setenv("NO_COLOR", "")
	m, _ := newTestModel(t, false)
	m.activePreset = preset.Preset{Name: "Custom"}
	seen := make(map[string]bool)
	var plainScene string
	for _, name := range ThemeNames() {
		m.theme, _ = GetTheme(name)
		out := strings.Join(m.renderLofiScene(52, 26), "\n")
		if !strings.Contains(out, "\x1b[") || seen[out] || lipgloss.Width(out) != 52 {
			t.Fatalf("missing or duplicate scene palette for %s", name)
		}
		seen[out] = true
		plainScene = ansi.Strip(out)
	}
	t.Setenv("NO_COLOR", "1")
	m.theme, _ = GetTheme("dusk")
	if out := strings.Join(m.renderLofiScene(52, 26), "\n"); out != plainScene {
		t.Fatal("NO_COLOR changed the scene or left styling behind")
	}
}

func TestLayoutBoundsWithAndWithoutAnim(t *testing.T) {
	sizes := [][2]int{{80, 24}, {80, 28}, {100, 24}, {120, 30}}

	checkBounds := func(t *testing.T, label string, m Model, w, h int) {
		t.Helper()
		m = sendWindow(m, w, h)
		out := m.View()
		lines := strings.Split(out, "\n")
		if len(lines) > h {
			t.Fatalf("%s (%dx%d): %d lines > %d\n%s", label, w, h, len(lines), h, out)
		}
		for i, ln := range lines {
			if lw := lipgloss.Width(ln); lw > w {
				t.Fatalf("%s (%dx%d) line %d: width %d > %d: %q", label, w, h, i+1, lw, w, ln)
			}
		}
	}

	for _, anim := range []bool{true, false} {
		for _, sz := range sizes {
			w, h := sz[0], sz[1]
			tag := "anim=on"
			if !anim {
				tag = "anim=off"
			}

			// Normal
			m, _ := newTestModel(t, true)
			m.showAnim = anim
			checkBounds(t, tag+"/normal", m, w, h)

			// Normal + timers + stats + statusMsg + all channels active
			for i := 0; i < dsp.NumChannels; i++ {
				m.levels[i] = 75
			}
			stats, _ := hooks.LoadStatsFromPath(filepath.Join(t.TempDir(), "stats.json"))
			_ = stats.RecordFocus(time.Now(), 25*time.Minute)
			m.stats = stats
			m.setStatusMsg("mix: brown:75,rain:75,fire:75")
			m, _ = sendKey(m, "f")
			m, _ = sendKey(m, "z")
			checkBounds(t, tag+"/full+all", m, w, h)
			m, _ = sendKey(m, "tab")
			m.showAnim = anim
			checkBounds(t, tag+"/normal+all", m, w, h)

			// All descriptions must be visible, not just a clipped sheet.
			mHelp, _ := newTestModel(t, true)
			mHelp.showAnim = anim
			mHelp, _ = sendKey(mHelp, "?")
			checkBounds(t, tag+"/help", mHelp, w, h)
			help := ansi.Strip(sendWindow(mHelp, w, h).View())
			for _, entry := range HelpEntries() {
				if !strings.Contains(help, entry.Desc) {
					t.Fatalf("%s (%dx%d): help sheet missing %q:\n%s", tag, w, h, entry.Desc, help)
				}
			}
			if !strings.Contains(help, "tab    Full scene") || !strings.Contains(help, "Toggle scene") {
				t.Fatalf("missing scene shortcuts:\n%s", help)
			}

			// Picker
			mPick, _ := newTestModel(t, true)
			mPick.showAnim = anim
			mPick, _ = sendKey(mPick, "p")
			checkBounds(t, tag+"/picker", mPick, w, h)

			// Save input
			mSave, _ := newTestModel(t, true)
			mSave.showAnim = anim
			mSave, _ = sendKey(mSave, "P")
			mSave.saveInput = []rune("Cozy Rain")
			checkBounds(t, tag+"/save", mSave, w, h)

			// Focus duration input
			mFocus, _ := newTestModel(t, true)
			mFocus.showAnim = anim
			mFocus, _ = sendKey(mFocus, "G")
			mFocus.focusInput = []rune("45/10")
			checkBounds(t, tag+"/focus-input", mFocus, w, h)
		}
	}
}
