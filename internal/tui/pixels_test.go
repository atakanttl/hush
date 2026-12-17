package tui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"hush/internal/preset"
)

func TestPresetArt(t *testing.T) {
	defer lipgloss.SetColorProfile(lipgloss.ColorProfile())
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Setenv("NO_COLOR", "")
	seen := make(map[string]string)
	m, _ := newTestModel(t, false)
	for i, pr := range preset.BuiltIns() {
		m, _ = sendKey(m, strconv.Itoa(i+1))
		if presetArt[pr.Name] == nil || m.activePreset.Name != pr.Name {
			t.Fatalf("missing art for %s", pr.Name)
		}
		m.handleTick(m.now.Add(presetRamp))
		m.animFrame = 0
		initial := strings.Join(m.renderLofiScene(52, 26), "\n")
		if other, ok := seen[initial]; ok {
			t.Fatalf("same art on %s and %s", other, pr.Name)
		}
		seen[initial] = pr.Name
		if !strings.Contains(initial, "\x1b[") {
			t.Fatalf("missing color on %s", pr.Name)
		}
		moving := false
		for _, tick := range []int{3, 12, 37, 100} {
			m.animFrame = tick
			if strings.Join(m.renderLofiScene(52, 26), "\n") != initial {
				moving = true
				break
			}
		}
		if !moving {
			t.Errorf("no animation on %s", pr.Name)
		}
		for _, size := range [][2]int{{32, 12}, {40, 18}, {52, 26}, {76, 20}, {116, 26}, {160, 44}} {
			w, h := size[0], size[1]
			for _, profile := range []termenv.Profile{termenv.Ascii, termenv.ANSI256, termenv.TrueColor} {
				lipgloss.SetColorProfile(profile)
				rows := m.renderLofiScene(w, h)
				if len(rows) != h {
					t.Fatalf("%s height %d != %d", pr.Name, len(rows), h)
				}
				for _, row := range rows {
					if lipgloss.Width(row) != w || (profile == termenv.Ascii && strings.Contains(row, "\x1b")) {
						t.Fatalf("bad row for %s %dx%d: %q", pr.Name, w, h, row)
					}
				}
			}
		}
	}
}
