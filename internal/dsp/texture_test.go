package dsp

import "testing"

func TestFoamFollowsCrest(t *testing.T) {
	// The largest stereo time offset must still leave both sides quiet at
	// the wave boundary, and the hiss must linger after the .35 crest.
	for _, skew := range []float64{-0.048, 0, 0.048} {
		if foamEnvelope(skew) != 0 || foamEnvelope(1+skew) != 0 {
			t.Fatal("foam crosses wave boundary")
		}
		if foamEnvelope(.45+skew) <= foamEnvelope(.35+skew) || foamEnvelope(.65+skew) < .35 {
			t.Fatal("whitewater should trail the swell")
		}
	}
}

func TestRainVoiceReuse(t *testing.T) {
	g := NewRainGen(42)
	g.triggerDrop()
	v := &g.voices[0]
	if v.bodyMix <= 0 {
		t.Fatal("large drop missing impact")
	}
	v.active = false
	g.triggerMicro()
	if !v.active || v.bodyMix != 0 || v.hasPlink {
		t.Fatal("micro-impact inherited a large drop's layers")
	}
}
