package tui

import (
	"math"

	"hush/internal/dsp"
)

func (p *pixelCanvas) drawvinyl() {
	w, h := min(p.w, 5*p.h/2), min(p.h, p.w)
	x0, y0 := (p.w-w)/2, (p.h-h)/2
	// Walnut case, inset enamel deck and the lip of the platter.
	p.rect(0, 0, p.w, p.h, pxRust)
	rail := max(1, h/16)
	p.rect(x0, y0+rail, w, h-2*rail, pxBlack)
	p.rect(x0, y0+rail+1, w, h-2*rail-3, pxSlate)
	p.rect(x0, y0+rail+1, w, 1, pxCloud)
	r := min(9*w/25, (w+h)/5+1, 2*h/3)
	cx, cy := x0+16*w/25-r, p.h/2
	rim := max(1, r/14)
	p.disk(cx+1, cy+rim, r+rim+1, pxShade)
	p.disk(cx, cy, r+rim+1, pxBlack)
	p.disk(cx, cy, r+rim, pxSilver)

	// The light stays put; only the fine glint and printed label turn.
	s, c := math.Sincos(float64(p.tick%48) * math.Pi / 24)
	label, pitch := (r+1)/3, max(3, r/8)
	for y := max(-cy, -r); y <= min(p.h-1-cy, r); y++ {
		for x := -r; x <= r; x++ {
			d2 := x*x + y*y
			if d2 > r*r {
				continue
			}
			d := int(math.Sqrt(float64(d2)) + .5)
			ink := pxBlack
			if d2 <= label*label {
				u, v := float64(x)*c+float64(y)*s, float64(y)*c-float64(x)*s
				a := float64(label)
				ink = pxFlame
				switch {
				case v > a*.45:
					ink = pxRust
				case v > a*.25 || math.Hypot(u+a*.32, v+a*.36) < a*.39:
					ink = pxGold
				}
			} else if d < r && d > label+1 {
				groove := (r-d)%pitch == 1
				beam := abs(3*x - 4*y)
				glint := abs(3*x-4*y-int(s*float64(d)/2)) < d/3
				switch {
				case beam < d*2 && (groove || glint):
					ink = pxSlate
				case groove || beam < d*2 || abs(4*x+3*y) < d/2:
					ink = pxShade
				}
			}
			p.dot(cx+x, cy+y, ink)
		}
	}
	p.disk(cx, cy, max(1, label/7), pxBlack)
	p.dot(cx, cy, pxSnow)

	// Weighted pivot, bent chrome arm and the cartridge riding the groove.
	ax, ay := x0+82*w/100, y0+h/4
	b := max(2, min(w/13, h/9))
	p.rect(ax-b/2-1, ay-2*b, b+2, 2*b, pxBlack)
	p.rect(ax-b/2, ay-2*b+1, b, b, pxSilver)
	p.disk(ax+1, ay+1, b+1, pxShade)
	p.disk(ax, ay, b+1, pxBlack)
	p.disk(ax, ay, b, pxCloud)
	kx, ky := x0+73*w/100, cy
	tx, ty := cx+r/2, cy+min(2*r/5, h/5)
	hx, hy := tx+r/4, ty-r/8
	for i := rim + 1; i >= -1; i-- {
		ink := pxBlack
		if i == 0 {
			ink = pxSnow
		} else if i > 0 && i <= rim {
			ink = pxSilver
		}
		p.line(ax+i, ay, kx+i, ky, ink)
		p.line(kx+i, ky, kx, ky+i, ink)
		p.line(kx, ky+i, hx, hy+i, ink)
	}
	p.disk(ax, ay, max(1, b-1), pxShade)
	p.disk(ax, ay, b/3, pxSilver)
	p.dot(ax, ay, pxSnow)
	for i := -rim - 1; i <= rim+1; i++ {
		p.line(hx, hy+i, tx, ty+i, pxBlack)
		if abs(i) <= rim {
			p.line(hx-1, hy+i, tx, ty+i, pxFlame)
		}
	}
	p.line(hx-1, hy-rim, tx, ty-rim, pxGold)
	p.dot(tx-1, ty+1, pxSnow)

	// Backlit VU scale. Park the needle at the left stop in silence.
	mw, mh := max(4, w/8), max(5, h/5)
	base := y0 + h - rail - 3
	p.rect(ax-mw-1, base-mh, 2*mw+3, mh+2, pxBlack)
	p.rect(ax-mw, base-mh+1, 2*mw+1, mh, pxGold)
	p.rect(ax-mw, base-mh+1, 2*mw+1, 1, pxFlame)
	for i := 1 - mw; i < mw; i++ {
		y := base - mh + 2 + i*i*mh/(4*mw*mw)
		if 2*i > mw {
			p.rect(ax+i, y-1, 1, 2, pxFlame)
		}
		if i%max(2, mw/5) == 0 {
			p.rect(ax+i, y, 1, max(1, mh/6), pxRust)
		}
	}
	level := (2*p.levels[dsp.ChanVinyl] + p.levels[dsp.ChanDrone] + p.levels[dsp.ChanPink]) / 4
	pulse := 85 + int(10*math.Sin(float64(p.tick)*.47)) + scatter(p.tick/2)%10
	needle := (mw - 1) * (level*pulse - 5000) / 5000
	p.line(ax, base, ax+needle, base-mh+2, pxBlack)
	p.disk(ax, base, max(1, mh/6), pxShade)
}
