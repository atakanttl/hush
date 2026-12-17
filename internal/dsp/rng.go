package dsp

import "math"

// SplitMix64 advances state x and returns a well-mixed 64-bit value.
func SplitMix64(x *uint64) uint64 {
	*x += 0x9e3779b97f4a7c15
	z := *x
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// RNG is a per-generator xorshift64* PRNG.
// Safe for use on the audio thread (zero allocations, no global state).
type RNG struct {
	s uint64
}

// NewRNG initializes a xorshift64* RNG from seed via splitmix64.
func NewRNG(seed uint64) RNG {
	x := seed
	s := SplitMix64(&x)
	if s == 0 {
		s = SplitMix64(&x)
	}
	if s == 0 {
		s = 0x9e3779b97f4a7c15
	}
	return RNG{s: s}
}

// Next returns the next 64-bit pseudo-random integer.
func (r *RNG) Next() uint64 {
	x := r.s
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	r.s = x
	return x * 0x2545F4914F6CDD1D
}

// Float01 returns a uniform float64 in [0, 1).
func (r *RNG) Float01() float64 {
	return float64(r.Next()>>11) * (1.0 / (1 << 53))
}

// Float returns a uniform float64 in [-1, 1).
func (r *RNG) Float() float64 {
	return r.Float01()*2.0 - 1.0
}

// Range returns a uniform float64 in [lo, hi).
func (r *RNG) Range(lo, hi float64) float64 {
	return lo + (hi-lo)*r.Float01()
}

// LogRange returns a log-uniform float64 in [lo, hi) for lo > 0, hi >= lo.
func (r *RNG) LogRange(lo, hi float64) float64 {
	return lo * math.Pow(hi/lo, r.Float01())
}

// Exp returns an exponentially distributed random variate with mean 1/rate.
func (r *RNG) Exp(rate float64) float64 {
	// 1.0 - Float01() is strictly in (0, 1], avoiding log(0).
	return -math.Log(1.0-r.Float01()) / rate
}

// Intn returns a uniform integer in [0, n) for n > 0.
func (r *RNG) Intn(n int) int {
	if n <= 1 {
		return 0
	}
	return int(r.Next() % uint64(n))
}
