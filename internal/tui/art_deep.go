package tui

import "hush/internal/dsp"

func (p *pixelCanvas) drawdeep() {
	w, h, t := p.w, p.h, p.tick
	cx, base := w*13/20, h*3/4
	r := min(w/6, (h+2)/5)
	rim := base - r

	// A deep zenith, with the last light caught behind the peaks.
	p.rect(0, 0, w, h, pxSky)
	p.rect(0, h*3/8, w, h, pxDusk)
	p.rect(0, h*11/20, w, h, pxHaze)
	for y := 0; y < h/2; y += 4 {
		for x := 0; x < w; x += 4 {
			s := scatter(x + y*7919)
			if s%100 >= 36+p.levels[dsp.ChanPink]/3 {
				continue
			}
			ink := pxCloud
			if s%5 == 0 || (t+s)%43 < 6 {
				ink = pxSilver
			}
			p.dot(x+s/101%3, y+s/997%3, ink)
		}
	}
	sx, sy := w*5/6, h/5
	if t%36 < 12 {
		p.rect(sx-1, sy, 3, 1, pxCloud)
		p.rect(sx, sy-1, 1, 3, pxSilver)
	}
	p.dot(sx, sy, pxSnow)

	// The meteor follows a fixed track so even the faint end never jitters.
	travel := max(48, w*2/3)
	x := w*2/3 - (t+travel*2/5)%(travel+28)*w/travel
	tail := w * (14 + p.levels[dsp.ChanDrone]/8) / 100
	ink := [...]byte{pxSnow, pxMint, pxSilver, pxCloud, pxDusk, pxDusk}
	for i := tail; i >= 0; i-- {
		y := (w*2/3-x-i)*h/(w*2) - 1
		p.dot(x+i, y, ink[min(5, i*6/tail)])
		if i == 0 {
			p.dot(x, y-1, pxMint)
			p.dot(x-1, y, pxSilver)
		}
	}

	// A distant, broken ridgeline and two ice-lit faces framing the summit.
	step := h / 7
	for x := 0; x < w; x++ {
		i, f := x/step, x%step
		a, b := scatter(i)%step, scatter(i+1)%step
		y := h*3/5 + (a*(step-f)+b*f)/step
		p.rect(x, y, 1, h, pxCloud)
		c := scatter(i+2) % step
		p.rect(x, base+(b*(step-f)+c*f)/step, 1, h, pxSlate)
	}
	peak := func(x, y int) {
		for j := 0; j < h-y; j++ {
			left := x - j*5/4 - scatter(j+31)%2
			crest := x - j/3 + scatter(j)%2
			right := x + j*3/2 + scatter(j/2+19)%3
			p.rect(left, y+j, crest-left, 1, pxSlate)
			p.rect(crest, y+j, right-crest+1, 1, pxShade)
			if j < step {
				p.rect(left, y+j, min(crest-left+1, step-j), 1, pxSilver)
				p.rect(x+j, y+j, min(right-x-j+1, (step-j)/2), 1, pxSlate)
			}
		}
	}
	peak(w*15/16, h*3/5)
	peak(w/6, h/2)

	// Basalt ledges recede into the unlit side of the crag.
	for j := 0; j < h-base; j++ {
		left := cx - r - 2 - j*3/2 - scatter(j/2)%3
		right := cx + r + 2 + j + scatter(j/3)%3
		p.rect(left, base+j, right-left+1, 1, pxBlack)
		p.rect(left, base+j, r+2+j/2, 1, pxShade)
		if j < r {
			p.rect(left, base+j, (r-j+1)/2, 1, pxSlate)
		}
	}

	// Cylindrical drum, recessed windows and the overhanging rotation rail.
	p.rect(cx-r+1, rim, 2*r-1, r, pxBlack)
	p.rect(cx-r+1, rim+2, r, r-3, pxSlate)
	p.rect(cx-r+2, rim+2, r+r/2, r-3, pxShade)
	lamp := pxFlame
	if p.levels[dsp.ChanBrown] > 50 {
		lamp = pxGold
	}
	pane := max(1, r/4)
	for x := cx - r + 3; x <= cx+r/3; x += pane + max(1, r/6) {
		p.rect(x, rim+3, pane, r/3, lamp)
	}
	p.rect(cx-r-1, rim, 2*r+3, 2, pxBlack)
	p.rect(cx-r-1, rim, 2*r+2, 1, pxSlate)
	p.rect(cx-r-1, rim, r, 1, pxSilver)

	// Curved shutter opening between the moonlit and shadowed dome panels.
	b := max(1, r/5)
	for j, a := 1, r; j <= r; j++ {
		for a*a+j*j > r*r+r {
			a--
		}
		y := rim - j
		p.rect(cx-a, y, 2*a+1, 1, pxShade)
		p.rect(cx-a, y, a+a/2, 1, pxSlate)
		p.rect(cx-a, y, a, 1, pxSilver)
		p.rect(cx-a, y, 1+j/4, 1, pxSnow)
		slit := min(b, a-a/3)
		p.rect(cx-a/3-slit, y, 2*slit+1, 1, pxBlack)
	}

	// A stepped barrel and raised objective collar, aimed into the open sky.
	for i := r / 3; i <= 2*r; i++ {
		x, y := cx-i, rim-r/3-i/2
		d := b
		if i >= 2*r-b {
			d++
		}
		p.rect(x, y-d, 1, 2*d+1, pxBlack)
		p.rect(x, y-d, 1, d+1, pxSlate)
		p.dot(x, y-d, pxSilver)
		if i == 2*r {
			p.rect(x, y-d, 1, 2*d, pxMint)
		}
	}
}
