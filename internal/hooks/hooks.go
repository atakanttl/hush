package hooks

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

const defaultHookTimeout = 10 * time.Second

// Event describes a timer lifecycle event passed to a hook command.
type Event struct {
	Name   string
	Phase  string
	Cycle  int
	Preset string
}

// Runner executes a shell hook command asynchronously on lifecycle events.
type Runner struct {
	Command string
	Timeout time.Duration
	ExecFn  func(ctx context.Context, cmd string, env []string) error
}

// NewRunner returns a Runner configured with a 10s default timeout.
func NewRunner(command string) *Runner {
	return &Runner{
		Command: command,
		Timeout: defaultHookTimeout,
		ExecFn:  defaultHookExec,
	}
}

// Fire executes the configured hook command asynchronously in a goroutine.
// If Command is empty, Fire is a no-op.
func (r *Runner) Fire(ev Event) {
	if r == nil || r.Command == "" {
		return
	}
	cmd := r.Command
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = defaultHookTimeout
	}
	execFn := r.ExecFn
	if execFn == nil {
		execFn = defaultHookExec
	}

	baseEnv := os.Environ()
	env := make([]string, len(baseEnv), len(baseEnv)+4)
	copy(env, baseEnv)
	env = append(env,
		"HUSH_EVENT="+ev.Name,
		"HUSH_PHASE="+ev.Phase,
		"HUSH_CYCLE="+strconv.Itoa(ev.Cycle),
		"HUSH_PRESET="+ev.Preset,
	)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		_ = execFn(ctx, cmd, env)
	}()
}

func defaultHookExec(ctx context.Context, cmd string, env []string) error {
	var c *exec.Cmd
	if runtime.GOOS == "windows" {
		c = exec.CommandContext(ctx, "cmd", "/C", cmd)
	} else {
		c = exec.CommandContext(ctx, "sh", "-c", cmd)
	}
	c.Env = env
	return c.Run()
}
