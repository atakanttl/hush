package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"hush/internal/dsp"
	"hush/internal/preset"
	"hush/internal/timer"
)

func colorTerminal(t *testing.T) {
	t.Helper()
	profile := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Setenv("NO_COLOR", "")
}

func TestStudioSceneFade(t *testing.T) {
	colorTerminal(t)
	m, _ := newTestModel(t, false)
	old := m.sceneAccent()
	m, _ = sendKey(m, "3")
	start := m.now
	if m.fadeProgress() != 0 || m.sceneAccent() != old {
		t.Fatal("preset change skipped the start of the fade")
	}
	m.handleTick(start.Add(presetRamp / 2))
	mid := m.sceneAccent()
	if mid == old || m.fadeProgress() != .5 {
		t.Fatal("expected half-faded accent")
	}
	// The image itself must blend, not just its frame. Freeze motion while comparing.
	mixed := strings.Join(m.renderLofiScene(52, 16), "\n")
	m.now = start.Add(presetRamp)
	if m.sceneAccent() == mid || m.fadeProgress() != 1 || strings.Join(m.renderLofiScene(52, 16), "\n") == mixed {
		t.Fatal("scene did not finish fading")
	}
	m, _ = sendKey(m, "U")
	if m.fade.name != "Cabin Fire" || m.activePreset.Name != "Deep Work" {
		t.Fatal("undo didn't reverse the fade")
	}
}

func TestBuiltinSceneFollowsAudibleMix(t *testing.T) {
	colorTerminal(t)
	for _, tc := range []struct {
		key     string
		channel dsp.Channel
	}{{"2", dsp.ChanRain}, {"3", dsp.ChanFire}, {"6", dsp.ChanThunder}, {"7", dsp.ChanCrickets}} {
		m, _ := newTestModel(t, false)
		m, _ = sendKey(m, tc.key)
		m.handleTick(m.now.Add(presetRamp))
		m.animFrame = 2
		view := func() string { return strings.Join(m.renderLofiScene(76, 24), "\n") }
		active := view()
		m.selected = int(tc.channel)
		m, _ = sendKey(m, "m")
		muted := view()
		m, _ = sendKey(m, "m")
		level := m.levels[tc.channel]
		m.levels[tc.channel] = 0
		if active == muted || muted != view() {
			t.Errorf("%s: muted channel should look like a zero slider", m.activePreset.Name)
		}
		m.levels[tc.channel] = level
		for i := range m.soloed {
			m.soloed[i] = i != int(tc.channel)
		}
		if view() != muted {
			t.Errorf("%s: soloing other channels should hide this effect", m.activePreset.Name)
		}
	}
}

func TestDayNightPreference(t *testing.T) {
	colorTerminal(t)
	m, store := newTestModel(t, true)
	m.now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.Local)
	night := m.scenePalette()
	m, _ = sendKey(m, "D")
	day := m.scenePalette()
	m.now = m.now.Add(7 * time.Hour)
	dusk := m.scenePalette()
	m.now = m.now.Add(4 * time.Hour)
	if night == day || dusk == night || dusk == day || m.scenePalette() != night {
		t.Fatal("missing day, twilight or night palette")
	}
	saved, _, err := preset.LoadFromPath(store.Path())
	if err != nil || !saved.DayNight {
		t.Fatal("D did not save the preference", err)
	}
	off := false
	if New(Options{Store: saved, DayNight: &off}).dayNight || !New(Options{Store: saved}).dayNight {
		t.Fatal("session override changed the saved preference")
	}
}

func TestImmersiveSession(t *testing.T) {
	colorTerminal(t)
	now := time.Now()
	tm := timer.NewManager(func() time.Time { return now })
	m := New(Options{Timer: tm, ThemeName: "dusk"})
	m.handleTick(now)
	if !strings.Contains(ansi.Strip(m.View()), "G set timer") {
		t.Fatal("mixer doesn't show the timer editor shortcut")
	}
	checkControls := func() {
		t.Helper()
		rows := strings.Split(ansi.Strip(m.View()), "\n")
		footer := rows[len(rows)-2]
		if !strings.Contains(footer, "tab mixer") || !strings.Contains(footer, "G set timer") || !strings.Contains(footer, "F stop") {
			t.Fatalf("missing timer controls: %q", footer)
		}
	}
	m, _ = sendKey(m, "f")
	checkControls()
	now = now.Add(5 * time.Minute)
	m.handleTick(now)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	checkControls()
	if !strings.Contains(lines[1], clockRows("20:00")[0]) || !strings.HasPrefix(lines[len(lines)-1], strings.Repeat("━", 15)) {
		t.Fatalf("idle focus clock or progress missing: %v", lines)
	}
	m, _ = sendKey(m, "f")
	m.setStatusMsg("Volume 75%")
	checkControls()
	if !strings.Contains(ansi.Strip(m.View()), "f resume") || !strings.Contains(m.View(), "paused") {
		t.Fatal("paused session should show the resume shortcut")
	}
	m, _ = sendKey(m, "f")
	work := m.scenePalette()
	now = now.Add(20 * time.Minute)
	m.handleTick(now)
	checkControls()
	if work == m.scenePalette() || !strings.Contains(m.View(), "BREAK") {
		t.Fatal("missing break palette or label")
	}
}

func TestClickClockToSetTimer(t *testing.T) {
	m, _ := newTestModel(t, false)
	m, _ = sendKey(m, "f")
	next, _ := m.Update(tea.MouseMsg{X: m.width / 2, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	if m.mode != ModeFocusInput || !strings.Contains(m.View(), "restart focus") {
		t.Fatal("clicking the clock should open the timer editor and explain the restart")
	}
	m, _ = sendText(m, "45", false)
	m, _ = sendKey(m, "enter")
	if !m.fullScene || m.timer.FocusState().Remaining != 45*time.Minute || !strings.Contains(ansi.Strip(m.View()), "G set timer") {
		t.Fatal("expected a 45-minute countdown with controls still visible")
	}
}

func TestShortTerminalNavigation(t *testing.T) {
	m, _ := newTestModel(t, false)
	m = sendWindow(m, 38, 12)
	m, _ = sendKey(m, "up")
	rows := strings.Split(ansi.Strip(m.View()), "\n")
	if !strings.Contains(rows[3], "Crickets") || !strings.Contains(rows[3], "›") {
		t.Fatalf("last channel off screen: %v", rows)
	}
	next, _ := m.Update(tea.MouseMsg{X: 4, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	if m.selected != int(dsp.ChanVinyl) {
		t.Fatal("mouse targeted a hidden channel")
	}
	m, _ = sendKey(m, "?")
	for range HelpEntries() {
		m, _ = sendKey(m, "down")
	}
	if !strings.Contains(m.View(), "Day/night cycle") || m.selected != int(dsp.ChanVinyl) {
		t.Fatal("scrolling help must reveal the last group without moving the mixer selection")
	}
}

func TestGalleryAndVolumeMouse(t *testing.T) {
	m, _ := newTestModel(t, false)
	m = sendWindow(m, 112, 26)
	mouse := func(x, y int, action tea.MouseAction) {
		next, _ := m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: action})
		m = next.(Model)
	}
	row := strings.Split(ansi.Strip(m.View()), "\n")[1]
	before, _, ok := strings.Cut(row, "━")
	if !ok {
		t.Fatal("missing volume slider")
	}
	x := lipgloss.Width(before)
	mouse(x, 1, tea.MouseActionPress)
	if m.master != 0 {
		t.Fatal("volume slider missed left edge")
	}
	mouse(x+15, 1, tea.MouseActionMotion)
	mouse(x+15, 1, tea.MouseActionRelease)
	if m.master != 100 || m.mouseDragging {
		t.Fatal("volume drag missed right edge")
	}
	m, _ = sendKey(m, "p")
	m, _ = sendKey(m, "down")
	m, _ = sendKey(m, "right")
	v := ansi.Strip(m.View())
	if m.pickerIdx != 4 || !strings.Contains(v, "› 5 Ocean") || !strings.ContainsAny(v, "▀▄") {
		t.Fatal("missing gallery thumbnails or selection")
	}
	for y, row := range strings.Split(v, "\n") {
		if before, _, ok := strings.Cut(row, "3 Cabin Fire"); ok {
			mouse(lipgloss.Width(before), y-1, tea.MouseActionPress)
			break
		}
	}
	if m.mode != ModeNormal || m.activePreset.Name != "Cabin Fire" {
		t.Fatal("click on thumbnail didn't load the preset")
	}
	m = sendWindow(m, 48, 15)
	m, _ = sendKey(m, "p")
	if m.galleryLayout().cols != 1 || !strings.Contains(m.View(), "Cabin Fire") {
		t.Fatal("missing compact list fallback")
	}
}
