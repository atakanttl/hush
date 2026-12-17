package timer

import (
	"testing"
	"time"
)

type fakeClock struct {
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.now = c.now.Add(d)
}

func TestFocusBreakLoopAndBells(t *testing.T) {
	clk := newFakeClock()
	m := NewManager(clk.Now)

	m.StartFocus()
	st := m.FocusState()
	if st.Phase != PhaseFocus || st.Cycle != 1 || st.Remaining != 25*time.Minute {
		t.Fatalf("initial focus state = %+v", st)
	}

	// Mid-focus tick: no transition, no bell.
	clk.Advance(10 * time.Minute)
	res := m.Tick()
	if res.FocusTransition || res.RingBell {
		t.Fatalf("unexpected transition at 10m: %+v", res)
	}
	if got := m.FocusState().Remaining; got != 15*time.Minute {
		t.Fatalf("remaining = %v, want 15m", got)
	}

	// End of focus #1 -> break #1 + bell.
	clk.Advance(15 * time.Minute)
	res = m.Tick()
	if !res.FocusTransition || res.NewPhase != PhaseBreak || res.Cycle != 1 || !res.RingBell {
		t.Fatalf("expected focus->break transition with bell, got %+v", res)
	}
	if st := m.FocusState(); st.Phase != PhaseBreak || st.Cycle != 1 || st.Remaining != 5*time.Minute {
		t.Fatalf("break state = %+v", st)
	}

	// End of break #1 -> focus #2 + bell.
	clk.Advance(5 * time.Minute)
	res = m.Tick()
	if !res.FocusTransition || res.NewPhase != PhaseFocus || res.Cycle != 2 || !res.RingBell {
		t.Fatalf("expected break->focus #2 transition with bell, got %+v", res)
	}
	if st := m.FocusState(); st.Phase != PhaseFocus || st.Cycle != 2 || st.Remaining != 25*time.Minute {
		t.Fatalf("focus #2 state = %+v", st)
	}
}

func TestFocusPauseResumePreservesRemaining(t *testing.T) {
	clk := newFakeClock()
	m := NewManager(clk.Now)

	// ToggleFocusPause from stopped starts focus.
	m.ToggleFocusPause()
	clk.Advance(7 * time.Minute)
	m.ToggleFocusPause() // pause with 18m remaining

	st := m.FocusState()
	if !st.Paused || st.Remaining != 18*time.Minute {
		t.Fatalf("paused state = %+v", st)
	}

	// Time advances while paused: remaining must remain frozen, no transition.
	clk.Advance(30 * time.Minute)
	if res := m.Tick(); res.FocusTransition || res.RingBell {
		t.Fatalf("paused timer must not transition: %+v", res)
	}
	if st := m.FocusState(); !st.Paused || st.Remaining != 18*time.Minute {
		t.Fatalf("remaining drifted while paused: %+v", st)
	}

	// Resume and advance 18m -> transitions to break.
	m.ToggleFocusPause()
	if st := m.FocusState(); st.Paused || st.Remaining != 18*time.Minute {
		t.Fatalf("resumed state = %+v", st)
	}
	clk.Advance(18 * time.Minute)
	res := m.Tick()
	if !res.FocusTransition || res.NewPhase != PhaseBreak || !res.RingBell {
		t.Fatalf("expected break transition after remaining elapsed, got %+v", res)
	}

	// StopFocus resets everything.
	m.StopFocus()
	st = m.FocusState()
	if st.Phase != PhaseStopped || st.Cycle != 0 || st.Paused || st.Remaining != 0 {
		t.Fatalf("stopped state = %+v", st)
	}
}

func TestOverdueSystemSleepCollapsesToCurrentPhaseAndRingsOnce(t *testing.T) {
	clk := newFakeClock()
	m := NewManager(clk.Now)
	m.StartFocus()

	// Sleep for 62 minutes:
	// 0..25m Focus #1, 25..30m Break #1, 30..55m Focus #2, 55..60m Break #2, 60..85m Focus #3.
	clk.Advance(62 * time.Minute)
	res := m.Tick()
	if !res.FocusTransition || res.NewPhase != PhaseFocus || res.Cycle != 3 || !res.RingBell {
		t.Fatalf("overdue collapse result = %+v, want Focus #3 with 1 bell", res)
	}
	st := m.FocusState()
	if st.Phase != PhaseFocus || st.Cycle != 3 || st.Remaining != 23*time.Minute {
		t.Fatalf("focus state after overdue collapse = %+v, want Focus #3 23m remaining", st)
	}
}

func TestCycleFocusLength(t *testing.T) {
	clk := newFakeClock()
	m := NewManager(clk.Now)

	// Without custom durations: 25/5 -> 50/10 -> 25/5.
	f, b, ok := m.CycleFocusLength()
	if !ok || f != 50*time.Minute || b != 10*time.Minute {
		t.Fatalf("cycle 1 = (%v, %v, %v)", f, b, ok)
	}
	f, b, ok = m.CycleFocusLength()
	if !ok || f != 25*time.Minute || b != 5*time.Minute {
		t.Fatalf("cycle 2 = (%v, %v, %v)", f, b, ok)
	}

	// With custom durations: 25/5 -> 50/10 -> custom -> 25/5.
	m.SetFocusDurations(40*time.Minute, 8*time.Minute)
	f, b, ok = m.CycleFocusLength()
	if !ok || f != 25*time.Minute || b != 5*time.Minute {
		t.Fatalf("from custom -> 25/5 = (%v, %v, %v)", f, b, ok)
	}
	f, b, ok = m.CycleFocusLength()
	if !ok || f != 50*time.Minute || b != 10*time.Minute {
		t.Fatalf("from 25/5 -> 50/10 = (%v, %v, %v)", f, b, ok)
	}
	f, b, ok = m.CycleFocusLength()
	if !ok || f != 40*time.Minute || b != 8*time.Minute {
		t.Fatalf("from 50/10 -> custom = (%v, %v, %v)", f, b, ok)
	}

	// Cannot cycle while running or paused.
	m.StartFocus()
	f, b, ok = m.CycleFocusLength()
	if ok || f != 40*time.Minute || b != 8*time.Minute {
		t.Fatalf("CycleFocusLength must be no-op while running, got (%v, %v, %v)", f, b, ok)
	}
}

func TestSleepTimerFadeStartAndShortDurations(t *testing.T) {
	clk := newFakeClock()
	m := NewManager(clk.Now)

	// Duration >= 15s: fade starts at deadline - 15s.
	m.StartSleep(1 * time.Minute)
	clk.Advance(44 * time.Second)
	if res := m.Tick(); res.StartSleepFade || res.SleepDone {
		t.Fatalf("fade started too early: %+v", res)
	}
	clk.Advance(1 * time.Second) // t = 45s
	res := m.Tick()
	if !res.StartSleepFade || res.SleepFadeDuration != 15*time.Second || res.SleepDone {
		t.Fatalf("expected 15s fade start at 45s, got %+v", res)
	}
	// Subsequent tick during fade does not re-trigger StartSleepFade.
	clk.Advance(5 * time.Second)
	if res := m.Tick(); res.StartSleepFade || res.SleepDone {
		t.Fatalf("unexpected fade retrigger/completion at 50s: %+v", res)
	}
	clk.Advance(10 * time.Second) // t = 60s
	res = m.Tick()
	if !res.SleepDone {
		t.Fatalf("expected SleepDone at 60s, got %+v", res)
	}
	if st := m.SleepState(); st.Active || st.Fading || !st.Slept {
		t.Fatalf("unexpected sleep state after completion: %+v", st)
	}

	// Duration < 15s: fade starts immediately over min(15s, dur).
	m.StartSleep(8 * time.Second)
	res = m.Tick()
	if !res.StartSleepFade || res.SleepFadeDuration != 8*time.Second || res.SleepDone {
		t.Fatalf("short sleep fade start = %+v", res)
	}
	clk.Advance(8 * time.Second)
	res = m.Tick()
	if !res.SleepDone {
		t.Fatalf("short sleep expected SleepDone after 8s, got %+v", res)
	}

	// Already-passed deadline fades immediately and completes.
	m.StartSleep(-5 * time.Second)
	res = m.Tick()
	if !res.StartSleepFade || res.SleepFadeDuration != 0 || !res.SleepDone {
		t.Fatalf("past deadline sleep = %+v", res)
	}
}

func TestBellSuppressedAfterSleepFadeStarts(t *testing.T) {
	clk := newFakeClock()
	m := NewManager(clk.Now)
	m.SetFocusDurations(1*time.Minute, 1*time.Minute)
	m.StartFocus()
	m.StartSleep(1 * time.Minute)

	// At t=45s, sleep fade starts.
	clk.Advance(45 * time.Second)
	res := m.Tick()
	if !res.StartSleepFade {
		t.Fatalf("expected sleep fade start at 45s, got %+v", res)
	}

	// At t=60s, focus transitions AND sleep finishes -> bell must be suppressed.
	clk.Advance(15 * time.Second)
	res = m.Tick()
	if !res.FocusTransition || res.RingBell || !res.SleepDone {
		t.Fatalf("expected focus transition with bell suppressed, got %+v", res)
	}
}

func TestCycleSleepAndCancelDuringFade(t *testing.T) {
	clk := newFakeClock()
	m := NewManager(clk.Now)

	wantSteps := []time.Duration{
		15 * time.Minute,
		30 * time.Minute,
		45 * time.Minute,
		60 * time.Minute,
		0,
	}
	for i, want := range wantSteps {
		got, wasFading := m.CycleSleep()
		if got != want || wasFading {
			t.Fatalf("step %d: got (%v, %v), want (%v, false)", i, got, wasFading, want)
		}
	}

	// Turning off during active fade returns wasFading = true.
	m.CycleSleep() // 15m
	m.CycleSleep() // 30m
	m.CycleSleep() // 45m
	m.CycleSleep() // 60m
	clk.Advance(59*time.Minute + 50*time.Second)
	res := m.Tick()
	if !res.StartSleepFade {
		t.Fatalf("expected fade to have started")
	}
	got, wasFading := m.CycleSleep() // 60m -> off
	if got != 0 || !wasFading {
		t.Fatalf("turning off during fade = (%v, %v), want (0, true)", got, wasFading)
	}
}
