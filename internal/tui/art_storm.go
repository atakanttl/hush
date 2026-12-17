package tui

import (
	"math"

	"hush/internal/dsp"
)

func (p *pixelCanvas) drawstorm() {
	w, h, t := p.w, p.h, p.tick
	wind, rain := p.levels[dsp.ChanWind], p.levels[dsp.ChanRain]
	tree, crest := w*3/10, h*76/100
	p.rect(0, 0, w, h, pxCloud)
	p.rect(0, h*55/100, w, h, pxHaze)
	for i := 0; i < 6*w/h+2; i++ {
		x := (scatter(i+93)+t/5)%(w+h/2) - h/2
		p.rect(x, h*55/100+scatter(i+81)%max(2, h/10), h/(3+i%5), 1, pxCloud)
	}

	// Overlapping banks roll at different speeds. Lift the shelf over the oak.
	for layer, ink := range []byte{pxSlate, pxDusk, pxShade, pxSky} {
		step := h * (7 + layer) / 50
		drift := t * (5 + layer*2 + wind/15) / 32
		for i := -drift/step - 3; i <= (w-drift)/step+3; i++ {
			seed := 271*layer + 3*i
			cx := i*step + drift + scatter(seed)%step/2
			r := step*3/4 + scatter(seed+1)%step
			base := h*(30-10*layer)/100 + scatter(seed+2)%max(2, h/12)
			for dx := -r; dx <= r; dx++ {
				x := cx + dx
				arc := math.Cos(2 * math.Pi * float64(x-tree) / float64(min(w, 2*h)))
				y := base + int(0.62*math.Sqrt(float64(r*r-dx*dx))-0.075*float64(h)*arc)
				p.rect(x, 0, 1, y, ink)
				if dx == r/2 && seed%2 == 0 {
					p.rect(x, y-1, r, max(1, r/7), ink)
				}
			}
		}
	}

	// A curtain of slanting rain under the heavier end of the shelf.
	for i := 0; i < w*h*rain/12000; i++ {
		y := h/3 + (scatter(i+501)+t*2)%(h*2/5)
		x := w/2 + scatter(i+301)%(w/2) + (y-h/2)*wind/250
		p.line(x, y, x+wind/65, y+max(1, h/25), pxSlate)
	}

	// Only the narrow channel lights up, never the sky. The forks fade first.
	period := 52 - p.levels[dsp.ChanThunder]/4
	if age := t % period; age < 7 && p.levels[dsp.ChanThunder] > 0 {
		strike := scatter(t / period)
		x := w*3/4 + strike%(w/10)
		scale := min(w, h)
		if strike&1 != 0 {
			scale = -scale
			x -= w / 10
		}
		bolt := func(ink byte, path ...int) {
			for i := 2; i < len(path); i += 2 {
				p.line(x+path[i-2]*scale/50, path[i-1]*h/50, x+path[i]*scale/50, path[i+1]*h/50, ink)
			}
		}
		ink := pxSilver
		if age < 3 {
			bolt(ink, -3, 17, -7, 19, -7, 21, -11, 23)
			bolt(ink, 0, 22, 5, 24, 6, 27, 10, 29)
		} else if age >= 5 {
			ink = pxHaze
		}
		bolt(ink, 1, 12, -3, 17, 0, 19, -1, 21, 0, 22, -5, 27, -2, 26, -4, 30, -3, 31, -7, 37)
	}

	// Interlocking ridges recede into the strip of light at the horizon.
	for x := 0; x < w; x++ {
		u := float64(x-tree) / float64(min(w, 2*h))
		far := .69 + .045*math.Cos(10*u-1) + .016*math.Sin(23*u)
		near := .82 + .075*math.Cos(7*u-1.6)
		front := .76 + .09*(1-math.Cos(6*u))
		p.rect(x, int(float64(h)*far), 1, h, pxSlate)
		p.rect(x, int(float64(h)*near), 1, h, pxShade)
		y := int(float64(h) * front)
		p.rect(x, y, 1, h, pxBlack)
		if scatter(x+41)%6 == 0 {
			p.line(x, y, x+1, y-max(1, h/32), pxBlack)
		}
	}

	// Crooked trunk and spreading limbs, in local coordinates on a 50px grid.
	s := min(w, h)
	unit := func(n int) int { return int(math.Round(float64(n*s) / 50)) }
	limb := func(x, y, u, v int) {
		p.line(tree+unit(x), crest-unit(y), tree+unit(u), crest-unit(v), pxBlack)
	}
	for i := -s / 50; i <= (s+12)/50; i++ {
		p.line(tree+i, crest, tree-unit(1)+i, crest-unit(5), pxBlack)
		p.line(tree-unit(1)+i, crest-unit(5), tree+unit(2)+i, crest-unit(12), pxBlack)
	}
	limb(-3, 0, 0, 3)
	limb(3, 0, -1, 3)
	limb(-1, 5, -6, 8)
	limb(-6, 8, -7, 11)
	limb(-6, 8, -3, 11)
	limb(0, 5, 6, 8)
	limb(6, 8, 9, 11)
	limb(6, 8, 4, 12)
	limb(1, 9, -2, 13)

	// Staggered clumps leave small windows of sky between the boughs.
	for _, b := range [][4]int{
		{-7, 10, 4, 2}, {-5, 12, 3, 2}, {-2, 13, 4, 2}, {1, 14, 4, 2},
		{5, 13, 4, 2}, {9, 12, 3, 1}, {1, 11, 4, 2}, {8, 10, 4, 2}, {12, 9, 2, 1},
	} {
		x, y := tree+unit(b[0]), crest-unit(b[1])
		r, d := max(1, unit(b[2])), max(1, unit(b[3]))
		for j := -d; j <= d; j++ {
			a := r - j*j*(r+1)/(2*d*d)
			p.rect(x-a, y+j, 2*a+1, 1, pxBlack)
			if j == -d {
				p.rect(x, y+j, a+1, 1, pxShade)
			}
		}
	}
}
