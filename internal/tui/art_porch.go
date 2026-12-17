package tui

import (
	"math"

	"hush/internal/dsp"
)

func (p *pixelCanvas) drawporch() {
	w, h, t := p.w, p.h, p.tick
	fire, wind := p.levels[dsp.ChanFire], p.levels[dsp.ChanWind]
	wave := func(phase, size int) int { return int(math.Round(math.Sin(float64(phase)/10) * float64(size))) }

	// A crescent above the last band of twilight.
	p.rect(0, 0, w, h, pxSky)
	for i := 0; i < w*h/180; i++ {
		p.dot(scatter(i+31)%w, scatter(i+90)%(h/3), pxCloud)
	}
	moon := max(2, h/15)
	p.disk(3*w/4, h/5, moon, pxSilver)
	p.disk(3*w/4+moon/2, h/5-1, moon, pxSky)
	p.rect(0, h/3, w, h, pxDusk)
	p.rect(0, h*9/20, w, h, pxHaze)
	for x := 0; x < w; x++ {
		u := 100 * x / w
		p.rect(x, h/2+wave(u+9, h/22), 1, h, pxSlate)
		ridge := h*3/5 + wave(u/2-12, h/13)
		p.rect(x, ridge, 1, h-ridge, pxShade)
	}
	for x := 0; x < w; x += max(2, h/18) {
		y := h*3/5 + wave(50*x/w-12, h/13)
		p.disk(x, y, h/22+scatter(x)%max(2, h/16), pxShade)
	}
	for x := 0; x < w; x++ {
		p.rect(x, h*7/10+wave(50*x/w+12, h/20), 1, h, pxWater)
		p.rect(x, h*4/5+wave(50*x/w-3, h/16), 1, h, pxPine)
	}

	// Seed heads catch the light just above the foreground grass.
	for x := 0; x < w; x++ {
		y := h - 1 - scatter(x+58)%max(2, h/12)
		p.rect(x, y, 1, h, pxBlack)
		if x%3 != 0 {
			continue
		}
		length := h/12 + scatter(x+11)%(h/8)
		if x > w*4/5 {
			length += h / 8
		}
		tip := x + scatter(x)%7 - 4 + wave(t+x/3, 1+wind/50)
		p.line(x, h-1, tip, h-length, pxBlack)
		if length >= h/6 {
			p.line(tip, h-length, tip-1, h-length-h/16, pxLeaf)
		}
	}

	// Independent orbits and pulses keep the lights from blinking in unison.
	for i := 0; i < w/5+w*p.levels[dsp.ChanCrickets]/1400; i++ {
		s := scatter(i + 121)
		// Golden-ratio spacing lets new arrivals fill gaps without moving the others.
		x := 3 + (640+618*i)%1000*(w-6)/1000 + wave(t+s%63, 2)
		y := h*2/5 + (260+273*i)%1000*h/2000 + wave(t+s%91, max(1, h/24))
		pulse := wave(2*t+15+23*i, 5)
		if pulse < -3 {
			continue
		}
		glow := pxLeaf
		if pulse >= -1 {
			glow = pxGold
		}
		if pulse == 5 {
			p.disk(x, y, 1, pxLeaf)
			glow = pxSnow
		}
		p.dot(x, y, glow)
	}

	// Hanging eye, vented chimney and folded metal hood.
	r := min(w/4, (h+1)/4)
	cx, top := max(r+1, w*28/100), h/2-r/2
	bar := max(1, r/7)
	band := func(y, radius, height int, c byte) { p.rect(cx-radius, y, 2*radius+1, height, c) }
	eye := top - r - r/5
	band(0, bar/2, eye+1, pxBlack)
	p.disk(cx, eye, r/4, pxBlack)
	p.disk(cx, eye, r/4-bar, pxSky)
	band(top-r, r/3, r/2, pxBlack)
	band(top-r, r/3, bar, pxSlate)
	for i := -1; i <= 1; i++ {
		p.rect(cx+i*(r/4), top-r+bar, bar, bar, pxFlame)
	}
	for j := 0; j < r*2/3; j++ {
		a := r/3 + j
		y := top - r*2/3 + j
		band(y, a, 1, pxBlack)
		p.rect(cx-a+bar, y, a-bar, 1, pxShade)
		p.rect(cx-a+bar, y, bar, 1, pxSlate)
		p.rect(cx+a-2*bar, y, bar, 1, pxRust)
	}
	band(top-bar, r, 2*bar, pxBlack)
	band(top, r-bar, bar, pxRust)

	// Tapered amber glass, with a narrow side pane behind each iron rib.
	depth := 3 * r / 2
	base := top + depth
	for j := 1; j < depth; j++ {
		y := top + j
		a := r - bar - j*r/(5*depth)
		band(y, a, 1, pxBlack)
		band(y, a-bar, 1, pxRust)
		band(y, a-bar-1, 1, pxFlame)
		inset := max(0, r/3-j, j-depth+r/4)
		rib := a - 2*bar - 1
		band(y, rib-inset, 1, pxGold)
		if r >= 9 {
			p.rect(cx-rib, y, bar, 1, pxRust)
			p.rect(cx+rib-bar+1, y, bar, 1, pxRust)
		}
		if j >= r/3 && j < 2*r/3 {
			p.dot(cx-a+bar+1, y, pxSnow)
		}
	}
	// White-hot tongue above the wick, bending gently in the draft.
	flame := r/2 + r*fire/300 + wave(t*3, 1)
	for j := 0; j < flame; j++ {
		dx := wave(t*2-j, 10+wind/10) * j / (10 * flame)
		size := min(j+1, (flame-j)*r/(4*flame))
		p.rect(cx+dx-size, base-2*bar-j-1, size*2+1, 1, pxSnow)
	}
	band(base-2*bar, bar, bar, pxBlack)
	band(base-bar, r/3, bar, pxRust)
	band(base, r-bar, 2*bar, pxBlack)
	band(base, r-2*bar, bar, pxRust)
	band(base+2*bar, r*2/3, bar, pxBlack)
	band(base+bar, r/2, bar, pxShade)
	band(base+3*bar, r/2, bar, pxBlack)
}
