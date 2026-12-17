package tui

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"hush/internal/ctl"
	"hush/internal/dsp"
	"hush/internal/hooks"
	"hush/internal/preset"
	"hush/internal/timer"
)

const (
	vizTickInterval   = 83 * time.Millisecond  // ~12 FPS
	animPlayingPeriod = 220 * time.Millisecond // ~4.5 FPS gentle motion when playing
	animRestingPeriod = 600 * time.Millisecond // calm slower pace when paused/slept
	histSamplePeriod  = 250 * time.Millisecond
	maxHistoryCols    = 64
	maxUndoSnapshots  = 32
	statusMsgTTL      = 4 * time.Second

	nudgeRamp  = 50 * time.Millisecond
	pauseRamp  = 300 * time.Millisecond
	presetRamp = 1500 * time.Millisecond
	wakeRamp   = 1500 * time.Millisecond
	sleepAbort = 1000 * time.Millisecond
)

var binauralSteps = []float64{0, 4, 7, 10}

// Options configures the Bubble Tea TUI model and program.
type Options struct {
	Mixer           *dsp.Mixer
	Store           *preset.Store
	Timer           *timer.Manager
	InitialPreset   preset.Preset
	BreakPreset     *preset.Preset // optional: auto-crossfade to this preset on break, back on focus
	InitialMaster   int            // 0..100
	InitialKey      dsp.Key
	InitialBinaural float64       // 0, 4, 7, 10
	InitialWarmth   int           // -2..+2 (mapped to float32(w)*0.5 for Mixer.SetWarmth)
	ThemeName       string        // "" means auto-detect
	DayNight        *bool         // nil uses saved preference
	CustomFocusDur  time.Duration // 0 if not set
	CustomBreakDur  time.Duration // 0 if not set
	Notifier        *hooks.Notifier
	HookRunner      *hooks.Runner
	Stats           *hooks.StatsStore
	SocketPath      string // if non-empty, Run() starts a ctl.Server wired into the Bubble Tea program
	Warnings        []string
}

type confirmKind int

const (
	confirmNone confirmKind = iota
	confirmDeletePreset
	confirmOverwritePreset
)

type tickMsg struct {
	at  time.Time
	seq int
}

type ctlMsg struct {
	req   ctl.Request
	reply chan<- ctl.Response
}

type mixSnapshot struct {
	levels       [dsp.NumChannels]int
	muted        [dsp.NumChannels]bool
	soloed       [dsp.NumChannels]bool
	activePreset preset.Preset
	modified     bool
	droneKey     dsp.Key
}

// Model implements tea.Model for hush's interactive mixer.
type Model struct {
	mixer *dsp.Mixer
	store *preset.Store
	timer *timer.Manager

	selected int
	levels   [dsp.NumChannels]int
	muted    [dsp.NumChannels]bool
	soloed   [dsp.NumChannels]bool
	master   int
	paused   bool
	slept    bool
	droneKey dsp.Key
	binaural float64
	warmth   int

	activePreset preset.Preset
	modified     bool

	breakPreset   *preset.Preset
	savedFocusMix *mixSnapshot
	notifier      *hooks.Notifier
	hookRunner    *hooks.Runner
	stats         *hooks.StatsStore

	undoStack      []mixSnapshot
	statusMsg      string
	statusMsgUntil time.Time

	mouseDragging bool
	dragChannel   int

	width      int
	height     int
	showHelp   bool
	helpOffset int
	showViz    bool
	showAnim   bool
	fullScene  bool
	theme      Theme
	themeIdx   int
	warnings   []string

	mode              Mode
	pickerIdx         int
	pickerErr         string
	saveInput         []rune
	saveErr           string
	focusInput        []rune
	focusErr          string
	confirmKind       confirmKind
	confirmTarget     string
	confirmReturnMode Mode

	meters           dsp.Meters
	history          []float32
	lastHistAt       time.Time
	animFrame        int
	lastAnimAt       time.Time
	now, interaction time.Time
	fade             sceneFade
	dayNight         bool
	tickSeq          int
}

// New constructs a new TUI Model from Options.
func New(opts Options) Model {
	initPreset := clonePreset(opts.InitialPreset)
	if initPreset.Name == "" && len(initPreset.Levels) == 0 {
		builtIns := preset.BuiltIns()
		if len(builtIns) > 0 {
			initPreset = builtIns[0]
		}
	}

	var breakPreset *preset.Preset
	if opts.BreakPreset != nil {
		cp := clonePreset(*opts.BreakPreset)
		breakPreset = &cp
	}

	tmr := opts.Timer
	if tmr == nil {
		tmr = timer.NewManager(nil)
	}
	if opts.CustomFocusDur > 0 && !tmr.FocusState().HasCustom && tmr.FocusState().Phase == timer.PhaseStopped {
		brk := opts.CustomBreakDur
		if brk <= 0 {
			brk = timer.DefaultBreakDuration
		}
		tmr.SetFocusDurations(opts.CustomFocusDur, brk)
	}

	themeName := opts.ThemeName
	if themeName == "" && opts.Store != nil {
		themeName = opts.Store.Theme
	}
	th, thIdx := resolveTheme(themeName)
	dayNight := opts.Store != nil && opts.Store.DayNight
	if opts.DayNight != nil {
		dayNight = *opts.DayNight
	}
	now := time.Now()

	master := clampInt(opts.InitialMaster, 0, 100)
	key := opts.InitialKey
	if key < 0 || int(key) >= len(dsp.AllKeys) {
		key = dsp.KeyC
	}
	binaural := opts.InitialBinaural
	if binaural < 0 {
		binaural = 0
	}
	warmth := clampInt(opts.InitialWarmth, -2, 2)

	if opts.Mixer != nil {
		opts.Mixer.SetDroneBinaural(binaural)
		opts.Mixer.SetWarmth(float32(warmth) * 0.5)
	}

	return Model{
		mixer:        opts.Mixer,
		store:        opts.Store,
		timer:        tmr,
		levels:       initPreset.LevelArray(),
		master:       master,
		droneKey:     key,
		binaural:     binaural,
		warmth:       warmth,
		activePreset: initPreset,
		breakPreset:  breakPreset,
		notifier:     opts.Notifier,
		hookRunner:   opts.HookRunner,
		stats:        opts.Stats,
		width:        80,
		height:       24,
		showViz:      true,
		showAnim:     true,
		fullScene:    tmr.FocusState().Phase == timer.PhaseFocus,
		theme:        th,
		themeIdx:     thIdx,
		now:          now,
		interaction:  now,
		dayNight:     dayNight,
		warnings:     append([]string(nil), opts.Warnings...),
		mode:         ModeNormal,
		history:      make([]float32, 0, maxHistoryCols),
	}
}

// Run starts the interactive Bubble Tea program on the alternate screen with mouse support.
// If opts.SocketPath is non-empty, it also starts a ctl.Server wired to the running program.
func Run(opts Options) error {
	p := tea.NewProgram(New(opts), tea.WithAltScreen(), tea.WithMouseCellMotion())

	if opts.SocketPath != "" {
		done := make(chan struct{})
		defer close(done)

		srv, err := ctl.Listen(opts.SocketPath, ctl.HandlerFunc(func(req ctl.Request) ctl.Response {
			replyCh := make(chan ctl.Response, 1)
			go func() {
				p.Send(ctlMsg{req: req, reply: replyCh})
			}()
			select {
			case resp := <-replyCh:
				return resp
			case <-done:
				return ctl.Response{OK: false, Error: "hush is shutting down"}
			}
		}))
		if err != nil {
			return err
		}
		defer func() { _ = srv.Close() }()
	}

	_, err := p.Run()
	return err
}

// Init schedules the initial tick loop and startup fade-in.
func (m Model) Init() tea.Cmd {
	if m.mixer != nil && !m.paused && !m.slept {
		m.mixer.SetFade(1.0, wakeRamp)
	}
	return m.nextTickCmd()
}

func (m Model) nextTickCmd() tea.Cmd {
	seq := m.tickSeq
	var d time.Duration
	if m.showViz || m.showAnim {
		d = vizTickInterval
	} else {
		now := time.Now()
		d = now.Truncate(time.Second).Add(time.Second).Sub(now)
		if d <= 0 {
			d = time.Second
		}
	}
	return tea.Tick(d, func(t time.Time) tea.Msg {
		return tickMsg{at: t, seq: seq}
	})
}

// Update handles Bubble Tea messages and returns the updated model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.mouseDragging = false
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		return m, nil

	case tickMsg:
		if msg.seq != m.tickSeq {
			return m, nil
		}
		m.handleTick(msg.at)
		return m, m.nextTickCmd()

	case tea.KeyMsg:
		m.interaction = m.now
		m.mouseDragging = false
		return m.handleKey(msg)

	case tea.MouseMsg:
		m.interaction = m.now
		return m.handleMouse(msg)

	case ctlMsg:
		resp, shouldQuit := m.handleCtl(msg.req)
		msg.reply <- resp
		if shouldQuit {
			return m, tea.Quit
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) handleTick(now time.Time) {
	m.now = now
	if m.statusMsg != "" && !m.statusMsgUntil.IsZero() && now.After(m.statusMsgUntil) {
		m.statusMsg = ""
		m.statusMsgUntil = time.Time{}
	}

	if m.timer != nil {
		res := m.timer.Tick()
		if res.FocusTransition {
			fs := m.timer.FocusState()
			if res.NewPhase == timer.PhaseBreak {
				completedPreset := m.activePreset.Name
				if m.stats != nil {
					_ = m.stats.RecordFocus(time.Now(), fs.FocusDuration)
				}
				if m.breakPreset != nil {
					snap := m.captureSnapshot()
					m.savedFocusMix = &snap
					m.applyPreset(*m.breakPreset, presetRamp, false)
				}
				if m.notifier != nil {
					m.notifier.Send("hush", fmt.Sprintf("Focus #%d complete — break %s", res.Cycle, formatClock(fs.BreakDuration)))
				}
				if m.hookRunner != nil {
					m.hookRunner.Fire(hooks.Event{
						Name:   "focus_done",
						Phase:  res.NewPhase.String(),
						Cycle:  res.Cycle,
						Preset: completedPreset,
					})
				}
			} else if res.NewPhase == timer.PhaseFocus {
				if m.breakPreset != nil && m.savedFocusMix != nil {
					m.restoreSnapshot(*m.savedFocusMix, presetRamp)
					m.savedFocusMix = nil
				}
				if m.notifier != nil {
					m.notifier.Send("hush", fmt.Sprintf("Break complete — focus #%d started", res.Cycle))
				}
				if m.hookRunner != nil {
					m.hookRunner.Fire(hooks.Event{
						Name:   "break_done",
						Phase:  res.NewPhase.String(),
						Cycle:  res.Cycle,
						Preset: m.activePreset.Name,
					})
				}
			}
		}
		if res.RingBell && m.mixer != nil {
			m.mixer.RingBell()
		}
		if res.StartSleepFade && m.mixer != nil && !m.paused && !m.slept {
			m.mixer.SetFade(0.0, res.SleepFadeDuration)
		}
		if res.SleepDone {
			m.slept = true
			m.paused = false
			if m.mixer != nil {
				m.mixer.SetFade(0.0, 0)
			}
			if m.notifier != nil {
				m.notifier.Send("hush", "Sleep timer complete")
			}
			if m.hookRunner != nil {
				fs := m.timer.FocusState()
				m.hookRunner.Fire(hooks.Event{
					Name:   "sleep_done",
					Phase:  fs.Phase.String(),
					Cycle:  fs.Cycle,
					Preset: m.activePreset.Name,
				})
			}
		}
	}

	if m.showAnim {
		period := animPlayingPeriod
		if m.paused || m.slept || (m.timer != nil && m.timer.FocusState().Phase == timer.PhaseBreak) {
			period = animRestingPeriod
		}
		if m.lastAnimAt.IsZero() {
			m.lastAnimAt = now
		} else if now.Sub(m.lastAnimAt) >= period {
			m.animFrame++
			m.lastAnimAt = now
		}
	}

	if m.mixer != nil {
		m.meters = m.mixer.Meters()
		if m.lastHistAt.IsZero() || now.Sub(m.lastHistAt) >= histSamplePeriod {
			lvl := (m.meters.MasterL + m.meters.MasterR) * 0.5
			if len(m.history) >= maxHistoryCols {
				copy(m.history, m.history[1:])
				m.history[len(m.history)-1] = lvl
			} else {
				m.history = append(m.history, lvl)
			}
			m.lastHistAt = now
		}
	}
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()

	if m.mode == ModeSaveInput {
		return m.handleSaveInputKey(msg, keyStr)
	}
	if m.mode == ModeFocusInput {
		return m.handleFocusInputKey(msg, keyStr)
	}

	action, ok := LookupBinding(m.mode, keyStr)
	if !ok {
		return m, nil
	}

	switch m.mode {
	case ModeNormal:
		return m.execNormalAction(action)
	case ModePicker:
		return m.execPickerAction(action)
	case ModeConfirm:
		return m.execConfirmAction(action)
	}
	return m, nil
}

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action == tea.MouseActionRelease {
		m.mouseDragging = false
		return m, nil
	}
	if m.mode == ModePicker {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			return m.execPickerAction(ActionPickerPrev)
		case tea.MouseButtonWheelDown:
			return m.execPickerAction(ActionPickerNext)
		case tea.MouseButtonLeft:
			if idx, ok := m.galleryLayout().at(msg.X, msg.Y); ok && idx < len(m.allPresets()) && msg.Action == tea.MouseActionPress {
				m.pickerIdx = idx
				return m.execPickerAction(ActionPickerLoad)
			}
		}
	}
	if m.mode != ModeNormal || m.showHelp {
		return m, nil
	}
	if m.fullScene {
		if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress && m.clockAt(msg.X, msg.Y) {
			return m.execNormalAction(ActionFocusCustom)
		}
		return m, nil
	}

	lay := computeLayout(m.width, m.height, m.showViz, m.showAnim)
	if lay.volumeW > 1 && msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress && msg.Y == lay.headerY && msg.X >= lay.volumeX && msg.X < lay.volumeX+lay.volumeW {
		m.dragChannel = -1
		m.mouseDragging = true
	}
	if m.mouseDragging && m.dragChannel == -1 {
		m.setMaster(sliderLevel(msg.X, lay.volumeX, lay.volumeW))
		return m, nil
	}
	inChannelsCard := msg.X >= lay.chCardX && msg.X < lay.chCardX+lay.chCardW &&
		msg.Y >= lay.chCardY && msg.Y < min(lay.chCardY+lay.chCardH, lay.presetY)

	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		if inChannelsCard {
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				m.nudgeSelected(5)
			case tea.MouseButtonWheelDown:
				m.nudgeSelected(-5)
			}
		}
		return m, nil
	}

	chIdx, onRow := lay.channelAt(msg.Y, m.selected)
	onSlider := msg.X >= lay.sliderX && msg.X < lay.sliderX+lay.sliderW
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		if onRow && inChannelsCard {
			m.selected = chIdx
			if onSlider {
				m.mouseDragging = true
				m.dragChannel = chIdx
				m.pushUndo()
				m.setChannelFromSliderX(chIdx, msg.X, lay.sliderX, lay.sliderW)
			}
			return m, nil
		}

		if msg.Y == lay.presetY {
			_, spans := m.presetPillLayout(m.width - 4)
			relX := msg.X - 2
			for _, sp := range spans {
				if relX >= sp.startX && relX < sp.endX {
					m.loadBuiltIn(sp.idx)
					return m, nil
				}
			}
		}
		return m, nil
	}

	if msg.Action == tea.MouseActionMotion && (m.mouseDragging || msg.Button == tea.MouseButtonLeft) {
		if !m.mouseDragging {
			if !onRow || !onSlider {
				return m, nil
			}
			m.selected = chIdx
			m.dragChannel = chIdx
			m.mouseDragging = true
			m.pushUndo()
		}
		m.setChannelFromSliderX(m.dragChannel, msg.X, lay.sliderX, lay.sliderW)
		return m, nil
	}

	return m, nil
}

func sliderLevel(x, start, width int) int {
	if width <= 1 {
		return 100
	}
	return (clampInt(x-start, 0, width-1)*100 + (width-1)/2) / (width - 1)
}

func (m *Model) setChannelFromSliderX(chIdx, x, sliderX, sliderW int) {
	if chIdx < 0 || chIdx >= dsp.NumChannels || sliderW <= 0 {
		return
	}
	level := sliderLevel(x, sliderX, sliderW)
	if m.levels[chIdx] != level {
		m.levels[chIdx] = level
		m.modified = m.levels != m.activePreset.LevelArray()
		m.syncChannelLevels(nudgeRamp)
	}
}

// Switch on explicit view changes, not on ticks: a user can return to the
// mixer during a focus session and stay there through pauses and breaks.
func (m *Model) setFullScene(on bool) {
	m.fullScene = on
	m.showHelp = false
	m.mouseDragging = false
	if on {
		m.interaction = m.now
		m.showAnim = true
	}
}

func (m *Model) startFocus() {
	m.timer.StartFocus()
	m.setFullScene(true)
}

func (m *Model) stopFocus() {
	m.timer.StopFocus()
	m.setFullScene(false)
}

func (m Model) execNormalAction(action Action) (tea.Model, tea.Cmd) {
	if m.showHelp && (action == ActionSelectPrev || action == ActionSelectNext) {
		if action == ActionSelectPrev {
			m.helpOffset = max(0, m.helpOffset-1)
		} else {
			m.helpOffset = min(m.helpOffset+1, max(0, len(HelpEntries())-m.height+1))
		}
		return m, nil
	}
	switch action {
	case ActionQuit:
		return m, tea.Quit

	case ActionToggleHelp:
		m.mouseDragging = false
		m.showHelp = !m.showHelp
		m.helpOffset = 0
		return m, nil

	case ActionCloseOverlay:
		if m.showHelp {
			m.showHelp = false
		} else {
			m.setFullScene(false)
		}
		return m, nil

	case ActionSelectPrev:
		if m.selected > 0 {
			m.selected--
		} else {
			m.selected = dsp.NumChannels - 1
		}

	case ActionSelectNext:
		m.selected = (m.selected + 1) % dsp.NumChannels

	case ActionLevelDown:
		m.nudgeSelected(-5)

	case ActionLevelUp:
		m.nudgeSelected(5)

	case ActionLevelFineDown:
		m.nudgeSelected(-1)

	case ActionLevelFineUp:
		m.nudgeSelected(1)

	case ActionMasterDown:
		m.nudgeMaster(-5)

	case ActionMasterUp:
		m.nudgeMaster(5)

	case ActionToggleMute:
		m.pushUndo()
		m.muted[m.selected] = !m.muted[m.selected]
		m.syncChannelLevels(nudgeRamp)

	case ActionToggleSolo:
		m.pushUndo()
		m.soloed[m.selected] = !m.soloed[m.selected]
		m.syncChannelLevels(nudgeRamp)

	case ActionClearMuteSolo:
		var hasAny bool
		for i := 0; i < dsp.NumChannels; i++ {
			if m.muted[i] || m.soloed[i] {
				hasAny = true
				break
			}
		}
		if hasAny {
			m.pushUndo()
			m.muted = [dsp.NumChannels]bool{}
			m.soloed = [dsp.NumChannels]bool{}
			m.syncChannelLevels(nudgeRamp)
		}

	case ActionUndo:
		m.popUndo()

	case ActionTogglePause:
		m.togglePauseOrWake()

	case ActionPreset1, ActionPreset2, ActionPreset3, ActionPreset4, ActionPreset5,
		ActionPreset6, ActionPreset7, ActionPreset8, ActionPreset9:
		m.loadBuiltIn(int(action - ActionPreset1))

	case ActionOpenPicker:
		m.showHelp = false
		m.pickerErr = ""
		m.mode = ModePicker
		presets := m.allPresets()
		m.pickerIdx = 0
		normActive := preset.NormalizeName(m.activePreset.Name)
		for i, p := range presets {
			if preset.NormalizeName(p.Name) == normActive {
				m.pickerIdx = i
				break
			}
		}

	case ActionOpenSave:
		m.showHelp = false
		m.mode = ModeSaveInput
		m.saveInput = nil
		m.saveErr = ""

	case ActionCopyMix:
		eff := preset.EffectiveLevels(m.levels, m.muted, m.soloed)
		mixStr := preset.FormatMixString(eff)
		if mixStr == "" {
			m.setStatusMsg("mix: (silent)")
			return m, nil
		}
		m.setStatusMsg("mix: " + mixStr)
		return m, copyMixOSC52Cmd(mixStr)

	case ActionDroneKeyNext:
		m.cycleDroneKey(1)

	case ActionDroneKeyPrev:
		m.cycleDroneKey(-1)

	case ActionCycleBinaural:
		m.cycleBinaural()

	case ActionWarmthUp:
		m.setWarmth(m.warmth + 1)

	case ActionWarmthDown:
		m.setWarmth(m.warmth - 1)

	case ActionFocusToggle:
		if m.timer != nil {
			if m.timer.FocusState().Phase == timer.PhaseStopped {
				m.startFocus()
			} else {
				m.timer.ToggleFocusPause()
			}
		}

	case ActionFocusStop:
		if m.timer != nil {
			m.stopFocus()
		}

	case ActionFocusLength:
		if m.timer != nil {
			m.timer.CycleFocusLength()
		}

	case ActionFocusCustom:
		m.showHelp = false
		m.mode = ModeFocusInput
		m.focusInput = nil
		m.focusErr = ""

	case ActionTestBell:
		if m.mixer != nil {
			m.mixer.RingBell()
		}

	case ActionCycleSleep:
		if m.timer != nil {
			dur, wasFading := m.timer.CycleSleep()
			if dur == 0 && wasFading && !m.paused && !m.slept && m.mixer != nil {
				m.mixer.SetFade(1.0, sleepAbort)
			}
		}

	case ActionToggleViz:
		m.showViz = !m.showViz
		m.tickSeq++
		return m, m.nextTickCmd()

	case ActionToggleFullScene:
		m.setFullScene(!m.fullScene)

	case ActionToggleAnim:
		m.showAnim = !m.showAnim
		if !m.showAnim {
			m.fullScene = false
		}
		m.mouseDragging = false
		m.tickSeq++
		return m, m.nextTickCmd()

	case ActionToggleDayNight:
		m.dayNight = !m.dayNight
		if m.store != nil {
			m.store.DayNight = m.dayNight
			_ = m.store.Save()
		}
		if m.dayNight {
			m.setStatusMsg("Day/night cycle on · local time")
		} else {
			m.setStatusMsg("Day/night cycle off")
		}

	case ActionCycleTheme:
		names := ThemeNames()
		m.themeIdx = (m.themeIdx + 1) % len(names)
		if th, ok := GetTheme(names[m.themeIdx]); ok {
			m.theme = th
		}
		if m.store != nil {
			m.store.Theme = m.theme.Name
			_ = m.store.Save()
		}
	}
	return m, nil
}

func (m Model) execPickerAction(action Action) (tea.Model, tea.Cmd) {
	presets := m.allPresets()
	switch action {
	case ActionQuit:
		return m, tea.Quit
	case ActionCloseOverlay:
		m.mode = ModeNormal
		m.pickerErr = ""
	case ActionPickerPrev, ActionPickerNext, ActionPickerUp, ActionPickerDown:
		// Vertical wrapping stays in the same column even when the last
		// row contains only one or two saved mixes.
		cols := 1
		if action == ActionPickerUp || action == ActionPickerDown {
			cols = m.galleryLayout().cols
		}
		col, row := m.pickerIdx%cols, m.pickerIdx/cols
		rows := (len(presets)-1-col)/cols + 1
		if action == ActionPickerUp || action == ActionPickerPrev {
			row--
		} else {
			row++
		}
		m.pickerIdx = col + (row+rows)%rows*cols
		m.pickerErr = ""
	case ActionPickerLoad:
		if m.pickerIdx >= 0 && m.pickerIdx < len(presets) {
			m.loadPreset(presets[m.pickerIdx])
			m.mode = ModeNormal
			m.pickerErr = ""
		}
	case ActionPickerDelete:
		if m.pickerIdx >= 0 && m.pickerIdx < len(presets) {
			p := presets[m.pickerIdx]
			if p.BuiltIn {
				m.pickerErr = "Built-in presets cannot be deleted"
				return m, nil
			}
			m.confirmKind = confirmDeletePreset
			m.confirmTarget = p.Name
			m.confirmReturnMode = ModePicker
			m.mode = ModeConfirm
			m.pickerErr = ""
		}
	}
	return m, nil
}

func (m Model) handleSaveInputKey(msg tea.KeyMsg, keyStr string) (tea.Model, tea.Cmd) {
	if action, ok := LookupBinding(ModeSaveInput, keyStr); ok {
		switch action {
		case ActionQuit:
			return m, tea.Quit
		case ActionCloseOverlay:
			m.mode = ModeNormal
			m.saveInput = nil
			m.saveErr = ""
			return m, nil
		case ActionSaveBackspace:
			if len(m.saveInput) > 0 {
				m.saveInput = m.saveInput[:len(m.saveInput)-1]
				m.saveErr = ""
			}
			return m, nil
		case ActionSaveSubmit:
			return m.submitSaveName()
		}
	}

	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		runes := msg.Runes
		if msg.Type == tea.KeySpace && len(runes) == 0 {
			runes = []rune{' '}
		}
		for _, r := range runes {
			if unicode.IsControl(r) {
				continue
			}
			m.saveInput = append(m.saveInput, r)
		}
		m.saveErr = ""
	}
	return m, nil
}

func (m Model) handleFocusInputKey(msg tea.KeyMsg, keyStr string) (tea.Model, tea.Cmd) {
	if action, ok := LookupBinding(ModeFocusInput, keyStr); ok {
		switch action {
		case ActionQuit:
			return m, tea.Quit
		case ActionCloseOverlay:
			m.mode = ModeNormal
			m.focusInput = nil
			m.focusErr = ""
			return m, nil
		case ActionFocusInputBackspace:
			if len(m.focusInput) > 0 {
				m.focusInput = m.focusInput[:len(m.focusInput)-1]
				m.focusErr = ""
			}
			return m, nil
		case ActionFocusInputSubmit:
			return m.submitFocusDuration()
		}
	}

	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		runes := msg.Runes
		if msg.Type == tea.KeySpace && len(runes) == 0 {
			runes = []rune{' '}
		}
		for _, r := range runes {
			if unicode.IsControl(r) {
				continue
			}
			if len(m.focusInput) < 32 {
				m.focusInput = append(m.focusInput, r)
			}
		}
		m.focusErr = ""
	}
	return m, nil
}

func (m Model) submitFocusDuration() (tea.Model, tea.Cmd) {
	defaultBreak := timer.DefaultBreakDuration
	if m.timer != nil {
		if b := m.timer.FocusState().BreakDuration; b > 0 {
			defaultBreak = b
		}
	}
	focusDur, breakDur, err := parseFocusDurationInput(string(m.focusInput), defaultBreak)
	if err != nil {
		m.focusErr = err.Error()
		return m, nil
	}

	if m.timer != nil {
		fs := m.timer.FocusState()
		wasRunning := fs.Phase != timer.PhaseStopped && !fs.Paused
		wasPaused := fs.Phase != timer.PhaseStopped && fs.Paused
		if fs.Phase != timer.PhaseStopped {
			m.timer.StopFocus()
		}
		m.timer.SetFocusDurations(focusDur, breakDur)
		if wasRunning {
			m.timer.StartFocus()
		} else if wasPaused {
			m.timer.StartFocus()
			m.timer.ToggleFocusPause()
		}
	}

	m.mode = ModeNormal
	m.focusInput = nil
	m.focusErr = ""
	m.setStatusMsg(fmt.Sprintf("focus: %s / break: %s", formatCompactDur(focusDur), formatCompactDur(breakDur)))
	return m, nil
}

func parseFocusDurationInput(raw string, defaultBreak time.Duration) (time.Duration, time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, 0, errors.New("enter a duration (e.g. 45, 45m, 45/10)")
	}
	var parts []string
	if strings.Contains(s, "/") {
		parts = strings.Split(s, "/")
	} else {
		parts = strings.Fields(s)
	}
	if len(parts) < 1 || len(parts) > 2 {
		return 0, 0, errors.New("use <focus> or <focus>/<break> (e.g. 45/10)")
	}

	focusDur, err := parseDurationToken(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("invalid focus duration: %w", err)
	}
	breakDur := defaultBreak
	if len(parts) == 2 {
		breakDur, err = parseDurationToken(parts[1])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid break duration: %w", err)
		}
	}
	return focusDur, breakDur, nil
}

func parseDurationToken(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("empty duration")
	}
	var d time.Duration
	if mins, err := strconv.Atoi(s); err == nil {
		d = time.Duration(mins) * time.Minute
	} else {
		var parseErr error
		d, parseErr = time.ParseDuration(s)
		if parseErr != nil {
			return 0, fmt.Errorf("%q (use e.g. 45, 45m, 1h30m)", s)
		}
	}
	if d <= 0 || d > 24*time.Hour {
		return 0, errors.New("must be > 0 and <= 24h")
	}
	return d, nil
}

func formatCompactDur(d time.Duration) string {
	if d%time.Minute == 0 && d >= time.Minute {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

func (m Model) submitSaveName() (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(string(m.saveInput))
	if err := preset.ValidateName(name); err != nil {
		m.saveErr = err.Error()
		return m, nil
	}

	if m.store != nil {
		norm := preset.NormalizeName(name)
		for _, existing := range m.store.CustomPresets() {
			if preset.NormalizeName(existing.Name) == norm {
				m.confirmKind = confirmOverwritePreset
				m.confirmTarget = name
				m.confirmReturnMode = ModeSaveInput
				m.mode = ModeConfirm
				m.saveErr = ""
				return m, nil
			}
		}
	}

	m.commitCustomSave(name)
	return m, nil
}

func (m *Model) commitCustomSave(name string) {
	eff := preset.EffectiveLevels(m.levels, m.muted, m.soloed)
	p := preset.Preset{
		Name:   name,
		Key:    m.droneKey.String(),
		Levels: preset.LevelsMapFromArray(eff),
	}
	if m.store != nil {
		if err := m.store.UpsertCustom(p); err != nil {
			m.saveErr = err.Error()
			return
		}
		m.store.LastPreset = p.Name
		_ = m.store.Save()
	}
	m.changeScene(p)
	m.modified = false
	m.saveInput = nil
	m.saveErr = ""
	m.mode = ModeNormal
}

func (m Model) execConfirmAction(action Action) (tea.Model, tea.Cmd) {
	switch action {
	case ActionQuit:
		return m, tea.Quit

	case ActionConfirmNo:
		m.mode = m.confirmReturnMode
		m.confirmKind = confirmNone
		m.confirmTarget = ""
		return m, nil

	case ActionConfirmYes:
		switch m.confirmKind {
		case confirmDeletePreset:
			if m.store != nil {
				m.store.DeleteCustom(m.confirmTarget)
				_ = m.store.Save()
			}
			if preset.NormalizeName(m.activePreset.Name) == preset.NormalizeName(m.confirmTarget) {
				m.modified = true
			}
			presets := m.allPresets()
			if m.pickerIdx >= len(presets) && len(presets) > 0 {
				m.pickerIdx = len(presets) - 1
			}
			m.mode = ModePicker
		case confirmOverwritePreset:
			m.commitCustomSave(m.confirmTarget)
		}
		m.confirmKind = confirmNone
		m.confirmTarget = ""
		return m, nil
	}
	return m, nil
}

func (m *Model) captureSnapshot() mixSnapshot {
	return mixSnapshot{
		levels:       m.levels,
		muted:        m.muted,
		soloed:       m.soloed,
		activePreset: clonePreset(m.activePreset),
		modified:     m.modified,
		droneKey:     m.droneKey,
	}
}

func (m *Model) restoreSnapshot(snap mixSnapshot, ramp time.Duration) {
	m.changeScene(clonePreset(snap.activePreset))
	m.levels = snap.levels
	m.muted = snap.muted
	m.soloed = snap.soloed
	m.modified = snap.modified
	m.syncChannelLevels(ramp)
	if m.droneKey != snap.droneKey {
		m.droneKey = snap.droneKey
		if m.mixer != nil {
			m.mixer.SetDroneKey(m.droneKey)
		}
	}
}

func (m *Model) pushUndo() {
	snap := m.captureSnapshot()
	if len(m.undoStack) >= maxUndoSnapshots {
		copy(m.undoStack, m.undoStack[1:])
		m.undoStack[len(m.undoStack)-1] = snap
		return
	}
	m.undoStack = append(m.undoStack, snap)
}

func (m *Model) popUndo() bool {
	n := len(m.undoStack)
	if n == 0 {
		return false
	}
	snap := m.undoStack[n-1]
	m.undoStack = m.undoStack[:n-1]
	m.restoreSnapshot(snap, nudgeRamp)
	return true
}

func (m *Model) setStatusMsg(msg string) {
	m.statusMsg = msg
	m.statusMsgUntil = m.now.Add(statusMsgTTL)
}

func (m *Model) nudgeSelected(delta int) {
	next := clampInt(m.levels[m.selected]+delta, 0, 100)
	if next == m.levels[m.selected] {
		return
	}
	m.pushUndo()
	m.levels[m.selected] = next
	m.modified = m.levels != m.activePreset.LevelArray()
	m.syncChannelLevels(nudgeRamp)
}

func (m *Model) nudgeMaster(delta int) {
	m.setMaster(clampInt(m.master+delta, 0, 100))
}

func (m *Model) setMaster(val int) {
	m.master = clampInt(val, 0, 100)
	if m.fullScene && m.timer.FocusState().Phase != timer.PhaseStopped {
		m.setStatusMsg(fmt.Sprintf("Volume %d%%", m.master))
	}
	if m.mixer != nil {
		m.mixer.SetMaster(float32(m.master)/100.0, nudgeRamp)
	}
	if m.store != nil {
		m.store.Master = m.master
		_ = m.store.Save()
	}
}

func (m *Model) syncChannelLevels(ramp time.Duration) {
	if m.mixer == nil {
		return
	}
	eff := preset.EffectiveLevels(m.levels, m.muted, m.soloed)
	for i := 0; i < dsp.NumChannels; i++ {
		m.mixer.SetLevel(dsp.Channel(i), float32(eff[i])/100.0, ramp)
	}
}

func (m *Model) togglePauseOrWake() {
	if m.slept {
		m.slept = false
		m.paused = false
		if m.timer != nil {
			m.timer.CancelSleep()
		}
		if m.mixer != nil {
			m.mixer.SetFade(1.0, wakeRamp)
		}
		return
	}
	m.paused = !m.paused
	if m.mixer != nil {
		if m.paused {
			m.mixer.SetFade(0.0, pauseRamp)
		} else {
			m.mixer.SetFade(1.0, pauseRamp)
		}
	}
}

func (m *Model) loadBuiltIn(idx int) {
	builtIns := preset.BuiltIns()
	if idx < 0 || idx >= len(builtIns) {
		return
	}
	m.loadPreset(builtIns[idx])
}

func (m *Model) loadPreset(p preset.Preset) {
	m.pushUndo()
	m.applyPreset(p, presetRamp, true)
}

func (m *Model) applyPreset(p preset.Preset, ramp time.Duration, persist bool) {
	cp := clonePreset(p)
	m.changeScene(cp)
	m.levels = cp.LevelArray()
	m.muted = [dsp.NumChannels]bool{}
	m.soloed = [dsp.NumChannels]bool{}
	m.modified = false
	m.syncChannelLevels(ramp)

	if cp.Key != "" {
		if k, ok := dsp.ParseKey(cp.Key); ok {
			m.droneKey = k
			if m.mixer != nil {
				m.mixer.SetDroneKey(k)
			}
		}
	}

	if persist && m.store != nil {
		m.store.LastPreset = cp.Name
		_ = m.store.Save()
	}
}

func (m *Model) cycleDroneKey(dir int) {
	keys := dsp.AllKeys
	idx := 0
	for i, k := range keys {
		if k == m.droneKey {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(keys)) % len(keys)
	m.droneKey = keys[idx]
	if m.mixer != nil {
		m.mixer.SetDroneKey(m.droneKey)
	}
}

func (m *Model) cycleBinaural() {
	nextIdx := 0
	found := false
	for i, hz := range binauralSteps {
		if m.binaural == hz {
			nextIdx = (i + 1) % len(binauralSteps)
			found = true
			break
		}
	}
	if !found {
		for i, hz := range binauralSteps {
			if hz > m.binaural {
				nextIdx = i
				found = true
				break
			}
		}
	}
	m.setBinaural(binauralSteps[nextIdx])
}

func (m *Model) setBinaural(hz float64) {
	if hz < 0 {
		hz = 0
	}
	m.binaural = hz
	if m.mixer != nil {
		m.mixer.SetDroneBinaural(hz)
	}
}

func (m *Model) setWarmth(w int) {
	w = clampInt(w, -2, 2)
	m.warmth = w
	if m.mixer != nil {
		m.mixer.SetWarmth(float32(w) * 0.5)
	}
}

// HandleCtl processes a single control request against the model.
func (m *Model) HandleCtl(req ctl.Request) ctl.Response {
	resp, _ := m.handleCtl(req)
	return resp
}

func (m *Model) handleCtl(req ctl.Request) (ctl.Response, bool) {
	cmd := strings.ToLower(strings.TrimSpace(req.Cmd))
	switch cmd {
	case "status":
		return ctl.Response{OK: true, Status: m.ctlStatus()}, false

	case "pause":
		if !m.paused && !m.slept {
			m.paused = true
			if m.mixer != nil {
				m.mixer.SetFade(0.0, pauseRamp)
			}
		}
		return ctl.Response{OK: true, Message: "paused", Status: m.ctlStatus()}, false

	case "resume":
		if m.slept {
			m.slept = false
			m.paused = false
			if m.timer != nil {
				m.timer.CancelSleep()
			}
			if m.mixer != nil {
				m.mixer.SetFade(1.0, wakeRamp)
			}
		} else if m.paused {
			m.paused = false
			if m.mixer != nil {
				m.mixer.SetFade(1.0, pauseRamp)
			}
		}
		return ctl.Response{OK: true, Message: "playing", Status: m.ctlStatus()}, false

	case "toggle":
		m.togglePauseOrWake()
		st := m.ctlStatus()
		return ctl.Response{OK: true, Message: st.State, Status: st}, false

	case "preset":
		name := strings.TrimSpace(strings.Join(req.Args, " "))
		if name == "" {
			return ctl.Response{OK: false, Error: "missing preset name"}, false
		}
		p, ok := m.findPreset(name)
		if !ok {
			return ctl.Response{OK: false, Error: fmt.Sprintf("unknown preset %q", name)}, false
		}
		m.loadPreset(p)
		return ctl.Response{OK: true, Message: fmt.Sprintf("preset %s", p.Name), Status: m.ctlStatus()}, false

	case "vol", "volume":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: vol <0-100|+N|-N>"}, false
		}
		arg := strings.TrimSpace(req.Args[0])
		if arg == "" {
			return ctl.Response{OK: false, Error: "empty volume"}, false
		}
		if strings.HasPrefix(arg, "+") || strings.HasPrefix(arg, "-") {
			delta, err := strconv.Atoi(arg)
			if err != nil {
				return ctl.Response{OK: false, Error: fmt.Sprintf("invalid volume delta %q", arg)}, false
			}
			m.nudgeMaster(delta)
		} else {
			v, err := strconv.Atoi(arg)
			if err != nil || v < 0 || v > 100 {
				return ctl.Response{OK: false, Error: fmt.Sprintf("volume must be 0..100 (got %q)", arg)}, false
			}
			m.setMaster(v)
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("volume %d%%", m.master), Status: m.ctlStatus()}, false

	case "set":
		if len(req.Args) != 2 {
			return ctl.Response{OK: false, Error: "usage: set <channel> <0-100>"}, false
		}
		ch, ok := dsp.ParseChannel(req.Args[0])
		if !ok {
			return ctl.Response{OK: false, Error: fmt.Sprintf("unknown channel %q", req.Args[0])}, false
		}
		v, err := strconv.Atoi(strings.TrimSpace(req.Args[1]))
		if err != nil || v < 0 || v > 100 {
			return ctl.Response{OK: false, Error: fmt.Sprintf("level must be 0..100 (got %q)", req.Args[1])}, false
		}
		if m.levels[ch] != v {
			m.pushUndo()
			m.levels[ch] = v
			m.modified = m.levels != m.activePreset.LevelArray()
			m.syncChannelLevels(nudgeRamp)
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("%s %d%%", ch.String(), v), Status: m.ctlStatus()}, false

	case "mix":
		spec := strings.TrimSpace(strings.Join(req.Args, ","))
		if spec == "" {
			return ctl.Response{OK: false, Error: "usage: mix <channel:level,...>"}, false
		}
		levels, err := preset.ParseMixString(spec)
		if err != nil {
			return ctl.Response{OK: false, Error: err.Error()}, false
		}
		m.pushUndo()
		m.levels = levels
		m.muted = [dsp.NumChannels]bool{}
		m.soloed = [dsp.NumChannels]bool{}
		m.modified = m.levels != m.activePreset.LevelArray()
		m.syncChannelLevels(nudgeRamp)
		return ctl.Response{OK: true, Message: "mix updated", Status: m.ctlStatus()}, false

	case "key":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: key <note>"}, false
		}
		k, ok := dsp.ParseKey(req.Args[0])
		if !ok {
			return ctl.Response{OK: false, Error: fmt.Sprintf("invalid key %q", req.Args[0])}, false
		}
		m.droneKey = k
		if m.mixer != nil {
			m.mixer.SetDroneKey(k)
		}
		return ctl.Response{OK: true, Message: fmt.Sprintf("key %s", k.String()), Status: m.ctlStatus()}, false

	case "binaural":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: binaural <off|0|4|7|10>"}, false
		}
		arg := strings.ToLower(strings.TrimSpace(req.Args[0]))
		arg = strings.TrimSuffix(arg, "hz")
		var hz float64
		if arg == "off" {
			hz = 0
		} else {
			v, err := strconv.ParseFloat(arg, 64)
			if err != nil || (v != 0 && v != 4 && v != 7 && v != 10) {
				return ctl.Response{OK: false, Error: fmt.Sprintf("binaural must be off, 0, 4, 7, or 10 (got %q)", req.Args[0])}, false
			}
			hz = v
		}
		m.setBinaural(hz)
		return ctl.Response{OK: true, Message: fmt.Sprintf("binaural %.0f Hz", hz), Status: m.ctlStatus()}, false

	case "warmth":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: warmth <-2..+2>"}, false
		}
		w, err := strconv.Atoi(strings.TrimSpace(req.Args[0]))
		if err != nil || w < -2 || w > 2 {
			return ctl.Response{OK: false, Error: fmt.Sprintf("warmth must be -2..2 (got %q)", req.Args[0])}, false
		}
		m.setWarmth(w)
		return ctl.Response{OK: true, Message: fmt.Sprintf("warmth %d", w), Status: m.ctlStatus()}, false

	case "bell":
		if m.mixer != nil {
			m.mixer.RingBell()
		}
		return ctl.Response{OK: true, Message: "bell"}, false

	case "focus":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: focus <start|pause|stop>"}, false
		}
		if m.timer == nil {
			return ctl.Response{OK: false, Error: "timer unavailable"}, false
		}
		sub := strings.ToLower(strings.TrimSpace(req.Args[0]))
		switch sub {
		case "start":
			m.startFocus()
		case "pause":
			fs := m.timer.FocusState()
			if fs.Phase != timer.PhaseStopped && !fs.Paused {
				m.timer.ToggleFocusPause()
			}
		case "resume":
			fs := m.timer.FocusState()
			if fs.Paused {
				m.timer.ToggleFocusPause()
			}
		case "stop":
			m.stopFocus()
		default:
			return ctl.Response{OK: false, Error: fmt.Sprintf("unknown focus subcommand %q (expected start|pause|stop)", req.Args[0])}, false
		}
		return ctl.Response{OK: true, Message: "focus " + sub, Status: m.ctlStatus()}, false

	case "sleep":
		if len(req.Args) != 1 {
			return ctl.Response{OK: false, Error: "usage: sleep <dur|off>"}, false
		}
		if m.timer == nil {
			return ctl.Response{OK: false, Error: "timer unavailable"}, false
		}
		arg := strings.ToLower(strings.TrimSpace(req.Args[0]))
		switch arg {
		case "off", "cancel", "0":
			wasFading := m.timer.CancelSleep()
			if wasFading && !m.paused && !m.slept && m.mixer != nil {
				m.mixer.SetFade(1.0, sleepAbort)
			}
			return ctl.Response{OK: true, Message: "sleep off", Status: m.ctlStatus()}, false
		default:
			d, err := parseCtlDuration(arg)
			if err != nil {
				return ctl.Response{OK: false, Error: err.Error()}, false
			}
			m.timer.StartSleep(d)
			if m.slept {
				m.slept = false
				if !m.paused && m.mixer != nil {
					m.mixer.SetFade(1.0, wakeRamp)
				}
			}
			return ctl.Response{OK: true, Message: "sleep " + d.String(), Status: m.ctlStatus()}, false
		}

	case "quit":
		return ctl.Response{OK: true, Message: "quitting"}, true

	default:
		return ctl.Response{OK: false, Error: fmt.Sprintf("unknown command %q", req.Cmd)}, false
	}
}

func (m Model) ctlStatus() *ctl.Status {
	state := "playing"
	if m.slept {
		state = "slept"
	} else if m.paused {
		state = "paused"
	}

	var focusStr string
	var sleepStr string
	if m.timer != nil {
		fs := m.timer.FocusState()
		if fs.Phase != timer.PhaseStopped {
			focusStr = fmt.Sprintf("%s #%d %s left", fs.Phase.String(), fs.Cycle, formatClock(fs.Remaining))
			if fs.Paused {
				focusStr += " (paused)"
			}
		}
		ss := m.timer.SleepState()
		if ss.Active {
			if ss.Fading {
				sleepStr = "fading " + formatClock(ss.Remaining)
			} else {
				sleepStr = formatClock(ss.Remaining) + " left"
			}
		}
	}

	todayCycles := 0
	if m.stats != nil {
		todayCycles = m.stats.Today(time.Now()).Cycles
	}

	eff := preset.EffectiveLevels(m.levels, m.muted, m.soloed)
	return &ctl.Status{
		State:       state,
		Preset:      m.activePreset.Name,
		Modified:    m.modified,
		Master:      m.master,
		Key:         m.droneKey.String(),
		Binaural:    m.binaural,
		Warmth:      m.warmth,
		Focus:       focusStr,
		Sleep:       sleepStr,
		TodayCycles: todayCycles,
		Levels:      preset.LevelsMapFromArray(eff),
	}
}

func (m Model) findPreset(name string) (preset.Preset, bool) {
	if m.store != nil {
		return m.store.Find(name)
	}
	norm := preset.NormalizeName(name)
	if norm == "" {
		return preset.Preset{}, false
	}
	for _, p := range preset.BuiltIns() {
		if preset.NormalizeName(p.Name) == norm {
			return p, true
		}
	}
	return preset.Preset{}, false
}

func (m Model) allPresets() []preset.Preset {
	if m.store != nil {
		return m.store.AllPresets()
	}
	return preset.BuiltIns()
}

func clonePreset(p preset.Preset) preset.Preset {
	cp := p
	cp.Levels = preset.LevelsMapFromArray(p.LevelArray())
	return cp
}

func copyMixOSC52Cmd(mixStr string) tea.Cmd {
	if mixStr == "" {
		return nil
	}
	return func() tea.Msg {
		if fi, err := os.Stdout.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
			encoded := base64.StdEncoding.EncodeToString([]byte(mixStr))
			_, _ = fmt.Fprintf(os.Stdout, "\x1b]52;c;%s\x07", encoded)
		}
		return nil
	}
}

func parseCtlDuration(s string) (time.Duration, error) {
	const maxDur = 24 * time.Hour
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, errors.New("duration cannot be empty")
	}
	var d time.Duration
	if mins, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if mins <= 0 || mins > int64(maxDur/time.Minute) {
			return 0, errors.New("duration must be > 0 and <= 24h")
		}
		d = time.Duration(mins) * time.Minute
	} else {
		parsed, err := time.ParseDuration(trimmed)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		d = parsed
	}
	if d <= 0 || d > maxDur {
		return 0, errors.New("duration must be > 0 and <= 24h")
	}
	return d, nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
