package ctl

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	serverIOTimeout = 2 * time.Second
	maxRequestBytes = 64 * 1024
)

// Handler processes incoming control requests.
type Handler interface {
	HandleCtl(req Request) Response
}

// HandlerFunc adapts a function to the Handler interface.
type HandlerFunc func(req Request) Response

// HandleCtl calls f(req).
func (f HandlerFunc) HandleCtl(req Request) Response {
	return f(req)
}

// DefaultSocketPath returns the default Unix domain socket path for hush.
func DefaultSocketPath() string {
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		return filepath.Join(xdg, "hush.sock")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("hush-%d.sock", os.Getuid()))
}

// Server listens on a Unix domain socket and dispatches JSON-line control requests.
type Server struct {
	path      string
	handler   Handler
	ln        net.Listener
	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// Listen binds a Unix domain socket at sockPath and serves requests using h.
// If a live hush instance is already listening at sockPath, Listen returns an error.
// If sockPath is a stale socket (connection refused), it is removed before binding.
func Listen(sockPath string, h Handler) (*Server, error) {
	if sockPath == "" {
		return nil, errors.New("hush: socket path cannot be empty")
	}
	if h == nil {
		return nil, errors.New("hush: ctl handler cannot be nil")
	}

	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return nil, fmt.Errorf("hush: create socket dir: %w", err)
	}

	if info, err := os.Lstat(sockPath); err == nil {
		conn, dialErr := net.DialTimeout("unix", sockPath, 500*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("another hush instance is already listening on %s", sockPath)
		}
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("hush: path %s already exists and is not a socket", sockPath)
		}
		if rmErr := os.Remove(sockPath); rmErr != nil && !os.IsNotExist(rmErr) {
			return nil, fmt.Errorf("hush: remove stale socket %s: %w", sockPath, rmErr)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("hush: stat socket %s: %w", sockPath, err)
	}

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("hush: listen on %s: %w", sockPath, err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, fmt.Errorf("hush: chmod socket %s: %w", sockPath, err)
	}

	s := &Server{
		path:    sockPath,
		handler: h,
		ln:      ln,
	}

	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

// Path returns the bound socket path.
func (s *Server) Path() string {
	return s.path
}

// Close stops accepting new connections, waits for active handlers, and removes the socket file.
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		lnErr := s.ln.Close()
		s.wg.Wait()
		rmErr := os.Remove(s.path)
		if os.IsNotExist(rmErr) {
			rmErr = nil
		}
		s.closeErr = errors.Join(lnErr, rmErr)
	})
	return s.closeErr
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.wg.Add(1)
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer s.wg.Done()
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(serverIOTimeout))

	r := bufio.NewReader(io.LimitReader(conn, maxRequestBytes))
	line, err := r.ReadBytes('\n')
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 && err != nil {
		return
	}

	var req Request
	var resp Response
	if uErr := json.Unmarshal(trimmed, &req); uErr != nil {
		resp = Response{
			OK:    false,
			Error: fmt.Sprintf("invalid request: %v", uErr),
		}
	} else {
		resp = s.handler.HandleCtl(req)
	}

	payload, mErr := json.Marshal(resp)
	if mErr != nil {
		payload = []byte(`{"ok":false,"error":"failed to marshal response"}`)
	}
	payload = append(payload, '\n')
	_, _ = conn.Write(payload)
}
