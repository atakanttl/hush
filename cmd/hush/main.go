package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"

	"hush/internal/audio"
	"hush/internal/ctl"
	"hush/internal/dsp"
	"hush/internal/hooks"
	"hush/internal/preset"
	"hush/internal/timer"
	"hush/internal/tui"
)

const (
	startupFadeDuration = 1500 * time.Millisecond
	quitFadeDuration    = 200 * time.Millisecond
	maxFlagDuration     = 24 * time.Hour
	defaultPresetName   = "Deep Work"
)

var validThemes = []string{"dusk", "paper", "forest", "ember", "slate", "mist"}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "render":
			return runRender(args[1:], stdout, stderr)
		case "ctl":
			return runCtl(args[1:], stdout, stderr)
		}
	}
	return runMain(args, stdout, stderr)
}

func runMain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hush", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		presetFlag       string
		mixFlag          string
		breakPresetFlag  string
		volumeFlag       int
		focusFlag        string
		breakFlag        string
		sleepFlag        string
		keyFlag          string
		binauralFlag     float64
		warmthFlag       int
		notifyFlag       bool
		onTransitionFlag string
		socketFlag       string
		noSocketFlag     bool
		noTUIFlag        bool
		listPresets      bool
		themeFlag        string
		dayNightFlag     bool
	)

	fs.StringVar(&presetFlag, "preset", "", "Starting preset name")
	fs.StringVar(&mixFlag, "mix", "", "Ad-hoc mix spec (e.g. brown:85,rain:95,thunder:60; overrides --preset)")
	fs.StringVar(&breakPresetFlag, "break-preset", "", "Preset to crossfade to during focus breaks")
	fs.IntVar(&volumeFlag, "volume", 75, "Initial master volume (0-100)")
	fs.StringVar(&focusFlag, "focus", "", "Start focus timer immediately (e.g. 25m, 25)")
	fs.StringVar(&breakFlag, "break", "5m", "Break length after each focus period")
	fs.StringVar(&sleepFlag, "sleep", "", "Sleep timer duration (fades out over final min(15s, dur))")
	fs.StringVar(&keyFlag, "key", "", "Drone root key: C, D, Eb, F, G, A, Bb")
	fs.Float64Var(&binauralFlag, "binaural", 0, "Drone binaural beat Hz: 0, 4, 7, 10")
	fs.IntVar(&warmthFlag, "warmth", 0, "Master warmth tilt (-2..+2)")
	fs.BoolVar(&notifyFlag, "notify", false, "Enable native desktop notifications on timer transitions")
	fs.StringVar(&onTransitionFlag, "on-transition", "", "Shell command hook on timer transitions")
	fs.StringVar(&socketFlag, "socket", "", "Unix socket path for hush ctl (default: auto)")
	fs.BoolVar(&noSocketFlag, "no-socket", false, "Disable remote control Unix socket")
	fs.BoolVar(&noTUIFlag, "no-tui", false, "Run headless without TUI")
	fs.BoolVar(&listPresets, "list-presets", false, "List built-in and saved presets and exit")
	fs.StringVar(&themeFlag, "theme", "", "TUI theme: dusk, paper, forest, ember, slate, mist")
	fs.BoolVar(&dayNightFlag, "day-night", false, "Tint the scenery according to local time")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printMainUsage(stdout)
			return 0
		}
		fmt.Fprintf(stderr, "hush: %v\n\n", err)
		printMainUsage(stderr)
		return 2
	}

	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "hush: unexpected argument %q\n\n", fs.Arg(0))
		printMainUsage(stderr)
		return 2
	}

	setFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	// Validate explicit flag values before loading config or opening audio.
	if setFlags["volume"] && (volumeFlag < 0 || volumeFlag > 100) {
		fmt.Fprintf(stderr, "hush: --volume must be between 0 and 100 (got %d)\n\n", volumeFlag)
		printMainUsage(stderr)
		return 2
	}

	var mixLevels [preset.NumChannels]int
	if setFlags["mix"] {
		parsed, err := preset.ParseMixString(mixFlag)
		if err != nil {
			fmt.Fprintf(stderr, "hush: invalid --mix %q: %v\n\n", mixFlag, err)
			printMainUsage(stderr)
			return 2
		}
		mixLevels = parsed
	}

	var focusDur time.Duration
	if setFlags["focus"] {
		d, err := parseDuration(focusFlag)
		if err != nil {
			fmt.Fprintf(stderr, "hush: invalid --focus %q: %v\n\n", focusFlag, err)
			printMainUsage(stderr)
			return 2
		}
		focusDur = d
	}

	breakDur := timer.DefaultBreakDuration
	if setFlags["break"] {
		d, err := parseDuration(breakFlag)
		if err != nil {
			fmt.Fprintf(stderr, "hush: invalid --break %q: %v\n\n", breakFlag, err)
			printMainUsage(stderr)
			return 2
		}
		breakDur = d
	}

	var sleepDur time.Duration
	if setFlags["sleep"] {
		d, err := parseDuration(sleepFlag)
		if err != nil {
			fmt.Fprintf(stderr, "hush: invalid --sleep %q: %v\n\n", sleepFlag, err)
			printMainUsage(stderr)
			return 2
		}
		sleepDur = d
	}

	var cliKey dsp.Key
	if setFlags["key"] {
		k, ok := dsp.ParseKey(keyFlag)
		if !ok {
			fmt.Fprintf(stderr, "hush: invalid --key %q (valid: C, D, Eb, F, G, A, Bb)\n\n", keyFlag)
			printMainUsage(stderr)
			return 2
		}
		cliKey = k
	}

	if setFlags["binaural"] && !isValidBinaural(binauralFlag) {
		fmt.Fprintf(stderr, "hush: invalid --binaural %g (valid: 0, 4, 7, 10)\n\n", binauralFlag)
		printMainUsage(stderr)
		return 2
	}

	if setFlags["warmth"] && (warmthFlag < -2 || warmthFlag > 2) {
		fmt.Fprintf(stderr, "hush: --warmth must be between -2 and +2 (got %d)\n\n", warmthFlag)
		printMainUsage(stderr)
		return 2
	}

	var cliTheme string
	if setFlags["theme"] {
		t, ok := parseTheme(themeFlag)
		if !ok {
			fmt.Fprintf(stderr, "hush: invalid --theme %q (valid: %s)\n\n", themeFlag, strings.Join(validThemes, ", "))
			printMainUsage(stderr)
			return 2
		}
		cliTheme = t
	}

	socketPath := ctl.DefaultSocketPath()
	if noSocketFlag {
		socketPath = ""
	} else if setFlags["socket"] {
		if strings.TrimSpace(socketFlag) == "" {
			fmt.Fprintln(stderr, "hush: --socket path cannot be empty")
			fmt.Fprintln(stderr)
			printMainUsage(stderr)
			return 2
		}
		socketPath = socketFlag
	}

	store, warnings, err := preset.Load()
	if err != nil {
		fmt.Fprintf(stderr, "hush: %v\n", err)
		return 1
	}

	if listPresets {
		for _, w := range warnings {
			fmt.Fprintf(stderr, "hush: warning: %s\n", w)
		}
		printPresetList(stdout, store)
		return 0
	}

	// Resolve starting preset (or ad-hoc --mix).
	var initialPreset preset.Preset
	if setFlags["mix"] {
		initialPreset = preset.Preset{
			Name:   "Custom Mix",
			Levels: preset.LevelsMapFromArray(mixLevels),
		}
	} else if setFlags["preset"] {
		p, ok := store.Find(presetFlag)
		if !ok {
			printUnknownPresetError(stderr, presetFlag, store)
			return 1
		}
		initialPreset = p
	} else if store.LastPreset != "" {
		if p, ok := store.Find(store.LastPreset); ok {
			initialPreset = p
		} else {
			warnings = append(warnings, fmt.Sprintf("saved last_preset %q not found; using %s", store.LastPreset, defaultPresetName))
			initialPreset, _ = store.Find(defaultPresetName)
		}
	} else {
		initialPreset, _ = store.Find(defaultPresetName)
	}

	// Resolve optional break preset.
	var breakPreset *preset.Preset
	if setFlags["break-preset"] {
		bp, ok := store.Find(breakPresetFlag)
		if !ok {
			printUnknownPresetError(stderr, breakPresetFlag, store)
			return 1
		}
		breakPreset = &bp
	}

	// Resolve initial master volume.
	masterVol := store.Master
	if setFlags["volume"] {
		masterVol = volumeFlag
	}

	// Resolve initial drone key.
	initialKey := dsp.KeyC
	if setFlags["key"] {
		initialKey = cliKey
	} else if initialPreset.Key != "" {
		if k, ok := dsp.ParseKey(initialPreset.Key); ok {
			initialKey = k
		}
	}

	// Resolve theme name ("" means auto-detect in TUI).
	themeName := ""
	if setFlags["theme"] {
		themeName = cliTheme
	} else if store.Theme != "" {
		if t, ok := parseTheme(store.Theme); ok {
			themeName = t
		} else {
			warnings = append(warnings, fmt.Sprintf("unknown theme %q in config; using auto", store.Theme))
		}
	}

	// Load daily focus stats (non-fatal on error).
	statsStore, statsErr := hooks.LoadStats()
	if statsErr != nil {
		warnings = append(warnings, fmt.Sprintf("could not load stats (%v)", statsErr))
	}

	notifier := hooks.NewNotifier(notifyFlag)
	hookRunner := hooks.NewRunner(onTransitionFlag)

	// Configure timers.
	tm := timer.NewManager(nil)
	var customFocusDur, customBreakDur time.Duration
	if setFlags["focus"] || setFlags["break"] {
		fDur := timer.DefaultFocusDuration
		if setFlags["focus"] {
			fDur = focusDur
		}
		tm.SetFocusDurations(fDur, breakDur)
		if tm.FocusState().HasCustom {
			customFocusDur = fDur
			customBreakDur = breakDur
		}
		if setFlags["focus"] {
			tm.StartFocus()
		}
	}
	if setFlags["sleep"] {
		tm.StartSleep(sleepDur)
	}

	headless := noTUIFlag
	if !headless && !isTTY(stdout) {
		fmt.Fprintln(stderr, "hush: stdout is not a terminal; running headless (--no-tui)")
		headless = true
	}

	// Initialize audio engine starting at Fade=0 for click-free startup fade-in.
	var levels [dsp.NumChannels]float32
	for i, v := range initialPreset.LevelArray() {
		levels[i] = float32(v) / 100.0
	}
	mixer := dsp.NewMixer(dsp.MixerConfig{
		Seed:   uint64(time.Now().UnixNano()),
		Levels: levels,
		Master: float32(masterVol) / 100.0,
		Fade:   0,
		Key:    initialKey,
	})
	mixer.SetDroneBinaural(binauralFlag)
	mixer.SetWarmth(warmthToFloat(warmthFlag))

	player, err := audio.NewPlayer(mixer)
	if err != nil {
		if errors.Is(err, audio.ErrNoAudioDevice) {
			fmt.Fprintln(stderr, audio.ErrNoAudioDevice.Error())
		} else {
			fmt.Fprintf(stderr, "hush: %v\n", err)
		}
		return 1
	}

	mixer.SetFade(1.0, startupFadeDuration)

	if headless {
		for _, w := range warnings {
			fmt.Fprintf(stderr, "hush: warning: %s\n", w)
		}
		return runHeadless(headlessConfig{
			mixer:       mixer,
			store:       store,
			timer:       tm,
			preset:      initialPreset,
			breakPreset: breakPreset,
			master:      masterVol,
			key:         initialKey,
			binaural:    binauralFlag,
			warmth:      warmthFlag,
			notifier:    notifier,
			hookRunner:  hookRunner,
			stats:       statsStore,
			socketPath:  socketPath,
			stderr:      stderr,
		}, player)
	}

	opts := tui.Options{
		Mixer:           mixer,
		Store:           store,
		Timer:           tm,
		InitialPreset:   initialPreset,
		BreakPreset:     breakPreset,
		InitialMaster:   masterVol,
		InitialKey:      initialKey,
		InitialBinaural: binauralFlag,
		InitialWarmth:   warmthFlag,
		ThemeName:       themeName,
		CustomFocusDur:  customFocusDur,
		CustomBreakDur:  customBreakDur,
		Notifier:        notifier,
		HookRunner:      hookRunner,
		Stats:           statsStore,
		SocketPath:      socketPath,
		Warnings:        warnings,
	}

	if setFlags["day-night"] {
		opts.DayNight = &dayNightFlag
	}
	tuiErr := tui.Run(opts)

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	exitCode := drainWithSecondSignal(player, sigCh)
	signal.Stop(sigCh)

	if tuiErr != nil {
		fmt.Fprintf(stderr, "hush: %v\n", tuiErr)
		return 1
	}
	return exitCode
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(val string) error {
	*s = append(*s, val)
	return nil
}

func runRender(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hush render", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		presetFlag   string
		mixFlag      string
		channels     stringSliceFlag
		seconds      int
		keyFlag      string
		binauralFlag float64
		warmthFlag   int
		seed         uint64
		volume       int
	)

	fs.StringVar(&presetFlag, "preset", "", "Preset name to render")
	fs.StringVar(&mixFlag, "mix", "", "Ad-hoc mix spec (e.g. brown:85,rain:95,thunder:60; overrides --preset)")
	fs.Var(&channels, "channel", "Solo channel at 100% (repeatable; overrides --preset and --mix)")
	fs.IntVar(&seconds, "seconds", 30, "Duration in seconds (> 0)")
	fs.StringVar(&keyFlag, "key", "C", "Drone root key: C, D, Eb, F, G, A, Bb")
	fs.Float64Var(&binauralFlag, "binaural", 0, "Drone binaural beat Hz: 0, 4, 7, 10")
	fs.IntVar(&warmthFlag, "warmth", 0, "Master warmth tilt (-2..+2)")
	fs.Uint64Var(&seed, "seed", 1, "Deterministic RNG seed")
	fs.IntVar(&volume, "volume", 100, "Master volume (0-100)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printRenderUsage(stdout)
			return 0
		}
		fmt.Fprintf(stderr, "hush render: %v\n\n", err)
		printRenderUsage(stderr)
		return 2
	}

	if fs.NArg() != 1 {
		if fs.NArg() == 0 {
			fmt.Fprintln(stderr, "hush render: missing output WAV path")
		} else {
			fmt.Fprintf(stderr, "hush render: expected exactly one output WAV path, got %d\n", fs.NArg())
		}
		fmt.Fprintln(stderr)
		printRenderUsage(stderr)
		return 2
	}
	outPath := fs.Arg(0)

	setFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	if seconds <= 0 {
		fmt.Fprintf(stderr, "hush render: --seconds must be > 0 (got %d)\n\n", seconds)
		printRenderUsage(stderr)
		return 2
	}

	if volume < 0 || volume > 100 {
		fmt.Fprintf(stderr, "hush render: --volume must be between 0 and 100 (got %d)\n\n", volume)
		printRenderUsage(stderr)
		return 2
	}

	key, ok := dsp.ParseKey(keyFlag)
	if !ok {
		fmt.Fprintf(stderr, "hush render: invalid --key %q (valid: C, D, Eb, F, G, A, Bb)\n\n", keyFlag)
		printRenderUsage(stderr)
		return 2
	}

	if setFlags["binaural"] && !isValidBinaural(binauralFlag) {
		fmt.Fprintf(stderr, "hush render: invalid --binaural %g (valid: 0, 4, 7, 10)\n\n", binauralFlag)
		printRenderUsage(stderr)
		return 2
	}

	if setFlags["warmth"] && (warmthFlag < -2 || warmthFlag > 2) {
		fmt.Fprintf(stderr, "hush render: --warmth must be between -2 and +2 (got %d)\n\n", warmthFlag)
		printRenderUsage(stderr)
		return 2
	}

	var mixLevels [preset.NumChannels]int
	if setFlags["mix"] {
		parsed, err := preset.ParseMixString(mixFlag)
		if err != nil {
			fmt.Fprintf(stderr, "hush render: invalid --mix %q: %v\n\n", mixFlag, err)
			printRenderUsage(stderr)
			return 2
		}
		mixLevels = parsed
	}

	var levels [dsp.NumChannels]float32
	if len(channels) > 0 {
		for _, chName := range channels {
			ch, ok := dsp.ParseChannel(chName)
			if !ok {
				fmt.Fprintf(stderr, "hush render: unknown --channel %q (valid: %s)\n\n",
					chName, strings.Join(preset.ChannelKeys[:], ", "))
				printRenderUsage(stderr)
				return 2
			}
			levels[ch] = 1.0
		}
	} else if setFlags["mix"] {
		for i, v := range mixLevels {
			levels[i] = float32(v) / 100.0
		}
	} else {
		store, warnings, err := preset.Load()
		if err != nil {
			fmt.Fprintf(stderr, "hush render: %v\n", err)
			return 1
		}
		for _, w := range warnings {
			fmt.Fprintf(stderr, "hush: warning: %s\n", w)
		}

		name := defaultPresetName
		if setFlags["preset"] {
			name = presetFlag
		}
		p, ok := store.Find(name)
		if !ok {
			printUnknownPresetError(stderr, name, store)
			return 1
		}
		for i, v := range p.LevelArray() {
			levels[i] = float32(v) / 100.0
		}
		if !setFlags["key"] && p.Key != "" {
			if pk, ok := dsp.ParseKey(p.Key); ok {
				key = pk
			}
		}
	}

	totalFrames := seconds * dsp.SampleRate
	quitFrames := int(int64(dsp.SampleRate) * quitFadeDuration.Milliseconds() / 1000)
	quitStartFrame := totalFrames - quitFrames
	if quitStartFrame < 0 {
		quitStartFrame = 0
	}

	mixer := dsp.NewMixer(dsp.MixerConfig{
		Seed:   seed,
		Levels: levels,
		Master: float32(volume) / 100.0,
		Fade:   0,
		Key:    key,
	})
	mixer.SetDroneBinaural(binauralFlag)
	mixer.SetWarmth(warmthToFloat(warmthFlag))
	mixer.SetFade(1.0, startupFadeDuration)

	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(stderr, "hush render: create output directory: %v\n", err)
			return 1
		}
	}

	rr := &renderReader{
		mixer:          mixer,
		quitStartFrame: quitStartFrame,
	}
	if err := audio.RenderToWAVFile(outPath, rr, dsp.SampleRate, audio.ChannelCount, totalFrames); err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	return 0
}

func runCtl(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hush ctl", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		socketFlag string
		jsonFlag   bool
	)

	fs.StringVar(&socketFlag, "socket", "", "Unix socket path (default: auto)")
	fs.BoolVar(&jsonFlag, "json", false, "Output raw JSON")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printCtlUsage(stdout)
			return 0
		}
		fmt.Fprintf(stderr, "hush ctl: %v\n\n", err)
		printCtlUsage(stderr)
		return 2
	}

	setFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, "hush ctl: missing command")
		fmt.Fprintln(stderr)
		printCtlUsage(stderr)
		return 2
	}

	sockPath := ctl.DefaultSocketPath()
	if setFlags["socket"] {
		if strings.TrimSpace(socketFlag) == "" {
			fmt.Fprintln(stderr, "hush ctl: --socket path cannot be empty")
			fmt.Fprintln(stderr)
			printCtlUsage(stderr)
			return 2
		}
		sockPath = socketFlag
	}

	cmd := strings.ToLower(strings.TrimSpace(fs.Arg(0)))
	var cmdArgs []string
	if fs.NArg() > 1 {
		cmdArgs = fs.Args()[1:]
	}

	resp, err := ctl.Send(sockPath, ctl.Request{Cmd: cmd, Args: cmdArgs})
	if err != nil {
		fmt.Fprintf(stderr, "hush ctl: no running hush instance at %s (%v)\n", sockPath, err)
		return 1
	}

	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = "command failed"
		}
		fmt.Fprintf(stderr, "hush ctl: %s\n", msg)
		return 1
	}

	if jsonFlag {
		var payload any = resp
		if cmd == "status" && resp.Status != nil {
			payload = resp.Status
		}
		data, mErr := json.MarshalIndent(payload, "", "  ")
		if mErr != nil {
			fmt.Fprintf(stderr, "hush ctl: encode json: %v\n", mErr)
			return 1
		}
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	if cmd == "status" && resp.Status != nil {
		fmt.Fprintln(stdout, ctl.FormatStatus(resp.Status))
	} else if resp.Message != "" {
		fmt.Fprintln(stdout, resp.Message)
	} else if resp.Status != nil {
		fmt.Fprintln(stdout, ctl.FormatStatus(resp.Status))
	}
	return 0
}

type renderReader struct {
	mixer          *dsp.Mixer
	framesRead     int
	quitStartFrame int
	quitTriggered  bool
}

func (r *renderReader) Read(p []byte) (int, error) {
	if !r.quitTriggered && r.framesRead >= r.quitStartFrame {
		r.mixer.BeginQuit(quitFadeDuration)
		r.quitTriggered = true
	}
	maxBytes := len(p) - (len(p) % 8)
	if !r.quitTriggered {
		framesUntilQuit := r.quitStartFrame - r.framesRead
		if framesUntilQuit*8 < maxBytes {
			maxBytes = framesUntilQuit * 8
		}
	}
	if maxBytes == 0 {
		return 0, nil
	}
	n, err := r.mixer.Read(p[:maxBytes])
	r.framesRead += n / 8
	return n, err
}

func drainWithSecondSignal(player *audio.Player, sigCh <-chan os.Signal) int {
	done := make(chan error, 1)
	go func() {
		done <- player.QuitAndDrain(quitFadeDuration)
	}()

	select {
	case <-done:
		return 0
	case <-sigCh:
		return 130
	}
}

func isValidBinaural(hz float64) bool {
	return hz == 0 || hz == 4 || hz == 7 || hz == 10
}

func parseBinauralArg(s string) (float64, bool) {
	norm := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), "hz")
	norm = strings.TrimSpace(norm)
	if norm == "off" {
		return 0, true
	}
	v, err := strconv.ParseFloat(norm, 64)
	if err != nil || !isValidBinaural(v) {
		return 0, false
	}
	return v, true
}

func warmthToFloat(step int) float32 {
	if step < -2 {
		step = -2
	} else if step > 2 {
		step = 2
	}
	return float32(step) / 2.0
}

func parseDuration(s string) (time.Duration, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, errors.New("duration cannot be empty")
	}

	var d time.Duration
	if isBareInteger(trimmed) {
		mins, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		if mins <= 0 || mins > int64(maxFlagDuration/time.Minute) {
			return 0, errors.New("duration must be > 0 and <= 24h")
		}
		d = time.Duration(mins) * time.Minute
	} else {
		parsed, err := time.ParseDuration(trimmed)
		if err != nil {
			return 0, err
		}
		d = parsed
	}

	if d <= 0 || d > maxFlagDuration {
		return 0, errors.New("duration must be > 0 and <= 24h")
	}
	return d, nil
}

func isBareInteger(s string) bool {
	if s == "" {
		return false
	}
	start := 0
	if s[0] == '-' {
		if len(s) == 1 {
			return false
		}
		start = 1
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseTheme(s string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(s))
	for _, t := range validThemes {
		if norm == t {
			return t, true
		}
	}
	return "", false
}

func isTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fd := f.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

func formatClockDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int((d + 500*time.Millisecond) / time.Second)
	hrs := totalSec / 3600
	mins := (totalSec % 3600) / 60
	secs := totalSec % 60
	if hrs > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hrs, mins, secs)
	}
	return fmt.Sprintf("%d:%02d", mins, secs)
}

func printPresetList(w io.Writer, store *preset.Store) {
	fmt.Fprintln(w, "Built-in presets:")
	builtIns := preset.BuiltIns()
	for i, p := range builtIns {
		fmt.Fprintf(w, "  %d. %-16s %s\n", i+1, p.Name, formatPresetMix(p))
	}

	custom := store.CustomPresets()
	if len(custom) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Saved presets:")
		for _, p := range custom {
			label := p.Name
			if p.Key != "" {
				label = fmt.Sprintf("%s (key %s)", p.Name, p.Key)
			}
			fmt.Fprintf(w, "  - %-18s %s\n", label, formatPresetMix(p))
		}
	}
}

func formatPresetMix(p preset.Preset) string {
	levels := p.LevelArray()
	parts := make([]string, 0, dsp.NumChannels)
	for i, v := range levels {
		if v > 0 {
			parts = append(parts, fmt.Sprintf("%s %d%%", preset.ChannelKeys[i], v))
		}
	}
	if len(parts) == 0 {
		return "(silent)"
	}
	return strings.Join(parts, ", ")
}

func printUnknownPresetError(w io.Writer, name string, store *preset.Store) {
	all := store.AllPresets()
	names := make([]string, len(all))
	for i, p := range all {
		names[i] = p.Name
	}
	fmt.Fprintf(w, "hush: unknown preset %q\navailable presets: %s\n", name, strings.Join(names, ", "))
}

func printMainUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  hush [flags]                         Interactive TUI mixer
  hush --no-tui [flags]                Headless playback
  hush --list-presets                  List built-in and saved presets
  hush ctl [ctl-flags] <cmd> [args...] Control a running hush instance
  hush render [render-flags] <out.wav> Offline render to 32-bit float WAV

Flags:
  --preset <name>        Starting preset (default: config last_preset, else "Deep Work")
  --mix <spec>           Ad-hoc mix spec (e.g. brown:85,rain:95,thunder:60; overrides --preset)
  --break-preset <name>  Preset to auto-crossfade to during focus breaks
  --volume <0-100>       Initial master volume (default: config master, else 75)
  --focus <dur>          Start focus timer immediately (e.g. 25m, 1h30m, or bare minutes)
  --break <dur>          Break length after each focus period (default: 5m)
  --sleep <dur>          Fade out over final min(15s, dur) then stop
  --key <note>           Drone root key: C, D, Eb, F, G, A, Bb (default: preset key, else C)
  --binaural <0|4|7|10>  Drone binaural beat split in Hz (default: 0)
  --warmth <-2..+2>      Master warmth tilt (-2 bright .. +2 warm; default: 0)
  --notify               Enable native desktop notifications on timer transitions
  --on-transition <cmd>  Shell command hook on timer transitions
  --socket <path>        Unix socket path for hush ctl (default: auto)
  --no-socket            Disable remote control Unix socket
  --no-tui               Run headless without TUI
  --list-presets         List presets and exit
  --theme <name>         TUI theme: dusk, paper, forest, ember, slate, mist
  --day-night            Tint scenery according to local time (D to toggle)
  -h, --help             Show this help
`)
}

func printRenderUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  hush render [flags] <out.wav>

Flags:
  --preset <name>        Preset to render (default: "Deep Work")
  --mix <spec>           Ad-hoc mix spec (e.g. brown:85,rain:95,thunder:60; overrides --preset)
  --channel <name>       Solo channel at 100% (repeatable; overrides --preset and --mix)
                         Channels: brown, pink, rain, wind, waves, drone, fire,
                                   thunder, vinyl, crickets
  --seconds <int>        Duration in seconds (default: 30, must be > 0)
  --key <note>           Drone root key: C, D, Eb, F, G, A, Bb (default: C)
  --binaural <0|4|7|10>  Drone binaural beat split in Hz (default: 0)
  --warmth <-2..+2>      Master warmth tilt (-2 bright .. +2 warm; default: 0)
  --seed <uint64>        RNG seed for deterministic output (default: 1)
  --volume <0-100>       Master volume (default: 100)
  -h, --help             Show this help
`)
}

func printCtlUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  hush ctl [flags] <cmd> [args...]

Flags:
  --socket <path>  Unix socket path (default: auto)
  --json           Output raw JSON
  -h, --help       Show this help

Commands:
  status                        Show playback, mix, and timer status
  pause | resume | toggle       Control playback fade
  preset <name>                 Crossfade to a built-in or saved preset
  vol <0-100|+N|-N>             Set or nudge master volume
  set <channel> <0-100|+N|-N>   Set or nudge a single channel level
  mix <ch:lvl,...>              Crossfade to an ad-hoc mix specification
  key <C|D|Eb|F|G|A|Bb>         Change Drone root key (2s glide)
  binaural <0|4|7|10|off>       Set Drone binaural beat split in Hz
  warmth <-2..+2>               Set master warmth tilt
  bell                          Ring the singing-bowl bell
  focus [start|pause|stop|dur]  Control focus timer
  sleep <dur|off>               Set or cancel sleep timer
  quit                          Gracefully stop the running hush instance
`)
}
