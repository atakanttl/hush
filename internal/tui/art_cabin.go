package tui

import "hush/internal/dsp"

func (p *pixelCanvas) drawcabin() {
	w, h, t := p.w, p.h, p.tick
	fire, wind := p.levels[dsp.ChanFire], p.levels[dsp.ChanWind]
	r := min((w+2)/6, h/4)
	side, lip := 3*r/2, max(1, r/5)
	x, base := w/2-side/2, 4*h/5
	eave := base - r
	peak := eave - r - lip

	// A clearing in the blue hour, with a thin crescent above the treeline.
	p.rect(0, 0, w, h, pxSky)
	p.rect(0, h/4, w, h, pxDusk)
	p.rect(0, h/2, w, h, pxHaze)
	moon := max(2, r/3)
	p.disk(x-r/2, h/7, moon, pxSnow)
	p.disk(x-r/2+moon, h/7-1, moon, pxSky)
	// The cabin's precipitation falls as snow.
	for i := 0; i < w*h*p.levels[dsp.ChanRain]/7600; i++ {
		y := (scatter(i+51) + (t+i)/3) % (2 * h / 3)
		p.dot((scatter(i)+(t+i)*(30+wind)/400)%w, y, pxSilver)
	}
	for i := 0; i < w+r; i += max(2, r/3) {
		n := h/6 + scatter(i+17)%(h/4)
		for j := 0; j < n; j++ {
			d := j/6 + j%(n/3)/3
			p.rect(i-d, 3*h/4-n+j, 2*d+1, 1, pxShade)
		}
	}
	p.rect(0, 3*h/4, w, h, pxSilver)
	for i := 0; i < w/r; i++ {
		p.rect(i*r, base+scatter(i+71)%(h-base), r/2, 1, pxSnow)
	}
	p.rect(x-r-lip, base-1, 2*r+side+3*lip, 2, pxSlate)
	door := x + r/2
	for j := 0; j < h-base; j++ {
		d := j*(h-base-j)/(h-base) - j*j/(h-base)
		p.rect(door+d-r/4-j/2, base+j, 2*(r/4)+j+1, 1, pxCloud)
	}

	// Four overlapping skirts of snow, blue on their shaded side.
	for _, sign := range []int{-1, 1} {
		for i := 0; ; i++ {
			cx := w/2 + sign*(5*r/2+i*r)
			if cx < -r || cx > w+r {
				break
			}
			seed := scatter(19*i + sign + 5)
			y := base + seed%(h/7)
			n := h/2 + (seed/37)%(h/3)
			p.rect(cx-n/5, y, 2*n/5, 1, pxCloud)
			p.rect(cx-lip/2, y-n/2, lip, n/2, pxBlack)
			for k := 3; k >= 0; k-- {
				length := (k + 5) * n / 19
				for j := 0; j < length; j++ {
					d := j * (k + 3) / (2*k + 9)
					row := y - n + k*n/7 + j
					p.rect(cx-d, row, 2*d+1, 1, pxBlack)
					if j < length-1 {
						p.rect(cx-d, row, 2*d+1, 1, pxPine)
					}
					if j*3 < length*2 {
						p.rect(cx-d, row, 2*d+1, 1, pxSlate)
						p.rect(cx-d, row, d+1, 1, pxSilver)
					}
				}
			}
		}
	}

	// Log courses, with the long wall turned away from the light.
	for y := peak; y < base; y++ {
		d := min(r, y-peak)
		front, back := pxRust, pxShade
		if (base-y)%max(2, r/4) == 1 {
			front, back = pxShade, pxBlack
		}
		p.rect(x-d, y, 2*d+1, 1, front)
		p.rect(x+d+1, y, side, 1, back)
		if y > eave && front == pxRust {
			p.rect(x-r-1, y, 1, 1, pxRust)
			p.rect(x+r+1, y, lip, 1, pxRust)
		}
	}
	// The ridge recedes to the right. Leave a dark fascia below the snow.
	for y := peak; y <= eave; y++ {
		d := y - peak
		p.rect(x-d, y, lip+2, 1, pxBlack)
		p.rect(x+d-lip-1, y, side+lip+2, 1, pxBlack)
		if y < eave {
			p.rect(x-d, y, lip, 1, pxSnow)
			snow := pxSilver
			if d < lip {
				snow = pxSnow
			} else if y >= eave-lip {
				snow = pxCloud
			}
			p.rect(x+d, y, side+1, 1, snow)
			p.rect(x+d, y, lip, 1, pxSnow)
		}
	}

	// Smoke rolls up the plume as the wind carries it off the ridge.
	stack, top := x+side+r/2-lip, peak-1
	for j := (top - 1) * fire / 100; j > 0; j-- {
		curl := abs((j+12-(t/2)%12)%12-6) - 3
		d := j*(35+wind)/100 + curl*min(j, 4)/6
		smoke := pxCloud
		if j > top*2/3 {
			smoke = pxDusk
		}
		p.disk(stack+d, top-j, (lip+j/4+fire/60)/2, smoke)
	}
	p.rect(stack-lip, top, 2*lip+1, r/2+2, pxRust)
	p.rect(stack, top, lip+1, r/2+2, pxShade)
	p.rect(stack-lip-1, top, 2*lip+3, 1, pxBlack)

	q := r / 4
	p.rect(door-q-1, eave+1, 2*q+3, r-1, pxBlack)
	p.rect(door-q, eave+2, 2*q+1, r-2, pxRust)
	p.dot(door+q, base-r/3, pxGold)
	upper, lower := pxSlate, pxShade
	if fire > 0 {
		upper, lower = pxFlame, pxGold
	}
	p.rect(x-lip/2, eave-r/3, lip+1, lip+1, lower)
	for _, cx := range []int{x - (r+1)/2, x + r + side/2} {
		cy := base - (r+1)/2
		p.rect(cx-q-1, cy-q-1, 2*q+3, 2*q+3, pxBlack)
		p.rect(cx-q, cy-q, 2*q+1, 2*q+1, upper)
		p.rect(cx-q, cy+1, 2*q+1, q, lower)
		if scatter(cx+t/3)%100 < fire*2/3 {
			p.rect(cx-q, cy-1, q, 1, pxGold)
		}
		p.rect(cx, cy-q, 1, 2*q+1, pxRust)
		p.rect(cx-q, cy, 2*q+1, 1, pxRust)
		p.rect(cx-q-1, cy+q+1, 2*q+3, 1, pxSilver)
	}
}
