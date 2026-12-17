package tui

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/lucasb-eyer/go-colorful"
	"github.com/muesli/termenv"

	"hush/internal/dsp"
	"hush/internal/preset"
	"hush/internal/timer"
)

// The headland stays fixed. The light, clouds and tide each have their own
// clock, so the whole landscape never moves in lockstep.
type coast struct {
	w, h, tide, moon, tower, beacon, tick int
	resting                               bool
	levels                                [dsp.NumChannels]int
	colors                                sceneColors
	cells                                 []coastCell
}
type coastCell struct {
	ch   rune
	ink  int
	wash lipgloss.Color
}

const (
	air = iota
	mist
	foam
	gold
	glint
	distant
	basalt
	white
	stripe
)

func (m Model) renderLofiScene(w, h int) []string {
	if w < 1 || h < 1 {
		return nil
	}
	c := coast{w: w, h: h, tide: h * 2 / 3, moon: w * 72 / 100, tower: w / 4, beacon: h * 3 / 10, tick: m.animFrame,
		levels: preset.EffectiveLevels(m.levels, m.muted, m.soloed), colors: m.theme.scene, resting: m.paused || m.slept}
	if m.timer != nil {
		f := m.timer.FocusState()
		c.resting = c.resting || f.Paused || f.Phase == timer.PhaseBreak
	}
	if draw := presetArt[m.activePreset.Name]; draw != nil && m.activePreset.BuiltIn && w >= 32 && h >= 12 {
		p := pixelCanvas{w: w, h: 2 * h, tick: c.tick, levels: c.levels, resting: c.resting, pixels: make([]byte, 2*w*h)}
		draw(&p)
		var previous []byte
		fade := m.fadeProgress()
		if old := presetArt[m.fade.name]; old != nil && fade < 1 && m.theme.scene.rock != "" && lipgloss.ColorProfile() <= termenv.ANSI256 {
			prior := pixelCanvas{w: w, h: 2 * h, tick: c.tick, levels: m.fade.levels, pixels: make([]byte, len(p.pixels))}
			old(&prior)
			previous = prior.pixels
		}
		pal := m.scenePalette()
		// Window light follows the audible fire level, including solo and mute.
		light := func(name string, fire int) float64 {
			if name == "Cabin Fire" || name == "Porch Light" {
				return float64(fire) / 100
			}
			return 1
		}
		glow := light(m.activePreset.Name, c.levels[dsp.ChanFire])*fade + light(m.fade.name, m.fade.levels[dsp.ChanFire])*(1-fade)
		for _, idx := range []byte{pxFlame, pxGold} {
			pal[idx] = string(blend(lipgloss.Color(pal[pxShade]), lipgloss.Color(pal[idx]), glow))
		}
		return p.render(m.theme, pal, previous, fade)
	}
	// Keep the responsive coastal panorama for custom mixes and shallow strips.
	c.cells = make([]coastCell, w*h)
	if lipgloss.ColorProfile() > termenv.ANSI256 {
		c.colors = sceneColors{}
	} else if day, warm := m.light(); c.colors.rock != "" && day+warm > 0 {
		pal := m.scenePalette()
		for i, idx := range []byte{pxSky, pxDusk, pxCloud, pxHaze} {
			c.colors.sky[i] = lipgloss.Color(pal[idx])
		}
	}
	c.sky()
	c.sea()
	if w >= 26 && h >= 11 {
		c.headland()
	}
	return c.render(m.theme)
}

func (c *coast) put(x, y int, text string, ink int) {
	if y < 0 || y >= c.h {
		return
	}
	for _, r := range text {
		if x >= 0 && x < c.w {
			p := &c.cells[y*c.w+x]
			p.ch, p.ink = r, ink
		}
		x++
	}
}
func (c *coast) fill(x, y, n int, bg lipgloss.Color) {
	if y < 0 || y >= c.h {
		return
	}
	for i := max(0, x); i < min(x+n, c.w); i++ {
		c.cells[y*c.w+i] = coastCell{' ', air, bg}
	}
}
func (c *coast) render(th Theme) []string {
	p := c.colors
	inks := [...]lipgloss.Style{air: lipgloss.NewStyle(), mist: th.SceneSky, foam: th.SceneWater, gold: th.SceneWarm, glint: th.SceneGlow,
		distant: lipgloss.NewStyle().Foreground(p.sky[1]), basalt: lipgloss.NewStyle().Foreground(p.rock), white: th.NormalRow, stripe: th.SceneFire}
	lines := make([]string, c.h)
	for y := range lines {
		row := c.cells[y*c.w : (y+1)*c.w]
		var b strings.Builder
		for x := 0; x < c.w; {
			cell := row[x]
			var run strings.Builder
			for x < c.w && (p.rock == "" || (row[x].ink == cell.ink && row[x].wash == cell.wash)) {
				run.WriteRune(row[x].ch)
				x++
			}
			if p.rock == "" {
				b.WriteString(run.String())
			} else {
				b.WriteString(inks[cell.ink].Background(cell.wash).Render(run.String()))
			}
		}
		lines[y] = b.String()
	}
	return lines
}

func scatter(seed int) int {
	v := uint32(seed+1) * 0x9e3779b9
	v = (v ^ v>>16) * 0x85ebca6b
	return int((v ^ v>>13) & 0x7fffffff)
}
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func blend(a, b lipgloss.Color, t float64) lipgloss.Color {
	if a == b || t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	from, _ := colorful.Hex(string(a))
	to, _ := colorful.Hex(string(b))
	return lipgloss.Color(from.BlendRgb(to, t).Hex())
}

func (c *coast) sky() {
	p := c.colors
	thunder := c.levels[dsp.ChanThunder]
	flash := thunder > 0 && c.tick%(160-thunder) == 3
	for y := 0; y < c.tide; y++ {
		t := 3 * float64(y) / float64(max(1, c.tide-1))
		if flash {
			t += 0.65
		}
		i := min(2, int(t))
		c.fill(0, y, c.w, blend(p.sky[i], p.sky[i+1], t-float64(i)))
	}
	for i := 0; i < c.w*c.tide/45; i++ {
		x, y := scatter(i*2)%c.w, scatter(i*2+1)%max(1, c.tide*4/5)
		phase := (scatter(i) + c.tick/5) % 17
		if phase == 0 {
			c.put(x, y, "✦", glint)
		} else if phase < 14 {
			c.put(x, y, "·", mist)
		}
	}
	if wind := c.levels[dsp.ChanWind]; wind > 0 {
		for i := 0; i < 1+c.w/45; i++ {
			x := (c.w/7+i*39+c.tick*(wind+20)/(230+i%2*140))%(c.w+22) - 5
			c.put(x, c.tide*(2+i%3*3)/10, "───▁▂▂▂▁─────", mist)
		}
	}
	// A round harvest moon. Partial blocks compensate for the 1:2 cell aspect.
	my := c.tide / 3
	if c.tide >= 9 && c.w >= 36 {
		radius := clampInt(min(c.h/9, c.w/18), 2, 5)
		for dy := -radius; dy <= radius; dy++ {
			span := int(2 * math.Sqrt(float64(radius*radius-dy*dy)))
			if span == 0 {
				span = radius
			}
			ch := "█"
			if dy == -radius {
				ch = "▄"
			} else if dy == radius {
				ch = "▀"
			}
			c.put(c.moon-span, my+dy, strings.Repeat(ch, span*2+1), gold)
		}
	} else {
		c.put(c.moon, my, "☾", gold)
	}
	// A distant coast falls away towards open water.
	for x := c.w * 3 / 4; x < c.w; x++ {
		u := float64(x)/float64(c.w)*4 - 3
		d := int(float64(c.tide) * u * (1.45 + 0.52*math.Sin(11*u) + 0.14*math.Sin(32*u)))
		if d > 0 {
			c.put(x, c.tide-1-d/8, string(sparkBlocks[1+d%8]), distant)
			for y := c.tide - d/8; y < c.tide; y++ {
				c.put(x, y, "█", distant)
			}
		}
	}
	if rain := c.levels[dsp.ChanRain]; rain > 0 {
		for i := 0; i < 1+c.w*c.tide*rain/1800; i++ {
			seed := scatter(i + 503)
			step := (seed%150 + c.tick*(rain+40)) / 150
			x := (scatter(seed)%c.w + c.w - step/2%c.w) % c.w
			y := (seed + step) % max(1, c.tide)
			c.put(x, y, []string{"/", "'", ",", "/"}[i%4], mist)
		}
	}
	if flash {
		c.put(c.w*9/10, c.tide/3, "↯", glint)
	}
}

func (c *coast) sea() {
	waves := c.levels[dsp.ChanWaves]
	speed := c.tick * (waves + 18) / 150
	for y := c.tide; y < c.h; y++ {
		depth := y - c.tide
		bg := blend(c.colors.sky[2], c.colors.sky[0], float64(depth)/float64(c.h-c.tide))
		c.fill(0, y, c.w, bg)
		if depth == 0 {
			c.put(0, y, strings.Repeat("─", c.w), mist)
		}
		// Break the moon's reflection into horizontal slivers. The gaps widen
		// towards the viewer, as do the ripples that drift across them.
		for i := 0; i < 1+c.w*(waves+30)/1200; i++ {
			x := (scatter(y*103+i)%c.w + speed/(1+y%2)) % c.w
			ripple := "──"
			if waves > 0 && i%3 == 0 {
				ripple = "≈"
			}
			c.put(x, y, ripple, mist)
		}
		offset := int(1.6 * math.Sin(float64(c.tick)/6+float64(y)*2))
		spread := min(c.w/6, 2+depth)
		for x := -spread; x <= spread; x++ {
			if scatter(y*67+x+speed)%max(2, depth+1) < 2 {
				c.put(c.moon+x+offset, y, "━", gold)
			}
		}
	}
}

func (c *coast) headland() {
	x, y := c.tower, c.beacon
	base := c.tide + 1
	// The rock shelf continues out beyond the tower and breaks in steps
	// into the foreground. Leave the pool of reflected light unobstructed.
	for j := base; j < c.h; j++ {
		end := x + 5 + (c.w/6)*(j-base)/max(1, c.h-base) + scatter(j)%4
		c.fill(0, j, end, c.colors.rock)
		c.put(0, j, strings.Repeat("█", end)+"▙", basalt)
		for k := 0; k < end/11; k++ {
			c.put(scatter(j*74+k)%(end-2), j, "▓▒", distant)
		}
		c.put(end+1, j, "▂", basalt)
		if j > base {
			c.put(end+3, j, "─", foam)
		}
	}
	// The focal point is the lantern. Project its beam through the haze,
	// narrowing as the lens turns away. At rest only the lantern stays lit.
	if !c.resting {
		period := 110 - c.levels[dsp.ChanVinyl]/2
		angle := float64(c.tick%period) * 2 * math.Pi / float64(period)
		reach := int(float64(c.w-x-4) * (0.53 + 0.45*math.Cos(angle)))
		slope := float64(c.tide-y-1) * (0.55 + 0.38*math.Sin(angle)) / float64(c.w-x-4)
		// Quantize light falloff to keep runs of cells the same color.
		var washes [8]lipgloss.Color
		for j := range washes {
			washes[j] = blend(c.colors.light, c.colors.halo, float64(j)/7)
		}
		for i := 0; i < reach; i++ {
			cx := x + 4 + i
			cy := y + int(float64(i)*slope)
			radius := i * max(1, c.tide/5) / (c.w - x - 4)
			for dy := -radius; dy <= radius; dy++ {
				row := cy + dy
				if row < 0 || row >= c.tide {
					continue
				}
				cell := &c.cells[row*c.w+cx]
				if cell.ink == gold || cell.ink == distant {
					continue
				}
				falloff := min(7, i*8/reach+abs(dy)*2)
				if cell.ch == ' ' && falloff < 5 {
					cell.ch = '░'
					cell.ink = gold
				}
				cell.wash = washes[falloff]
			}
		}
	}
	// Red bands and the gallery rail carry the silhouette even without color.
	c.put(x, y-3, "╷", white)
	c.put(x-2, y-2, "▄███▄", stripe)
	c.put(x-3, y-1, "▀┬───┬▀", white)
	c.fill(x-2, y, 5, c.colors.light)
	c.put(x-2, y, "│◀✦▶│", gold)
	c.put(x-4, y+1, "└┬─────┬┘", white)
	for j := y + 2; j < base; j++ {
		d := j - y - 2
		half := 2 + 3*d/max(1, base-y-2)
		ink := white
		block := "█"
		if d*5/max(1, base-y-2)%2 == 1 {
			ink = stripe
			block = "▓"
		}
		c.put(x-half, j, "▐"+strings.Repeat(block, 2*half-1)+"▌", ink)
		if j >= base-2 {
			c.fill(x-1, j, 3, c.colors.rock)
			c.put(x-1, j, "▐ ▌", basalt)
		}
	}
	if c.levels[dsp.ChanFire] > 0 {
		c.put(x, base-2, "▪", gold)
	}
	if c.levels[dsp.ChanCrickets] > 0 {
		c.put(x/2+1, base-2-c.tick/8%2, "✧", glint)
	}
	if c.levels[dsp.ChanDrone] > 0 && !c.resting {
		c.put(max(0, x/2-2), y-1+c.tick/7%2, "⌣⌣", mist)
	}
}
