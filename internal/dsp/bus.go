package dsp

import "math"

const (
	compThresholdDB  = -6.0
	compRatio        = 3.0
	compKneeDB       = 6.0
	compAttackSec    = 0.005
	compReleaseSec   = 0.500
	ClipperThreshold = 0.7

	warmthPivotHz = 1000.0
	warmthMaxDB   = 4.0
	warmthRampSec = 0.050
)

// SoftClip applies a C1-continuous soft-knee safety clipper:
// linear below ClipperThreshold (0.7), tanh compression above, strictly < 1.0.
func SoftClip(x float64) float64 {
	ax := math.Abs(x)
	if ax <= ClipperThreshold {
		return x
	}
	const margin = 1.0 - ClipperThreshold
	y := ClipperThreshold + margin*math.Tanh((ax-ClipperThreshold)/margin)
	if x < 0 {
		return -y
	}
	return y
}

// BusStats tracks optional diagnostics on the master bus (used by tests).
type BusStats struct {
	TotalSamples    uint64
	ClippedSamples  uint64 // samples with |preClip| > ClipperThreshold
	GainRedDBSum    float64
	GainRedBlocks   uint64
	MaxSampleAbsOut float64
}

// MeanGainReductionDB returns the mean compressor gain reduction in positive dB.
func (s BusStats) MeanGainReductionDB() float64 {
	if s.GainRedBlocks == 0 {
		return 0
	}
	return s.GainRedDBSum / float64(s.GainRedBlocks)
}

// ClippedFraction returns the fraction of samples exceeding ClipperThreshold.
func (s BusStats) ClippedFraction() float64 {
	if s.TotalSamples == 0 {
		return 0
	}
	return float64(s.ClippedSamples) / float64(s.TotalSamples)
}

// MasterBus implements the master warmth tilt EQ, stereo-linked peak
// compressor, and soft-knee safety clipper.
type MasterBus struct {
	sampleRate float64
	attCoeff   float64
	relCoeff   float64
	env        float64
	prevGain   float64

	// 1st-order TPT warmth tilt EQ around 1 kHz (±4 dB at ±1.0).
	tiltK         float64
	curWarmth     float64
	targetWarmth  float64
	warmthRem     int
	tiltG         float64
	tiltInvA      float64
	tiltDiffA     float64
	tiltSL        float64
	tiltSR        float64

	recordStats bool
	stats       BusStats
}

// NewMasterBus initializes the master bus for sampleRate.
func NewMasterBus(sampleRate float64) MasterBus {
	k := math.Tan(math.Pi * warmthPivotHz / sampleRate)
	b := MasterBus{
		sampleRate: sampleRate,
		attCoeff:   math.Exp(-1.0 / (compAttackSec * sampleRate)),
		relCoeff:   math.Exp(-1.0 / (compReleaseSec * sampleRate)),
		prevGain:   1.0,
		tiltK:      k,
	}
	b.tiltG, b.tiltInvA, b.tiltDiffA = tiltCoeffs(k, 0)
	return b
}

// tiltCoeffs computes TPT 1st-order tilt EQ coefficients for pivot tangent k
// and warmth amount in [-1, 1] (+1 = +4 dB low / -4 dB high, -1 = -4 dB low / +4 dB high).
func tiltCoeffs(k, amount float64) (G, invA, diffA float64) {
	if amount == 0 {
		return k / (1.0 + k), 1.0, 0.0
	}
	a := math.Pow(10.0, (warmthMaxDB*amount)/20.0)
	invA = 1.0 / a
	diffA = a - invA
	g := k / a
	G = g / (1.0 + g)
	return G, invA, diffA
}

// SetTargetWarmth schedules a 50 ms smooth ramp to amount in [-1, 1].
// Must only be called on the audio thread.
func (b *MasterBus) SetTargetWarmth(amount float64) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		amount = 0
	} else if amount < -1.0 {
		amount = -1.0
	} else if amount > 1.0 {
		amount = 1.0
	}
	if amount == b.targetWarmth {
		return
	}
	b.targetWarmth = amount
	frames := int(math.Round(warmthRampSec * b.sampleRate))
	if frames < 1 {
		frames = 1
	}
	b.warmthRem = frames
}

// AdvanceSilent settles the warmth ramp during silent blocks without processing audio.
func (b *MasterBus) AdvanceSilent(n int) {
	if b.warmthRem <= 0 {
		return
	}
	if n >= b.warmthRem {
		b.curWarmth = b.targetWarmth
		b.warmthRem = 0
	} else {
		b.curWarmth += (b.targetWarmth - b.curWarmth) * (float64(n) / float64(b.warmthRem))
		b.warmthRem -= n
	}
	b.tiltG, b.tiltInvA, b.tiltDiffA = tiltCoeffs(b.tiltK, b.curWarmth)
	b.tiltSL = 0
	b.tiltSR = 0
}

func (b *MasterBus) processWarmth(l, r []float64) {
	n := len(l)
	if b.warmthRem <= 0 {
		if b.curWarmth == 0 {
			b.tiltSL = 0
			b.tiltSR = 0
			return
		}
		G := b.tiltG
		invA := b.tiltInvA
		diffA := b.tiltDiffA
		sL := b.tiltSL
		sR := b.tiltSR
		for i := 0; i < n; i++ {
			xl := l[i]
			vl := (xl - sL) * G
			lpl := vl + sL
			sL = lpl + vl
			l[i] = invA*xl + diffA*lpl

			xr := r[i]
			vr := (xr - sR) * G
			lpr := vr + sR
			sR = lpr + vr
			r[i] = invA*xr + diffA*lpr
		}
		b.tiltSL = sL
		b.tiltSR = sR
		return
	}

	gStart, invAStart, diffAStart := b.tiltG, b.tiltInvA, b.tiltDiffA
	if n >= b.warmthRem {
		b.curWarmth = b.targetWarmth
		b.warmthRem = 0
	} else {
		b.curWarmth += (b.targetWarmth - b.curWarmth) * (float64(n) / float64(b.warmthRem))
		b.warmthRem -= n
	}
	gEnd, invAEnd, diffAEnd := tiltCoeffs(b.tiltK, b.curWarmth)
	b.tiltG, b.tiltInvA, b.tiltDiffA = gEnd, invAEnd, diffAEnd

	invN := 1.0 / float64(n)
	gStep := (gEnd - gStart) * invN
	invAStep := (invAEnd - invAStart) * invN
	diffAStep := (diffAEnd - diffAStart) * invN

	G := gStart
	invA := invAStart
	diffA := diffAStart
	sL := b.tiltSL
	sR := b.tiltSR
	for i := 0; i < n; i++ {
		G += gStep
		invA += invAStep
		diffA += diffAStep

		xl := l[i]
		vl := (xl - sL) * G
		lpl := vl + sL
		sL = lpl + vl
		l[i] = invA*xl + diffA*lpl

		xr := r[i]
		vr := (xr - sR) * G
		lpr := vr + sR
		sR = lpr + vr
		r[i] = invA*xr + diffA*lpr
	}
	b.tiltSL = sL
	b.tiltSR = sR
	if b.warmthRem == 0 && b.curWarmth == 0 {
		b.tiltSL = 0
		b.tiltSR = 0
	}
}

// compGainDB computes the gain reduction in dB (<= 0) for a given peak envelope.
func compGainDB(env float64) float64 {
	if env <= 1e-12 {
		return 0
	}
	inDB := 20.0 * math.Log10(env)
	over := inDB - compThresholdDB
	const halfKnee = compKneeDB * 0.5
	const slope = (1.0 / compRatio) - 1.0 // -2/3

	if over <= -halfKnee {
		return 0
	}
	if over >= halfKnee {
		return slope * over
	}
	t := over + halfKnee
	return slope * t * t / (2.0 * compKneeDB)
}

// Process applies the master warmth tilt EQ, stereo-linked compressor, and
// soft clipper in place over l and r.
func (b *MasterBus) Process(l, r []float64) {
	n := len(l)
	if n == 0 {
		return
	}

	b.processWarmth(l, r)

	// Update stereo-linked peak envelope follower across the block.
	env := b.env
	att := b.attCoeff
	rel := b.relCoeff
	attOne := 1.0 - att
	relOne := 1.0 - rel
	for i := 0; i < n; i++ {
		al := math.Abs(l[i])
		ar := math.Abs(r[i])
		pk := al
		if ar > pk {
			pk = ar
		}
		if pk > env {
			env = att*env + attOne*pk
		} else {
			env = rel*env + relOne*pk
		}
	}
	b.env = env

	grDB := compGainDB(env)
	targetGain := math.Pow(10.0, grDB/20.0)
	gStart := b.prevGain
	gStep := (targetGain - gStart) / float64(n)
	b.prevGain = targetGain

	if b.recordStats {
		b.stats.GainRedDBSum += -grDB
		b.stats.GainRedBlocks++
		b.stats.TotalSamples += uint64(n) * 2
	}

	g := gStart
	for i := 0; i < n; i++ {
		g += gStep
		xl := l[i] * g
		xr := r[i] * g
		if b.recordStats {
			if math.Abs(xl) > ClipperThreshold {
				b.stats.ClippedSamples++
			}
			if math.Abs(xr) > ClipperThreshold {
				b.stats.ClippedSamples++
			}
		}
		yl := SoftClip(xl)
		yr := SoftClip(xr)
		if b.recordStats {
			if a := math.Abs(yl); a > b.stats.MaxSampleAbsOut {
				b.stats.MaxSampleAbsOut = a
			}
			if a := math.Abs(yr); a > b.stats.MaxSampleAbsOut {
				b.stats.MaxSampleAbsOut = a
			}
		}
		l[i] = yl
		r[i] = yr
	}
}
