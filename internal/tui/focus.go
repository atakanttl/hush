package tui

import (
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"hush/internal/timer"
)

const controlsTimeout = 3 * time.Second

// Six square pixels high, packed into three ordinary terminal rows. A colon
// takes one column; long sessions get the same unambiguous H:MM:SS format.
var clockGlyphs = map[rune][3]string{
	'0': {"█▀█", "█ █", "█▄█"}, '1': {"▀█ ", " █ ", "▄█▄"},
	'2': {"▀▀█", "█▀▀", "█▄▄"}, '3': {"▀▀█", " ▀█", "▄▄█"},
	'4': {"█ █", "▀▀█", "  █"}, '5': {"█▀▀", "▀▀█", "▄▄█"},
	'6': {"█▀▀", "█▀█", "█▄█"}, '7': {"▀▀█", "  █", "  █"},
	'8': {"█▀█", "█▀█", "█▄█"}, '9': {"█▀█", "▀▀█", "▄▄█"},
	':': {"▄", " ", "▀"},
}

func clockRows(text string) [3]string {
	var rows [3]string
	for i, digit := range text {
		for y, row := range clockGlyphs[digit] {
			if i > 0 {
				rows[y] += " "
			}
			rows[y] += row
		}
	}
	return rows
}

func (m Model) phaseLabel(fs timer.FocusState) string {
	style, name := m.theme.TimerFocus, "Focus"
	if fs.Phase == timer.PhaseBreak {
		style, name = m.theme.TimerBreak, "Break"
	}
	label := name + " " + formatClock(fs.Remaining)
	if fs.Paused {
		label += " (paused)"
	}
	return style.Render(label)
}

func largeClock(w, h int, fs timer.FocusState) bool {
	return w >= 54 && h >= 18 && fs.Phase != timer.PhaseStopped
}

func clockLayout(w int, fs timer.FocusState) (digits [3]string, left, right int) {
	digits = clockRows(formatClock(fs.Remaining))
	space := w - lipgloss.Width(digits[0])
	return digits, space / 2, space - space/2
}

func (m Model) clockAt(x, y int) bool {
	fs := m.timer.FocusState()
	if !largeClock(m.width, m.height, fs) || y < 1 || y > 3 {
		return false
	}
	_, left, right := clockLayout(m.width, fs)
	return x >= left && x < m.width-right
}

func (m Model) focusView(w, h int) []string {
	fs := m.timer.FocusState()
	ss := m.timer.SleepState()
	running := fs.Phase != timer.PhaseStopped
	// Only the untimed, scenery-only view hides its controls on idle.
	visible := running || m.now.Sub(m.interaction) < controlsTimeout
	var lines []string
	if largeClock(w, h, fs) {
		lines = m.clockHeader(w, fs)
	} else if running {
		lines = append(lines, m.header(w, 0))
	}
	// Replace the last row with hints rather than resizing the landscape
	// each time the controls reappear.
	artH := h - len(lines)
	if running {
		artH--
	}
	lines = append(lines, m.renderLofiScene(w, artH)...)
	if !running && (visible || ss.Active || m.paused || m.slept) {
		lines[0] = m.header(w, 0)
	}
	if running {
		total := fs.FocusDuration
		if fs.Phase == timer.PhaseBreak {
			total = fs.BreakDuration
		}
		progress := 1 - float64(fs.Remaining)/float64(max(1, total))
		pos := clampInt(int(progress*float64(w)), 0, w-1)
		lines = append(lines, m.theme.Accent.Render(strings.Repeat("━", pos)+"●")+m.theme.ProgressDim.Render(strings.Repeat("─", w-pos-1)))
	}
	y := len(lines) - 1
	if running {
		y-- // Keep the progress bar below the controls.
	}
	if visible && y > 0 {
		lines[y] = lipgloss.PlaceHorizontal(w, lipgloss.Center, m.controls(w, true))
	}
	if running {
		y-- // Status messages must not obscure the timer shortcuts.
	}
	if note := m.notice(); note != "" && y > 0 {
		lines[y] = lipgloss.PlaceHorizontal(w, lipgloss.Center, note)
	}
	return lines
}

func (m Model) clockHeader(w int, fs timer.FocusState) []string {
	pal := m.scenePalette()
	phase, next := "FOCUS", formatCompactDur(fs.BreakDuration)+" break"
	if fs.Phase == timer.PhaseBreak {
		phase, next = "BREAK", formatCompactDur(fs.FocusDuration)+" focus"
	}
	if fs.Paused {
		phase += " paused"
	}
	if ss := m.timer.SleepState(); ss.Active {
		next = "Sleep " + formatClock(ss.Remaining)
	}
	if m.paused {
		next = "audio paused"
	}
	if m.slept {
		next = "☾ slept"
	}
	text := lipgloss.NewStyle()
	ink, label, info := text, text, text
	if m.theme.scene.rock != "" && lipgloss.ColorProfile() <= termenv.ANSI256 {
		text = text.Background(lipgloss.Color(pal[pxSky]))
		ink = text.Foreground(lipgloss.Color(pal[pxSnow]))
		label = text.Foreground(lipgloss.Color(pal[pxMint])).Bold(true)
		info = text.Foreground(lipgloss.Color(pal[pxSilver]))
		if day, warm := m.light(); day > .7 && warm < .55 {
			ink = text.Foreground(lipgloss.Color("#10152c"))
			label, info = ink.Bold(true), ink
		}
	}
	digits, left, right := clockLayout(w, fs)
	blank := text.Render(strings.Repeat(" ", w))
	rows := []string{blank, "", "", "", blank}
	for i, row := range digits {
		a, b := strings.Repeat(" ", left), strings.Repeat(" ", right)
		if i == 1 {
			name := phase
			if left > len(phase)+10 {
				name += " · " + m.presetName()
			}
			a = lipgloss.PlaceHorizontal(left, lipgloss.Left, "  "+truncateRunesWithEllipsis(name, left-4))
			b = lipgloss.PlaceHorizontal(right, lipgloss.Right, truncateRunesWithEllipsis(next, right-4)+"  ")
		}
		rows[i+1] = label.Render(a) + ink.Render(row) + info.Render(b)
	}
	return rows
}
