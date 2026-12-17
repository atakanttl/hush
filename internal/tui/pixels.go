package tui

import "hush/internal/dsp"

// A terminal cell holds two square pixels. Coordinates below are pixels,
// not character rows. Drawing helpers clip at all four edges.
type pixelCanvas struct {
	w, h, tick int
	resting    bool
	levels     [dsp.NumChannels]int
	pixels     []byte
}

const (
	pxSky    byte = iota // deep blue sky (default background)
	pxDusk               // lighter blue sky
	pxHaze               // lavender horizon
	pxCloud              // muted blue grey
	pxBlack              // near black silhouette
	pxShade              // dark indigo
	pxSlate              // medium slate blue
	pxSilver             // pale blue grey
	pxSnow               // ivory
	pxWater              // deep teal
	pxMint               // seafoam
	pxPine               // dark green
	pxLeaf               // sage
	pxRust               // dark rust
	pxFlame              // orange
	pxGold               // golden yellow
)

func (p *pixelCanvas) dot(x, y int, color byte) {
	if x >= 0 && x < p.w && y >= 0 && y < p.h {
		p.pixels[y*p.w+x] = color
	}
}
func (p *pixelCanvas) rect(x, y, w, h int, color byte) {
	for j := max(0, y); j < min(p.h, y+h); j++ {
		for i := max(0, x); i < min(p.w, x+w); i++ {
			p.pixels[j*p.w+i] = color
		}
	}
}
func (p *pixelCanvas) disk(x, y, r int, color byte) {
	for j := -r; j <= r; j++ {
		for i := -r; i <= r; i++ {
			if i*i+j*j <= r*r {
				p.dot(x+i, y+j, color)
			}
		}
	}
}
func (p *pixelCanvas) line(x, y, x2, y2 int, color byte) {
	n := max(1, abs(x2-x), abs(y2-y))
	for i := 0; i <= n; i++ {
		p.dot(x+(x2-x)*i/n, y+(y2-y)*i/n, color)
	}
}
