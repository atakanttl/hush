package analysis

import (
	"math"
	"math/cmplx"
	"sort"
)

// FFT computes an in-place radix-2 Cooley-Tukey FFT.
// len(x) must be a power of 2.
func FFT(x []complex128) {
	n := len(x)
	if n <= 1 {
		return
	}
	if n&(n-1) != 0 {
		panic("analysis.FFT: length must be a power of 2")
	}

	// Bit-reversal permutation.
	j := 0
	for i := 1; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}

	// Iterative Danielson-Lanczos butterflies.
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		angle := -2.0 * math.Pi / float64(size)
		wStep := complex(math.Cos(angle), math.Sin(angle))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := 0; k < half; k++ {
				u := x[start+k]
				v := w * x[start+k+half]
				x[start+k] = u + v
				x[start+k+half] = u - v
				w *= wStep
			}
		}
	}
}

// WelchPSD computes the one-sided Power Spectral Density using Welch's method
// with a Hann window of length nfft (must be a power of 2; default 8192 if <= 0)
// and 50% overlap. Returns frequencies in Hz and PSD in units^2/Hz.
func WelchPSD(samples []float64, sampleRate float64, nfft int) (freqs, psd []float64) {
	if nfft <= 0 {
		nfft = 8192
	}
	if nfft&(nfft-1) != 0 {
		panic("analysis.WelchPSD: nfft must be a power of 2")
	}
	bins := nfft/2 + 1
	freqs = make([]float64, bins)
	psd = make([]float64, bins)
	for k := 0; k < bins; k++ {
		freqs[k] = float64(k) * sampleRate / float64(nfft)
	}
	if len(samples) < nfft {
		return freqs, psd
	}

	win := make([]float64, nfft)
	winPower := 0.0
	for i := 0; i < nfft; i++ {
		w := 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(nfft)))
		win[i] = w
		winPower += w * w
	}

	step := nfft / 2
	buf := make([]complex128, nfft)
	segs := 0
	for start := 0; start+nfft <= len(samples); start += step {
		for i := 0; i < nfft; i++ {
			buf[i] = complex(samples[start+i]*win[i], 0)
		}
		FFT(buf)
		for k := 0; k < bins; k++ {
			mag := cmplx.Abs(buf[k])
			psd[k] += mag * mag
		}
		segs++
	}

	if segs > 0 {
		scale := 1.0 / (float64(segs) * sampleRate * winPower)
		for k := 0; k < bins; k++ {
			p := psd[k] * scale
			if k > 0 && k < bins-1 {
				p *= 2.0
			}
			psd[k] = p
		}
	}
	return freqs, psd
}

// SpectralSlopeDBPerOct fits the PSD slope in dB/octave between fLow and fHigh
// using 1/f-weighted least squares in (log2(f), 10*log10(psd)) space so each
// octave contributes equally.
func SpectralSlopeDBPerOct(freqs, psd []float64, fLow, fHigh float64) float64 {
	var sw, sx, sy, sxx, sxy float64
	for i := 0; i < len(freqs); i++ {
		f := freqs[i]
		if f < fLow || f > fHigh || f <= 0 {
			continue
		}
		p := psd[i]
		if p <= 0 {
			continue
		}
		w := 1.0 / f
		x := math.Log2(f)
		y := 10.0 * math.Log10(p)
		sw += w
		sx += w * x
		sy += w * y
		sxx += w * x * x
		sxy += w * x * y
	}
	denom := sw*sxx - sx*sx
	if denom == 0 {
		return 0
	}
	return (sw*sxy - sx*sy) / denom
}

// BandPower integrates PSD over [fLow, fHigh].
func BandPower(freqs, psd []float64, fLow, fHigh float64) float64 {
	if len(freqs) < 2 {
		return 0
	}
	df := freqs[1] - freqs[0]
	sum := 0.0
	for i, f := range freqs {
		if f >= fLow && f <= fHigh {
			sum += psd[i] * df
		}
	}
	return sum
}

// GoertzelPower returns the normalized Hann-windowed power at targetFreq.
func GoertzelPower(samples []float64, sampleRate, targetFreq float64) float64 {
	n := len(samples)
	if n == 0 {
		return 0
	}
	omega := 2.0 * math.Pi * targetFreq / sampleRate
	cosW := math.Cos(omega)
	sinW := math.Sin(omega)
	coeff := 2.0 * cosW

	var s0, s1, s2 float64
	invN := 2.0 * math.Pi / float64(n)
	winSum := 0.0
	for i, x := range samples {
		w := 0.5 * (1.0 - math.Cos(invN*float64(i)))
		winSum += w
		s0 = x*w + coeff*s1 - s2
		s2 = s1
		s1 = s0
	}
	re := s1 - s2*cosW
	im := s2 * sinW
	if winSum == 0 {
		return 0
	}
	// Normalized so a unit-amplitude sine wave yields power ~0.5 (amplitude^2 / 2).
	norm := 2.0 / (winSum * winSum)
	return (re*re + im*im) * norm
}

// GoertzelPeakFreq searches [fMin, fMax] for the frequency with maximum
// Goertzel power using a coarse grid followed by golden-section refinement.
func GoertzelPeakFreq(samples []float64, sampleRate, fMin, fMax float64, coarseSteps int) (peakFreq, peakPower float64) {
	if coarseSteps < 4 {
		coarseSteps = 4
	}
	step := (fMax - fMin) / float64(coarseSteps)
	bestF := fMin
	bestP := -1.0
	for i := 0; i <= coarseSteps; i++ {
		f := fMin + float64(i)*step
		p := GoertzelPower(samples, sampleRate, f)
		if p > bestP {
			bestP = p
			bestF = f
		}
	}

	// Golden-section search around bestF.
	a := math.Max(fMin, bestF-step)
	b := math.Min(fMax, bestF+step)
	const invPhi = 0.6180339887498949
	c := b - (b-a)*invPhi
	d := a + (b-a)*invPhi
	fc := GoertzelPower(samples, sampleRate, c)
	fd := GoertzelPower(samples, sampleRate, d)
	for iter := 0; iter < 30; iter++ {
		if fc > fd {
			b = d
			d = c
			fd = fc
			c = b - (b-a)*invPhi
			fc = GoertzelPower(samples, sampleRate, c)
		} else {
			a = c
			c = d
			fc = fd
			d = a + (b-a)*invPhi
			fd = GoertzelPower(samples, sampleRate, d)
		}
	}
	peakFreq = 0.5 * (a + b)
	peakPower = GoertzelPower(samples, sampleRate, peakFreq)
	return peakFreq, peakPower
}

type biquad struct {
	b0, b1, b2 float64
	a1, a2     float64
	z1, z2     float64
}

func (b *biquad) process(x float64) float64 {
	y := b.b0*x + b.z1
	b.z1 = b.b1*x - b.a1*y + b.z2
	b.z2 = b.b2*x - b.a2*y
	return y
}

// KWeightingBiquads returns the two ITU-R BS.1770-4 K-weighting biquad stages
// (pre-filter high shelf and RLB high-pass) computed for the given sample rate.
func KWeightingBiquads(sampleRate float64) (stage1, stage2 biquad) {
	// Stage 1: Acoustic head-effect high-shelf pre-filter.
	const (
		f0Shelf = 1681.974450955533
		gShelf  = 3.999843853973347
		qShelf  = 0.7071752369554196
	)
	k1 := math.Tan(math.Pi * f0Shelf / sampleRate)
	vh := math.Pow(10.0, gShelf/20.0)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1.0 + k1/qShelf + k1*k1
	stage1 = biquad{
		b0: (vh + vb*k1/qShelf + k1*k1) / a0,
		b1: 2.0 * (k1*k1 - vh) / a0,
		b2: (vh - vb*k1/qShelf + k1*k1) / a0,
		a1: 2.0 * (k1*k1 - 1.0) / a0,
		a2: (1.0 - k1/qShelf + k1*k1) / a0,
	}

	// Stage 2: RLB high-pass filter.
	const (
		f0HP = 38.13547087602444
		qHP  = 0.5003270373238773
	)
	k2 := math.Tan(math.Pi * f0HP / sampleRate)
	a0HP := 1.0 + k2/qHP + k2*k2
	stage2 = biquad{
		b0: 1.0,
		b1: -2.0,
		b2: 1.0,
		a1: 2.0 * (k2*k2 - 1.0) / a0HP,
		a2: (1.0 - k2/qHP + k2*k2) / a0HP,
	}
	return stage1, stage2
}

// LoudnessLKFS computes ungated ITU-R BS.1770 K-weighted integrated loudness
// in LKFS for a stereo signal (l, r) at sampleRate.
func LoudnessLKFS(l, r []float64, sampleRate float64) float64 {
	n := len(l)
	if len(r) < n {
		n = len(r)
	}
	if n == 0 {
		return math.Inf(-1)
	}
	s1L, s2L := KWeightingBiquads(sampleRate)
	s1R, s2R := KWeightingBiquads(sampleRate)

	var sumL, sumR float64
	for i := 0; i < n; i++ {
		yl := s2L.process(s1L.process(l[i]))
		yr := s2R.process(s1R.process(r[i]))
		sumL += yl * yl
		sumR += yr * yr
	}
	meanSq := (sumL + sumR) / float64(n)
	if meanSq <= 0 {
		return math.Inf(-1)
	}
	return -0.691 + 10.0*math.Log10(meanSq)
}

// PearsonCorr computes the Pearson correlation coefficient between x and y.
func PearsonCorr(x, y []float64) float64 {
	n := len(x)
	if len(y) < n {
		n = len(y)
	}
	if n == 0 {
		return 0
	}
	var mx, my float64
	for i := 0; i < n; i++ {
		mx += x[i]
		my += y[i]
	}
	mx /= float64(n)
	my /= float64(n)

	var cov, vx, vy float64
	for i := 0; i < n; i++ {
		dx := x[i] - mx
		dy := y[i] - my
		cov += dx * dy
		vx += dx * dx
		vy += dy * dy
	}
	denom := math.Sqrt(vx * vy)
	if denom == 0 {
		return 0
	}
	return cov / denom
}

// LowPassButterworth4 applies a 4th-order Butterworth low-pass filter at fc.
func LowPassButterworth4(samples []float64, sampleRate, fc float64) []float64 {
	out := make([]float64, len(samples))
	b1 := butterworthLP(fc, 0.541196100146197, sampleRate)
	b2 := butterworthLP(fc, 1.3065629648763766, sampleRate)
	for i, x := range samples {
		out[i] = b2.process(b1.process(x))
	}
	return out
}

func butterworthLP(fc, q, fs float64) biquad {
	w0 := 2.0 * math.Pi * fc / fs
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / (2.0 * q)
	a0 := 1.0 + alpha
	return biquad{
		b0: (1.0 - cosW) * 0.5 / a0,
		b1: (1.0 - cosW) / a0,
		b2: (1.0 - cosW) * 0.5 / a0,
		a1: -2.0 * cosW / a0,
		a2: (1.0 - alpha) / a0,
	}
}

// ClickFlag describes a 1 ms window flagged by the click detector.
type ClickFlag struct {
	WindowIdx int
	SampleIdx int
	Energy    float64
	Median    float64
	Ratio     float64
}

// DetectClicks computes the second difference d[n] = x[n] - 2*x[n-1] + x[n-2],
// aggregates its energy in 1 ms windows, and flags any window whose energy
// exceeds 15x the median of the surrounding ±250 ms windows.
func DetectClicks(samples []float64, sampleRate float64) []ClickFlag {
	winSamples := int(math.Round(sampleRate * 0.001))
	if winSamples < 1 || len(samples) < winSamples+2 {
		return nil
	}
	numWins := len(samples) / winSamples
	energies := make([]float64, numWins)

	for w := 0; w < numWins; w++ {
		start := w * winSamples
		end := start + winSamples
		var e float64
		for i := start; i < end; i++ {
			if i < 2 {
				continue
			}
			d := samples[i] - 2.0*samples[i-1] + samples[i-2]
			e += d * d
		}
		energies[w] = e
	}

	const radius = 250 // ±250 ms = ±250 windows
	const threshold = 15.0
	const noiseFloor = 1e-14

	scratch := make([]float64, 0, 2*radius+1)
	var flags []ClickFlag
	for w := 0; w < numWins; w++ {
		e := energies[w]
		if e <= noiseFloor {
			continue
		}
		lo := w - radius
		if lo < 0 {
			lo = 0
		}
		hi := w + radius
		if hi >= numWins {
			hi = numWins - 1
		}
		scratch = scratch[:0]
		for j := lo; j <= hi; j++ {
			scratch = append(scratch, energies[j])
		}
		sort.Float64s(scratch)
		med := scratch[len(scratch)/2]
		if med <= noiseFloor {
			// If surrounding median is at noise floor, only flag if e is genuinely
			// large (e.g. abrupt discontinuity into/from silence).
			if e > 1e-6 {
				flags = append(flags, ClickFlag{
					WindowIdx: w,
					SampleIdx: w * winSamples,
					Energy:    e,
					Median:    med,
					Ratio:     math.Inf(1),
				})
			}
			continue
		}
		if e > threshold*med {
			flags = append(flags, ClickFlag{
				WindowIdx: w,
				SampleIdx: w * winSamples,
				Energy:    e,
				Median:    med,
				Ratio:     e / med,
			})
		}
	}
	return flags
}

// RMSEnvelope computes the RMS energy in non-overlapping windows of winSamples.
func RMSEnvelope(samples []float64, winSamples int) []float64 {
	if winSamples <= 0 || len(samples) < winSamples {
		return nil
	}
	n := len(samples) / winSamples
	env := make([]float64, n)
	for i := 0; i < n; i++ {
		start := i * winSamples
		var sum float64
		for j := 0; j < winSamples; j++ {
			v := samples[start+j]
			sum += v * v
		}
		env[i] = math.Sqrt(sum / float64(winSamples))
	}
	return env
}

// Autocorrelation computes the normalized mean-removed autocorrelation up to maxLag.
func Autocorrelation(x []float64, maxLag int) []float64 {
	n := len(x)
	if n == 0 || maxLag < 0 {
		return nil
	}
	if maxLag >= n {
		maxLag = n - 1
	}
	var mean float64
	for _, v := range x {
		mean += v
	}
	mean /= float64(n)

	var variance float64
	for _, v := range x {
		d := v - mean
		variance += d * d
	}
	ac := make([]float64, maxLag+1)
	if variance == 0 {
		return ac
	}
	for lag := 0; lag <= maxLag; lag++ {
		var sum float64
		for i := 0; i < n-lag; i++ {
			sum += (x[i] - mean) * (x[i+lag] - mean)
		}
		ac[lag] = sum / variance
	}
	return ac
}

// Percentile returns the p-th percentile (p in [0, 100]) of x.
func Percentile(x []float64, p float64) float64 {
	if len(x) == 0 {
		return 0
	}
	cp := make([]float64, len(x))
	copy(cp, x)
	sort.Float64s(cp)
	if p <= 0 {
		return cp[0]
	}
	if p >= 100 {
		return cp[len(cp)-1]
	}
	idx := (p / 100.0) * float64(len(cp)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	frac := idx - float64(lo)
	return cp[lo]*(1-frac) + cp[hi]*frac
}

// SpectralCentroid computes the magnitude-weighted spectral centroid in Hz
// using a Hann-windowed FFT (zero-padded/truncated to power of 2).
func SpectralCentroid(samples []float64, sampleRate float64) float64 {
	n := 1
	for n < len(samples) {
		n <<= 1
	}
	buf := make([]complex128, n)
	for i := 0; i < len(samples); i++ {
		w := 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(len(samples))))
		buf[i] = complex(samples[i]*w, 0)
	}
	FFT(buf)
	bins := n/2 + 1
	var num, den float64
	for k := 1; k < bins; k++ {
		f := float64(k) * sampleRate / float64(n)
		mag := cmplx.Abs(buf[k])
		num += f * mag
		den += mag
	}
	if den == 0 {
		return 0
	}
	return num / den
}

// StdDev returns the standard deviation of x.
func StdDev(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	var mean float64
	for _, v := range x {
		mean += v
	}
	mean /= float64(len(x))
	var sum float64
	for _, v := range x {
		d := v - mean
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(x)))
}

// Peak returns the maximum absolute sample value.
func Peak(samples []float64) float64 {
	var p float64
	for _, x := range samples {
		if a := math.Abs(x); a > p {
			p = a
		}
	}
	return p
}
