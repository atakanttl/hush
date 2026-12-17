package tui

import (
	"math"

	"hush/internal/dsp"
)

func (p *pixelCanvas) drawocean() {
	w, h, t := p.w, p.h, p.tick
	waves, wind := p.levels[dsp.ChanWaves], p.levels[dsp.ChanWind]
	sea, ground := h*5/8, h*11/16
	cx, lamp := w*27/100, h/4
	r := max(2, min(w/16, (h+7)/15))
	mx, my, moon := w*3/4, h/6, min(w/11, h/10)

	p.rect(0, h*2/5, w, sea-h*2/5, pxDusk)
	p.rect(0, sea-h/12, w, h/12, pxHaze)
	for i := 0; i < w*h/145; i++ {
		x, y := scatter(2*i)%w, scatter(2*i+1)%(h*2/5)
		p.dot(x, y, pxSlate)
		if (t/4+scatter(i))%13 < 3 {
			p.dot(x, y, pxSilver)
		}
	}
	for i := 0; i < 3+w/30; i++ {
		x := (scatter(37+i)+t*(20+wind)/600)%(w+h/2) - h/2
		y := sea - h/12 - scatter(71+i)%max(1, h/9)
		p.rect(x, y, h/6+scatter(i)%(h/4), 1, pxCloud)
		p.rect(x+h/12, y-1, h/8, 1, pxCloud)
	}

	// The beam sweeps in elevation, broadening into the sea mist.
	p.disk(mx, my, moon+moon/2, pxDusk)
	sweep := .17 + .13*math.Cos(float64(t)*.115)
	for x := cx; x < w; x++ {
		d := float64(x-cx) / float64(w-cx)
		y := lamp + int(d*sweep*float64(h)+.5)
		a := int(d*float64(h)*.105 + .5)
		p.rect(x, y-a, 1, 2*a+1, pxCloud)
		if d < .64 {
			p.rect(x, y-a/2, 1, 2*(a/2)+1, pxSilver)
		}
	}
	p.disk(mx, my, moon, pxSilver)
	p.disk(mx, my-1, moon-1, pxSnow)

	// Long troughs, short crests, and a widening broken path of moonlight.
	p.rect(0, sea, w, h-sea, pxWater)
	p.rect(0, sea, w, 1, pxSlate)
	for j := 0; j < h-sea; j++ {
		y := sea + j
		for i := 0; i < w/15; i++ {
			s := scatter(103*y + i)
			x := w - (s+t*(30+waves)/(160+s%140))%(w+10)
			if s%4 == 0 {
				p.rect(x, y, 2+s%5+j/5, 1, pxShade)
			} else if s%100 < 10+waves/4 {
				p.rect(x, y, 1+s%3+j/9, 1, pxSlate)
			}
		}
		span := moon + j/3
		phase := float64(j)*2.4 + float64(t)*(.09+.001*float64(waves))
		x := mx + int(float64(span)*.6*math.Sin(phase))
		n := 1 + int(float64(moon)*(1+.65*math.Cos(phase*.7)))
		if j%4 != 3 {
			p.rect(x-n/2, y, n, 1, pxMint)
			if j%3 == 0 || j < moon {
				p.rect(x-n/4, y, 1+n/2, 1, pxSnow)
			}
		}
	}

	// Broken ledges: moon-facing facets above a near-black foreground.
	foot := 2 * r
	edge := cx + foot + max(2, w/24)
	for y := ground; y < h; y++ {
		j := (y - ground) * 16 / (h - ground)
		step := [...]int{0, 2, 2, 1, 1, 4, 5, 5, 4, 8, 11, 12, 13, 9, 6, 3}[j]
		x := edge + step*(w/8+foot)/13
		if j >= 9 {
			p.rect(x, y, 1+scatter(y+t/3)%(2+waves/20), 1, pxMint)
		}
		left := max(0, (cx-foot-2)*(6-j)/6-step)
		p.rect(left, y, x-left, 1, pxShade)
		p.rect(left, y, cx-foot+j*foot/6+step/2-left, 1, pxBlack)
		if j < 12 {
			p.rect(x-r-step%3, y, r+step%3, 1, pxSlate)
		}
	}
	p.rect(cx-foot-2, ground, 2*foot+2, 1, pxSlate)
	// A low outcrop breaks the surf at the foot of the bluff.
	for i := 0; i < r; i++ {
		x := edge + w/8 + foot + r
		p.rect(x-i, h-r+i, r+3*i, 1, pxBlack)
		p.rect(x+r+i, h-r+i, i+1, 1, pxSlate)
	}

	// Tapered masonry, with the red bands wrapping into shadow.
	deck := lamp + r
	height := ground - deck - 1
	for y := deck + 1; y < ground; y++ {
		j := y - deck - 1
		b := r + (r*j+height/2)/height
		shadow, mid, lit := pxSlate, pxSilver, pxSnow
		if (5*j/height)%2 == 1 {
			shadow, mid, lit = pxShade, pxRust, pxFlame
		}
		p.rect(cx-b, y, 2*b+1, 1, shadow)
		p.rect(cx-b/2, y, b+b/2+1, 1, mid)
		p.rect(cx+1, y, b, 1, lit)
		p.dot(cx-b, y, pxBlack)
	}
	p.rect(cx-r/2, ground-r-1, r, r+1, pxBlack)
	p.rect(cx, deck+1+height*2/5, max(1, r/2), max(1, r-1), pxBlack)

	// Lantern glass, iron gallery, pitched cap and finial.
	p.rect(cx-r, lamp-r+1, 2*r+1, 2*r-1, pxBlack)
	p.rect(cx-r+1, lamp-r+1, 2*r-1, 2*r-1, pxGold)
	p.disk(cx, lamp, r-1, pxSnow)
	p.rect(cx-r-2, deck, 2*r+5, 1, pxBlack)
	for _, x := range []int{cx - r - 2, cx + r + 2} {
		p.rect(x, deck-r+1, 1, r, pxBlack)
	}
	p.rect(cx, lamp-2*r-2, 1, r+2, pxBlack)
	for i := 0; i <= r; i++ {
		p.rect(cx-i, lamp-2*r+i, 2*i+1, 1, pxBlack)
		p.rect(cx, lamp-2*r+i, i, 1, pxRust)
	}
	p.rect(cx-r-1, lamp-r, 2*r+3, 1, pxBlack)
}
