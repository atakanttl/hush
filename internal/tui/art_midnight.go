package tui

import (
	"math"

	"hush/internal/dsp"
)

func (p *pixelCanvas) drawmidnight() {
	w, h := p.w, p.h
	drone, wind := p.levels[dsp.ChanDrone], p.levels[dsp.ChanWind]
	t := float64(p.tick) / 40
	p.rect(0, 0, w, h, pxSky)
	p.rect(0, h*43/100, w, h, pxDusk)
	p.rect(0, h*(57-p.levels[dsp.ChanBrown]/20)/100, w, h, pxHaze)
	for i := 0; i < w*h/105; i++ {
		s := scatter(i + 401)
		c := pxCloud
		if (s+p.tick)%80 < 12 {
			c = pxSnow
		}
		p.dot(s%w, scatter(s)%(h*2/5), c)
	}

	// Long folds drift independently of the shorter rays along the hem.
	for x := 0; x < w; x++ {
		u := 6 * float64(x) / float64(h)
		fold := math.Sin(2*u - t)
		edge := int(float64(h) * (.29 + .105*math.Sin(u+t) + .04*fold))
		glow := .56 + .33*fold + .18*math.Sin(5*u+2*t)
		rays := float64(scatter(x/2)%10) / 50
		length := int(float64(h*(15+drone/8)) / 100 * (glow + rays))
		p.rect(x, edge-length, 1, length, pxDusk)
		p.rect(x, edge-length/2, 1, length/2, pxWater)
		if glow > .74-.002*float64(wind) {
			trim := max(1, length/8)
			p.rect(x, edge-trim, 1, trim, pxMint)
		}
	}

	// The sign of v separates the near and far halves of the tilted rings.
	r := min((h+2)/5, w*18/100)
	cx, cy := w*58/100, h*28/100
	radius := float64(r) + .3
	for y := -r; y <= r; y++ {
		for x := -r * 9 / 4; x <= r*9/4; x++ {
			u, v := float64(x)/radius, float64(y)/radius
			z2 := 1 - u*u - v*v
			v += .32 * u
			ring := math.Hypot(.46*u, 1.72*v)
			if ring <= 1 && ring >= min(.74, 1-1.72/radius) && (v >= 0 || z2 < 0) {
				c := pxSilver
				if ring < .83 {
					c = pxHaze
				} else if v >= 0 {
					c = pxSnow
				}
				p.dot(cx+x, cy+y, c)
			} else if z2 >= 0 {
				z := math.Sqrt(z2)
				light := z - .8*u - v
				band := v - .24*z
				c := pxShade
				switch {
				case z < .45 && light > .8:
					c = pxSnow
				case light > 1.15 && (band < -.58 || band > -.42):
					c = pxSilver
				case light > .76:
					c = pxHaze
				case light > .3 || z < .32:
					c = pxSlate
				}
				p.dot(cx+x, cy+y, c)
			}
		}
	}

	// Distant mesas and a winding thread of reflected sky.
	floor := h * 69 / 100
	for x := 0; x < w; x++ {
		y := h * (58 + scatter(x/max(2, w/16))%9) / 100
		p.rect(x, y, 1, h-y, pxCloud)
	}
	prev := 47 * w / 100
	for y := floor; y < h; y++ {
		d := float64(y-floor) / float64(h-floor)
		x := int(float64(w) * (.52 - (.05+.09*d)*math.Cos(9*d)))
		a := int(float64(w) * (.008 + .055*d*d))
		left := min(prev, x) - a
		p.rect(0, y, w, 1, pxSlate)
		p.rect(left, y, abs(x-prev)+2*a+1, 1, pxHaze)
		p.dot(left, y, pxSilver)
		prev = x
	}

	// Each shelf ends at a percentage of the frame measured from its bank.
	type profile [][2]int
	bank := func(right bool, rock, face byte, shelves profile) {
		start := 0
		for i, shelf := range shelves {
			end, top := w*shelf[0]/100, h*shelf[1]/100
			base := h
			if rock == pxShade {
				base = h * (96 - shelf[0]/2) / 100
			}
			for x := start; x < end; x++ {
				col := x
				if right {
					col = w - 1 - x
				}
				p.rect(col, top, 1, base-top, rock)
				if i+1 == len(shelves) || shelves[i+1][1] > shelf[1] {
					depth := h * (3 + scatter(x/max(1, w/64))%12) / 100
					if end-x > max(1, (end-start)/3) {
						depth = 1
					}
					p.rect(col, top, 1, min(depth, base-top), face)
				}
			}
			start = end
		}
	}
	bank(false, pxShade, pxSlate, profile{
		{12, 55}, {21, 46}, {24, 57}, {29, 61}, {32, 54}, {35, 66}, {40, 69}, {45, 71},
	})
	bank(true, pxShade, pxSlate, profile{
		{10, 49}, {14, 58}, {23, 53}, {26, 64}, {32, 67}, {37, 72},
	})
	bank(false, pxBlack, pxShade, profile{
		{9, 62}, {13, 72}, {22, 77}, {26, 85}, {35, 90}, {48, 96},
	})
	bank(true, pxBlack, pxShade, profile{
		{8, 44}, {12, 63}, {17, 69}, {26, 78}, {31, 81}, {39, 88}, {42, 94},
	})
}
