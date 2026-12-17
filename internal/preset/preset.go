package preset

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const CurrentVersion = 1

// NumChannels is the total number of mixer channels.
const NumChannels = 10

// ChannelKeys defines the 10 mixer channels in canonical order.
var ChannelKeys = [NumChannels]string{
	"brown", "pink", "rain", "wind", "waves",
	"drone", "fire", "thunder", "vinyl", "crickets",
}

// Preset represents a named mix of channel positions (0..100) and optional drone key.
type Preset struct {
	Name    string         `json:"name"`
	Key     string         `json:"key,omitempty"`
	Levels  map[string]int `json:"levels"`
	BuiltIn bool           `json:"-"`
}

type builtInDef struct {
	preset    Preset
	shortName string
}

var builtInDefs = []builtInDef{
	{
		preset: Preset{
			Name:    "Deep Work",
			Levels:  LevelsMapFromArray([NumChannels]int{85, 65, 0, 0, 0, 70, 0, 0, 0, 0}),
			BuiltIn: true,
		},
		shortName: "Deep",
	},
	{
		preset: Preset{
			Name:    "Rainy Night",
			Levels:  LevelsMapFromArray([NumChannels]int{75, 0, 95, 70, 0, 0, 0, 0, 0, 0}),
			BuiltIn: true,
		},
		shortName: "Rain",
	},
	{
		preset: Preset{
			Name:    "Cabin Fire",
			Levels:  LevelsMapFromArray([NumChannels]int{0, 0, 80, 65, 0, 0, 90, 0, 0, 0}),
			BuiltIn: true,
		},
		shortName: "Cabin",
	},
	{
		preset: Preset{
			Name:    "Midnight Drone",
			Levels:  LevelsMapFromArray([NumChannels]int{75, 0, 0, 60, 0, 90, 0, 0, 0, 0}),
			BuiltIn: true,
		},
		shortName: "Midnight",
	},
	{
		preset: Preset{
			Name:    "Ocean",
			Levels:  LevelsMapFromArray([NumChannels]int{70, 0, 0, 60, 95, 0, 0, 0, 0, 0}),
			BuiltIn: true,
		},
		shortName: "Ocean",
	},
	{
		preset: Preset{Name: "Stormwatch", BuiltIn: true, Levels: map[string]int{
			"rain": 88, "thunder": 84, "wind": 72, "brown": 58,
		}},
		shortName: "Storm",
	},
	{
		preset: Preset{Name: "Porch Light", BuiltIn: true, Levels: map[string]int{
			"fire": 83, "crickets": 74, "wind": 62,
		}},
		shortName: "Porch",
	},
	{
		preset: Preset{Name: "Side B", BuiltIn: true, Levels: map[string]int{
			"vinyl": 84, "drone": 77, "pink": 55,
		}},
		shortName: "Side B",
	},
	{
		preset: Preset{Name: "Last Ferry", BuiltIn: true, Levels: map[string]int{
			"waves": 86, "drone": 75, "rain": 68, "wind": 57,
		}},
		shortName: "Ferry",
	},
}

// LevelArray returns channel levels in canonical ChannelKeys order, clamped to [0, 100].
func (p Preset) LevelArray() [NumChannels]int {
	var out [NumChannels]int
	for i, k := range ChannelKeys {
		if p.Levels != nil {
			out[i] = clampLevel(p.Levels[k])
		}
	}
	return out
}

// ShortName returns the compact display name for built-in presets, or Name otherwise.
func (p Preset) ShortName() string {
	norm := NormalizeName(p.Name)
	for _, b := range builtInDefs {
		if NormalizeName(b.preset.Name) == norm {
			return b.shortName
		}
	}
	return p.Name
}

// LevelsMapFromArray builds a levels map with all canonical keys clamped to [0, 100].
func LevelsMapFromArray(a [NumChannels]int) map[string]int {
	m := make(map[string]int, len(ChannelKeys))
	for i, k := range ChannelKeys {
		m[k] = clampLevel(a[i])
	}
	return m
}

func clonePreset(p Preset) Preset {
	cp := p
	cp.Levels = LevelsMapFromArray(p.LevelArray())
	return cp
}

// BuiltIns returns copies of the built-in presets in display order.
func BuiltIns() []Preset {
	out := make([]Preset, len(builtInDefs))
	for i, b := range builtInDefs {
		out[i] = clonePreset(b.preset)
	}
	return out
}

// Config is the persisted user configuration schema.
type Config struct {
	Version    int      `json:"version"`
	Theme      string   `json:"theme,omitempty"`
	DayNight   bool     `json:"day_night,omitempty"`
	Master     int      `json:"master"`
	LastPreset string   `json:"last_preset,omitempty"`
	Presets    []Preset `json:"presets,omitempty"`
}

func defaultConfig() Config {
	return Config{
		Version: CurrentVersion,
		Master:  75,
	}
}

// ConfigPath resolves the user configuration file path per §6.2.
func ConfigPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "hush", "config.json"), nil
	}
	if runtime.GOOS == "windows" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("hush: resolve user config dir: %w", err)
		}
		return filepath.Join(dir, "hush", "config.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("hush: resolve home dir: %w", err)
	}
	return filepath.Join(home, ".config", "hush", "config.json"), nil
}

// Store manages configuration and custom presets.
type Store struct {
	Config
	path                 string
	readOnly             bool
	corruptPendingBackup bool
}

// Load loads configuration from the default ConfigPath.
func Load() (*Store, []string, error) {
	p, err := ConfigPath()
	if err != nil {
		return nil, nil, err
	}
	return LoadFromPath(p)
}

// LoadFromPath loads configuration from path without ever creating or modifying files.
func LoadFromPath(path string) (*Store, []string, error) {
	s := &Store{
		Config: defaultConfig(),
		path:   path,
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil, nil
		}
		return nil, nil, fmt.Errorf("hush: read config: %w", err)
	}

	cfg := defaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		s.corruptPendingBackup = true
		return s, []string{
			fmt.Sprintf("config %s is corrupt (%v); using defaults", path, err),
		}, nil
	}

	var warnings []string
	if cfg.Version > CurrentVersion {
		s.readOnly = true
		warnings = append(warnings, fmt.Sprintf(
			"config version %d is newer than supported version %d; running read-only",
			cfg.Version, CurrentVersion,
		))
	} else if cfg.Version <= 0 {
		cfg.Version = CurrentVersion
	}

	cfg.Master = clampLevel(cfg.Master)

	// A new built-in may have the same name as a previously valid custom
	// mix. Preserve the mix and the startup selection, including on reload.
	reserved := make(map[string]bool)
	for _, p := range cfg.Presets {
		reserved[NormalizeName(p.Name)] = true
	}
	var cleanPresets []Preset
	seen := make(map[string]int)
	for _, raw := range cfg.Presets {
		trimmed := strings.TrimSpace(raw.Name)
		if isBuiltInName(trimmed) && utf8.RuneCountInString(trimmed) <= 32 {
			old := trimmed
			for n := 1; ; n++ {
				suffix := " (custom)"
				if n > 1 {
					suffix = fmt.Sprintf(" (custom %d)", n)
				}
				trimmed = strings.Join(strings.Fields(old), " ") + suffix
				if !reserved[NormalizeName(trimmed)] {
					break
				}
			}
			reserved[NormalizeName(trimmed)] = true
			if NormalizeName(cfg.LastPreset) == NormalizeName(old) {
				cfg.LastPreset = trimmed
			}
			warnings = append(warnings, fmt.Sprintf("renamed custom preset %q to %q to avoid a built-in name", old, trimmed))
		}
		if err := ValidateName(trimmed); err != nil {
			warnings = append(warnings, fmt.Sprintf("ignoring invalid preset %q: %v", raw.Name, err))
			continue
		}
		p := Preset{
			Name:    trimmed,
			Key:     strings.TrimSpace(raw.Key),
			Levels:  LevelsMapFromArray(raw.LevelArray()),
			BuiltIn: false,
		}
		norm := NormalizeName(p.Name)
		if idx, ok := seen[norm]; ok {
			cleanPresets[idx] = p
		} else {
			seen[norm] = len(cleanPresets)
			cleanPresets = append(cleanPresets, p)
		}
	}
	cfg.Presets = cleanPresets

	s.Config = cfg
	return s, warnings, nil
}

// Path returns the config file path associated with the store.
func (s *Store) Path() string {
	return s.path
}

// ReadOnly reports whether the store is read-only (e.g. loaded from a future config version).
func (s *Store) ReadOnly() bool {
	return s.readOnly
}

// Save atomically persists the configuration to disk.
// If the store is read-only, Save is a no-op returning nil.
func (s *Store) Save() error {
	if s.readOnly {
		return nil
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("hush: create config dir: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("hush: chmod config dir: %w", err)
	}

	if s.corruptPendingBackup {
		backupPath := fmt.Sprintf("%s.corrupt-%d", s.path, time.Now().Unix())
		if err := os.Rename(s.path, backupPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("hush: backup corrupt config: %w", err)
		}
		s.corruptPendingBackup = false
	}

	cfg := s.Config
	if cfg.Version <= 0 {
		cfg.Version = CurrentVersion
	}
	cfg.Master = clampLevel(cfg.Master)

	payload, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("hush: marshal config: %w", err)
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("hush: create temp config: %w", err)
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
		return fmt.Errorf("hush: chmod temp config: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("hush: write temp config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("hush: close temp config: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("hush: rename config: %w", err)
	}
	cleanup = false
	return nil
}

// AllPresets returns built-in presets followed by custom presets.
func (s *Store) AllPresets() []Preset {
	out := make([]Preset, 0, len(builtInDefs)+len(s.Presets))
	for _, b := range builtInDefs {
		out = append(out, clonePreset(b.preset))
	}
	for _, p := range s.Presets {
		cp := clonePreset(p)
		cp.BuiltIn = false
		out = append(out, cp)
	}
	return out
}

// CustomPresets returns a copy of all custom presets.
func (s *Store) CustomPresets() []Preset {
	out := make([]Preset, len(s.Presets))
	for i, p := range s.Presets {
		cp := clonePreset(p)
		cp.BuiltIn = false
		out[i] = cp
	}
	return out
}

// Find looks up a preset by name (case-insensitive, whitespace collapsed).
func (s *Store) Find(name string) (Preset, bool) {
	norm := NormalizeName(name)
	if norm == "" {
		return Preset{}, false
	}
	for _, b := range builtInDefs {
		if NormalizeName(b.preset.Name) == norm {
			return clonePreset(b.preset), true
		}
	}
	for _, p := range s.Presets {
		if NormalizeName(p.Name) == norm {
			cp := clonePreset(p)
			cp.BuiltIn = false
			return cp, true
		}
	}
	return Preset{}, false
}

// IsBuiltIn reports whether name matches a built-in preset.
func (s *Store) IsBuiltIn(name string) bool {
	return isBuiltInName(name)
}

func isBuiltInName(name string) bool {
	norm := NormalizeName(name)
	if norm == "" {
		return false
	}
	for _, b := range builtInDefs {
		if NormalizeName(b.preset.Name) == norm {
			return true
		}
	}
	return false
}

// UpsertCustom validates and inserts or updates a custom preset.
func (s *Store) UpsertCustom(p Preset) error {
	trimmed := strings.TrimSpace(p.Name)
	if err := ValidateName(trimmed); err != nil {
		return err
	}
	clean := Preset{
		Name:    trimmed,
		Key:     strings.TrimSpace(p.Key),
		Levels:  LevelsMapFromArray(p.LevelArray()),
		BuiltIn: false,
	}
	norm := NormalizeName(clean.Name)
	for i, existing := range s.Presets {
		if NormalizeName(existing.Name) == norm {
			s.Presets[i] = clean
			return nil
		}
	}
	s.Presets = append(s.Presets, clean)
	return nil
}

// DeleteCustom removes a custom preset by name. Returns false if not found or built-in.
func (s *Store) DeleteCustom(name string) bool {
	if isBuiltInName(name) {
		return false
	}
	norm := NormalizeName(name)
	if norm == "" {
		return false
	}
	for i, existing := range s.Presets {
		if NormalizeName(existing.Name) == norm {
			s.Presets = append(s.Presets[:i], s.Presets[i+1:]...)
			return true
		}
	}
	return false
}

// NormalizeName normalizes a preset name for matching (lowercase, collapsed whitespace).
func NormalizeName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// ValidateName checks that a custom preset name is 1..32 runes after trimming
// and does not collide with a built-in preset name.
func ValidateName(name string) error {
	trimmed := strings.TrimSpace(name)
	n := utf8.RuneCountInString(trimmed)
	if n == 0 {
		return errors.New("preset name cannot be empty")
	}
	if n > 32 {
		return errors.New("preset name must be 32 characters or fewer")
	}
	if isBuiltInName(trimmed) {
		return fmt.Errorf("%q is a reserved built-in preset name", trimmed)
	}
	return nil
}

// EffectiveLevels computes the audible channel levels ("save what you hear" per §5.3):
// a channel is audible when !muted && (noSoloActive || soloed); otherwise 0.
func EffectiveLevels(levels [NumChannels]int, muted, soloed [NumChannels]bool) [NumChannels]int {
	noSolo := true
	for _, s := range soloed {
		if s {
			noSolo = false
			break
		}
	}
	var out [NumChannels]int
	for i := range levels {
		if !muted[i] && (noSolo || soloed[i]) {
			out[i] = clampLevel(levels[i])
		}
	}
	return out
}

// ParseMixString parses a compact mix specification like "brown:85,rain:95,thunder:60".
// Channel names are matched case-insensitively; levels must be integers in [0, 100].
func ParseMixString(spec string) ([NumChannels]int, error) {
	var out [NumChannels]int
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return out, errors.New("empty mix specification")
	}
	parts := strings.Split(spec, ",")
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, ":", 2)
		if len(kv) != 2 {
			return out, fmt.Errorf("invalid mix entry %q (expected channel:level)", part)
		}
		chName := strings.ToLower(strings.TrimSpace(kv[0]))
		idx := -1
		for i, k := range ChannelKeys {
			if k == chName {
				idx = i
				break
			}
		}
		if idx < 0 {
			return out, fmt.Errorf("unknown channel %q in mix", kv[0])
		}
		val, err := strconv.Atoi(strings.TrimSpace(kv[1]))
		if err != nil || val < 0 || val > 100 {
			return out, fmt.Errorf("invalid level %q for channel %q (must be 0..100)", kv[1], chName)
		}
		out[idx] = val
	}
	return out, nil
}

// FormatMixString formats non-zero channel levels as a compact shareable string (e.g. "brown:85,pink:65").
func FormatMixString(levels [NumChannels]int) string {
	var parts []string
	for i, k := range ChannelKeys {
		v := clampLevel(levels[i])
		if v > 0 {
			parts = append(parts, fmt.Sprintf("%s:%d", k, v))
		}
	}
	return strings.Join(parts, ",")
}

func clampLevel(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}
