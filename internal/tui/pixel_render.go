package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Names, not preset indices: reordering a shortcut must not change its art.
var presetArt = map[string]func(*pixelCanvas){
	"Deep Work":      (*pixelCanvas).drawdeep,
	"Rainy Night":    (*pixelCanvas).drawrain,
	"Cabin Fire":     (*pixelCanvas).drawcabin,
	"Midnight Drone": (*pixelCanvas).drawmidnight,
	"Ocean":          (*pixelCanvas).drawocean,
	"Stormwatch":     (*pixelCanvas).drawstorm,
	"Porch Light":    (*pixelCanvas).drawporch,
	"Side B":         (*pixelCanvas).drawvinyl,
	"Last Ferry":     (*pixelCanvas).drawferry,
}

// Keep the lights and silhouettes consistent while tinting the atmosphere.
// Even the light themes need a dark value range for night scenes.
func pixelPalette(theme string) [16]string {
	pal := [16]string{"#161837", "#333564", "#9977ac", "#687ba1", "#090b1c", "#22213e", "#46547b", "#acbfdb", "#fff3d6", "#164561", "#74d8cf", "#103437", "#619d7a", "#883e3d", "#ed7841", "#ffce67"}
	switch theme {
	case "forest":
		pal[pxSky], pal[pxDusk], pal[pxHaze], pal[pxCloud] = "#10212c", "#214250", "#86a89c", "#527e82"
	case "ember":
		pal[pxSky], pal[pxDusk], pal[pxHaze], pal[pxCloud] = "#24152d", "#523050", "#d28278", "#935c73"
	case "slate":
		pal[pxSky], pal[pxDusk], pal[pxHaze], pal[pxCloud] = "#0d192f", "#1f3957", "#789db9", "#506789"
	case "paper":
		pal[pxSky], pal[pxDusk], pal[pxHaze], pal[pxCloud] = "#352f53", "#58517c", "#ebb6a8", "#937e9e"
	case "mist":
		pal[pxSky], pal[pxDusk], pal[pxHaze], pal[pxCloud] = "#192e49", "#385877", "#abcaca", "#698ead"
	}
	return pal
}

func (p *pixelCanvas) render(th Theme, pal [16]string, previous []byte, fade float64) []string {
	profile := lipgloss.ColorProfile()
	color := th.scene.rock != "" && profile <= termenv.ANSI256
	// One interpolated terminal color per distinct old/new palette pair.
	// Most frames only touch the first 16 entries.
	var fg, bg [256]string
	index := func(i int) int {
		key := int(p.pixels[i])
		if previous != nil {
			key += 16 * int(previous[i])
		}
		if fg[key] == "" {
			hex := pal[key%16]
			if previous != nil {
				hex = string(blend(lipgloss.Color(pal[key/16]), lipgloss.Color(hex), fade))
			}
			ink := profile.Color(hex)
			fg[key], bg[key] = ink.Sequence(false), ink.Sequence(true)
		}
		return key
	}
	lines := make([]string, p.h/2)
	for y := range lines {
		var b strings.Builder
		prevTop, prevBottom := -1, -1
		for x := 0; x < p.w; x++ {
			i := 2*y*p.w + x
			if !color {
				b.WriteRune(monoPixel(p.pixels[i], p.pixels[i+p.w]))
				continue
			}
			top, bottom := index(i), index(i+p.w)
			// One foreground/background pair per run, never a style per pixel.
			if top != prevTop || bottom != prevBottom {
				b.WriteString("\x1b[")
				b.WriteString(fg[top])
				b.WriteByte(';')
				b.WriteString(bg[bottom])
				b.WriteByte('m')
				prevTop, prevBottom = top, bottom
			}
			if top == bottom {
				b.WriteByte(' ')
			} else {
				b.WriteRune('▀')
			}
		}
		if color {
			b.WriteString("\x1b[0m")
		}
		lines[y] = b.String()
	}
	return lines
}

// Resolve edges at half-cell precision, surfaces as five levels of ink.
func monoPixel(top, bottom byte) rune {
	values := [16]int{1, 1, 3, 2, 0, 0, 2, 3, 4, 1, 3, 0, 2, 2, 3, 4}
	a, b := values[top], values[bottom]
	if a > b {
		return '▀'
	}
	if a < b {
		return '▄'
	}
	return [...]rune{' ', '░', '▒', '▓', '█'}[a]
}
