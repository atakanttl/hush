package ctl

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func testSocketPath(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if len(p) < 100 {
		return p
	}
	dir, err := os.MkdirTemp("/tmp", "hctl-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, name)
}

func TestRoundTripStatusAndCommand(t *testing.T) {
	sockPath := testSocketPath(t, "h.sock")

	srv, err := Listen(sockPath, HandlerFunc(func(req Request) Response {
		switch req.Cmd {
		case "status":
			return Response{
				OK: true,
				Status: &Status{
					State:       "playing",
					Preset:      "Deep Work",
					Modified:    true,
					Master:      80,
					Key:         "D",
					Binaural:    4.5,
					Warmth:      30,
					Focus:       "24:10 left",
					TodayCycles: 2,
					Levels: map[string]int{
						"brown": 85,
						"pink":  65,
						"drone": 70,
					},
				},
			}
		case "volume":
			if len(req.Args) != 1 {
				return Response{OK: false, Error: "missing volume arg"}
			}
			return Response{
				OK:      true,
				Message: fmt.Sprintf("volume set to %s", req.Args[0]),
			}
		default:
			return Response{OK: false, Error: "unknown command"}
		}
	}))
	if err != nil {
		t.Fatalf("Listen failed: %v", err)
	}
	defer func() {
		if err := srv.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
	}()

	if srv.Path() != sockPath {
		t.Fatalf("Path() = %q, want %q", srv.Path(), sockPath)
	}

	info, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("socket perm = %#o, want 0600", perm)
	}

	resp, err := Send(sockPath, Request{Cmd: "status"})
	if err != nil {
		t.Fatalf("Send status failed: %v", err)
	}
	if !resp.OK || resp.Status == nil {
		t.Fatalf("unexpected status response: %+v", resp)
	}
	if resp.Status.Preset != "Deep Work" || !resp.Status.Modified || resp.Status.Master != 80 {
		t.Fatalf("unexpected status payload: %+v", resp.Status)
	}
	if resp.Status.Levels["brown"] != 85 || resp.Status.Levels["drone"] != 70 {
		t.Fatalf("unexpected levels: %+v", resp.Status.Levels)
	}

	cmdResp, err := Send(sockPath, Request{Cmd: "volume", Args: []string{"60"}})
	if err != nil {
		t.Fatalf("Send volume failed: %v", err)
	}
	if !cmdResp.OK || cmdResp.Message != "volume set to 60" {
		t.Fatalf("unexpected command response: %+v", cmdResp)
	}
}

func TestStaleSocketRecovery(t *testing.T) {
	sockPath := testSocketPath(t, "stale.sock")

	// Create a stale socket file by binding and closing without unlinking.
	addr, err := net.ResolveUnixAddr("unix", sockPath)
	if err != nil {
		t.Fatalf("ResolveUnixAddr: %v", err)
	}
	rawLn, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatalf("ListenUnix: %v", err)
	}
	rawLn.SetUnlinkOnClose(false)
	if err := rawLn.Close(); err != nil {
		t.Fatalf("close raw listener: %v", err)
	}

	if _, err := os.Lstat(sockPath); err != nil {
		t.Fatalf("expected stale socket to exist: %v", err)
	}

	srv, err := Listen(sockPath, HandlerFunc(func(req Request) Response {
		return Response{OK: true, Message: "recovered"}
	}))
	if err != nil {
		t.Fatalf("Listen should recover stale socket, got: %v", err)
	}
	defer srv.Close()

	resp, err := Send(sockPath, Request{Cmd: "ping"})
	if err != nil {
		t.Fatalf("Send after stale recovery failed: %v", err)
	}
	if !resp.OK || resp.Message != "recovered" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestActiveServerCollisionDetection(t *testing.T) {
	sockPath := testSocketPath(t, "active.sock")

	srv1, err := Listen(sockPath, HandlerFunc(func(req Request) Response {
		return Response{OK: true}
	}))
	if err != nil {
		t.Fatalf("first Listen failed: %v", err)
	}
	defer srv1.Close()

	srv2, err := Listen(sockPath, HandlerFunc(func(req Request) Response {
		return Response{OK: true}
	}))
	if err == nil {
		_ = srv2.Close()
		t.Fatal("expected second Listen on active socket to fail")
	}
	if !strings.Contains(err.Error(), "already listening") {
		t.Fatalf("unexpected collision error: %v", err)
	}

	// Original server must still respond normally.
	resp, err := Send(sockPath, Request{Cmd: "ping"})
	if err != nil || !resp.OK {
		t.Fatalf("original server unhealthy after collision: resp=%+v err=%v", resp, err)
	}
}

func TestCleanShutdownRemovesSocket(t *testing.T) {
	sockPath := testSocketPath(t, "clean.sock")

	srv, err := Listen(sockPath, HandlerFunc(func(req Request) Response {
		return Response{OK: true}
	}))
	if err != nil {
		t.Fatalf("Listen failed: %v", err)
	}

	if _, err := os.Lstat(sockPath); err != nil {
		t.Fatalf("expected socket to exist while listening: %v", err)
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	// Closing a second time should be idempotent.
	if err := srv.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}

	if _, err := os.Lstat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected socket %q to be removed after Close, stat err=%v", sockPath, err)
	}
}

func TestDefaultSocketPath(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/tmp/xdg-rt")
	if got, want := DefaultSocketPath(), filepath.Join("/tmp/xdg-rt", "hush.sock"); got != want {
		t.Fatalf("DefaultSocketPath with XDG_RUNTIME_DIR = %q, want %q", got, want)
	}

	t.Setenv("XDG_RUNTIME_DIR", "")
	wantFallback := filepath.Join(os.TempDir(), fmt.Sprintf("hush-%d.sock", os.Getuid()))
	if got := DefaultSocketPath(); got != wantFallback {
		t.Fatalf("DefaultSocketPath fallback = %q, want %q", got, wantFallback)
	}
}

func TestFormatStatus(t *testing.T) {
	if got := FormatStatus(nil); got != "" {
		t.Fatalf("FormatStatus(nil) = %q, want empty", got)
	}

	out := FormatStatus(&Status{
		State:       "playing",
		Preset:      "Rainy Night",
		Modified:    true,
		Master:      75,
		Key:         "C",
		Binaural:    4.0,
		Warmth:      20,
		Focus:       "12:34 left",
		Sleep:       "29:59 left",
		TodayCycles: 3,
		Levels: map[string]int{
			"brown": 75,
			"rain":  95,
			"wind":  70,
			"pink":  0,
		},
	})

	lines := strings.Split(out, "\n")
	for _, wantSubstr := range []string{
		"playing",
		"Rainy Night*",
		"75%",
		"C (binaural 4.0 Hz, warmth 20%)",
		"12:34 left",
		"29:59 left",
		"3 cycles",
		"brown 75  rain 95  wind 70",
	} {
		if !slices.ContainsFunc(lines, func(line string) bool {
			return strings.Contains(line, wantSubstr)
		}) {
			t.Fatalf("FormatStatus missing %q in:\n%s", wantSubstr, out)
		}
	}
	if strings.Contains(out, "pink") {
		t.Fatalf("FormatStatus should omit 0-level channels when others are active:\n%s", out)
	}
}
