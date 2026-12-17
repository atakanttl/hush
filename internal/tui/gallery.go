package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"hush/internal/preset"
	"hush/internal/timer"
)

// Entries stay in shortcut order. On small displays use the same selection
// index in a one-column list, without spending the screen on thumbnails.
type galleryLayout struct {
	cols, rows, tileW, tileH, start, x, y int
}

func (m Model) galleryLayout() galleryLayout {
	w, h := m.width, m.height
	g := galleryLayout{cols: 1, rows: max(1, h-4), tileW: max(1, w-4), tileH: 1, x: 2, y: 2}
	if w >= 62 && h >= 16 {
		g.cols = 3
		g.rows = min(3, (h-3)/5)
		g.tileW = min(50, (w-2)/g.cols-2)
		g.tileH = min(13, (h-3)/g.rows)
		g.x = (w - (g.tileW+2)*g.cols + 2) / 2
		g.y = 2 + (h-3-g.tileH*g.rows)/2
	}
	page := g.cols * g.rows
	g.start = m.pickerIdx / page * page
	return g
}

func (g galleryLayout) at(x, y int) (int, bool) {
	x -= g.x
	y -= g.y
	if x < 0 || y < 0 || y >= g.rows*g.tileH || x >= g.cols*(g.tileW+2) || x%(g.tileW+2) >= g.tileW {
		return 0, false
	}
	return g.start + y/g.tileH*g.cols + x/(g.tileW+2), true
}

func (m Model) galleryView(w, h int) []string {
	g := m.galleryLayout()
	presets := m.allPresets()
	page := g.rows * g.cols
	lines := make([]string, h)
	lines[0] = "  " + m.theme.Accent.Render("PRESETS") + m.theme.Muted.Render(fmt.Sprintf("   %d / %d", m.pickerIdx+1, len(presets)))
	pal := m.scenePalette()
	for i := g.start; i < min(len(presets), g.start+page); i++ {
		p := presets[i]
		x := g.x + (i-g.start)%g.cols*(g.tileW+2)
		y := g.y + (i-g.start)/g.cols*g.tileH
		put := func(row int, s string) {
			if row >= h {
				return
			}
			lines[row] += strings.Repeat(" ", max(0, x-lipgloss.Width(lines[row]))) + s
		}
		if g.tileH > 1 {
			thumb := thumbnail(p, g.tileW, g.tileH-1)
			for j, row := range thumb.render(m.theme, pal, nil, 1) {
				put(y+j, row)
			}
			y += g.tileH - 1
		}
		tag := "★"
		if p.BuiltIn {
			tag = fmt.Sprint(i + 1)
		}
		name := tag + " " + p.Name
		if p.Key != "" {
			name += " [" + p.Key + "]"
		}
		if p.Name == m.activePreset.Name {
			if m.modified {
				name += " *"
			} else {
				name += " ●"
			}
		}
		style := m.theme.NormalRow
		if m.pickerIdx == i {
			style = m.theme.ActivePreset
			name = "› " + name
		}
		put(y, style.Render(lipgloss.PlaceHorizontal(g.tileW, lipgloss.Center, truncateRunesWithEllipsis(name, g.tileW))))
	}
	hint := "↑↓ select · enter load · d delete custom · esc close"
	if g.cols > 1 {
		hint = "←↑↓→ select · enter load · d delete custom · esc close"
	}
	lines[h-1] = "  " + m.theme.Muted.Render(hint)
	if m.mode == ModeConfirm {
		lines[h-1] = m.theme.Error.Render(fmt.Sprintf("Delete %q? y/n", m.confirmTarget))
	} else if m.pickerErr != "" {
		lines[h-1] = m.theme.Error.Render(m.pickerErr)
	}
	return lines
}

// Render above the scenes' minimum resolution, then sample pixel centers.
// The gallery is still so browsing doesn't animate nine scenes at once.
func thumbnail(pr preset.Preset, w, h int) pixelCanvas {
	draw := presetArt[pr.Name]
	if draw == nil {
		draw = (*pixelCanvas).drawocean
	}
	// Scale both axes together to preserve circular moons and records.
	scale := max(1, (32+w-1)/w, (12+h-1)/h)
	sw, sh := w*scale, 2*h*scale
	src := pixelCanvas{w: sw, h: sh, tick: 2, levels: pr.LevelArray(), pixels: make([]byte, sw*sh)}
	draw(&src)
	dst := pixelCanvas{w: w, h: 2 * h, pixels: make([]byte, 2*w*h)}
	for y := 0; y < dst.h; y++ {
		for x := 0; x < w; x++ {
			sx, sy := x*scale+scale/2, y*scale+scale/2
			dst.dot(x, y, src.pixels[sy*sw+sx])
		}
	}
	return dst
}

func (m Model) promptView(w, h int) []string {
	title, input, hint := "Save preset", "Save as: "+string(m.saveInput)+"█", "enter save · esc cancel"
	err := m.saveErr
	if m.mode == ModeFocusInput {
		title = "Set focus timer · minutes"
		input, err = "Duration: "+string(m.focusInput)+"█", m.focusErr
		hint = "45 focus · 45/10 focus/break\nenter set · esc cancel"
		if m.timer.FocusState().Phase != timer.PhaseStopped {
			hint = "45 focus · 45/10 focus/break\nenter restart focus · esc cancel"
		}
	}
	if m.mode == ModeConfirm {
		title, input, hint = "Overwrite preset", fmt.Sprintf("Overwrite %q? y/n", m.confirmTarget), ""
	}
	bottom := m.theme.Muted.Render(hint)
	if err != "" {
		bottom = m.theme.Error.Render(err)
	}
	return strings.Split(lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, strings.Join([]string{m.theme.Accent.Render(title), "", m.theme.Header.Render(input), "", bottom}, "\n")), "\n")
}

func (m Model) helpView(w, h int) []string {
	groups := map[string][]string{}
	var entries []string
	for _, e := range HelpEntries() {
		line := m.theme.HelpKey.Render(fmt.Sprintf("%-6s", e.Key)) + " " + m.theme.HelpDesc.Render(e.Desc)
		entries = append(entries, line)
		groups[e.Group] = append(groups[e.Group], line)
	}
	col := func(a, b string) string {
		var lines []string
		for _, g := range []string{a, b} {
			lines = append(lines, m.theme.HelpHeader.Render(g))
			lines = append(lines, groups[g]...)
			lines = append(lines, "")
		}
		return strings.Join(lines, "\n")
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top, col("Mixer", "Presets"), "    ", col("Timers & Audio", "View & App"))
	sheet := m.theme.Accent.Render("SHORTCUTS · ? or esc to close") + "\n\n" + body
	if lipgloss.Width(sheet) > w || lipgloss.Height(sheet) > h {
		start := min(m.helpOffset, max(0, len(entries)-h+1))
		title := m.theme.Accent.Render("↑↓ scroll · esc close")
		return append([]string{title}, entries[start:min(len(entries), start+h-1)]...)
	}
	return strings.Split(lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, sheet), "\n")
}
