package hooks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestNotifyCommandDarwinEscaping(t *testing.T) {
	name, args, ok := notifyCommand(
		"darwin",
		`Focus "1" \ Done`,
		"Break time!\nNext: \"Rest\"\t\\now",
	)
	if !ok {
		t.Fatal("expected darwin command to be supported")
	}
	if name != "osascript" {
		t.Fatalf("name = %q, want osascript", name)
	}
	wantArgs := []string{
		"-e",
		`display notification "Break time!\nNext: \"Rest\"\t\\now" with title "Focus \"1\" \\ Done"`,
	}
	if !slices.Equal(args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", args, wantArgs)
	}
}

func TestNotifyCommandLinux(t *testing.T) {
	name, args, ok := notifyCommand("linux", "hush", "Focus 1 done")
	if !ok {
		t.Fatal("expected linux command to be supported")
	}
	if name != "notify-send" {
		t.Fatalf("name = %q, want notify-send", name)
	}
	wantArgs := []string{"hush", "Focus 1 done"}
	if !slices.Equal(args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", args, wantArgs)
	}
}

func TestNotifierSendAndDisabled(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skipf("notifications only supported on darwin/linux, got %s", runtime.GOOS)
	}

	type call struct {
		name string
		args []string
	}
	ch := make(chan call, 1)

	n := NewNotifier(true)
	n.ExecFn = func(name string, args ...string) error {
		ch <- call{name: name, args: append([]string(nil), args...)}
		return errors.New("missing tool ignored")
	}

	n.Send(`Title "A"`, `Body \ B`)

	select {
	case c := <-ch:
		wantName, wantArgs, _ := notifyCommand(runtime.GOOS, `Title "A"`, `Body \ B`)
		if c.name != wantName || !slices.Equal(c.args, wantArgs) {
			t.Fatalf("ExecFn got (%q, %#v), want (%q, %#v)", c.name, c.args, wantName, wantArgs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Notifier.Send")
	}

	// Disabled notifier must be a no-op.
	var called atomic.Int32
	disabled := NewNotifier(false)
	disabled.ExecFn = func(name string, args ...string) error {
		called.Add(1)
		return nil
	}
	disabled.Send("Title", "Body")
	time.Sleep(30 * time.Millisecond)
	if called.Load() != 0 {
		t.Fatalf("disabled notifier invoked ExecFn %d times, want 0", called.Load())
	}
}

func TestRunnerFireAndEmptyNoOp(t *testing.T) {
	type call struct {
		cmd     string
		env     []string
		hasDL   bool
		dlAfter time.Duration
	}
	ch := make(chan call, 1)

	r := NewRunner("echo hi")
	if r.Timeout != 10*time.Second {
		t.Fatalf("default timeout = %v, want 10s", r.Timeout)
	}
	r.ExecFn = func(ctx context.Context, cmd string, env []string) error {
		dl, ok := ctx.Deadline()
		ch <- call{
			cmd:     cmd,
			env:     env,
			hasDL:   ok,
			dlAfter: time.Until(dl),
		}
		return nil
	}

	r.Fire(Event{
		Name:   "focus_done",
		Phase:  "break",
		Cycle:  3,
		Preset: "Deep Work",
	})

	select {
	case c := <-ch:
		if c.cmd != "echo hi" {
			t.Fatalf("cmd = %q, want %q", c.cmd, "echo hi")
		}
		if !c.hasDL || c.dlAfter <= 0 || c.dlAfter > 11*time.Second {
			t.Fatalf("unexpected deadline: hasDL=%v dlAfter=%v", c.hasDL, c.dlAfter)
		}
		for _, want := range []string{
			"HUSH_EVENT=focus_done",
			"HUSH_PHASE=break",
			"HUSH_CYCLE=3",
			"HUSH_PRESET=Deep Work",
		} {
			if !slices.Contains(c.env, want) {
				t.Fatalf("env missing %q", want)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Runner.Fire")
	}

	// Empty command must be a no-op.
	var emptyCalled atomic.Int32
	empty := NewRunner("")
	empty.ExecFn = func(ctx context.Context, cmd string, env []string) error {
		emptyCalled.Add(1)
		return nil
	}
	empty.Fire(Event{Name: "sleep_done"})
	time.Sleep(30 * time.Millisecond)
	if emptyCalled.Load() != 0 {
		t.Fatalf("empty runner invoked ExecFn %d times, want 0", emptyCalled.Load())
	}
}

func TestStatsStoreMissingAtomicMultiDayAndReload(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "sub", "stats.json")

	// Missing file -> empty stats, nothing created on disk.
	store, err := LoadStatsFromPath(statsPath)
	if err != nil {
		t.Fatalf("LoadStatsFromPath missing failed: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(statsPath)); !os.IsNotExist(err) {
		t.Fatalf("expected parent dir %q not to be created on load", filepath.Dir(statsPath))
	}

	day1 := time.Date(2026, 4, 10, 9, 30, 0, 0, time.UTC)
	day2 := time.Date(2026, 4, 11, 14, 0, 0, 0, time.UTC)

	if got := store.Today(day1); got != (DayStats{}) {
		t.Fatalf("initial Today(day1) = %+v, want zero", got)
	}

	// Record two focus sessions on day1 (25m + 25m31s -> rounded 25 + 26 = 51m).
	if err := store.RecordFocus(day1, 25*time.Minute); err != nil {
		t.Fatalf("RecordFocus 1 failed: %v", err)
	}
	if err := store.RecordFocus(day1, 25*time.Minute+31*time.Second); err != nil {
		t.Fatalf("RecordFocus 2 failed: %v", err)
	}
	// Record one session on day2.
	if err := store.RecordFocus(day2, 50*time.Minute); err != nil {
		t.Fatalf("RecordFocus day2 failed: %v", err)
	}

	// Verify permissions on dir (0700) and file (0600) and no leftover temp files.
	dirInfo, err := os.Stat(filepath.Dir(statsPath))
	if err != nil {
		t.Fatalf("stat stats dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("dir perm = %#o, want 0700", perm)
	}
	fileInfo, err := os.Stat(statsPath)
	if err != nil {
		t.Fatalf("stat stats file: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("file perm = %#o, want 0600", perm)
	}
	entries, err := os.ReadDir(filepath.Dir(statsPath))
	if err != nil {
		t.Fatalf("readdir stats dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "stats.json" {
		t.Fatalf("unexpected files in stats dir: %v", entries)
	}

	if got := store.Today(day1); got != (DayStats{Cycles: 2, Minutes: 51}) {
		t.Fatalf("Today(day1) = %+v, want {Cycles:2 Minutes:51}", got)
	}
	if got := store.Today(day2); got != (DayStats{Cycles: 1, Minutes: 50}) {
		t.Fatalf("Today(day2) = %+v, want {Cycles:1 Minutes:50}", got)
	}

	// Reload from disk and verify persistence.
	reloaded, err := LoadStatsFromPath(statsPath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if got := reloaded.Today(day1); got != (DayStats{Cycles: 2, Minutes: 51}) {
		t.Fatalf("reloaded Today(day1) = %+v, want {Cycles:2 Minutes:51}", got)
	}
	if got := reloaded.Today(day2); got != (DayStats{Cycles: 1, Minutes: 50}) {
		t.Fatalf("reloaded Today(day2) = %+v, want {Cycles:1 Minutes:50}", got)
	}
}

func TestLoadStatsUsesConfigDir(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)

	store, err := LoadStats()
	if err != nil {
		t.Fatalf("LoadStats failed: %v", err)
	}
	want := filepath.Join(xdg, "hush", "stats.json")
	if store.Path() != want {
		t.Fatalf("LoadStats Path = %q, want %q", store.Path(), want)
	}
}
