package dsp

// airTexture is a diffuse stereo band of noise. Independent slow changes on
// each side keep the texture moving without panning the entire sound source.
// Its random stream must not affect the timing of the underlying waves/gusts.
type airTexture struct {
	rng        RNG
	band       [2]Biquad
	drift      [2]SmoothRand
	gain, step [2]float64
}

func newAirTexture(seed uint64, center float64) airTexture {
	a := airTexture{rng: NewRNG(seed)}
	for i := range a.band {
		a.band[i].SetBandPass(center, 0.78, SampleRate)
		a.drift[i] = NewSmoothRand(0.28, 1.35, 0.55, 1.25, &a.rng)
	}
	return a
}

func (a *airTexture) prepare(n int, left, right float64) {
	for i, level := range [2]float64{left, right} {
		end := level * a.drift[i].Advance(float64(n)/SampleRate, &a.rng)
		a.step[i] = (end - a.gain[i]) / float64(n)
	}
}

func (a *airTexture) sample(side int) float64 {
	a.gain[side] += a.step[side]
	return a.band[side].Process(a.rng.Float()) * a.gain[side]
}
