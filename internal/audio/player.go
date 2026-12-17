package audio

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

const (
	SampleRate           = 44100
	ChannelCount         = 2
	DeviceBufferSize     = 40 * time.Millisecond
	PlayerBufferFrames   = 2048
	PlayerBufferBytes    = PlayerBufferFrames * 8
	PlayerBufferDuration = time.Duration(PlayerBufferFrames) * time.Second / SampleRate
)

// ErrNoAudioDevice is returned when no audio output device can be opened.
var ErrNoAudioDevice = errors.New("hush: no audio output device available (hush render can still write WAVs)")

// AudioSource is the interface required by Player from the audio mixer.
type AudioSource interface {
	io.Reader
	BeginQuit(ramp time.Duration)
	Silent() bool
}

var (
	ctxMu     sync.Mutex
	sharedCtx *oto.Context
)

func getOrCreateContext() (*oto.Context, error) {
	ctxMu.Lock()
	defer ctxMu.Unlock()

	if sharedCtx != nil {
		if err := sharedCtx.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrNoAudioDevice, err)
		}
		return sharedCtx, nil
	}

	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate:      SampleRate,
		ChannelCount:    ChannelCount,
		Format:          oto.FormatFloat32LE,
		BufferSize:      DeviceBufferSize,
		ApplicationName: "hush",
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoAudioDevice, err)
	}
	<-ready
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoAudioDevice, err)
	}
	sharedCtx = ctx
	return sharedCtx, nil
}

// Player wraps an oto.Player configured for low-latency 44.1 kHz stereo float32 playback.
type Player struct {
	mu     sync.Mutex
	src    AudioSource
	player *oto.Player
	closed bool
}

// NewPlayer opens the audio output context (reusing the process-wide oto context)
// and begins playing from src.
func NewPlayer(src AudioSource) (*Player, error) {
	if src == nil {
		return nil, errors.New("hush: audio source must not be nil")
	}
	ctx, err := getOrCreateContext()
	if err != nil {
		return nil, err
	}
	p := ctx.NewPlayer(src)
	p.SetBufferSize(PlayerBufferBytes)
	p.Play()
	return &Player{
		src:    src,
		player: p,
	}, nil
}

// QuitAndDrain triggers a quit fade on the source, waits until the source reports
// silence (polling every 5 ms up to 1 s), drains the device and player buffers,
// and closes the player.
func (p *Player) QuitAndDrain(ramp time.Duration) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	src := p.src
	p.mu.Unlock()

	src.BeginQuit(ramp)

	deadline := time.Now().Add(time.Second)
	for !src.Silent() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	time.Sleep(DeviceBufferSize + PlayerBufferDuration + 20*time.Millisecond)
	return p.Close()
}

// Close closes the underlying oto player. Calling Close multiple times is safe.
func (p *Player) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	if p.player != nil {
		return p.player.Close()
	}
	return nil
}
