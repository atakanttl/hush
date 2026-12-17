package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"hush/internal/audio"
	"hush/internal/ctl"
	"hush/internal/dsp"
	"hush/internal/hooks"
	"hush/internal/preset"
	"hush/internal/timer"
)

const (
	nudgeRamp  = 50 * time.Millisecond
	pauseRamp  = 300 * time.Millisecond
	presetRamp = 1500 * time.Millisecond
	wakeRamp   = 1500 * time.Millisecond
	sleepAbort = 1000 * time.Millisecond
)

type headlessConfig struct {
	mixer       *dsp.Mixer
	store       *preset.Store
	timer       *timer.Manager
	preset      preset.Preset
	breakPreset *preset.Preset
	master      int
	key         dsp.Key
	binaural    float64
	warmth      int
	notifier    *hooks.Notifier
	hookRunner  *hooks.Runner
	stats       *hooks.StatsStore
	socketPath  string
	stderr      io.Writer
}

type headlessController struct {
	mu sync.Mutex

	mixer      *dsp.Mixer
	store      *preset.Store
	tm         *timer.Manager
	notifier   *hooks.Notifier
	hookRunner *hooks.Runner
	stats      *hooks.StatsStore
	stderr     io.Writer

	levels        [dsp.NumChannels]int
	master        int
	key           dsp.Key
	binaural      float64
	warmth        int
	paused        bool
	slept         bool
	activePreset  preset.Preset
	focusPreset   preset.Preset
	breakPreset   *preset.Preset
	inBreakPreset bool
	modified      bool

	quitCh   chan struct{}
	quitOnce sync.Once
}

func newHeadlessController(cfg headlessConfig) *headlessController {
	stderr := cfg.stderr
	if stderr == nil {
		stderr = io.Discard
	}
	var bpCopy *preset.Preset
	if cfg.breakPreset != nil {
		cp := *cfg.breakPreset
		cp.Levels = preset.LevelsMapFromArray(cp.LevelArray())
		bpCopy = &cp
	}
	active := cfg.preset
	active.Levels = preset.LevelsMapFromArray(active.LevelArray())
	return &headlessController{
		mixer:        cfg.mixer,
		store:        cfg.store,
		tm:           cfg.timer,
		notifier:     cfg.notifier,
		hookRunner:   cfg.hookRunner,
		stats:        cfg.stats,
		stderr:       stderr,
		levels:       active.LevelArray(),
		master:       cfg.master,
		key:          cfg.key,
		binaural:     cfg.binaural,
		warmth:       cfg.warmth,
		activePreset: active,
		focusPreset:  active,
		breakPreset:  bpCopy,
		quitCh:       make(chan struct{}),
	}
}

func (hc *headlessController) requestQuit() {
	hc.quitOnce.Do(func() {
		close(hc.quitCh)
	})
}

func (hc *headlessController) applyPresetLocked(p preset.Preset, ramp time.Duration) {
	levels := p.LevelArray()
	hc.levels = levels
	for i, v := range levels {
		hc.mixer.SetLevel(dsp.Channel(i), float32(v)/100.0, ramp)
	}
	p.Levels = preset.LevelsMapFromArray(levels)
	hc.activePreset = p
	if p.Key != "" {
		if k, ok := dsp.ParseKey(p.Key); ok {
			hc.key = k
			hc.mixer.SetDroneKey(k)
		}
	}
}

func (hc *headlessController) statusLocked() *ctl.Status {
	state := "playing"
	if hc.slept {
		state = "slept"
	} else if hc.paused {
		state = "paused"
	}

	var focusStr string
	if hc.tm != nil {
		fs := hc.tm.FocusState()
		if fs.Phase != timer.PhaseStopped {
			phase := fs.Phase.String()
			focusStr = fmt.Sprintf("%s #%d · %s left", phase, fs.Cycle, formatClockDuration(fs.Remaining))
			if fs.Paused {
				focusStr += " (paused)"
			}
		}
	}

	var sleepStr string
	if hc.tm != nil {
		ss := hc.tm.SleepState()
		if ss.Active {
			if ss.Fading {
				sleepStr = fmt.Sprintf("fading · %s left", formatClockDuration(ss.Remaining))
			} else {
				sleepStr = fmt.Sprintf("%s left", formatClockDuration(ss.Remaining))
			}
		}
	}

	var todayCycles int
	if hc.stats != nil {
		todayCycles = hc.stats.Today(time.Now()).Cycles
	}

	return &ctl.Status{
		State:       state,
		Preset:      hc.activePreset.Name,
		Modified:    hc.modified,
		Master:      hc.master,
		Key:         hc.key.String(),
		Binaural:    hc.binaural,
		Warmth:      hc.warmth,
		Focus:       focusStr,
		Sleep:       sleepStr,
		TodayCycles: todayCycles,
		Levels:      preset.LevelsMapFromArray(hc.levels),
	}
}

func (hc *headlessController) pauseLocked() ctl.Response {
	if !hc.paused && !hc.slept {
		hc.paused = true
		hc.mixer.SetFade(0, pauseRamp)
	}
	return ctl.Response{OK: true, Message: "paused"}
}

func (hc *headlessController) resumeLocked() ctl.Response {
	if hc.slept {
		hc.slept = false
		hc.paused = false
		if hc.tm != nil {
			hc.tm.CancelSleep()
		}
		hc.mixer.SetFade(1.0, wakeRamp)
	} else if hc.paused {
		hc.paused = false
		hc.mixer.SetFade(1.0, pauseRamp)
	}
	return ctl.Response{OK: true, Message: "playing"}
}

// HandleCtl processes a control socket request thread-safely.
func (hc *headlessController) HandleCtl(req ctl.Request) ctl.Response {
	hc.mu.Lock()
	defer hc.mu.Unlock()

	cmd := strings.ToLower(strings.TrimSpace(req.Cmd))
	switch cmd {
	case "status":
		return ctl.Response{OK: true, Status: hc.statusLocked()}

	case "pause":
		return hc.pauseLocked()

	case "resume":
		return hc.resumeLocked()

	case "toggle":
		if hc.slept || hc.paused {
			return hc.resumeLocked()
		}
		return hc.pauseLocked()

	case "preset":
		name := strings.TrimSpace(strings.Join(req.Args, " "))
		if name == "" {
			return ctl.Response{OK: false, Error: "usage: preset <name>"}
		}
		if hc.store == nil {
			return ctl.Response{OK: false, Error: "preset store unavailable"}
		}
		p, ok := hc.store.Find(name)
		if !ok {
			return ctl.Response{OK: false, Error: fmt.Sprintf("unknown preset %q", name)}
		}
		hc.applyPresetLocked(p, presetRamp)
		hc.focusPreset = hc.activePreset
		hc.inBreakPreset = false
		hc.modified = false
		return ctl.Response{OK: true, Message: fmt.Sprintf("preset: %s", p.Name)}

	case "vol", "volume":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: vol <0-100|+N|-N>"}
		}
		next, err := parseLevelArg(req.Args[0], hc.master)
		if err != nil {
			return ctl.Response{OK: false, Error: err.Error()}
		}
		hc.master = next
		hc.mixer.SetMaster(float32(next)/100.0, nudgeRamp)
		return ctl.Response{OK: true, Message: fmt.Sprintf("volume: %d%%", next)}

	case "set":
		if len(req.Args) != 2 {
			return ctl.Response{OK: false, Error: "usage: set <channel> <0-100|+N|-N>"}
		}
		ch, ok := dsp.ParseChannel(req.Args[0])
		if !ok {
			return ctl.Response{
				OK:    false,
				Error: fmt.Sprintf("unknown channel %q (valid: %s)", req.Args[0], strings.Join(preset.ChannelKeys[:], ", ")),
			}
		}
		next, err := parseLevelArg(req.Args[1], hc.levels[ch])
		if err != nil {
			return ctl.Response{OK: false, Error: err.Error()}
		}
		hc.levels[ch] = next
		hc.modified = true
		hc.mixer.SetLevel(ch, float32(next)/100.0, nudgeRamp)
		return ctl.Response{OK: true, Message: fmt.Sprintf("%s: %d%%", ch.String(), next)}

	case "mix":
		if len(req.Args) == 0 {
			return ctl.Response{OK: false, Error: "usage: mix <channel:level,...>"}
		}
		spec := strings.Join(req.Args, ",")
		levels, err := preset.ParseMixString(spec)
		if err != nil {
			return ctl.Response{OK: false, Error: err.Error()}
		}
		p := preset.Preset{
			Name:   "Custom Mix",
			Levels: preset.LevelsMapFromArray(levels),
		}
		hc.applyPresetLocked(p, presetRamp)
		hc.focusPreset = hc.activePreset
		hc.inBreakPreset = false
		hc.modified = false
		return ctl.Response{OK: true, Message: fmt.Sprintf("mix: %s", preset.FormatMixString(levels))}

	case "key":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: key <C|D|Eb|F|G|A|Bb>"}
		}
		k, ok := dsp.ParseKey(req.Args[0])
		if !ok {
			return ctl.Response{OK: false, Error: fmt.Sprintf("invalid key %q (valid: C, D, Eb, F, G, A, Bb)", req.Args[0])}
		}
		hc.key = k
		hc.mixer.SetDroneKey(k)
		return ctl.Response{OK: true, Message: fmt.Sprintf("key: %s", k.String())}

	case "binaural":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: binaural <0|4|7|10|off>"}
		}
		hz, ok := parseBinauralArg(req.Args[0])
		if !ok {
			return ctl.Response{OK: false, Error: fmt.Sprintf("invalid binaural %q (valid: 0, 4, 7, 10)", req.Args[0])}
		}
		hc.binaural = hz
		hc.mixer.SetDroneBinaural(hz)
		if hz == 0 {
			return ctl.Response{OK: true, Message: "binaural: off"}
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("binaural: %.0f Hz", hz)}

	case "warmth":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: warmth <-2..+2>"}
		}
		w, err := strconv.Atoi(strings.TrimSpace(req.Args[0]))
		if err != nil || w < -2 || w > 2 {
			return ctl.Response{OK: false, Error: fmt.Sprintf("invalid warmth %q (must be -2..+2)", req.Args[0])}
		}
		hc.warmth = w
		hc.mixer.SetWarmth(warmthToFloat(w))
		if w > 0 {
			return ctl.Response{OK: true, Message: fmt.Sprintf("warmth: +%d", w)}
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("warmth: %d", w)}

	case "bell":
		hc.mixer.RingBell()
		return ctl.Response{OK: true, Message: "bell"}

	case "focus":
		return hc.handleFocusLocked(req.Args)

	case "sleep":
		return hc.handleSleepLocked(req.Args)

	case "quit":
		hc.requestQuit()
		return ctl.Response{OK: true, Message: "quitting"}

	default:
		return ctl.Response{OK: false, Error: fmt.Sprintf("unknown command %q", req.Cmd)}
	}
}

func (hc *headlessController) handleFocusLocked(args []string) ctl.Response {
	if hc.tm == nil {
		return ctl.Response{OK: false, Error: "timer unavailable"}
	}
	if len(args) == 0 {
		hc.tm.ToggleFocusPause()
		fs := hc.tm.FocusState()
		if fs.Paused {
			return ctl.Response{OK: true, Message: fmt.Sprintf("focus paused (%s left)", formatClockDuration(fs.Remaining))}
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("focus %s #%d (%s left)", fs.Phase.String(), fs.Cycle, formatClockDuration(fs.Remaining))}
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "toggle":
		hc.tm.ToggleFocusPause()
		fs := hc.tm.FocusState()
		if fs.Paused {
			return ctl.Response{OK: true, Message: fmt.Sprintf("focus paused (%s left)", formatClockDuration(fs.Remaining))}
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("focus %s #%d (%s left)", fs.Phase.String(), fs.Cycle, formatClockDuration(fs.Remaining))}
	case "start", "resume":
		hc.tm.StartFocus()
		fs := hc.tm.FocusState()
		return ctl.Response{OK: true, Message: fmt.Sprintf("focus %s #%d (%s left)", fs.Phase.String(), fs.Cycle, formatClockDuration(fs.Remaining))}
	case "pause":
		fs := hc.tm.FocusState()
		if fs.Phase == timer.PhaseStopped {
			return ctl.Response{OK: false, Error: "focus timer is stopped"}
		}
		if !fs.Paused {
			hc.tm.ToggleFocusPause()
			fs = hc.tm.FocusState()
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("focus paused (%s left)", formatClockDuration(fs.Remaining))}
	case "stop", "off":
		hc.tm.StopFocus()
		if hc.inBreakPreset {
			hc.applyPresetLocked(hc.focusPreset, presetRamp)
			hc.inBreakPreset = false
		}
		return ctl.Response{OK: true, Message: "focus stopped"}
	default:
		d, err := parseDuration(args[0])
		if err != nil {
			return ctl.Response{OK: false, Error: fmt.Sprintf("invalid focus argument %q: %v", args[0], err)}
		}
		brk := hc.tm.FocusState().BreakDuration
		if len(args) >= 2 {
			bd, bErr := parseDuration(args[1])
			if bErr != nil {
				return ctl.Response{OK: false, Error: fmt.Sprintf("invalid break duration %q: %v", args[1], bErr)}
			}
			brk = bd
		}
		hc.tm.StopFocus()
		hc.tm.SetFocusDurations(d, brk)
		hc.tm.StartFocus()
		fs := hc.tm.FocusState()
		return ctl.Response{OK: true, Message: fmt.Sprintf("focus started (%s / break %s)", formatClockDuration(fs.FocusDuration), formatClockDuration(fs.BreakDuration))}
	}
}

func (hc *headlessController) handleSleepLocked(args []string) ctl.Response {
	if hc.tm == nil {
		return ctl.Response{OK: false, Error: "timer unavailable"}
	}
	if len(args) != 1 {
		return ctl.Response{OK: false, Error: "usage: sleep <duration|off>"}
	}
	arg := strings.ToLower(strings.TrimSpace(args[0]))
	switch arg {
	case "off", "cancel", "stop", "0":
		wasFading := hc.tm.CancelSleep()
		if wasFading && !hc.paused {
			hc.mixer.SetFade(1.0, sleepAbort)
		}
		return ctl.Response{OK: true, Message: "sleep: off"}
	default:
		d, err := parseDuration(args[0])
		if err != nil {
			return ctl.Response{OK: false, Error: fmt.Sprintf("invalid sleep duration %q: %v", args[0], err)}
		}
		hc.tm.StartSleep(d)
		if hc.slept {
			hc.slept = false
			if !hc.paused {
				hc.mixer.SetFade(1.0, sleepAbort)
			}
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("sleep: %s", formatClockDuration(d))}
	}
}

// tick advances timers and fires break-preset crossfades, notifications, hooks, and stats.
// Returns true if the headless process should exit (sleep timer finished).
func (hc *headlessController) tick() bool {
	hc.mu.Lock()
	defer hc.mu.Unlock()

	if hc.tm == nil {
		return false
	}

	res := hc.tm.Tick()
	if res.StartSleepFade {
		hc.mixer.SetFade(0, res.SleepFadeDuration)
		fmt.Fprintln(hc.stderr, "hush: sleep fade started")
	}

	if res.FocusTransition {
		fs := hc.tm.FocusState()
		if res.NewPhase == timer.PhaseBreak {
			if hc.stats != nil {
				if err := hc.stats.RecordFocus(time.Now(), fs.FocusDuration); err != nil {
					fmt.Fprintf(hc.stderr, "hush: warning: record stats: %v\n", err)
				}
			}
			fmt.Fprintf(hc.stderr, "hush: focus %d done · break %s\n", res.Cycle, formatClockDuration(fs.BreakDuration))
			if hc.breakPreset != nil && !hc.inBreakPreset {
				hc.focusPreset = preset.Preset{
					Name:   hc.activePreset.Name,
					Key:    hc.key.String(),
					Levels: preset.LevelsMapFromArray(hc.levels),
				}
				hc.applyPresetLocked(*hc.breakPreset, presetRamp)
				hc.inBreakPreset = true
			}
			if hc.notifier != nil {
				hc.notifier.Send("hush", fmt.Sprintf("Focus %d done — break %s", res.Cycle, formatClockDuration(fs.BreakDuration)))
			}
			if hc.hookRunner != nil {
				hc.hookRunner.Fire(hooks.Event{
					Name:   "focus_done",
					Phase:  "break",
					Cycle:  res.Cycle,
					Preset: hc.activePreset.Name,
				})
			}
		} else {
			fmt.Fprintf(hc.stderr, "hush: break done · focus %d · %s\n", res.Cycle, formatClockDuration(fs.FocusDuration))
			if hc.inBreakPreset {
				hc.applyPresetLocked(hc.focusPreset, presetRamp)
				hc.inBreakPreset = false
			}
			if hc.notifier != nil {
				hc.notifier.Send("hush", fmt.Sprintf("Break done — focus %d (%s)", res.Cycle, formatClockDuration(fs.FocusDuration)))
			}
			if hc.hookRunner != nil {
				hc.hookRunner.Fire(hooks.Event{
					Name:   "break_done",
					Phase:  "focus",
					Cycle:  res.Cycle,
					Preset: hc.activePreset.Name,
				})
			}
		}
	}

	if res.RingBell {
		hc.mixer.RingBell()
	}

	if res.SleepDone {
		hc.slept = true
		fmt.Fprintln(hc.stderr, "hush: sleep timer done")
		if hc.notifier != nil {
			hc.notifier.Send("hush", "Sleep timer complete")
		}
		if hc.hookRunner != nil {
			hc.hookRunner.Fire(hooks.Event{
				Name:   "sleep_done",
				Phase:  "sleep",
				Cycle:  hc.tm.FocusState().Cycle,
				Preset: hc.activePreset.Name,
			})
		}
		return true
	}

	return false
}

func runHeadless(cfg headlessConfig, player *audio.Player) int {
	hc := newHeadlessController(cfg)

	if cfg.socketPath != "" {
		srv, err := ctl.Listen(cfg.socketPath, hc)
		if err != nil {
			fmt.Fprintf(hc.stderr, "hush: warning: control socket disabled (%v)\n", err)
		} else {
			defer srv.Close()
		}
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigCh)

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-sigCh:
			return drainWithSecondSignal(player, sigCh)
		case <-hc.quitCh:
			return drainWithSecondSignal(player, sigCh)
		case <-ticker.C:
			if hc.tick() {
				return drainWithSecondSignal(player, sigCh)
			}
		}
	}
}

func parseLevelArg(raw string, current int) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("level cannot be empty")
	}
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		delta, err := strconv.Atoi(s)
		if err != nil {
			return 0, fmt.Errorf("invalid relative level %q", raw)
		}
		next := current + delta
		if next < 0 {
			next = 0
		} else if next > 100 {
			next = 100
		}
		return next, nil
	}
	val, err := strconv.Atoi(s)
	if err != nil || val < 0 || val > 100 {
		return 0, fmt.Errorf("level %q must be between 0 and 100", raw)
	}
	return val, nil
}
