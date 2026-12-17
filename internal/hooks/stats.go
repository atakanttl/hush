package hooks

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"hush/internal/preset"
)

const dateLayout = "2006-01-02"

// DayStats records completed focus sessions for a single calendar day.
type DayStats struct {
	Cycles  int `json:"cycles"`
	Minutes int `json:"minutes"`
}

// StatsStore persists daily focus session statistics as JSON.
type StatsStore struct {
	mu   sync.Mutex
	path string
	days map[string]DayStats
}

// LoadStats loads stats from stats.json in the same config directory as preset.ConfigPath().
func LoadStats() (*StatsStore, error) {
	cfgPath, err := preset.ConfigPath()
	if err != nil {
		return nil, err
	}
	statsPath := filepath.Join(filepath.Dir(cfgPath), "stats.json")
	return LoadStatsFromPath(statsPath)
}

// LoadStatsFromPath loads stats from path. A missing file returns empty stats
// without creating directories or files.
func LoadStatsFromPath(path string) (*StatsStore, error) {
	s := &StatsStore{
		path: path,
		days: make(map[string]DayStats),
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, fmt.Errorf("hush: read stats: %w", err)
	}

	var days map[string]DayStats
	if err := json.Unmarshal(data, &days); err != nil {
		return nil, fmt.Errorf("hush: parse stats: %w", err)
	}
	if days != nil {
		s.days = days
	}
	return s, nil
}

// Path returns the stats file path associated with the store.
func (s *StatsStore) Path() string {
	return s.path
}

// RecordFocus increments today's (YYYY-MM-DD) cycles and rounded minutes and persists atomically.
func (s *StatsStore) RecordFocus(now time.Time, dur time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := now.Format(dateLayout)
	mins := 0
	if dur > 0 {
		mins = int(math.Round(dur.Minutes()))
	}

	prev, existed := s.days[key]
	s.days[key] = DayStats{
		Cycles:  prev.Cycles + 1,
		Minutes: prev.Minutes + mins,
	}

	if err := s.saveLocked(); err != nil {
		if existed {
			s.days[key] = prev
		} else {
			delete(s.days, key)
		}
		return err
	}
	return nil
}

// Today returns the recorded stats for now's calendar date (YYYY-MM-DD).
func (s *StatsStore) Today(now time.Time) DayStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.days[now.Format(dateLayout)]
}

func (s *StatsStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("hush: create stats dir: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("hush: chmod stats dir: %w", err)
	}

	payload, err := json.MarshalIndent(s.days, "", "  ")
	if err != nil {
		return fmt.Errorf("hush: marshal stats: %w", err)
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, ".stats-*.tmp")
	if err != nil {
		return fmt.Errorf("hush: create temp stats: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("hush: chmod temp stats: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("hush: write temp stats: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("hush: close temp stats: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("hush: rename stats: %w", err)
	}
	cleanup = false
	return nil
}
