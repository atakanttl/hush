package tui

import "hush/internal/dsp"

func (p *pixelCanvas) drawrain() {
	w, h, t := p.w, p.h, p.tick
	street := h * 3 / 5
	u := max(1, h/32)
	bay := max(7, h/5)
	floor := max(7, h/6)
	rain := min(100, max(0, p.levels[dsp.ChanRain]))

	// A wedge of luminous sky between successive rows of rooftops.
	p.rect(0, 0, w, street, pxSky)
	p.rect(0, street/5, w, street, pxDusk)
	p.rect(0, street/2, w, street, pxHaze)
	for layer, color := range []byte{pxCloud, pxSlate, pxShade} {
		for x := 0; x < w; {
			s := scatter(x + 91*layer)
			b := bay/2 + s%bay
			y := street*(6+layer)/10 - s/13%floor - abs(x+b/2-w*11/20)*street/w
			p.rect(x, y, b, street-y, color)
			p.rect(x+b/3, y-2*u, 2*u, 2*u, color)
			if s%3 == 0 {
				p.rect(x+b/3, y-5*u, 1, 5*u, color)
			}
			for j := y + 2*u; j < street-u; j += 3 * u {
				if scatter(j+x*31)%3 == 0 {
					p.rect(x+u, j, 2*u, u, pxHaze)
				}
			}
			x += b
		}
	}

	// Mirror the architecture, but not the lighting, across the alley.
	for side, edge := range []int{w * 2 / 5, w / 3} {
		block := func(x, y, width, height int, c byte) {
			if side == 1 {
				x = w - x - width
			}
			p.rect(x, y, width, height, c)
		}
		roof := side*street/5 - u
		block(0, roof, edge, street-roof, pxBlack)
		block(edge/2, roof-3*u, 3*u, 3*u, pxBlack)
		block(0, roof, edge+u, u, pxBlack)
		block(edge-u, roof+u, u, street-roof-u, pxSlate)
		for row, y := 0, street-floor; y > roof; row, y = row+1, y-floor {
			block(0, y, edge-u, floor-1, pxShade)
			for col, x := 0, edge-bay; x > -bay; col, x = col+1, x-bay {
				s := scatter(17*row + col*73 + side*101)
				glow, light := pxWater, pxMint
				if (side+row+col)%3 == 1 {
					glow, light = pxFlame, pxGold
				}
				if (col != 0 || row > 0) && s%3 == 0 {
					glow, light = pxBlack, pxSlate
				}
				ww, wh := bay-3*u, floor-3*u
				block(x, y+u, ww, wh, glow)
				block(x, y+2*u, ww, wh-u, light)
				block(x+ww/2, y+u, 1, wh, pxBlack)
				block(x-u, y+u+wh, ww+2*u, u, pxBlack)
			}
		}
	}
	p.rect(0, street-u, w, u, pxBlack)

	// Broken mirror: adjacent scanlines share a swell but catch different glints.
	for d := 0; d < h-street; d++ {
		y := street + d
		src := street - 1 - d*(street-1)/(h-street)
		shift := scatter(d/2+t/4)%(2*u+1) - u
		for x := 0; x < w; x++ {
			s := scatter(137*d + x/(4*u) + t/3)
			xx := min(w-1, max(0, x+shift+s%3-1))
			c := p.pixels[src*w+xx]
			switch c {
			case pxGold, pxFlame:
				if s%3 != 0 {
					c = pxRust
				}
			case pxMint, pxWater:
				if s%3 != 0 {
					c = pxWater
				}
			case pxBlack, pxShade:
				c = pxBlack
			default:
				c = pxShade
			}
			if scatter(d+51)%5 == 0 {
				c = pxSky
			}
			p.dot(x, y, c)
		}
	}

	// Use the effective level so muting rain clears both streaks and splashes.
	for i := 0; i < (max(2, w/(16*u))+3)*rain/100; i++ {
		age := (t + i*5) % 14
		if age > 9 {
			continue
		}
		s := scatter(67*i + (t+i*5)/14)
		x, y := s%w, street+2+s/97%(h-street-4)
		r := 1 + age*u/2
		c := pxSilver
		if age > 3 {
			c = pxSlate
		}
		p.rect(x-r/2, y-1, r, 1, c)
		p.rect(x-r/2, y+1, r, 1, c)
		p.dot(x-r, y, c)
		p.dot(x+r, y, c)
	}
	wind := p.levels[dsp.ChanWind]
	for i := 0; i < w*h*rain/(3000*u*u); i++ {
		s := scatter(313*i + 7)
		speed, c := 2*u, pxSlate
		if i%4 == 0 {
			speed, c = 4*u, pxSilver
		}
		x := (s%w + w - t*speed*wind/280%w) % w
		y := (s/97 + t*speed) % h
		p.line(x, y, x-speed*wind/280, y+speed/2, c)
	}
}
