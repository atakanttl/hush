package tui

import (
	"time"

	"github.com/charmbracelet/lipgloss"

	"hush/internal/dsp"
	"hush/internal/preset"
	"hush/internal/timer"
)

// Keep the outgoing mix, not a terminal-sized screenshot: a resize or Tab
// during a fade should redraw both landscapes at the new dimensions.
type sceneFade struct {
	started time.Time
	name    string
	levels  [dsp.NumChannels]int
	accent  lipgloss.Color
}

func (m *Model) changeScene(next preset.Preset) {
	if next.Name != m.activePreset.Name {
		m.fade = sceneFade{
			started: m.now, name: m.activePreset.Name, accent: m.sceneAccent(),
			levels: preset.EffectiveLevels(m.levels, m.muted, m.soloed),
		}
	}
	m.activePreset = next
}

func (m Model) fadeProgress() float64 {
	if m.fade.started.IsZero() {
		return 1
	}
	t := min(1.0, max(0.0, float64(m.now.Sub(m.fade.started))/float64(presetRamp)))
	return t * t * (3 - 2*t)
}

// Each landscape has a bright ink for dark terminals and a darker one for
// paper/mist. Only the interactive details use it, not the whole interface.
var presetInks = map[string][2]lipgloss.Color{
	"Deep Work": {"#a0baff", "#3459ac"}, "Rainy Night": {"#75d9ea", "#0f6783"},
	"Cabin Fire": {"#ffce67", "#92470b"}, "Midnight Drone": {"#d2aaff", "#773cad"},
	"Ocean": {"#74d8cf", "#006c6c"}, "Stormwatch": {"#bfb6fa", "#534494"},
	"Porch Light": {"#c3df86", "#426628"}, "Side B": {"#ff996d", "#9c3d17"},
	"Last Ferry": {"#ffb899", "#923f38"},
}

func (m Model) sceneAccent() lipgloss.Color {
	color := lipgloss.Color(themePalettes[m.themeIdx].accent)
	if pair, ok := presetInks[m.activePreset.Name]; ok && m.activePreset.BuiltIn {
		color = pair[0]
		if !m.theme.Dark {
			color = pair[1]
		}
	}
	return blend(m.fade.accent, color, m.fadeProgress())
}

func (m Model) accentTheme() Theme {
	th := m.theme
	if th.scene.rock == "" {
		return th
	}
	ink := m.sceneAccent()
	th.Accent = th.Accent.Foreground(ink)
	th.SelectedRow = th.SelectedRow.Foreground(ink)
	th.ActivePreset = th.ActivePreset.Foreground(ink).Reverse(true)
	th.SliderFill = th.SliderFill.Foreground(lipgloss.Color(themePalettes[m.themeIdx].highlight))
	th.SliderThumb = th.SliderFill
	return th
}

// Local wall time only. Twilight is a continuous two-hour ramp at either
// end of the day, with a golden horizon halfway through each ramp.
func (m Model) light() (day, warm float64) {
	if m.dayNight {
		h := float64(m.now.Hour()) + float64(m.now.Minute())/60
		day = min(1.0, max(0.0, min(h-5, 20-h)/2))
		warm = 4 * day * (1 - day)
	}
	if m.timer != nil && m.timer.FocusState().Phase == timer.PhaseBreak {
		warm = max(warm, .85)
	}
	return day, warm
}

func (m Model) scenePalette() [16]string {
	pal := pixelPalette(m.theme.Name)
	day, warm := m.light()
	if day == 0 && warm == 0 {
		return pal
	}
	for i, target := range [...]lipgloss.Color{"#4f9fd0", "#87cbe0", "#fbe3ac", "#adcddd", "#17223a", "#354464", "#5b7391", "#d4eaf5", "#fff6d9", "#277c98"} {
		pal[i] = string(blend(lipgloss.Color(pal[i]), target, day*.9))
	}
	for i, target := range [...]lipgloss.Color{"#45345d", "#885476", "#ffb074", "#be7b83"} {
		pal[i] = string(blend(lipgloss.Color(pal[i]), target, warm))
	}
	return pal
}
