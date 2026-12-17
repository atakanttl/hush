package dsp

// PoissonScheduler schedules events with exponentially distributed inter-arrival
// times at a configurable mean rate (events/sec). Zero allocations.
type PoissonScheduler struct {
	remaining float64
	inited    bool
}

// Step advances by 1 sample at sampleRate with event rate (events/sec) and
// reports whether an event triggers on this sample.
func (p *PoissonScheduler) Step(rng *RNG, rate, sampleRate float64) bool {
	if rate <= 0 {
		return false
	}
	if !p.inited {
		p.remaining = rng.Exp(rate) * sampleRate
		p.inited = true
	}
	p.remaining -= 1.0
	if p.remaining <= 0 {
		p.remaining += rng.Exp(rate) * sampleRate
		if p.remaining < 1.0 {
			p.remaining = 1.0
		}
		return true
	}
	return false
}

// ClusterScheduler schedules Poisson-arriving clusters of 1..maxBurst events
// spaced uniformly between minGapSec and maxGapSec. Zero allocations.
type ClusterScheduler struct {
	clusterRate float64
	minBurst    int
	maxBurst    int
	minGapSec   float64
	maxGapSec   float64

	remaining float64
	burstLeft int
	inited    bool
}

// NewClusterScheduler creates a clustered Poisson event scheduler.
func NewClusterScheduler(clusterRate float64, minBurst, maxBurst int, minGapSec, maxGapSec float64) ClusterScheduler {
	return ClusterScheduler{
		clusterRate: clusterRate,
		minBurst:    minBurst,
		maxBurst:    maxBurst,
		minGapSec:   minGapSec,
		maxGapSec:   maxGapSec,
	}
}

// Step advances by 1 sample and reports whether an event triggers.
func (c *ClusterScheduler) Step(rng *RNG, sampleRate float64) bool {
	if c.clusterRate <= 0 {
		return false
	}
	if !c.inited {
		c.remaining = rng.Exp(c.clusterRate) * sampleRate
		c.inited = true
	}
	c.remaining -= 1.0
	if c.remaining > 0 {
		return false
	}
	if c.burstLeft > 0 {
		c.burstLeft--
		if c.burstLeft > 0 {
			c.remaining = rng.Range(c.minGapSec, c.maxGapSec) * sampleRate
		} else {
			c.remaining = rng.Exp(c.clusterRate) * sampleRate
		}
		return true
	}
	// Start a new cluster.
	span := c.maxBurst - c.minBurst + 1
	if span < 1 {
		span = 1
	}
	count := c.minBurst + rng.Intn(span)
	c.burstLeft = count - 1
	if c.burstLeft > 0 {
		c.remaining = rng.Range(c.minGapSec, c.maxGapSec) * sampleRate
	} else {
		c.remaining = rng.Exp(c.clusterRate) * sampleRate
	}
	return true
}

// VoiceSlot is the minimal interface for voice pool stealing helpers.
// Generators embed fixed arrays of concrete voice structs and use FindVoiceSlot
// to allocate or steal the quietest voice without heap allocations.
const VoiceReleaseThreshold = 1e-5 // -100 dB
