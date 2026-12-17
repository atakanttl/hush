package dsp

import "math"

// OnePoleLP is a 1-pole low-pass filter.
type OnePoleLP struct {
	a float64
	y float64
}

// NewOnePoleLP returns a 1-pole LP with cutoff fc at sampleRate.
func NewOnePoleLP(fc, sampleRate float64) OnePoleLP {
	var f OnePoleLP
	f.SetCutoff(fc, sampleRate)
	return f
}

// SetCutoff updates the filter cutoff frequency.
func (f *OnePoleLP) SetCutoff(fc, sampleRate float64) {
	if fc <= 0 {
		f.a = 0
		return
	}
	if fc >= 0.49*sampleRate {
		f.a = 1
		return
	}
	f.a = 1.0 - math.Exp(-2.0*math.Pi*fc/sampleRate)
}

// Process filters a single sample.
func (f *OnePoleLP) Process(x float64) float64 {
	f.y += f.a * (x - f.y)
	return f.y
}

// OnePoleHP is a bilinear-transformed 1-pole high-pass filter
// with exact -3 dB cutoff at fc and unity gain at Nyquist.
type OnePoleHP struct {
	b0, b1, a1 float64
	x1, y1     float64
}

// NewOnePoleHP returns a 1-pole HP with cutoff fc at sampleRate.
func NewOnePoleHP(fc, sampleRate float64) OnePoleHP {
	var f OnePoleHP
	f.SetCutoff(fc, sampleRate)
	return f
}

// SetCutoff updates the filter cutoff frequency.
func (f *OnePoleHP) SetCutoff(fc, sampleRate float64) {
	if fc <= 0 {
		f.b0, f.b1, f.a1 = 1, 0, 0
		return
	}
	if fc >= 0.49*sampleRate {
		fc = 0.49 * sampleRate
	}
	k := math.Tan(math.Pi * fc / sampleRate)
	inv := 1.0 / (1.0 + k)
	f.b0 = inv
	f.b1 = -inv
	f.a1 = (k - 1.0) * inv
}

// Process filters a single sample.
func (f *OnePoleHP) Process(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 - f.a1*f.y1
	f.x1 = x
	f.y1 = y
	return y
}

// DCBlocker is a 1-pole high-pass filter used to remove DC offset.
type DCBlocker struct {
	hp OnePoleHP
}

// NewDCBlocker returns a DC blocker with cutoff fc (typically 20 Hz).
func NewDCBlocker(fc, sampleRate float64) DCBlocker {
	return DCBlocker{hp: NewOnePoleHP(fc, sampleRate)}
}

// Process filters a single sample.
func (d *DCBlocker) Process(x float64) float64 {
	return d.hp.Process(x)
}

// Biquad is a Direct Form II Transposed RBJ biquad filter for static filtering.
type Biquad struct {
	b0, b1, b2 float64
	a1, a2     float64
	z1, z2     float64
}

// Reset clears the filter delay state.
func (b *Biquad) Reset() {
	b.z1 = 0
	b.z2 = 0
}

// SetLowPass configures a 2nd-order RBJ low-pass filter.
func (b *Biquad) SetLowPass(fc, q, sampleRate float64) {
	fc = clampFreq(fc, sampleRate)
	w0 := 2.0 * math.Pi * fc / sampleRate
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / (2.0 * q)
	a0 := 1.0 + alpha
	invA0 := 1.0 / a0
	b.b0 = (1.0 - cosW) * 0.5 * invA0
	b.b1 = (1.0 - cosW) * invA0
	b.b2 = b.b0
	b.a1 = -2.0 * cosW * invA0
	b.a2 = (1.0 - alpha) * invA0
}

// SetHighPass configures a 2nd-order RBJ high-pass filter.
func (b *Biquad) SetHighPass(fc, q, sampleRate float64) {
	fc = clampFreq(fc, sampleRate)
	w0 := 2.0 * math.Pi * fc / sampleRate
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / (2.0 * q)
	a0 := 1.0 + alpha
	invA0 := 1.0 / a0
	b.b0 = (1.0 + cosW) * 0.5 * invA0
	b.b1 = -(1.0 + cosW) * invA0
	b.b2 = b.b0
	b.a1 = -2.0 * cosW * invA0
	b.a2 = (1.0 - alpha) * invA0
}

// SetBandPass configures a 2nd-order RBJ band-pass filter with 0 dB peak gain.
func (b *Biquad) SetBandPass(fc, q, sampleRate float64) {
	fc = clampFreq(fc, sampleRate)
	w0 := 2.0 * math.Pi * fc / sampleRate
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / (2.0 * q)
	a0 := 1.0 + alpha
	invA0 := 1.0 / a0
	b.b0 = alpha * invA0
	b.b1 = 0
	b.b2 = -alpha * invA0
	b.a1 = -2.0 * cosW * invA0
	b.a2 = (1.0 - alpha) * invA0
}

// Process filters a single sample.
func (b *Biquad) Process(x float64) float64 {
	y := b.b0*x + b.z1
	b.z1 = b.b1*x - b.a1*y + b.z2
	b.z2 = b.b2*x - b.a2*y
	return y
}

// SVF is a Topology-Preserving Transform (Zavalishin / Simper) state-variable
// filter that remains unconditionally stable under cutoff and Q modulation.
type SVF struct {
	g, k       float64
	a1, a2, a3 float64
	ic1eq      float64
	ic2eq      float64
}

// Set updates the SVF cutoff frequency and Q (intended to be called per block).
func (s *SVF) Set(fc, q, sampleRate float64) {
	fc = clampFreq(fc, sampleRate)
	if q < 0.5 {
		q = 0.5
	}
	if q > 20.0 {
		q = 20.0
	}
	s.g = math.Tan(math.Pi * fc / sampleRate)
	s.k = 1.0 / q
	s.a1 = 1.0 / (1.0 + s.g*(s.g+s.k))
	s.a2 = s.g * s.a1
	s.a3 = s.g * s.a2
}

// ProcessLP filters x and returns the low-pass output.
func (s *SVF) ProcessLP(x float64) float64 {
	v3 := x - s.ic2eq
	v1 := s.a1*s.ic1eq + s.a2*v3
	v2 := s.ic2eq + s.a2*s.ic1eq + s.a3*v3
	s.ic1eq = 2.0*v1 - s.ic1eq
	s.ic2eq = 2.0*v2 - s.ic2eq
	return v2
}

// ProcessBP filters x and returns the band-pass output normalized to 0 dB peak gain.
func (s *SVF) ProcessBP(x float64) float64 {
	v3 := x - s.ic2eq
	v1 := s.a1*s.ic1eq + s.a2*v3
	v2 := s.ic2eq + s.a2*s.ic1eq + s.a3*v3
	s.ic1eq = 2.0*v1 - s.ic1eq
	s.ic2eq = 2.0*v2 - s.ic2eq
	return s.k * v1
}

// ProcessHP filters x and returns the high-pass output.
func (s *SVF) ProcessHP(x float64) float64 {
	v3 := x - s.ic2eq
	v1 := s.a1*s.ic1eq + s.a2*v3
	v2 := s.ic2eq + s.a2*s.ic1eq + s.a3*v3
	s.ic1eq = 2.0*v1 - s.ic1eq
	s.ic2eq = 2.0*v2 - s.ic2eq
	return x - s.k*v1 - v2
}

func clampFreq(fc, sampleRate float64) float64 {
	if fc < 5.0 {
		return 5.0
	}
	maxF := 0.45 * sampleRate
	if fc > maxF {
		return maxF
	}
	return fc
}
