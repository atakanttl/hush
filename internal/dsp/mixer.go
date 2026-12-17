package dsp

import (
	"encoding/binary"
	"math"
	"strings"
	"sync/atomic"
	"time"
)

const (
	SampleRate  = 44100
	MaxBlock    = 256
	NumChannels = 10
)

// Channel identifies one of the 10 procedural soundscape generators.
type Channel int

const (
	ChanBrown Channel = iota
	ChanPink
	ChanRain
	ChanWind
	ChanWaves
	ChanDrone
	ChanFire
	ChanThunder
	ChanVinyl
	ChanCrickets
)

var channelNames = [NumChannels]string{
	ChanBrown:    "brown",
	ChanPink:     "pink",
	ChanRain:     "rain",
	ChanWind:     "wind",
	ChanWaves:    "waves",
	ChanDrone:    "drone",
	ChanFire:     "fire",
	ChanThunder:  "thunder",
	ChanVinyl:    "vinyl",
	ChanCrickets: "crickets",
}

var channelDisplayNames = [NumChannels]string{
	ChanBrown:    "Brown",
	ChanPink:     "Pink",
	ChanRain:     "Rain",
	ChanWind:     "Wind",
	ChanWaves:    "Waves",
	ChanDrone:    "Drone",
	ChanFire:     "Fire",
	ChanThunder:  "Thunder",
	ChanVinyl:    "Vinyl",
	ChanCrickets: "Crickets",
}

func (c Channel) String() string {
	if c < 0 || int(c) >= NumChannels {
		return "unknown"
	}
	return channelNames[c]
}

func (c Channel) DisplayName() string {
	if c < 0 || int(c) >= NumChannels {
		return "Unknown"
	}
	return channelDisplayNames[c]
}

// ParseChannel parses a channel name (case-insensitive).
func ParseChannel(s string) (Channel, bool) {
	norm := strings.ToLower(strings.TrimSpace(s))
	for i, name := range channelNames {
		if norm == name {
			return Channel(i), true
		}
	}
	return 0, false
}

// Key identifies the root note of the harmonic Drone generator.
type Key int

const (
	KeyC Key = iota
	KeyD
	KeyEb
	KeyF
	KeyG
	KeyA
	KeyBb
)

// AllKeys lists all supported drone keys in cycling order.
var AllKeys = []Key{KeyC, KeyD, KeyEb, KeyF, KeyG, KeyA, KeyBb}

var keyNames = [...]string{
	KeyC:  "C",
	KeyD:  "D",
	KeyEb: "Eb",
	KeyF:  "F",
	KeyG:  "G",
	KeyA:  "A",
	KeyBb: "Bb",
}

// Root frequencies keep the fundamental in 55-100 Hz (§4.8.6).
var keyRootFreqs = [...]float64{
	KeyC:  65.41, // C2
	KeyD:  73.42, // D2
	KeyEb: 77.78, // Eb2
	KeyF:  87.31, // F2
	KeyG:  98.00, // G2
	KeyA:  55.00, // A1
	KeyBb: 58.27, // Bb1
}

func (k Key) String() string {
	if k < 0 || int(k) >= len(keyNames) {
		return "C"
	}
	return keyNames[k]
}

func (k Key) RootFreq() float64 {
	if k < 0 || int(k) >= len(keyRootFreqs) {
		return keyRootFreqs[KeyC]
	}
	return keyRootFreqs[k]
}

// ParseKey parses a key name (case-insensitive).
func ParseKey(s string) (Key, bool) {
	norm := strings.ToLower(strings.TrimSpace(s))
	for _, k := range AllKeys {
		if strings.ToLower(k.String()) == norm {
			return k, true
		}
	}
	return KeyC, false
}

// Generator is the audio-thread interface implemented by all 10 channels.
type Generator interface {
	Name() string
	// Render overwrites l and r (len(l) == len(r) <= MaxBlock) with the next frames.
	// Must not allocate, block, or touch state shared with other goroutines.
	Render(l, r []float32)
}

// Meters is a lock-free snapshot of smoothed RMS levels for the visualizer.
type Meters struct {
	Channels [NumChannels]float32
	MasterL  float32
	MasterR  float32
}

// MixerConfig configures a new Mixer instance.
type MixerConfig struct {
	Seed   uint64
	Levels [NumChannels]float32
	Master float32
	Fade   float32
	Key    Key
}

// paramRamp packs a float32 target position and uint32 ramp duration (ms)
// into a single atomic.Uint64 for lock-free, tear-free updates across goroutines.
type paramRamp struct {
	packed     atomic.Uint64
	lastPacked uint64

	curPos    float64
	targetPos float64
	remFrames int
}

func packRamp(pos float32, ramp time.Duration) uint64 {
	if pos < 0 {
		pos = 0
	} else if pos > 1 {
		pos = 1
	}
	var ms uint32
	if ramp > 0 {
		m := ramp.Milliseconds()
		if m <= 0 {
			m = 1
		}
		if m > math.MaxUint32 {
			m = math.MaxUint32
		}
		ms = uint32(m)
	}
	return (uint64(ms) << 32) | uint64(math.Float32bits(pos))
}

func (r *paramRamp) init(pos float32) {
	if pos < 0 {
		pos = 0
	} else if pos > 1 {
		pos = 1
	}
	p := packRamp(pos, 0)
	r.packed.Store(p)
	r.lastPacked = p
	r.curPos = float64(pos)
	r.targetPos = float64(pos)
	r.remFrames = 0
}

func (r *paramRamp) set(pos float32, ramp time.Duration) {
	r.packed.Store(packRamp(pos, ramp))
}

// sync reads any pending atomic target and updates ramp state on the audio thread.
func (r *paramRamp) sync() {
	p := r.packed.Load()
	if p == r.lastPacked {
		return
	}
	r.lastPacked = p
	pos := float64(math.Float32frombits(uint32(p)))
	ms := uint32(p >> 32)
	r.targetPos = pos
	if ms == 0 {
		r.curPos = pos
		r.remFrames = 0
		return
	}
	frames := int(math.Round(float64(ms) * SampleRate / 1000.0))
	if frames < 1 {
		frames = 1
	}
	r.remFrames = frames
}

// stepBlock advances the ramp across n frames and returns the starting and
// ending linear gains (via Taper) for per-sample interpolation.
func (r *paramRamp) stepBlock(n int) (gainStart, gainEnd float64) {
	gainStart = Taper(r.curPos)
	if r.remFrames <= 0 {
		return gainStart, gainStart
	}
	if n >= r.remFrames {
		r.curPos = r.targetPos
		r.remFrames = 0
	} else {
		r.curPos += (r.targetPos - r.curPos) * (float64(n) / float64(r.remFrames))
		r.remFrames -= n
	}
	gainEnd = Taper(r.curPos)
	return gainStart, gainEnd
}

func (r *paramRamp) isSilent() bool {
	return r.curPos == 0 && r.targetPos == 0 && r.remFrames == 0
}

// Mixer is the real-time stereo DSP engine implementing io.Reader.
// All DSP state is owned exclusively by Read; control methods communicate via atomics.
type Mixer struct {
	gens        [NumChannels]Generator
	drone       *DroneGen
	calib       [NumChannels]float64
	bypassCalib bool

	bell Bell
	bus  MasterBus

	// Atomic parameter ramps.
	chRamps    [NumChannels]paramRamp
	masterRamp paramRamp
	fadeRamp   paramRamp
	quitRamp   paramRamp

	// Drone key target frequency and binaural split (float64 bits).
	droneFreqBits     atomic.Uint64
	lastDroneFreq     uint64
	droneBinauralBits atomic.Uint64
	lastDroneBinaural uint64

	// Master warmth tilt target in [-1, 1] (float32 bits).
	warmthBits atomic.Uint32
	lastWarmth uint32

	// Bell trigger counter.
	bellTriggers     atomic.Uint64
	lastBellTriggers uint64

	// Silence tracking.
	silent     atomic.Bool
	zeroBlocks int

	// Preallocated scratch buffers (audio thread only).
	chanL [MaxBlock]float32
	chanR [MaxBlock]float32
	mixL  [MaxBlock]float64
	mixR  [MaxBlock]float64
	bellL [MaxBlock]float64
	bellR [MaxBlock]float64

	// Meter state (audio thread) & atomic slots (read by UI).
	chMeterState [NumChannels]float64
	masterLState float64
	masterRState float64
	chMeterBits  [NumChannels]atomic.Uint32
	masterLBits  atomic.Uint32
	masterRBits  atomic.Uint32
}

// NewMixer constructs a Mixer with all 10 procedural generators and preallocated buffers.
func NewMixer(cfg MixerConfig) *Mixer {
	seed := cfg.Seed
	var gens [NumChannels]Generator
	gens[ChanBrown] = NewBrownGen(SplitMix64(&seed))
	gens[ChanPink] = NewPinkGen(SplitMix64(&seed))
	gens[ChanRain] = NewRainGen(SplitMix64(&seed))
	gens[ChanWind] = NewWindGen(SplitMix64(&seed))
	gens[ChanWaves] = NewWavesGen(SplitMix64(&seed))
	drone := NewDroneGen(SplitMix64(&seed), cfg.Key.RootFreq())
	gens[ChanDrone] = drone
	gens[ChanFire] = NewFireGen(SplitMix64(&seed))
	gens[ChanThunder] = NewThunderGen(SplitMix64(&seed))
	gens[ChanVinyl] = NewVinylGen(SplitMix64(&seed))
	gens[ChanCrickets] = NewCricketsGen(SplitMix64(&seed))

	m := newMixerWithGenerators(cfg, gens, false)
	m.drone = drone
	return m
}

// newMixerWithGenerators allows tests to inject custom generators and optionally
// bypass calibration (e.g., constant-DC gain-envelope tests).
func newMixerWithGenerators(cfg MixerConfig, gens [NumChannels]Generator, bypassCalib bool) *Mixer {
	m := &Mixer{
		gens:        gens,
		calib:       ChannelCalibration,
		bypassCalib: bypassCalib,
		bus:         NewMasterBus(SampleRate),
	}
	if bypassCalib {
		for i := range m.calib {
			m.calib[i] = 1.0
		}
	}
	for i := 0; i < NumChannels; i++ {
		m.chRamps[i].init(cfg.Levels[i])
	}
	m.masterRamp.init(cfg.Master)
	m.fadeRamp.init(cfg.Fade)
	m.quitRamp.init(1.0)

	rf := math.Float64bits(cfg.Key.RootFreq())
	m.droneFreqBits.Store(rf)
	m.lastDroneFreq = rf
	return m
}

// SetLevel schedules a smooth position-space ramp for channel ch.
func (m *Mixer) SetLevel(ch Channel, pos float32, ramp time.Duration) {
	if ch < 0 || int(ch) >= NumChannels {
		return
	}
	m.chRamps[ch].set(pos, ramp)
}

// SetMaster schedules a smooth position-space ramp for the master level.
func (m *Mixer) SetMaster(pos float32, ramp time.Duration) {
	m.masterRamp.set(pos, ramp)
}

// SetFade schedules a smooth position-space ramp for pause/sleep/startup fades.
// The bell bypasses this fade.
func (m *Mixer) SetFade(pos float32, ramp time.Duration) {
	if pos > 0 {
		m.silent.Store(false)
	}
	m.fadeRamp.set(pos, ramp)
}

// BeginQuit ramps both the main fade and the bell gain to 0 over ramp.
func (m *Mixer) BeginQuit(ramp time.Duration) {
	m.silent.Store(false)
	m.fadeRamp.set(0, ramp)
	m.quitRamp.set(0, ramp)
}

// SetDroneKey schedules a 2-second log-frequency glide to key k.
func (m *Mixer) SetDroneKey(k Key) {
	m.droneFreqBits.Store(math.Float64bits(k.RootFreq()))
}

// SetDroneBinaural sets the drone binaural beat split in Hz (0 = off, >0 splits
// fundamental and octave by -hz/2 on Left and +hz/2 on Right with smooth glide).
func (m *Mixer) SetDroneBinaural(hz float64) {
	if math.IsNaN(hz) || math.IsInf(hz, 0) || hz < 0 {
		hz = 0
	} else if hz > 40.0 {
		hz = 40.0
	}
	m.droneBinauralBits.Store(math.Float64bits(hz))
}

// DroneBinaural returns the current target drone binaural split in Hz.
func (m *Mixer) DroneBinaural() float64 {
	return math.Float64frombits(m.droneBinauralBits.Load())
}

// SetWarmth sets the master warmth tilt filter amount in [-1.0, 1.0]
// (0 = flat pass-through, +1 = warm dark tilt, -1 = crisp bright tilt),
// ramped smoothly over 50 ms on the audio thread.
func (m *Mixer) SetWarmth(amount float32) {
	if math.IsNaN(float64(amount)) || math.IsInf(float64(amount), 0) {
		amount = 0
	} else if amount < -1.0 {
		amount = -1.0
	} else if amount > 1.0 {
		amount = 1.0
	}
	m.warmthBits.Store(math.Float32bits(amount))
}

// Warmth returns the current target master warmth tilt amount in [-1.0, 1.0].
func (m *Mixer) Warmth() float32 {
	return math.Float32frombits(m.warmthBits.Load())
}

// RingBell triggers a singing-bowl bell voice on the next audio block.
func (m *Mixer) RingBell() {
	m.silent.Store(false)
	m.bellTriggers.Add(1)
}

// Meters returns a lock-free snapshot of smoothed per-channel and master RMS levels.
func (m *Mixer) Meters() Meters {
	var out Meters
	for i := 0; i < NumChannels; i++ {
		out.Channels[i] = math.Float32frombits(m.chMeterBits[i].Load())
	}
	out.MasterL = math.Float32frombits(m.masterLBits.Load())
	out.MasterR = math.Float32frombits(m.masterRBits.Load())
	return out
}

// Silent reports true once fade is at 0 with its ramp complete, no bell is
// ringing, and at least one full zero block has been emitted.
func (m *Mixer) Silent() bool {
	return m.silent.Load()
}

// Read renders 44.1 kHz stereo float32 LE PCM frames into p.
// Must only be called from the audio thread. Never allocates or returns an error.
func (m *Mixer) Read(p []byte) (int, error) {
	framesTotal := len(p) / 8
	if framesTotal == 0 {
		return 0, nil
	}
	rendered := 0
	for rendered < framesTotal {
		n := framesTotal - rendered
		if n > MaxBlock {
			n = MaxBlock
		}
		m.renderBlock(n)

		base := rendered * 8
		for i := 0; i < n; i++ {
			off := base + i*8
			binary.LittleEndian.PutUint32(p[off:off+4], math.Float32bits(float32(m.mixL[i])))
			binary.LittleEndian.PutUint32(p[off+4:off+8], math.Float32bits(float32(m.mixR[i])))
		}
		rendered += n
	}
	return framesTotal * 8, nil
}

func (m *Mixer) renderBlock(n int) {
	// Sync all atomic parameters once per block.
	for i := 0; i < NumChannels; i++ {
		m.chRamps[i].sync()
	}
	m.masterRamp.sync()
	m.fadeRamp.sync()
	m.quitRamp.sync()

	// Sync drone key glide and binaural split.
	if fb := m.droneFreqBits.Load(); fb != m.lastDroneFreq {
		m.lastDroneFreq = fb
		if m.drone != nil {
			m.drone.SetTargetFreq(math.Float64frombits(fb))
		}
	}
	if bb := m.droneBinauralBits.Load(); bb != m.lastDroneBinaural {
		m.lastDroneBinaural = bb
		if m.drone != nil {
			m.drone.SetTargetBinaural(math.Float64frombits(bb))
		}
	}

	// Sync master warmth tilt.
	if wb := m.warmthBits.Load(); wb != m.lastWarmth {
		m.lastWarmth = wb
		m.bus.SetTargetWarmth(float64(math.Float32frombits(wb)))
	}

	// Sync bell triggers.
	if bt := m.bellTriggers.Load(); bt != m.lastBellTriggers {
		delta := bt - m.lastBellTriggers
		m.lastBellTriggers = bt
		if delta > bellVoiceCount {
			delta = bellVoiceCount
		}
		for k := uint64(0); k < delta; k++ {
			m.bell.Trigger()
		}
	}

	// Advance master, fade, and quit ramps.
	masterStart, masterEnd := m.masterRamp.stepBlock(n)
	fadeStart, fadeEnd := m.fadeRamp.stepBlock(n)
	quitStart, quitEnd := m.quitRamp.stepBlock(n)

	// Once quit fade has completely finished (both start and end at 0), stop any
	// ringing bell so Silent() completes promptly on the zero block.
	if quitStart == 0 && quitEnd == 0 && m.quitRamp.isSilent() && m.bell.Active() {
		m.bell.Reset()
	}

	mixL := m.mixL[:n]
	mixR := m.mixR[:n]
	for i := 0; i < n; i++ {
		mixL[i] = 0
		mixR[i] = 0
	}

	dt := float64(n) / SampleRate
	meterAtt := math.Exp(-dt / 0.050)
	meterRel := math.Exp(-dt / 0.400)
	invN := 1.0 / float64(n)

	fadeSilent := fadeStart == 0 && fadeEnd == 0 && m.fadeRamp.isSilent()
	bellActive := m.bell.Active()

	// Fast path: completely silent (skip all generators and bus).
	if fadeSilent && !bellActive {
		// Advance channel ramps and warmth ramp so any position changes while
		// paused still settle, without running generators.
		m.bus.AdvanceSilent(n)
		for ch := 0; ch < NumChannels; ch++ {
			m.chRamps[ch].stepBlock(n)
			m.updateMeter(&m.chMeterState[ch], &m.chMeterBits[ch], 0, meterAtt, meterRel)
		}
		m.updateMeter(&m.masterLState, &m.masterLBits, 0, meterAtt, meterRel)
		m.updateMeter(&m.masterRState, &m.masterRBits, 0, meterAtt, meterRel)
		m.zeroBlocks++
		if m.zeroBlocks >= 1 {
			m.silent.Store(true)
		}
		return
	}

	m.zeroBlocks = 0
	m.silent.Store(false)

	// Render active channels when fade is non-silent.
	if !fadeSilent {
		chanL := m.chanL[:n]
		chanR := m.chanR[:n]
		for ch := 0; ch < NumChannels; ch++ {
			if m.chRamps[ch].isSilent() || m.gens[ch] == nil {
				m.updateMeter(&m.chMeterState[ch], &m.chMeterBits[ch], 0, meterAtt, meterRel)
				continue
			}
			gStart, gEnd := m.chRamps[ch].stepBlock(n)
			calib := m.calib[ch]
			gStart *= calib
			gEnd *= calib
			gStep := (gEnd - gStart) * invN

			m.gens[ch].Render(chanL, chanR)

			g := gStart
			var sumSq float64
			for i := 0; i < n; i++ {
				g += gStep
				sl := float64(chanL[i]) * g
				sr := float64(chanR[i]) * g
				mixL[i] += sl
				mixR[i] += sr
				sumSq += sl*sl + sr*sr
			}
			rms := math.Sqrt(sumSq * 0.5 * invN)
			m.updateMeter(&m.chMeterState[ch], &m.chMeterBits[ch], rms, meterAtt, meterRel)
		}

		// Apply master × fade gain with per-sample linear interpolation.
		mfStart := masterStart * fadeStart
		mfEnd := masterEnd * fadeEnd
		mfStep := (mfEnd - mfStart) * invN
		mf := mfStart
		for i := 0; i < n; i++ {
			mf += mfStep
			mixL[i] *= mf
			mixR[i] *= mf
		}
	} else {
		// Fade is silent, but bell is ringing: settle channel ramps and decay meters.
		for ch := 0; ch < NumChannels; ch++ {
			m.chRamps[ch].stepBlock(n)
			m.updateMeter(&m.chMeterState[ch], &m.chMeterBits[ch], 0, meterAtt, meterRel)
		}
	}

	// Add bell post-fade (bypasses pause/sleep fade, follows quit fade).
	if bellActive {
		bellL := m.bellL[:n]
		bellR := m.bellR[:n]
		m.bell.Render(bellL, bellR)

		bgStart := math.Max(masterStart, 0.05) * quitStart
		bgEnd := math.Max(masterEnd, 0.05) * quitEnd
		bgStep := (bgEnd - bgStart) * invN
		bg := bgStart
		for i := 0; i < n; i++ {
			bg += bgStep
			mixL[i] += bellL[i] * bg
			mixR[i] += bellR[i] * bg
		}
	}

	// Master bus compressor + soft clipper.
	m.bus.Process(mixL, mixR)

	// Master L/R meters.
	var sumL, sumR float64
	for i := 0; i < n; i++ {
		sumL += mixL[i] * mixL[i]
		sumR += mixR[i] * mixR[i]
	}
	m.updateMeter(&m.masterLState, &m.masterLBits, math.Sqrt(sumL*invN), meterAtt, meterRel)
	m.updateMeter(&m.masterRState, &m.masterRBits, math.Sqrt(sumR*invN), meterAtt, meterRel)
}

func (m *Mixer) updateMeter(state *float64, slot *atomic.Uint32, rms, att, rel float64) {
	c := rel
	if rms > *state {
		c = att
	}
	*state = c*(*state) + (1.0-c)*rms
	if *state < 1e-6 {
		*state = 0
	}
	slot.Store(math.Float32bits(float32(*state)))
}
