package timer

import "time"

const (
	DefaultFocusDuration = 25 * time.Minute
	DefaultBreakDuration = 5 * time.Minute
	LongFocusDuration    = 50 * time.Minute
	LongBreakDuration    = 10 * time.Minute
	MaxSleepFadeDuration = 15 * time.Second
)

// FocusPhase represents the current phase of the focus/break loop.
type FocusPhase int

const (
	PhaseStopped FocusPhase = iota
	PhaseFocus
	PhaseBreak
)

func (p FocusPhase) String() string {
	switch p {
	case PhaseFocus:
		return "focus"
	case PhaseBreak:
		return "break"
	default:
		return "stopped"
	}
}

// FocusState is a snapshot of the focus/break timer.
type FocusState struct {
	Phase         FocusPhase
	Cycle         int
	Paused        bool
	Remaining     time.Duration
	FocusDuration time.Duration
	BreakDuration time.Duration
	HasCustom     bool
}

// SleepState is a snapshot of the sleep timer.
type SleepState struct {
	Active    bool
	Fading    bool
	Slept     bool
	Duration  time.Duration
	Remaining time.Duration
	FadeStart time.Time
	Deadline  time.Time
}

// TickResult describes events produced by a single Manager.Tick call.
type TickResult struct {
	FocusTransition   bool
	NewPhase          FocusPhase
	Cycle             int
	RingBell          bool
	StartSleepFade    bool
	SleepFadeDuration time.Duration
	SleepDone         bool
}

type lengthSlot int

const (
	slotDefault lengthSlot = iota
	slotLong
	slotCustom
)

// Manager manages focus/break and sleep timers using an injectable wall clock.
type Manager struct {
	clock func() time.Time

	focusPhase    FocusPhase
	focusCycle    int
	focusPaused   bool
	focusDeadline time.Time
	focusRemain   time.Duration

	focusDur    time.Duration
	breakDur    time.Duration
	hasCustom   bool
	customFocus time.Duration
	customBreak time.Duration
	slot        lengthSlot

	sleepActive    bool
	sleepFading    bool
	sleepSlept     bool
	sleepDuration  time.Duration
	sleepFadeStart time.Time
	sleepDeadline  time.Time
}

// NewManager creates a timer Manager. If clock is nil, time.Now().Round(0) is used
// so monotonic readings are stripped and system sleep counts as elapsed time.
func NewManager(clock func() time.Time) *Manager {
	if clock == nil {
		clock = func() time.Time { return time.Now().Round(0) }
	}
	return &Manager{
		clock:    clock,
		focusDur: DefaultFocusDuration,
		breakDur: DefaultBreakDuration,
		slot:     slotDefault,
	}
}

func (m *Manager) now() time.Time {
	return m.clock().Round(0)
}

// SetFocusDurations configures focus and break durations (e.g. from CLI flags).
func (m *Manager) SetFocusDurations(focus, brk time.Duration) {
	if focus <= 0 || brk <= 0 {
		return
	}
	m.focusDur = focus
	m.breakDur = brk
	switch {
	case focus == DefaultFocusDuration && brk == DefaultBreakDuration:
		m.slot = slotDefault
	case focus == LongFocusDuration && brk == LongBreakDuration:
		m.slot = slotLong
	default:
		m.hasCustom = true
		m.customFocus = focus
		m.customBreak = brk
		m.slot = slotCustom
	}
}

// CycleFocusLength cycles 25/5 -> 50/10 -> custom (if set) -> 25/5 while stopped.
// If the focus timer is running or paused, it leaves durations unchanged and returns false.
func (m *Manager) CycleFocusLength() (time.Duration, time.Duration, bool) {
	if m.focusPhase != PhaseStopped {
		return m.focusDur, m.breakDur, false
	}
	switch m.slot {
	case slotDefault:
		m.slot = slotLong
		m.focusDur = LongFocusDuration
		m.breakDur = LongBreakDuration
	case slotLong:
		if m.hasCustom {
			m.slot = slotCustom
			m.focusDur = m.customFocus
			m.breakDur = m.customBreak
		} else {
			m.slot = slotDefault
			m.focusDur = DefaultFocusDuration
			m.breakDur = DefaultBreakDuration
		}
	case slotCustom:
		m.slot = slotDefault
		m.focusDur = DefaultFocusDuration
		m.breakDur = DefaultBreakDuration
	}
	return m.focusDur, m.breakDur, true
}

// StartFocus starts the focus timer from stopped, or resumes if paused.
func (m *Manager) StartFocus() {
	now := m.now()
	switch {
	case m.focusPhase == PhaseStopped:
		m.focusPhase = PhaseFocus
		m.focusCycle = 1
		m.focusPaused = false
		m.focusRemain = 0
		m.focusDeadline = now.Add(m.focusDur)
	case m.focusPaused:
		m.focusPaused = false
		m.focusDeadline = now.Add(m.focusRemain)
		m.focusRemain = 0
	}
}

// ToggleFocusPause starts focus if stopped, pauses if running, or resumes if paused.
func (m *Manager) ToggleFocusPause() {
	now := m.now()
	switch {
	case m.focusPhase == PhaseStopped:
		m.focusPhase = PhaseFocus
		m.focusCycle = 1
		m.focusPaused = false
		m.focusRemain = 0
		m.focusDeadline = now.Add(m.focusDur)
	case !m.focusPaused:
		rem := m.focusDeadline.Sub(now)
		if rem < 0 {
			rem = 0
		}
		m.focusRemain = rem
		m.focusPaused = true
	default:
		m.focusDeadline = now.Add(m.focusRemain)
		m.focusRemain = 0
		m.focusPaused = false
	}
}

// StopFocus stops and resets the focus timer.
func (m *Manager) StopFocus() {
	m.focusPhase = PhaseStopped
	m.focusCycle = 0
	m.focusPaused = false
	m.focusRemain = 0
	m.focusDeadline = time.Time{}
}

// StartSleep starts (or restarts) the sleep timer for duration d from now.
func (m *Manager) StartSleep(d time.Duration) {
	now := m.now()
	m.sleepActive = true
	m.sleepFading = false
	m.sleepSlept = false
	m.sleepDuration = d
	m.sleepDeadline = now.Add(d)

	fadeDur := MaxSleepFadeDuration
	if d < fadeDur {
		fadeDur = d
	}
	if fadeDur < 0 {
		fadeDur = 0
	}
	m.sleepFadeStart = m.sleepDeadline.Add(-fadeDur)
}

// CancelSleep clears any active or slept sleep timer state.
// It returns true if a sleep fade was actively in progress when canceled.
func (m *Manager) CancelSleep() bool {
	wasFading := m.sleepActive && m.sleepFading
	m.sleepActive = false
	m.sleepFading = false
	m.sleepSlept = false
	m.sleepDuration = 0
	m.sleepFadeStart = time.Time{}
	m.sleepDeadline = time.Time{}
	return wasFading
}

// CycleSleep cycles off -> 15m -> 30m -> 45m -> 60m -> off, restarting from now.
// Returns the newly selected duration (0 when turned off) and true if a fade was
// already in progress so the caller can fade back in over 1s.
func (m *Manager) CycleSleep() (time.Duration, bool) {
	if !m.sleepActive {
		m.StartSleep(15 * time.Minute)
		return 15 * time.Minute, false
	}

	wasFading := m.sleepFading
	switch m.sleepDuration {
	case 15 * time.Minute:
		m.StartSleep(30 * time.Minute)
		return 30 * time.Minute, wasFading
	case 30 * time.Minute:
		m.StartSleep(45 * time.Minute)
		return 45 * time.Minute, wasFading
	case 45 * time.Minute:
		m.StartSleep(60 * time.Minute)
		return 60 * time.Minute, wasFading
	default:
		m.CancelSleep()
		return 0, wasFading
	}
}

// Tick advances the focus/break and sleep timers to the current clock time.
func (m *Manager) Tick() TickResult {
	now := m.now()
	var res TickResult

	// Evaluate sleep first so bell suppression applies immediately if sleep fade begins on this tick.
	if m.sleepActive {
		if !m.sleepFading && !now.Before(m.sleepFadeStart) {
			m.sleepFading = true
			res.StartSleepFade = true
			fadeRem := m.sleepDeadline.Sub(now)
			if fadeRem < 0 {
				fadeRem = 0
			}
			res.SleepFadeDuration = fadeRem
		}
		if !now.Before(m.sleepDeadline) {
			res.SleepDone = true
			m.sleepSlept = true
			m.sleepActive = false
			m.sleepFading = false
		}
	}

	if m.focusPhase != PhaseStopped && !m.focusPaused && m.focusDur > 0 && m.breakDur > 0 {
		if !now.Before(m.focusDeadline) {
			m.advanceOneFocusStep()

			period := m.focusDur + m.breakDur
			if !now.Before(m.focusDeadline) && period > 0 {
				overdue := now.Sub(m.focusDeadline)
				if full := int(overdue / period); full > 0 {
					m.focusCycle += full
					m.focusDeadline = m.focusDeadline.Add(time.Duration(full) * period)
				}
				for !now.Before(m.focusDeadline) {
					m.advanceOneFocusStep()
				}
			}

			res.FocusTransition = true
			res.NewPhase = m.focusPhase
			res.Cycle = m.focusCycle
			if !m.sleepFading && !m.sleepSlept {
				res.RingBell = true
			}
		}
	}

	return res
}

func (m *Manager) advanceOneFocusStep() {
	if m.focusPhase == PhaseFocus {
		m.focusPhase = PhaseBreak
		m.focusDeadline = m.focusDeadline.Add(m.breakDur)
	} else {
		m.focusPhase = PhaseFocus
		m.focusCycle++
		m.focusDeadline = m.focusDeadline.Add(m.focusDur)
	}
}

// FocusState returns a snapshot of the focus/break timer.
func (m *Manager) FocusState() FocusState {
	st := FocusState{
		Phase:         m.focusPhase,
		Cycle:         m.focusCycle,
		Paused:        m.focusPaused,
		FocusDuration: m.focusDur,
		BreakDuration: m.breakDur,
		HasCustom:     m.hasCustom,
	}
	if m.focusPhase == PhaseStopped {
		return st
	}
	if m.focusPaused {
		st.Remaining = m.focusRemain
		return st
	}
	rem := m.focusDeadline.Sub(m.now())
	if rem < 0 {
		rem = 0
	}
	st.Remaining = rem
	return st
}

// SleepState returns a snapshot of the sleep timer.
func (m *Manager) SleepState() SleepState {
	st := SleepState{
		Active:    m.sleepActive,
		Fading:    m.sleepFading,
		Slept:     m.sleepSlept,
		Duration:  m.sleepDuration,
		FadeStart: m.sleepFadeStart,
		Deadline:  m.sleepDeadline,
	}
	if m.sleepActive {
		rem := m.sleepDeadline.Sub(m.now())
		if rem < 0 {
			rem = 0
		}
		st.Remaining = rem
	}
	return st
}
