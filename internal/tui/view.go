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
	dsp.ChanBrown:    "≈",
	dsp.ChanPink:     "~",
	dsp.ChanRain:     "⋮",
	dsp.ChanWind:     "»",
	dsp.ChanWaves:    "∿",
	dsp.ChanDrone:    "♪",
	dsp.ChanFire:     "*",
	dsp.ChanThunder:  "↯",
	dsp.ChanVinyl:    "◎",
	dsp.ChanCrickets: "⋆",
}

var sparkBlocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

type layoutGeometry struct {
	wide        bool
	mainMaxH    int
	chCardX     int
	chCardY     int
	chCardW     int
	chCardH     int
	pad         int
	rowStep     int
	sliderX     int
	sliderW     int
	meters      bool
	sceneW      int
	statusCardX int
	statusCardY int
	statusCardW int
	statusCardH int
}

type presetPillSpan struct {
	idx    int
	startX int
	endX   int
}

// Rendering and hit testing share these terminal-cell coordinates. The
// mixer and session always have the same width and share a left edge.
func computeLayout(w, h int, showViz, showAnim bool) layoutGeometry {
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	mainH := max(1, h-2)
	wide := w >= 100
	leftW, sceneW := w, 0
	if wide && showAnim {
		leftW = w * 53 / 100
		sceneW = w - leftW - 1 // one-column gutter
	}

	const beforeSlider = 2 + 10 + 1 + 3 + 1 // cursor, name, mute/solo and spaces
	const afterSlider = 1 + 4               // space and percentage
	innerW := leftW - 4
	meterCols := 0
	if showViz && innerW >= 30 {
		meterCols = 3
	}
	pad, rowStep := 0, 1
	if wide && mainH >= 26 {
		pad = 1
		if mainH >= 35 {
			rowStep = 2
		}
	}
	mixerH := (dsp.NumChannels-1)*rowStep + 3 + 2*pad
	return layoutGeometry{
		wide:        wide,
		mainMaxH:    mainH,
		chCardY:     1,
		chCardW:     leftW,
		chCardH:     mixerH,
		pad:         pad,
		rowStep:     rowStep,
		sliderX:     2 + beforeSlider,
		sliderW:     max(1, innerW-beforeSlider-afterSlider-meterCols),
		meters:      meterCols != 0,
		sceneW:      sceneW,
		statusCardY: 1 + mixerH,
		statusCardW: leftW,
		statusCardH: mainH - mixerH,
	}
}

// channelAt skips the border, padding and any space between rows.
func (l layoutGeometry) channelAt(y int) (int, bool) {
	d := y - l.chCardY - 1 - l.pad
	return d / l.rowStep, d >= 0 && d%l.rowStep == 0 && d/l.rowStep < dsp.NumChannels
}

// View renders the full TUI frame within m.width × m.height.
func (m Model) View() string {
	w := m.width
	h := m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}

	lay := computeLayout(w, h, m.showViz, m.showAnim)
	mainArea := m.renderMain(w, lay)
	outLines := make([]string, h)
	outLines[0] = clampLineWidth(m.renderHeader(w), w)
	for i, ln := range strings.Split(mainArea, "\n") {
		if i >= h-2 {
			break
		}
		outLines[i+1] = clampLineWidth(ln, w)
	}
	outLines[h-1] = clampLineWidth(m.renderFooter(w), w)
	return strings.Join(outLines, "\n")
}

func (m Model) renderMain(w int, lay layoutGeometry) string {
	h := lay.mainMaxH
	picker := m.mode == ModePicker || (m.mode == ModeConfirm && m.confirmKind == confirmDeletePreset)
	// Sheets and input prompts temporarily take precedence over the scene.
	// Keep the help sheet wide enough for both columns of descriptions.
	switch {
	case m.showHelp:
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.renderHelpCard(min(w, 80), h))
	case picker && (lay.sceneW == 0 || m.fullScene):
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.renderPickerCard(min(w, 80), h))
	case m.fullScene && m.mode == ModeNormal:
		return m.renderSceneCard(w, h)
	}

	left := m.renderChannelsCard(lay)
	if lay.statusCardH >= 3 {
		left += "\n" + m.renderStatusCard(lay)
	}
	if lay.sceneW > 0 {
		var right string
		if picker {
			right = m.renderPickerCard(lay.sceneW, h)
		} else {
			right = m.renderSceneCard(lay.sceneW, h)
		}
		return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	}
	if m.showAnim && m.mode == ModeNormal {
		if strip := m.renderSceneCard(w, h-countLines(left)); strip != "" {
			left += "\n" + strip
		}
	}
	return left
}

func (m Model) renderHeader(w int) string {
	brand := m.theme.Brand.Render("♪ hush")
	sep := m.theme.Muted.Render(" · ")
	vol := m.theme.Header.Render(fmt.Sprintf("vol %d%%", m.master))

	var statePill string
	switch {
	case m.slept:
		statePill = m.theme.SleptPill.Render("☾ slept")
	case m.paused:
		statePill = m.theme.PausedPill.Render("⏸ paused")
	default:
		statePill = m.theme.PlayingPill.Render("▶ playing")
	}

	presetName := m.activePreset.Name
	if presetName == "" {
		presetName = "Custom"
	}
	modMark := ""
	if m.modified {
		modMark = "*"
	}

	var timerSegs []string
	if m.timer != nil {
		fs := m.timer.FocusState()
		if fs.Phase == timer.PhaseFocus {
			lbl := fmt.Sprintf("Focus %s", formatClock(fs.Remaining))
			if fs.Paused {
				lbl += " (paused)"
			}
			timerSegs = append(timerSegs, m.theme.TimerFocus.Render(lbl))
		} else if fs.Phase == timer.PhaseBreak {
			lbl := fmt.Sprintf("Break %s", formatClock(fs.Remaining))
			if fs.Paused {
				lbl += " (paused)"
			}
			timerSegs = append(timerSegs, m.theme.TimerBreak.Render(lbl))
		}
		ss := m.timer.SleepState()
		if ss.Active {
			timerSegs = append(timerSegs, m.theme.SleptPill.Render("Sleep "+formatClock(ss.Remaining)))
		}
	}

	buildLine := func(pName string, includeTimers bool) string {
		parts := []string{brand, m.theme.Header.Render(pName + modMark), statePill}
		if includeTimers {
			parts = append(parts, timerSegs...)
		}
		left := strings.Join(parts, sep)
		gap := w - lipgloss.Width(left) - lipgloss.Width(vol)
		if gap >= 2 {
			return left + strings.Repeat(" ", gap) + vol
		}
		return left + sep + vol
	}

	// 1. Try full header with timers.
	if len(timerSegs) > 0 {
		line := buildLine(presetName, true)
		over := lipgloss.Width(line) - w
		if over <= 0 {
			return line
		}
		// The countdown has no second home when the mixer is hidden.
		if available := lipgloss.Width(presetName) - over; m.fullScene && available >= 1 {
			return buildLine(truncateRunesWithEllipsis(presetName, available), true)
		}
	}

	// 2. Move timer segments out of header (they live in status card).
	line := buildLine(presetName, false)
	if lipgloss.Width(line) <= w {
		return line
	}

	// 3. Truncate preset name with ellipsis.
	baseNoName := buildLine("", false)
	availForName := w - lipgloss.Width(baseNoName)
	if availForName >= 2 {
		truncName := truncateRunesWithEllipsis(presetName, availForName)
		line = buildLine(truncName, false)
		if lipgloss.Width(line) <= w {
			return line
		}
	}

	// 4. Last-resort clamp for ultra-narrow terminals.
	return clampLineWidth(line, w)
}

func (m Model) renderChannelsCard(lay layoutGeometry) string {
	innerW := lay.chCardW - 4
	if innerW < 10 {
		innerW = 10
	}

	noSolo := true
	for _, s := range m.soloed {
		if s {
			noSolo = false
			break
		}
	}

	rows := make([]string, dsp.NumChannels)
	for i := 0; i < dsp.NumChannels; i++ {
		ch := dsp.Channel(i)
		selected := i == m.selected

		cursor := "  "
		if selected {
			cursor = m.theme.Cursor.Render("› ")
		}

		sym := channelSymbols[i]
		nameStr := fmt.Sprintf("%-8s", ch.DisplayName())
		if selected {
			nameStr = m.theme.SelectedRow.Render(sym + " " + nameStr)
		} else {
			nameStr = m.theme.NormalRow.Render(sym + " " + nameStr)
		}

		mPill := " "
		if m.muted[i] {
			mPill = m.theme.MutePill.Render("M")
		}
		sPill := " "
		if m.soloed[i] {
			sPill = m.theme.SoloPill.Render("S")
		}
		pills := mPill + " " + sPill

		pctStr := fmt.Sprintf("%3d%%", m.levels[i])
		inaudible := m.muted[i] || (!noSolo && !m.soloed[i]) || m.paused || m.slept
		if inaudible {
			pctStr = m.theme.Muted.Render(pctStr)
		} else {
			pctStr = m.theme.NormalRow.Render(pctStr)
		}

		meterStr := ""
		if lay.meters {
			meterStr = " " + m.renderMiniMeter(m.meters.Channels[i], inaudible)
		}
		slider := m.renderSlider(m.levels[i], lay.sliderW, selected, inaudible)

		row := cursor + nameStr + " " + pills + " " + slider + " " + pctStr + meterStr
		rows[i] = clampLineWidth(row, innerW)
	}

	pad := strings.Repeat("\n", lay.pad)
	content := strings.Join(rows, strings.Repeat("\n", lay.rowStep))
	return m.renderTitledCard("MIXER", lay.chCardW, pad+content+pad)
}

func (m Model) renderSlider(level, sliderW int, selected, inaudible bool) string {
	if sliderW <= 0 {
		return ""
	}
	if level <= 0 {
		if selected {
			if sliderW == 1 {
				return m.theme.Muted.Render("○")
			}
			return m.theme.Muted.Render("○") + m.theme.SliderEmpty.Render(strings.Repeat("─", sliderW-1))
		}
		return m.theme.SliderEmpty.Render(strings.Repeat("─", sliderW))
	}

	fillStyle := m.theme.SliderFill
	thumbStyle := m.theme.SliderThumb
	if inaudible {
		fillStyle = m.theme.Muted
		thumbStyle = m.theme.Muted
	}

	if sliderW == 1 {
		return thumbStyle.Render("●")
	}

	thumbIdx := (level*(sliderW-1) + 50) / 100
	if thumbIdx < 0 {
		thumbIdx = 0
	}
	if thumbIdx >= sliderW {
		thumbIdx = sliderW - 1
	}

	leftFill := ""
	if thumbIdx > 0 {
		leftFill = fillStyle.Render(strings.Repeat("━", thumbIdx))
	}
	rightEmpty := ""
	if rem := sliderW - 1 - thumbIdx; rem > 0 {
		rightEmpty = m.theme.SliderEmpty.Render(strings.Repeat("─", rem))
	}
	return leftFill + thumbStyle.Render("●") + rightEmpty
}

func (m Model) renderSceneCard(outerW, maxH int) string {
	if maxH < 4 || outerW < 20 {
		return ""
	}
	lines := m.renderLofiScene(outerW-4, maxH-2)
	return m.renderTitledCard("", outerW, strings.Join(lines, "\n"))
}

func (m Model) renderTitledCard(title string, outerW int, content string) string {
	if outerW < 4 {
		return clampLineWidth(content, outerW)
	}
	innerW := outerW - 4
	b := m.theme.Border

	// Top border with subtle integrated section label: ╭─ TITLE ───────╮
	var top string
	if title != "" && outerW >= 8 {
		maxTitleW := outerW - 6
		t := truncateRunesWithEllipsis(title, maxTitleW)
		dashes := outerW - 5 - lipgloss.Width(t)
		if dashes < 1 {
			dashes = 1
		}
		top = b.Render("╭─ ") + m.theme.CardTitle.Render(t) + b.Render(" "+strings.Repeat("─", dashes)+"╮")
	} else {
		top = b.Render("╭" + strings.Repeat("─", outerW-2) + "╮")
	}

	rawLines := strings.Split(content, "\n")
	out := make([]string, 0, len(rawLines)+2)
	out = append(out, clampLineWidth(top, outerW))

	side := b.Render("│")
	for _, ln := range rawLines {
		clamped := clampLineWidth(ln, innerW)
		pad := innerW - lipgloss.Width(clamped)
		if pad < 0 {
			pad = 0
		}
		out = append(out, side+" "+clamped+strings.Repeat(" ", pad)+" "+side)
	}

	bottom := b.Render("╰" + strings.Repeat("─", outerW-2) + "╯")
	out = append(out, clampLineWidth(bottom, outerW))
	return strings.Join(out, "\n")
}

func (m Model) renderMiniMeter(rms float32, inaudible bool) string {
	if inaudible || rms <= 0.001 {
		return m.theme.Muted.Render("▁▁")
	}
	norm := math.Sqrt(float64(rms) / 0.30)
	if norm > 1 {
		norm = 1
	}
	if norm < 0 {
		norm = 0
	}
	idx1 := int(math.Round(norm * 8))
	if idx1 < 1 {
		idx1 = 1
	}
	if idx1 > 8 {
		idx1 = 8
	}
	idx2 := int(math.Round(norm * 6.5))
	if idx2 < 1 {
		idx2 = 1
	}
	if idx2 > 8 {
		idx2 = 8
	}
	bars := string([]rune{sparkBlocks[idx1], sparkBlocks[idx2]})
	if norm > 0.75 {
		return m.theme.MeterHigh.Render(bars)
	}
	return m.theme.MeterLow.Render(bars)
}

func (m Model) renderStatusCard(lay layoutGeometry) string {
	innerW := max(10, lay.statusCardW-4)
	maxInnerLines := max(1, lay.statusCardH-2-2*lay.pad)

	var lines []string

	// Save prompt / overwrite confirm replaces or tops the status card cleanly.
	if m.mode == ModeSaveInput || (m.mode == ModeConfirm && m.confirmKind == confirmOverwritePreset) {
		lines = append(lines, m.theme.CardTitle.Render("Save Preset"))
		if m.mode == ModeConfirm && m.confirmKind == confirmOverwritePreset {
			prompt := fmt.Sprintf("Overwrite %q? y/n", m.confirmTarget)
			lines = append(lines, clampLineWidth(m.theme.Accent.Render(prompt), innerW))
		} else {
			inputLine := "Save as: " + string(m.saveInput) + "█"
			lines = append(lines, clampLineWidth(m.theme.SelectedRow.Render(inputLine), innerW))
			if m.saveErr != "" {
				lines = append(lines, clampLineWidth(m.theme.Error.Render(m.saveErr), innerW))
			} else {
				hint := m.theme.Muted.Render("enter save · esc cancel")
				lines = append(lines, clampLineWidth(hint, innerW))
			}
		}
		lines = append(lines, "")
	} else if m.mode == ModeFocusInput {
		lines = append(lines, m.theme.CardTitle.Render("Set Focus Timer"))
		inputLine := "Duration: " + string(m.focusInput) + "█"
		lines = append(lines, clampLineWidth(m.theme.SelectedRow.Render(inputLine), innerW))
		if m.focusErr != "" {
			lines = append(lines, clampLineWidth(m.theme.Error.Render(m.focusErr), innerW))
		} else {
			hint := m.theme.Muted.Render("e.g. 45, 45m, 45/10 · enter set · esc cancel")
			lines = append(lines, clampLineWidth(hint, innerW))
		}
		lines = append(lines, "")
	}

	// 1. Presets line.
	lines = append(lines, clampLineWidth(m.renderPresetsLine(innerW), innerW))

	// 2. Drone key, binaural, warmth (and custom preset indicator if active preset is not built-in).
	lines = append(lines, clampLineWidth(m.renderAudioLine(innerW), innerW))

	// 3. Timer line.
	lines = append(lines, clampLineWidth(m.renderTimerLine(innerW), innerW))

	// 4. Sleep line (if active or slept).
	if m.slept {
		sleepMsg := m.theme.SleptPill.Render("☾ Slept") + m.theme.Muted.Render(" · space to resume")
		lines = append(lines, clampLineWidth(sleepMsg, innerW))
	} else if m.timer != nil {
		ss := m.timer.SleepState()
		if ss.Active {
			lbl := fmt.Sprintf("Sleep: %s left", formatClock(ss.Remaining))
			if ss.Fading {
				lbl = fmt.Sprintf("Sleep: fading %s", formatClock(ss.Remaining))
			}
			lines = append(lines, clampLineWidth(m.theme.SleptPill.Render(lbl), innerW))
		}
	}

	// 5. Inline status message (e.g., copied mix string).
	if m.statusMsg != "" {
		lines = append(lines, clampLineWidth(m.theme.Accent.Render(m.statusMsg), innerW))
	}

	// At 80x24 a single-row history leaves just enough room for a framed
	// sky strip. Never sacrifice a prompt, timer or warning for it.
	if m.showViz && len(lines)+2 <= maxInnerLines {
		compact := !lay.wide && m.showAnim && m.mode == ModeNormal && len(m.warnings) == 0 && maxInnerLines-len(lines) == 5
		lines = append(lines, m.renderSparkline(innerW, compact)...)
	}

	// 7. Warnings (if space permits).
	if len(m.warnings) > 0 && len(lines) < maxInnerLines {
		warn := m.theme.Error.Render("! " + m.warnings[0])
		lines = append(lines, clampLineWidth(warn, innerW))
	}

	pad := strings.Repeat("\n", lay.pad)
	content := strings.Join(lines[:min(len(lines), maxInnerLines)], "\n")
	return m.renderTitledCard("SESSION", lay.statusCardW, pad+content+pad)
}

func (m Model) renderAudioLine(innerW int) string {
	binLabel := "off"
	if m.binaural > 0 {
		if m.binaural == float64(int(m.binaural)) {
			binLabel = fmt.Sprintf("%.0fHz", m.binaural)
		} else {
			binLabel = fmt.Sprintf("%.1fHz", m.binaural)
		}
	}
	warmLabel := "0"
	if m.warmth != 0 {
		warmLabel = fmt.Sprintf("%+d", m.warmth)
	}

	sep := m.theme.Muted.Render(" · ")
	compact := m.theme.Muted.Render("Key: ") + m.theme.Accent.Render(m.droneKey.String()) +
		sep + m.theme.Muted.Render("Bin: ") + m.theme.Accent.Render(binLabel) +
		sep + m.theme.Muted.Render("Warm: ") + m.theme.Accent.Render(warmLabel)

	verbose := m.theme.Muted.Render("Key: ") + m.theme.Accent.Render(m.droneKey.String()) + m.theme.Muted.Render(" (n/N)") +
		sep + m.theme.Muted.Render("Bin: ") + m.theme.Accent.Render(binLabel) + m.theme.Muted.Render(" (B)") +
		sep + m.theme.Muted.Render("Warm: ") + m.theme.Accent.Render(warmLabel) + m.theme.Muted.Render(" (w/W)")

	if !m.activePreset.BuiltIn && m.activePreset.Name != "" {
		mod := ""
		if m.modified {
			mod = "*"
		}
		customTag := m.theme.ActivePreset.Render("★ " + m.activePreset.Name + mod)
		withVerbose := customTag + sep + verbose
		if lipgloss.Width(withVerbose) <= innerW {
			return withVerbose
		}
		withCompact := customTag + sep + compact
		if lipgloss.Width(withCompact) <= innerW {
			return withCompact
		}
	}

	if lipgloss.Width(verbose) <= innerW {
		return verbose
	}
	return compact
}

func (m Model) renderPresetsLine(innerW int) string {
	s, _ := m.presetPillLayout(innerW)
	return s
}

func (m Model) presetPillLayout(innerW int) (string, []presetPillSpan) {
	builtIns := preset.BuiltIns()
	normActive := preset.NormalizeName(m.activePreset.Name)
	mod := ""
	if m.modified {
		mod = "*"
	}

	// In a narrow panel, label the active bank and keep the other
	// shortcuts clickable as numbers.
	secondBank := false
	for _, p := range builtIns[5:] {
		if preset.NormalizeName(p.Name) == normActive {
			secondBank = true
		}
	}
	build := func(mode int) (string, []presetPillSpan) {
		var line strings.Builder
		var spans []presetPillSpan
		x := 0
		for i, p := range builtIns {
			if i != 0 {
				line.WriteString("  ")
				x += 2
			}
			active := preset.NormalizeName(p.Name) == normActive
			num := fmt.Sprintf("%d", i+1)
			var label string
			switch mode {
			case 0: // full names
				label = num + " " + p.Name
			case 1, 2: // short names, then active bank only
				label = num
				if mode == 1 || (i >= 5) == secondBank {
					label += " " + p.ShortName()
				}
			default: // numbers only
				label = num
			}
			if active {
				label = m.theme.ActivePreset.Render(label + mod)
			} else {
				label = m.theme.PresetNum.Render(num) + m.theme.Muted.Render(strings.TrimPrefix(label, num))
			}
			line.WriteString(label)
			end := x + lipgloss.Width(label)
			if x < innerW {
				spans = append(spans, presetPillSpan{idx: i, startX: x, endX: min(end, innerW)})
			}
			x = end
		}
		return line.String(), spans
	}

	for mode := 0; ; mode++ {
		s, spans := build(mode)
		if mode == 3 || lipgloss.Width(s) <= innerW {
			return clampLineWidth(s, innerW), spans
		}
	}
}

func (m Model) renderTimerLine(innerW int) string {
	todayCount := 0
	if m.stats != nil {
		todayCount = m.stats.Today(time.Now()).Cycles
	}
	todayStr := ""
	if todayCount > 0 {
		todayStr = fmt.Sprintf("today: %d", todayCount)
	}

	if m.timer == nil {
		base := "f start 25m focus · g length"
		if todayStr != "" {
			withToday := base + " · " + todayStr
			if lipgloss.Width(withToday) <= innerW {
				return m.theme.Muted.Render(withToday)
			}
		}
		return m.theme.Muted.Render(base)
	}
	fs := m.timer.FocusState()
	if fs.Phase == timer.PhaseStopped {
		mins := int(fs.FocusDuration.Round(time.Minute) / time.Minute)
		var durLabel string
		if mins > 0 && fs.FocusDuration == time.Duration(mins)*time.Minute {
			durLabel = fmt.Sprintf("%dm", mins)
		} else {
			durLabel = fs.FocusDuration.String()
		}
		base := fmt.Sprintf("f start %s focus · g/G length", durLabel)
		if todayStr != "" {
			withToday := base + " · " + todayStr
			if lipgloss.Width(withToday) <= innerW {
				return m.theme.Muted.Render(withToday)
			}
			shortWithToday := fmt.Sprintf("f %s focus · %s", durLabel, todayStr)
			if lipgloss.Width(shortWithToday) <= innerW {
				return m.theme.Muted.Render(shortWithToday)
			}
		}
		return m.theme.Muted.Render(base)
	}

	var text string
	var total time.Duration
	var style lipgloss.Style
	if fs.Phase == timer.PhaseFocus {
		text = fmt.Sprintf("Focus #%d · %s left", fs.Cycle, formatClock(fs.Remaining))
		total = fs.FocusDuration
		style = m.theme.TimerFocus
	} else {
		text = fmt.Sprintf("Break · %s left", formatClock(fs.Remaining))
		total = fs.BreakDuration
		style = m.theme.TimerBreak
	}
	if fs.Paused {
		text += " (paused)"
	}

	styledText := style.Render(text)
	styledToday := ""
	todayWidth := 0
	if todayStr != "" {
		styledToday = m.theme.Muted.Render(" · " + todayStr)
		todayWidth = lipgloss.Width(styledToday)
	}

	barW := innerW - lipgloss.Width(styledText) - 2 - todayWidth
	if barW < 6 || total <= 0 {
		if todayWidth > 0 && lipgloss.Width(styledText)+todayWidth <= innerW {
			return styledText + styledToday
		}
		return styledText
	}
	if barW > 18 {
		barW = 18
	}

	elapsed := total - fs.Remaining
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > total {
		elapsed = total
	}
	frac := float64(elapsed) / float64(total)
	filled := int(math.Round(frac * float64(barW)))
	if filled > barW {
		filled = barW
	}
	bar := m.theme.ProgressFill.Render(strings.Repeat("━", filled)) +
		m.theme.ProgressDim.Render(strings.Repeat("─", barW-filled))

	return styledText + "  " + bar + styledToday
}

func (m Model) renderSparkline(innerW int, compact bool) []string {
	labelTop := m.theme.Muted.Render("Level ")
	labelBot := strings.Repeat(" ", 6)
	cols := innerW - 6
	if cols < 4 {
		labelTop = ""
		labelBot = ""
		cols = innerW
	}
	if cols > maxHistoryCols {
		cols = maxHistoryCols
	}

	// Align history to right edge of sparkline.
	topRunes := make([]rune, cols)
	botRunes := make([]rune, cols)
	offset := cols - len(m.history)
	for x := 0; x < cols; x++ {
		hi := x - offset
		if hi < 0 || hi >= len(m.history) {
			topRunes[x] = ' '
			botRunes[x] = '▁'
			continue
		}
		v := float64(m.history[hi])
		norm := math.Sqrt(v / 0.30)
		if norm < 0 {
			norm = 0
		}
		if norm > 1 {
			norm = 1
		}
		if compact {
			norm *= 0.5
		}
		steps := int(math.Round(norm * 16))
		if steps <= 0 {
			botRunes[x] = '▁'
			topRunes[x] = ' '
		} else if steps <= 8 {
			botRunes[x] = sparkBlocks[steps]
			topRunes[x] = ' '
		} else {
			botRunes[x] = '█'
			topRunes[x] = sparkBlocks[steps-8]
		}
	}

	bottom := m.theme.Sparkline.Render(string(botRunes))
	if compact {
		return []string{labelTop + bottom}
	}
	return []string{labelTop + m.theme.Sparkline.Render(string(topRunes)), labelBot + bottom}
}

func (m Model) renderPickerCard(outerW, maxH int) string {
	innerW := outerW - 4
	if innerW < 12 {
		innerW = 12
	}
	maxInnerLines := maxH - 2
	if maxInnerLines < 3 {
		maxInnerLines = 3
	}

	presets := m.allPresets()
	normActive := preset.NormalizeName(m.activePreset.Name)

	var lines []string

	listCap := maxInnerLines - 1
	if listCap < 1 {
		listCap = 1
	}

	start := 0
	if m.pickerIdx >= listCap {
		start = m.pickerIdx - listCap + 1
	}
	end := start + listCap
	if end > len(presets) {
		end = len(presets)
	}

	for i := start; i < end; i++ {
		p := presets[i]
		cursor := "  "
		if i == m.pickerIdx {
			cursor = m.theme.Cursor.Render("› ")
		}
		tag := "★"
		if p.BuiltIn {
			tag = fmt.Sprintf("%d", i+1)
		}
		activeMark := ""
		if preset.NormalizeName(p.Name) == normActive {
			if m.modified {
				activeMark = " *"
			} else {
				activeMark = " ●"
			}
		}
		keyTag := ""
		if p.Key != "" {
			keyTag = " [" + p.Key + "]"
		}
		rowText := fmt.Sprintf("%s %s%s%s", tag, p.Name, keyTag, activeMark)
		var styled string
		if i == m.pickerIdx {
			styled = cursor + m.theme.SelectedRow.Render(rowText)
		} else if preset.NormalizeName(p.Name) == normActive {
			styled = cursor + m.theme.ActivePreset.Render(rowText)
		} else {
			styled = cursor + m.theme.NormalRow.Render(rowText)
		}
		lines = append(lines, clampLineWidth(styled, innerW))
	}

	var bottom string
	switch {
	case m.mode == ModeConfirm && m.confirmKind == confirmDeletePreset:
		bottom = m.theme.Error.Render(fmt.Sprintf("Delete %q? y/n", m.confirmTarget))
	case m.pickerErr != "":
		bottom = m.theme.Error.Render(m.pickerErr)
	default:
		bottom = m.theme.Muted.Render("enter load · d delete custom · esc close")
	}
	lines = append(lines, clampLineWidth(bottom, innerW))

	return m.renderTitledCard("PRESETS", outerW, strings.Join(lines, "\n"))
}

func (m Model) renderHelpCard(outerW, maxH int) string {
	innerW := outerW - 4
	if innerW < 20 {
		innerW = 20
	}
	maxInnerLines := maxH - 2
	if maxInnerLines < 3 {
		maxInnerLines = 3
	}

	entries := HelpEntries()
	grouped := make(map[string][]HelpEntry)
	for _, e := range entries {
		grouped[e.Group] = append(grouped[e.Group], e)
	}

	leftGroups := []string{"Mixer", "Presets"}
	rightGroups := []string{"Timers & Audio", "View & App"}

	colGap := 2
	colW := (innerW - colGap) / 2
	if colW < 14 {
		colW = 14
	}

	buildCol := func(groups []string) []string {
		var col []string
		for gi, g := range groups {
			if gi > 0 {
				col = append(col, "")
			}
			col = append(col, clampLineWidth(m.theme.HelpHeader.Render(g), colW))
			for _, e := range grouped[g] {
				keyPart := fmt.Sprintf("%-6s", e.Key)
				line := m.theme.HelpKey.Render(keyPart) + " " + m.theme.HelpDesc.Render(e.Desc)
				col = append(col, clampLineWidth(line, colW))
			}
		}
		return col
	}

	leftCol := buildCol(leftGroups)
	rightCol := buildCol(rightGroups)

	numRows := len(leftCol)
	if len(rightCol) > numRows {
		numRows = len(rightCol)
	}

	lines := make([]string, 0, numRows)

	for r := 0; r < numRows && len(lines) < maxInnerLines; r++ {
		var l, rStr string
		if r < len(leftCol) {
			l = leftCol[r]
		}
		if r < len(rightCol) {
			rStr = rightCol[r]
		}
		pad := colW - lipgloss.Width(l)
		if pad < 0 {
			pad = 0
		}
		row := l + strings.Repeat(" ", pad+colGap) + rStr
		lines = append(lines, clampLineWidth(row, innerW))
	}

	return m.renderTitledCard("SHORTCUTS · ? or esc to close", outerW, strings.Join(lines, "\n"))
}

func (m Model) renderFooter(w int) string {
	if m.fullScene && m.mode == ModeNormal && !m.showHelp {
		return renderFooterLine([]FooterItem{
			{Label: "tab mixer", Always: true},
			{Label: "space pause", Priority: 3},
			{Label: "-+ volume", Priority: 2},
			{Label: "1-9 preset", Priority: 1},
			{Label: "f/F focus", Priority: 4},
			{Label: "? help", Always: true},
			{Label: "q quit", Always: true},
		}, w, m.theme.Footer)
	}
	return renderFooterLine(FooterItems(), w, m.theme.Footer)
}

// renderFooterLine builds the single-line footer from binding items, dropping
// lower-priority non-always items until the rendered width fits w.
func renderFooterLine(items []FooterItem, w int, style lipgloss.Style) string {
	active := make([]bool, len(items))
	for i := range active {
		active[i] = true
	}

	joinActive := func() string {
		var labels []string
		for i, it := range items {
			if active[i] {
				labels = append(labels, it.Label)
			}
		}
		return strings.Join(labels, "  ")
	}

	for {
		line := joinActive()
		if lipgloss.Width(line) <= w {
			return style.Render(line)
		}
		dropIdx := -1
		for i, it := range items {
			if !active[i] || it.Always {
				continue
			}
			if dropIdx == -1 || it.Priority < items[dropIdx].Priority ||
				(it.Priority == items[dropIdx].Priority && it.Order > items[dropIdx].Order) {
				dropIdx = i
			}
		}
		if dropIdx == -1 {
			return style.Render(clampLineWidth(line, w))
		}
		active[dropIdx] = false
	}
}

func formatClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int(d.Round(time.Second) / time.Second)
	hours := totalSec / 3600
	mins := (totalSec % 3600) / 60
	secs := totalSec % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, mins, secs)
	}
	return fmt.Sprintf("%02d:%02d", mins, secs)
}

func truncateRunesWithEllipsis(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	return ansi.Truncate(s, maxWidth-1, "…")
}

func clampLineWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	return ansi.Truncate(s, maxWidth, "")
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}
