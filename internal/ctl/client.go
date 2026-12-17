package ctl

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"time"
)

const (
	clientTimeout    = 2 * time.Second
	maxResponseBytes = 1024 * 1024
)

var canonicalChannels = []string{"brown", "pink", "rain", "wind", "waves", "drone", "fire"}

// Send sends a single JSON request over the Unix domain socket at sockPath and returns the response.
func Send(sockPath string, req Request) (Response, error) {
	conn, err := net.DialTimeout("unix", sockPath, clientTimeout)
	if err != nil {
		return Response{}, fmt.Errorf("hush: connect %s: %w", sockPath, err)
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(clientTimeout))

	payload, err := json.Marshal(req)
	if err != nil {
		return Response{}, fmt.Errorf("hush: marshal request: %w", err)
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return Response{}, fmt.Errorf("hush: write request: %w", err)
	}

	r := bufio.NewReader(io.LimitReader(conn, maxResponseBytes))
	line, err := r.ReadBytes('\n')
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		if err != nil {
			return Response{}, fmt.Errorf("hush: read response: %w", err)
		}
		return Response{}, fmt.Errorf("hush: empty response from %s", sockPath)
	}

	var resp Response
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return Response{}, fmt.Errorf("hush: decode response: %w", err)
	}
	return resp, nil
}

// FormatStatus returns a clean, compact multi-line summary of s.
func FormatStatus(s *Status) string {
	if s == nil {
		return ""
	}

	var b strings.Builder

	presetName := s.Preset
	if presetName == "" {
		presetName = "-"
	}
	if s.Modified {
		presetName += "*"
	}

	fmt.Fprintf(&b, "State:   %s\n", s.State)
	fmt.Fprintf(&b, "Preset:  %s\n", presetName)
	fmt.Fprintf(&b, "Master:  %d%%\n", s.Master)
	fmt.Fprintf(&b, "Key:     %s (binaural %.1f Hz, warmth %d%%)\n", s.Key, s.Binaural, s.Warmth)

	if s.Focus != "" {
		fmt.Fprintf(&b, "Focus:   %s\n", s.Focus)
	}
	if s.Sleep != "" {
		fmt.Fprintf(&b, "Sleep:   %s\n", s.Sleep)
	}
	if s.TodayCycles > 0 {
		unit := "cycles"
		if s.TodayCycles == 1 {
			unit = "cycle"
		}
		fmt.Fprintf(&b, "Today:   %d %s\n", s.TodayCycles, unit)
	}

	fmt.Fprintf(&b, "Levels:  %s", formatLevels(s.Levels))
	return b.String()
}

func formatLevels(levels map[string]int) string {
	if len(levels) == 0 {
		return "none"
	}

	seen := make(map[string]bool, len(levels))
	var parts []string

	for _, ch := range canonicalChannels {
		seen[ch] = true
		if v, ok := levels[ch]; ok && v > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", ch, v))
		}
	}

	var extra []string
	for k, v := range levels {
		if !seen[k] && v > 0 {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		parts = append(parts, fmt.Sprintf("%s %d", k, levels[k]))
	}

	if len(parts) == 0 {
		return "all 0"
	}
	return strings.Join(parts, "  ")
}
