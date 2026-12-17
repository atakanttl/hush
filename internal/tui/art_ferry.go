package tui

import "hush/internal/dsp"

func (p *pixelCanvas) drawferry() {
	w, h, t := p.w, p.h, p.tick
	waves, wind := p.levels[dsp.ChanWaves], p.levels[dsp.ChanWind]
	shore, moon, r := h*54/100, w*4/5, max(2, min(w, h)/12)
	length := min(w*5/6, h*4/3)
	u := max(1, (length+11)/24)
	stern := (w-length)/2 + w/40
	bow := stern + length
	sea := h*72/100 + (abs(t%28-14)-7)*(80+waves)/800
	deck := sea - max(4, (length+5)/10)
	roof := deck - max(4, length/12+2)
	bridge := roof - max(3, length/16+1)

	// A moon in the clearing above the low bank of mist.
	p.rect(0, 0, w, shore/2, pxSky)
	p.rect(0, shore/2, w, shore, pxDusk)
	p.rect(0, shore*3/4, w, shore/4+1, pxHaze)
	for i := 0; i < w/6; i++ {
		p.dot(scatter(3*i)%w, scatter(3*i+1)%(shore/2), pxSlate)
	}
	for i := 0; i < w*h*p.levels[dsp.ChanRain]/18000; i++ {
		y := (scatter(i+87) + 2*t) % shore
		x := (scatter(i+192)%w + w - (t/2)%w) % w
		p.line(x, y, x-wind/55, y+1, pxDusk)
	}

	p.disk(moon, shore/3, r+1, pxDusk)
	p.disk(moon, shore/3, r, pxSnow)

	// The quay slips astern more slowly than the water.
	p.rect(0, shore, w, h-shore, pxWater)
	span, drift := 3*r, t/6
	for x := 0; x < w; x++ {
		ridge := r + abs((x+t/12)%(12*r)-6*r)/6
		p.rect(x, shore-ridge, 1, ridge, pxCloud)
	}
	p.rect(0, shore-1, w, 1, pxShade)
	for i := drift / span; i*span-drift < w; i++ {
		x, seed := i*span-drift, scatter(i+31)
		y := shore - 1 - seed%r
		p.rect(x, y, span-1, shore-y, pxShade)
		p.rect(x+1, y-1, span/2, 1, pxShade)
		if seed%5 != 0 {
			p.dot(x+span-2, shore-1, pxGold)
			p.rect(x+span-2, shore+1, 1+seed%2, 1, pxRust)
		}
		if i%7 == 0 {
			p.rect(x+r, shore-3*r, r, 3*r, pxShade)
			p.rect(x+r, shore-3*r, r, r/2, pxGold)
			p.rect(x+r-1, shore-3*r-1, r+2, 1, pxShade)
			p.dot(x+r+r/2, shore-3*r-2, pxShade)
		}
	}
	for i := 0; i < w*(h-shore)/34; i++ {
		x := (scatter(i+78)%w + w - (t/2)%w) % w
		y := shore + scatter(i+135)%(h-shore)
		p.rect(x, y, 1+scatter(i)%r, 1, pxShade)
	}
	for y := shore; y < h; y += 2 {
		x := moon + scatter(y)%r - r + abs((t/2+y)%6-3)
		p.rect(x, y, 1+scatter(y+1)%r, 1, pxSilver)
	}

	// Broken mirror of the dark hull and the saloon lights.
	for d := 0; d < h-sea; d++ {
		shift := (abs((t/2+d*2)%12-6) - 3) * (50 + waves) / 130
		x := stern + shift
		if d < (h-sea)/2 {
			p.rect(x+d/2, sea+d, length-d-2*u, 1, pxShade)
		}
		for j := 1; j <= 4; j++ {
			glint := scatter(d*41 + j)
			if glint%(h-sea) >= d {
				color := []byte{pxGold, pxFlame, pxRust}[min(2, 3*d/(h-sea)+glint%2)]
				p.rect(x+j*length/6, sea+d, 1+glint%(2*u+1), 1, color)
			}
		}
	}

	// Raked funnel, trailing exhaust and the mast above the wheelhouse.
	stack, mast := stern+length/3, stern+length*3/5
	for i := 0; i < length/4; i++ {
		phase := (i + 9 - t/(4-wind/35)%9) % 9
		p.disk(stack-i, bridge-1-i/3, u+phase/6, pxSlate)
	}
	for y := bridge - 1; y < roof; y++ {
		color := pxFlame
		if y < bridge+u-1 {
			color = pxBlack
		}
		x := stack + (y-bridge+1)/3
		p.rect(x, y, length/8, 1, color)
		p.rect(x, y, u, 1, pxRust)
	}
	p.rect(mast, bridge-length/8, 1, length/8, pxBlack)
	p.dot(mast, bridge-length/8, pxSnow)
	p.rect(mast-2*u, bridge-length/8+1, 2*u, u, pxFlame)

	// Two stepped decks with overhanging eaves and amber window bays.
	cabin := func(x, end, top, bottom, bays int) {
		p.rect(x, top, end-x, bottom-top, pxShade)
		p.rect(x-u, top, end-x+2*u, 1, pxSnow)
		p.rect(x, bottom-1, end-x, 1, pxSilver)
		for i := 0; i < bays; i++ {
			a, b := x+i*(end-x-1)/bays, x+(i+1)*(end-x-1)/bays
			p.rect(a+1, top+1, b-a-1, bottom-top-2, pxGold)
			if bottom-top > 3 {
				p.rect(a+1, bottom-2, b-a-1, 1, pxFlame)
			}
		}
	}
	cabin(stern+length/2, bow-length/4, bridge, roof, 3)
	cabin(stern+length/8, bow-length/5, roof, deck, 7)
	p.rect(stern+1, deck-1, length/8, 1, pxSilver)
	p.rect(bow-length/5, deck-1, length/5, 1, pxSilver)
	if u > 1 {
		p.rect(bow-length/5, deck-3, length/5-1, 1, pxSilver)
		for x := bow - 2; x > bow-length/5; x -= u + 1 {
			p.dot(x, deck-2, pxSilver)
		}
	}
	for y := deck; y < sea; y++ {
		inset := y - deck
		p.rect(stern+inset/2, y, length-2*inset, 1, pxBlack)
	}
	p.rect(stern, deck, length, 1, pxSlate)
	p.rect(bow-3*u, deck-1, 3*u, 1, pxBlack)
	p.rect(stern+u, sea-1, length-5*u, 1, pxRust)
	for i := 1; i <= 5; i++ {
		p.rect(stern+i*length/7, deck+(sea-deck)/2, (u+1)/2, 1, pxGold)
	}

	// A bow curl and two spreading ribbons of foam.
	p.rect(bow-5*u, sea, 3*u, 1, pxMint)
	p.rect(bow-3*u, sea-1, u+1, 1, pxSilver)
	for i := 0; i <= stern+length/3; i++ {
		x := stern + length/3 - i
		d := abs((i+10-t%10)%10-5) / 4
		p.dot(x, sea+d, pxMint)
		if x < stern && (i+7-t%7)%7 < 5 {
			p.dot(x, sea+1+(stern-x)/5+d, pxSilver)
		}
	}
}
