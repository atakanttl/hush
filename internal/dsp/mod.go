package dsp

import "math"

const (
	sinTableSize = 4096
	sinTableMask = sinTableSize - 1
)

var sinTable [sinTableSize + 1]float64

func init() {
	for i := 0; i <= sinTableSize; i++ {
		sinTable[i] = math.Sin(2.0 * math.Pi * float64(i) / float64(sinTableSize))
	}
}

// LookupSin evaluates sin(2*pi*phase) for phase in [0, 1) using a 4096-entry
// table with linear interpolation.
func LookupSin(phase float64) float64 {
	pos := phase * sinTableSize
	idx := int(pos)
	frac := pos - float64(idx)
	idx &= sinTableMask
	return sinTable[idx] + frac*(sinTable[idx+1]-sinTable[idx])
}

// Osc is a phase-wrapped sine oscillator keeping Phase strictly in [0, 1).
type Osc struct {
	Phase float64
}

// Step advances the oscillator by freq/sampleRate and returns the sine value
// at the current phase before advancing.
func (o *Osc) Step(freq, sampleRate float64) float64 {
	v := LookupSin(o.Phase)
	o.Phase += freq / sampleRate
	if o.Phase >= 1.0 {
		o.Phase -= math.Floor(o.Phase)
	} else if o.Phase < 0 {
		o.Phase -= math.Floor(o.Phase)
	}
	return v
}

// RaisedCosine returns a smooth S-curve in [0, 1] for u in [0, 1].
func RaisedCosine(u float64) float64 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	return 0.5 * (1.0 - math.Cos(math.Pi*u))
}

// SmoothRand is a smoothed-random modulator evaluated at block rate.
// Every T in [TMin, TMax] seconds, it chooses a new random target in [Lo, Hi]
// and transitions along a raised-cosine curve.
type SmoothRand struct {
	tMin, tMax float64
	lo, hi     float64
	start      float64
	target     float64
	elapsed    float64
	dur        float64
	value      float64
}

// NewSmoothRand creates and seeds a SmoothRand modulator mid-trajectory.
func NewSmoothRand(tMin, tMax, lo, hi float64, rng *RNG) SmoothRand {
	s := SmoothRand{
		tMin:   tMin,
		tMax:   tMax,
		lo:     lo,
		hi:     hi,
		start:  rng.Range(lo, hi),
		target: rng.Range(lo, hi),
		dur:    rng.Range(tMin, tMax),
	}
	s.elapsed = rng.Range(0, s.dur)
	s.value = s.eval()
	return s
}

func (s *SmoothRand) eval() float64 {
	u := s.elapsed / s.dur
	return s.start + (s.target-s.start)*RaisedCosine(u)
}

// Value returns the current modulator value without advancing.
func (s *SmoothRand) Value() float64 {
	return s.value
}

// Advance steps the modulator forward by dt seconds and returns the new value.
func (s *SmoothRand) Advance(dt float64, rng *RNG) float64 {
	s.elapsed += dt
	for s.elapsed >= s.dur {
		s.elapsed -= s.dur
		s.start = s.target
		s.target = rng.Range(s.lo, s.hi)
		s.dur = rng.Range(s.tMin, s.tMax)
		if s.dur <= 0 {
			s.dur = 1.0
		}
	}
	s.value = s.eval()
	return s.value
}

// SineLFO is a low-frequency sine oscillator with phase wrapped to [0, 1).
type SineLFO struct {
	freq  float64
	phase float64
}

// NewSineLFO creates a SineLFO with the given frequency in Hz and initial phase in [0, 1).
func NewSineLFO(freq, initPhase float64) SineLFO {
	p := initPhase - math.Floor(initPhase)
	return SineLFO{freq: freq, phase: p}
}

// Advance steps the LFO by dt seconds and returns sin(2*pi*phase).
func (l *SineLFO) Advance(dt float64) float64 {
	v := LookupSin(l.phase)
	l.phase += l.freq * dt
	if l.phase >= 1.0 {
		l.phase -= math.Floor(l.phase)
	}
	return v
}

// DBToLin converts decibels to linear amplitude gain.
func DBToLin(db float64) float64 {
	return math.Pow(10.0, db/20.0)
}
