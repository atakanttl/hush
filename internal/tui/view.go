package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"hush/internal/dsp"
	"hush/internal/preset"
	"hush/internal/timer"
)

var channelSymbols = [dsp.NumChannels]string{
	dsp.ChanBrown: "≈", dsp.ChanPink: "~", dsp.ChanRain: "⋮", dsp.ChanWind: "»",
	dsp.ChanWaves: "∿", dsp.ChanDrone: "♪", dsp.ChanFire: "*", dsp.ChanThunder: "↯",
	dsp.ChanVinyl: "◎", dsp.ChanCrickets: "⋆",
}

var sparkBlocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// Absolute cell coordinates shared by the renderer and mouse hit testing.
type layoutGeometry struct {
	chCardX, chCardY, chCardW, chCardH int
	pad, rowStep, sliderX, sliderW     int
	meters                             bool
	sceneW, sceneH                     int
	headerY, volumeX, volumeW          int
	presetY, footerY                   int
}

type presetPillSpan struct{ idx, startX, endX int }

func computeLayout(w, h int, showViz, showAnim bool) layoutGeometry {
	l := layoutGeometry{chCardX: 2, chCardW: w - 4, chCardY: 2, rowStep: 1, presetY: h - 3, footerY: h - 1}
	if h >= 23 {
		l.headerY, l.chCardY, l.presetY, l.footerY = 1, 4, h-5, h-2
	} else if h < 17 {
		l.chCardY, l.presetY = 1, h-2
	}
	if w >= 100 {
		l.volumeW, l.volumeX = 16, w-24
		if h >= 24 {
			l.pad = 1
		}
	}
	if h >= 35 {
		l.rowStep = 2
	}
	l.chCardH = 2 + l.pad + (dsp.NumChannels-1)*l.rowStep
	l.sceneH = l.presetY - l.chCardY - 2
	if showAnim && w >= 80 && l.sceneH >= 12 {
		l.sceneW = min(w*52/100, w-43)
		l.chCardX = l.sceneW + 6
		l.chCardW = w - 2 - l.chCardX
	}
	l.meters = showViz && l.chCardW >= 32
	l.sliderX, l.sliderW = l.chCardX+14, l.chCardW-19 // name + mute/solo, then space + percentage
	if l.meters {
		l.sliderW -= 3
	}
	l.sliderW = max(0, l.sliderW)
	return l
}

// Short terminals page by channel so keyboard selection is never offscreen.
// Keep the page fixed when clicking another row on it.
func (l layoutGeometry) firstChannel(selected int) int {
	rows := max(1, (l.presetY-l.chCardY-2-l.pad)/l.rowStep+1)
	return selected / rows * rows
}

func (l layoutGeometry) channelAt(y, selected int) (int, bool) {
	d := y - l.chCardY - 1 - l.pad
	i := l.firstChannel(selected) + d/l.rowStep
	return i, d >= 0 && y < l.presetY && d%l.rowStep == 0 && i < dsp.NumChannels
}

// View renders exactly one terminal frame. Prompts take precedence over both
// the mixer and the immersive scene, without changing the underlying view.
func (m Model) View() string {
	w, h := m.width, m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	m.theme = m.accentTheme()
	var lines []string
	switch {
	case m.showHelp:
		lines = m.helpView(w, h)
	case m.mode == ModePicker || (m.mode == ModeConfirm && m.confirmKind == confirmDeletePreset):
		lines = m.galleryView(w, h)
	case m.mode != ModeNormal:
		lines = m.promptView(w, h)
	case m.fullScene:
		lines = m.focusView(w, h)
	default:
		lines = m.mixerView(w, h)
	}
	out := make([]string, h)
	for y := range out {
		if y < len(lines) {
			out[y] = clampLineWidth(lines[y], w)
		}
	}
	// Give Bubble Tea a full-width frame even when every line has margins.
	out[0] += strings.Repeat(" ", max(0, w-lipgloss.Width(out[0])))
	return strings.Join(out, "\n")
}

func (m Model) mixerView(w, h int) []string {
	l := computeLayout(w, h, m.showViz, m.showAnim)
	lines := make([]string, h)
	put := func(y int, text string) {
		if y >= 0 && y < h {
			lines[y] = "  " + text
		}
	}
	rule := m.theme.Border.Render(strings.Repeat("─", max(0, w-4)))
	put(l.headerY, m.header(w-4, l.volumeW))
	if l.chCardY > l.headerY+1 {
		put(l.headerY+1, rule)
	}
	if l.sceneW > 0 {
		for i, row := range m.renderLofiScene(l.sceneW, l.sceneH) {
			put(l.chCardY+i, row)
		}
	}
	panel := func(y int, text string) {
		if y < 0 || y >= h {
			return
		}
		lines[y] += strings.Repeat(" ", max(0, l.chCardX-lipgloss.Width(lines[y]))) + clampLineWidth(text, l.chCardW)
	}
	active := 0
	for _, level := range preset.EffectiveLevels(m.levels, m.muted, m.soloed) {
		if level > 0 {
			active++
		}
	}
	count := fmt.Sprintf("%d active", active)
	title := m.theme.Header.Bold(true).Render("MIXER") + m.theme.Border.Render("  "+strings.Repeat("─", max(0, l.chCardW-len(count)-9))+"  ") + m.theme.Muted.Render(count)
	panel(l.chCardY, title)
	anySolo := false
	for _, solo := range m.soloed {
		anySolo = anySolo || solo
	}
	first := l.firstChannel(m.selected)
	for i := first; i < len(m.levels); i++ {
		y := l.chCardY + 1 + l.pad + (i-first)*l.rowStep
		if y >= l.presetY {
			break
		}
		panel(y, m.channelRow(i, l, anySolo))
	}
	end := l.chCardY + l.chCardH
	room := l.presetY - 1 - end
	if room > 0 {
		panel(end+min(1, room-1), m.audioLine(l.chCardW))
		if room >= 3 {
			panel(end+2, m.timerLine(l.chCardW))
		}
	}
	if l.sceneW == 0 && m.showAnim && room >= 8 {
		for i, row := range m.renderLofiScene(w-4, room-6) {
			put(end+5+i, row)
		}
	}
	if end < l.presetY {
		put(l.presetY-1, rule)
	}
	pills, _ := m.presetPillLayout(w - 4)
	put(l.presetY, pills)
	if l.presetY+1 < l.footerY {
		put(l.presetY+1, rule)
	}
	put(l.footerY, m.controls(w-4, false))
	if msg := m.notice(); msg != "" {
		put(l.footerY, msg)
	}
	return lines
}

func (m Model) presetName() string {
	name := m.activePreset.Name
	if name == "" {
		name = "Custom"
	}
	if m.modified {
		name += "*"
	}
	return name
}

func (m Model) playbackState() string {
	switch {
	case m.slept:
		return m.theme.SleptPill.Render("☾ slept")
	case m.paused:
		return m.theme.PausedPill.Render("⏸ paused")
	default:
		return m.theme.PlayingPill.Render("▶ playing")
	}
}

func (m Model) header(w, volumeW int) string {
	brand := m.theme.Accent.Render("▂▅▇▅▂") + m.theme.Header.Bold(true).Render(" hush") + m.theme.Muted.Render("  /  ")
	if w < 65 {
		brand = m.theme.Brand.Render("♪ hush  ")
	}
	state := m.playbackState()
	vol := m.theme.Header.Render(fmt.Sprintf("%3d%%", m.master))
	if volumeW > 0 {
		vol = m.theme.Muted.Render("volume  ") + m.slider(m.master, volumeW, true, false) + "  " + vol
	}
	if m.timer != nil {
		if fs := m.timer.FocusState(); fs.Phase != timer.PhaseStopped {
			state += "  " + m.phaseLabel(fs)
		}
		if ss := m.timer.SleepState(); ss.Active {
			state += "  " + m.theme.SleptPill.Render("Sleep "+formatClock(ss.Remaining))
		}
	}
	room := w - lipgloss.Width(brand+state+vol) - 6
	if room < 4 {
		brand = ""
		room = w - lipgloss.Width(state+vol) - 6
	}
	if room < 1 {
		if m.timer != nil {
			if fs := m.timer.FocusState(); fs.Phase != timer.PhaseStopped {
				return m.phaseLabel(fs)
			}
		}
		return state
	}
	left := brand + m.theme.Header.Bold(true).Render(truncateRunesWithEllipsis(m.presetName(), room)) + "    " + state
	return left + strings.Repeat(" ", max(1, w-lipgloss.Width(left+vol))) + vol
}

func (m Model) channelRow(i int, l layoutGeometry, anySolo bool) string {
	selected := i == m.selected
	quiet := m.muted[i] || (anySolo && !m.soloed[i]) || m.paused || m.slept
	style := m.theme.NormalRow
	if quiet || m.levels[i] == 0 {
		style = m.theme.Muted
	}
	cursor := "  "
	if selected {
		style = m.theme.SelectedRow
		cursor = "› "
		// Apply the highlight to each span, including gaps. The model is a
		// value receiver so these changes stay local to the selected row.
		if m.theme.scene.rock != "" {
			bg := m.theme.SliderEmpty.GetForeground()
			style = style.Background(bg)
			m.theme.SliderEmpty = m.theme.Border.Background(bg)
			m.theme.Accent = m.theme.Accent.Background(bg)
			m.theme.Muted = m.theme.Muted.Background(bg)
			m.theme.MutePill = m.theme.MutePill.Background(bg)
			m.theme.SoloPill = m.theme.SoloPill.Background(bg)
			m.theme.MeterLow = m.theme.MeterLow.Background(bg)
			m.theme.MeterHigh = m.theme.MeterHigh.Background(bg)
		}
	}
	name := fmt.Sprintf("%s%s %-8s", cursor, channelSymbols[i], dsp.Channel(i).DisplayName())
	mute, solo := style.Render(" "), style.Render(" ")
	if m.muted[i] {
		mute = m.theme.MutePill.Render("M")
	}
	if m.soloed[i] {
		solo = m.theme.SoloPill.Render("S")
	}
	row := style.Render(name) + mute + solo + m.slider(m.levels[i], l.sliderW, selected, quiet) + style.Render(fmt.Sprintf(" %3d%%", m.levels[i]))
	if l.meters {
		meter := style.Render("  ")
		if rms := m.meters.Channels[i]; !quiet && m.levels[i] > 0 && rms > .001 {
			v := math.Sqrt(float64(rms) / .30)
			s := m.theme.MeterLow
			if v > .75 {
				s = m.theme.MeterHigh
			}
			meter = s.Render(string([]rune{sparkBlock(v), sparkBlock(.8 * v)}))
		}
		row += style.Render(" ") + meter
	}
	return row
}

func (m Model) slider(level, w int, selected, quiet bool) string {
	if w <= 0 {
		return ""
	}
	fill, thumb := m.theme.SliderFill, m.theme.SliderThumb
	if selected {
		fill, thumb = m.theme.Accent, m.theme.Accent
	}
	if quiet {
		fill, thumb = m.theme.Muted, m.theme.Muted
	}
	idx := (level*(w-1) + 50) / 100
	if level == 0 {
		if selected {
			return thumb.Render("○") + m.theme.SliderEmpty.Render(strings.Repeat("─", w-1))
		}
		return m.theme.SliderEmpty.Render(strings.Repeat("─", w))
	}
	return fill.Render(strings.Repeat("━", idx)) + thumb.Render("●") + m.theme.SliderEmpty.Render(strings.Repeat("─", w-idx-1))
}

func sparkBlock(v float64) rune { return sparkBlocks[clampInt(int(math.Round(v*8)), 1, 8)] }

func (m Model) historyLine(w int) string {
	n := min(len(m.history), max(0, w))
	var b strings.Builder
	for _, v := range m.history[len(m.history)-n:] {
		b.WriteRune(sparkBlock(math.Sqrt(float64(v) / .30)))
	}
	return m.theme.Sparkline.Render(b.String())
}

func (m Model) audioLine(w int) string {
	bin := "off"
	if m.binaural > 0 {
		bin = fmt.Sprintf("%gHz", m.binaural)
	}
	label := func(key, value string) string { return m.theme.Muted.Render(key+" ") + m.theme.NormalRow.Render(value) }
	s := label("Key", m.droneKey.String()) + "   " + label("Binaural", bin) + "   " + label("Warmth", fmt.Sprint(m.warmth))
	if extra := w - lipgloss.Width(s); m.showViz && extra >= 7 {
		s += "   " + m.historyLine(extra-3)
	}
	return s
}

func (m Model) timerLine(w int) string {
	if m.timer == nil {
		return ""
	}
	fs := m.timer.FocusState()
	text := fmt.Sprintf("%s focus · %s break", formatCompactDur(fs.FocusDuration), formatCompactDur(fs.BreakDuration))
	if fs.Phase != timer.PhaseStopped {
		text = fmt.Sprintf("%s #%d · %s left", fs.Phase, fs.Cycle, formatClock(fs.Remaining))
	}
	if m.stats != nil {
		if n := m.stats.Today(time.Now()).Cycles; n > 0 {
			today := fmt.Sprintf("today: %d", n)
			if lipgloss.Width(text)+len(today)+3 > w {
				text = "focus"
			}
			text += " · " + today
		}
	}
	return m.theme.Muted.Render(text)
}

func (m Model) notice() string {
	if m.statusMsg != "" {
		return m.theme.Accent.Render(m.statusMsg)
	}
	if len(m.warnings) > 0 {
		return m.theme.Error.Render("! " + m.warnings[0])
	}
	return ""
}

func (m Model) presetPillLayout(w int) (string, []presetPillSpan) {
	presets := preset.BuiltIns()
	var names []string
	width := 0
	for i, p := range presets {
		s := fmt.Sprintf("%d %s", i+1, p.ShortName())
		if m.modified && m.activePreset.Name == p.Name {
			s += "*"
		}
		names = append(names, s)
		width += lipgloss.Width(s)
	}
	if width+len(names)-1 > w {
		width = 0
		for i, p := range presets {
			if p.Name != m.activePreset.Name || w < 40 {
				names[i] = fmt.Sprint(i + 1)
			}
			width += lipgloss.Width(names[i])
		}
	}
	var b strings.Builder
	var spans []presetPillSpan
	x := 0
	for i, s := range names {
		if i > 0 {
			gap := max(1, (w-width)*i/(len(names)-1)-(w-width)*(i-1)/(len(names)-1))
			b.WriteString(strings.Repeat(" ", gap))
			x += gap
		}
		if x >= w {
			break
		}
		end := x + lipgloss.Width(s)
		spans = append(spans, presetPillSpan{i, x, min(w, end)})
		if presets[i].Name == m.activePreset.Name {
			b.WriteString(m.theme.ActivePreset.Render(s))
		} else {
			b.WriteString(m.theme.PresetNum.Render(s[:1]) + m.theme.Muted.Render(s[1:]))
		}
		x = end
	}
	return clampLineWidth(b.String(), w), spans
}

func (m Model) controls(w int, full bool) string {
	var items []FooterItem
	for _, it := range FooterItems() {
		key, _, _ := strings.Cut(it.Label, " ")
		if full {
			switch key {
			case "tab":
				it.Label = "tab mixer"
				it.Always = true
			case "space", "f", "G", "?", "q", "1-9":
			default:
				continue
			}
		} else if key == "1-9" || key == "t" || key == "m" {
			continue
		}
		if key == "space" {
			if m.paused || m.slept {
				it.Label = "space resume"
			}
			if full && m.timer.FocusState().Phase != timer.PhaseStopped {
				it.Label += " audio"
			}
		}
		if key == "f" && m.timer != nil {
			fs := m.timer.FocusState()
			if fs.Phase == timer.PhaseStopped {
				it.Label += " " + formatCompactDur(fs.FocusDuration)
			} else {
				it.Label = "f pause"
				if fs.Paused {
					it.Label = "f resume"
				}
				items = append(items, it)
				it.Label = "F stop"
				it.Priority = 65
			}
		}
		items = append(items, it)
	}
	plain := renderFooterLine(items, w, lipgloss.NewStyle())
	parts := strings.Split(plain, "  ")
	gap := max(2, min(6, 2+(w-lipgloss.Width(plain))/max(1, len(parts)-1)))
	for i, part := range parts {
		k, desc, _ := strings.Cut(part, " ")
		parts[i] = m.theme.Accent.Render(k) + m.theme.Footer.Render(" "+desc)
	}
	return strings.Join(parts, strings.Repeat(" ", gap))
}

func renderFooterLine(items []FooterItem, w int, style lipgloss.Style) string {
	items = append([]FooterItem(nil), items...)
	for {
		var labels []string
		drop := -1
		for i, it := range items {
			labels = append(labels, it.Label)
			if !it.Always && (drop < 0 || it.Priority < items[drop].Priority || it.Priority == items[drop].Priority && it.Order > items[drop].Order) {
				drop = i
			}
		}
		line := strings.Join(labels, "  ")
		if drop < 0 || lipgloss.Width(line) <= w {
			return style.Render(clampLineWidth(line, w))
		}
		items = append(items[:drop], items[drop+1:]...)
	}
}

func formatClock(d time.Duration) string {
	sec := max(0, int(d.Round(time.Second)/time.Second))
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func truncateRunesWithEllipsis(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

func clampLineWidth(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "")
}
