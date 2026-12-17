package hooks

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const notifyTimeout = 5 * time.Second

// Notifier sends best-effort desktop notifications asynchronously.
type Notifier struct {
	Enabled bool
	ExecFn  func(name string, args ...string) error
}

// NewNotifier returns a Notifier using the default OS command executor.
func NewNotifier(enabled bool) *Notifier {
	return &Notifier{
		Enabled: enabled,
		ExecFn:  defaultNotifyExec,
	}
}

// Send dispatches a desktop notification asynchronously with a 5s timeout.
// Errors (such as missing notification tools) are silently ignored.
func (n *Notifier) Send(title, body string) {
	if n == nil || !n.Enabled {
		return
	}
	name, args, ok := notifyCommand(runtime.GOOS, title, body)
	if !ok {
		return
	}
	execFn := n.ExecFn
	if execFn == nil {
		execFn = defaultNotifyExec
	}
	go func() {
		_ = execFn(name, args...)
	}()
}

func notifyCommand(goos, title, body string) (string, []string, bool) {
	switch goos {
	case "darwin":
		script := fmt.Sprintf(
			"display notification %s with title %s",
			appleScriptQuote(body),
			appleScriptQuote(title),
		)
		return "osascript", []string{"-e", script}, true
	case "linux":
		return "notify-send", []string{title, body}, true
	default:
		return "", nil, false
	}
}

func appleScriptQuote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func defaultNotifyExec(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run()
}
