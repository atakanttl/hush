package tui

import (
	"fmt"
	"sort"
)

// Mode identifies the active input mode of the TUI.
type Mode int

const (
	ModeNormal Mode = iota
	ModePicker
	ModeSaveInput
	ModeFocusInput
	ModeConfirm
)

func (m Mode) String() string {
	switch m {
	case ModeNormal:
		return "normal"
	case ModePicker:
		return "picker"
	case ModeSaveInput:
		return "save-input"
	case ModeFocusInput:
		return "focus-input"
	case ModeConfirm:
		return "confirm"
	default:
		return "unknown"
	}
}

// Action identifies a logical user command triggered by a key binding.
type Action int

const (
	ActionNone Action = iota
	ActionSelectPrev
	ActionSelectNext
	ActionLevelDown
	ActionLevelUp
	ActionLevelFineDown
	ActionLevelFineUp
	ActionMasterDown
	ActionMasterUp
	ActionToggleMute
	ActionToggleSolo
	ActionClearMuteSolo
	ActionUndo
	ActionTogglePause
	ActionPreset1
	ActionPreset2
	ActionPreset3
	ActionPreset4
	ActionPreset5
	ActionPreset6
	ActionPreset7
	ActionPreset8
	ActionPreset9
	ActionOpenPicker
	ActionOpenSave
	ActionCopyMix
	ActionDroneKeyNext
	ActionDroneKeyPrev
	ActionCycleBinaural
	ActionWarmthUp
	ActionWarmthDown
	ActionFocusToggle
	ActionFocusStop
	ActionFocusLength
	ActionFocusCustom
	ActionTestBell
	ActionCycleSleep
	ActionToggleViz
	ActionToggleAnim
	ActionToggleFullScene
	ActionCycleTheme
	ActionToggleDayNight
	ActionToggleHelp
	ActionCloseOverlay
	ActionQuit

	// Picker actions
	ActionPickerPrev
	ActionPickerNext
	ActionPickerUp
	ActionPickerDown
	ActionPickerLoad
	ActionPickerDelete

	// Save input actions
	ActionSaveSubmit
	ActionSaveBackspace

	// Focus input actions
	ActionFocusInputSubmit
	ActionFocusInputBackspace

	// Confirm actions
	ActionConfirmYes
	ActionConfirmNo
)

// Binding defines a keybinding entry within a specific Mode.
// It is the single source of truth for dispatch, footer generation, and the help sheet.
type Binding struct {
	Mode           Mode
	Keys           []string
	Action         Action
	Group          string
	HelpKey        string
	HelpDesc       string
	FooterLabel    string
	FooterOrder    int
	FooterPriority int // higher means retained longer when terminal narrows
	AlwaysInFooter bool
}

// FooterItem represents one rendered entry in the bottom footer bar.
type FooterItem struct {
	Label    string
	Order    int
	Priority int
	Always   bool
}

// HelpEntry represents one entry in the ? shortcut sheet.
type HelpEntry struct {
	Group string
	Key   string
	Desc  string
}

var allBindings = []Binding{
	// ModeNormal
	{
		Mode:           ModeNormal,
		Keys:           []string{"up", "k"},
		Action:         ActionSelectPrev,
		Group:          "Mixer",
		HelpKey:        "↑↓/kj",
		HelpDesc:       "Select channel",
		FooterLabel:    "↑↓ channel",
		FooterOrder:    1,
		FooterPriority: 80,
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"down", "j"},
		Action:   ActionSelectNext,
		Group:    "Mixer",
		HelpKey:  "",
		HelpDesc: "",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"left", "h"},
		Action:         ActionLevelDown,
		Group:          "Mixer",
		HelpKey:        "←→/hl",
		HelpDesc:       "Level ±5%",
		FooterLabel:    "←→ level",
		FooterOrder:    2,
		FooterPriority: 70,
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"right", "l"},
		Action:   ActionLevelUp,
		Group:    "Mixer",
		HelpKey:  "",
		HelpDesc: "",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"H"},
		Action:   ActionLevelFineDown,
		Group:    "Mixer",
		HelpKey:  "H / L",
		HelpDesc: "Fine ±1%",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"L"},
		Action:   ActionLevelFineUp,
		Group:    "Mixer",
		HelpKey:  "",
		HelpDesc: "",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"-", "["},
		Action:   ActionMasterDown,
		Group:    "Mixer",
		HelpKey:  "-+[]",
		HelpDesc: "Master ±5%",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"+", "=", "]"},
		Action:   ActionMasterUp,
		Group:    "Mixer",
		HelpKey:  "",
		HelpDesc: "",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"m"},
		Action:         ActionToggleMute,
		Group:          "Mixer",
		HelpKey:        "m / s",
		HelpDesc:       "Mute / Solo",
		FooterLabel:    "m mute",
		FooterOrder:    8,
		FooterPriority: 30,
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"s"},
		Action:   ActionToggleSolo,
		Group:    "Mixer",
		HelpKey:  "",
		HelpDesc: "",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"u"},
		Action:   ActionClearMuteSolo,
		Group:    "Mixer",
		HelpKey:  "u",
		HelpDesc: "Clear mute/solo",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"ctrl+z", "U"},
		Action:   ActionUndo,
		Group:    "Mixer",
		HelpKey:  "U/^Z",
		HelpDesc: "Undo mix",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{" "},
		Action:         ActionTogglePause,
		Group:          "Mixer",
		HelpKey:        "space",
		HelpDesc:       "Pause / Resume",
		FooterLabel:    "space pause",
		FooterOrder:    3,
		FooterPriority: 60,
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"1"},
		Action:         ActionPreset1,
		Group:          "Presets",
		HelpKey:        "1 - 9",
		HelpDesc:       "Load built-in",
		FooterLabel:    "1-9 preset",
		FooterOrder:    4,
		FooterPriority: 50,
	},
	{Mode: ModeNormal, Keys: []string{"2"}, Action: ActionPreset2, Group: "Presets"},
	{Mode: ModeNormal, Keys: []string{"3"}, Action: ActionPreset3, Group: "Presets"},
	{Mode: ModeNormal, Keys: []string{"4"}, Action: ActionPreset4, Group: "Presets"},
	{Mode: ModeNormal, Keys: []string{"5"}, Action: ActionPreset5, Group: "Presets"},
	{Mode: ModeNormal, Keys: []string{"6"}, Action: ActionPreset6, Group: "Presets"},
	{Mode: ModeNormal, Keys: []string{"7"}, Action: ActionPreset7, Group: "Presets"},
	{Mode: ModeNormal, Keys: []string{"8"}, Action: ActionPreset8, Group: "Presets"},
	{Mode: ModeNormal, Keys: []string{"9"}, Action: ActionPreset9, Group: "Presets"},
	{
		Mode:           ModeNormal,
		Keys:           []string{"p"},
		Action:         ActionOpenPicker,
		Group:          "Presets",
		HelpKey:        "p",
		HelpDesc:       "Preset picker",
		FooterLabel:    "p presets",
		FooterOrder:    5,
		FooterPriority: 20,
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"P"},
		Action:   ActionOpenSave,
		Group:    "Presets",
		HelpKey:  "P",
		HelpDesc: "Save preset",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"c"},
		Action:   ActionCopyMix,
		Group:    "Presets",
		HelpKey:  "c",
		HelpDesc: "Copy mix",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"n"},
		Action:   ActionDroneKeyNext,
		Group:    "Timers & Audio",
		HelpKey:  "n / N",
		HelpDesc: "Drone key ±",
	},
	{
		Mode:   ModeNormal,
		Keys:   []string{"N"},
		Action: ActionDroneKeyPrev,
		Group:  "Timers & Audio",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"B"},
		Action:   ActionCycleBinaural,
		Group:    "Timers & Audio",
		HelpKey:  "B",
		HelpDesc: "Binaural Hz",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"w"},
		Action:   ActionWarmthUp,
		Group:    "Timers & Audio",
		HelpKey:  "w / W",
		HelpDesc: "Warmth ±",
	},
	{
		Mode:   ModeNormal,
		Keys:   []string{"W"},
		Action: ActionWarmthDown,
		Group:  "Timers & Audio",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"f"},
		Action:         ActionFocusToggle,
		Group:          "Timers & Audio",
		HelpKey:        "f / F",
		HelpDesc:       "Focus / Stop",
		FooterLabel:    "f focus",
		FooterOrder:    6,
		FooterPriority: 85,
	},
	{
		Mode:   ModeNormal,
		Keys:   []string{"F"},
		Action: ActionFocusStop,
		Group:  "Timers & Audio",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"g"},
		Action:   ActionFocusLength,
		Group:    "Timers & Audio",
		HelpKey:  "g / G",
		HelpDesc: "Cycle / set timer",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"G"},
		Action:         ActionFocusCustom,
		Group:          "Timers & Audio",
		FooterLabel:    "G set timer",
		FooterOrder:    7,
		FooterPriority: 90,
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"b"},
		Action:   ActionTestBell,
		Group:    "Timers & Audio",
		HelpKey:  "b",
		HelpDesc: "Test bell",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"z"},
		Action:   ActionCycleSleep,
		Group:    "Timers & Audio",
		HelpKey:  "z",
		HelpDesc: "Sleep timer",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"v"},
		Action:   ActionToggleViz,
		Group:    "View & App",
		HelpKey:  "v",
		HelpDesc: "Toggle viz",
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"a"},
		Action:   ActionToggleAnim,
		Group:    "View & App",
		HelpKey:  "a",
		HelpDesc: "Toggle scene",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"tab"},
		Action:         ActionToggleFullScene,
		Group:          "View & App",
		HelpKey:        "tab",
		HelpDesc:       "Full scene",
		FooterLabel:    "tab scene",
		FooterOrder:    9,
		FooterPriority: 25,
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"t"},
		Action:         ActionCycleTheme,
		Group:          "View & App",
		HelpKey:        "t",
		HelpDesc:       "Cycle theme",
		FooterLabel:    "t theme",
		FooterOrder:    10,
		FooterPriority: 10,
	},
	{
		Mode:     ModeNormal,
		Keys:     []string{"D"},
		Action:   ActionToggleDayNight,
		Group:    "View & App",
		HelpKey:  "D",
		HelpDesc: "Day/night cycle",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"?"},
		Action:         ActionToggleHelp,
		Group:          "View & App",
		HelpKey:        "?/esc",
		HelpDesc:       "Help / Close",
		FooterLabel:    "? help",
		FooterOrder:    11,
		FooterPriority: 100,
		AlwaysInFooter: true,
	},
	{
		Mode:   ModeNormal,
		Keys:   []string{"esc"},
		Action: ActionCloseOverlay,
		Group:  "View & App",
	},
	{
		Mode:           ModeNormal,
		Keys:           []string{"q", "ctrl+c"},
		Action:         ActionQuit,
		Group:          "View & App",
		HelpKey:        "q",
		HelpDesc:       "Quit",
		FooterLabel:    "q quit",
		FooterOrder:    12,
		FooterPriority: 100,
		AlwaysInFooter: true,
	},

	// ModePicker
	{Mode: ModePicker, Keys: []string{"left", "h"}, Action: ActionPickerPrev},
	{Mode: ModePicker, Keys: []string{"right", "l"}, Action: ActionPickerNext},
	{Mode: ModePicker, Keys: []string{"up", "k"}, Action: ActionPickerUp},
	{Mode: ModePicker, Keys: []string{"down", "j"}, Action: ActionPickerDown},
	{Mode: ModePicker, Keys: []string{"enter"}, Action: ActionPickerLoad},
	{Mode: ModePicker, Keys: []string{"d"}, Action: ActionPickerDelete},
	{Mode: ModePicker, Keys: []string{"esc"}, Action: ActionCloseOverlay},
	{Mode: ModePicker, Keys: []string{"ctrl+c"}, Action: ActionQuit},

	// ModeSaveInput
	{Mode: ModeSaveInput, Keys: []string{"enter"}, Action: ActionSaveSubmit},
	{Mode: ModeSaveInput, Keys: []string{"backspace", "ctrl+h"}, Action: ActionSaveBackspace},
	{Mode: ModeSaveInput, Keys: []string{"esc"}, Action: ActionCloseOverlay},
	{Mode: ModeSaveInput, Keys: []string{"ctrl+c"}, Action: ActionQuit},

	// ModeFocusInput
	{Mode: ModeFocusInput, Keys: []string{"enter"}, Action: ActionFocusInputSubmit},
	{Mode: ModeFocusInput, Keys: []string{"backspace", "ctrl+h"}, Action: ActionFocusInputBackspace},
	{Mode: ModeFocusInput, Keys: []string{"esc"}, Action: ActionCloseOverlay},
	{Mode: ModeFocusInput, Keys: []string{"ctrl+c"}, Action: ActionQuit},

	// ModeConfirm
	{Mode: ModeConfirm, Keys: []string{"y", "Y"}, Action: ActionConfirmYes},
	{Mode: ModeConfirm, Keys: []string{"n", "N", "esc"}, Action: ActionConfirmNo},
	{Mode: ModeConfirm, Keys: []string{"ctrl+c"}, Action: ActionQuit},
}

// AllBindings returns a copy of all configured keybindings.
func AllBindings() []Binding {
	out := make([]Binding, len(allBindings))
	for i, b := range allBindings {
		cp := b
		cp.Keys = append([]string(nil), b.Keys...)
		out[i] = cp
	}
	return out
}

// BindingsForMode returns all bindings active in mode.
func BindingsForMode(mode Mode) []Binding {
	var out []Binding
	for _, b := range allBindings {
		if b.Mode == mode {
			cp := b
			cp.Keys = append([]string(nil), b.Keys...)
			out = append(out, cp)
		}
	}
	return out
}

// LookupBinding finds the Action mapped to key in mode.
func LookupBinding(mode Mode, key string) (Action, bool) {
	for _, b := range allBindings {
		if b.Mode != mode {
			continue
		}
		for _, k := range b.Keys {
			if k == key {
				return b.Action, true
			}
		}
	}
	return ActionNone, false
}

// ValidateBindings verifies that no key is bound more than once within any mode.
func ValidateBindings() error {
	seen := make(map[Mode]map[string]Action)
	for _, b := range allBindings {
		m, ok := seen[b.Mode]
		if !ok {
			m = make(map[string]Action)
			seen[b.Mode] = m
		}
		for _, k := range b.Keys {
			if prev, dup := m[k]; dup {
				return fmt.Errorf("duplicate key %q in mode %s (actions %d and %d)", k, b.Mode, prev, b.Action)
			}
			m[k] = b.Action
		}
	}
	return nil
}

// FooterItems returns the footer items derived from the ModeNormal binding table,
// sorted in display order.
func FooterItems() []FooterItem {
	var items []FooterItem
	for _, b := range allBindings {
		if b.Mode != ModeNormal || b.FooterLabel == "" {
			continue
		}
		items = append(items, FooterItem{
			Label:    b.FooterLabel,
			Order:    b.FooterOrder,
			Priority: b.FooterPriority,
			Always:   b.AlwaysInFooter,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Order < items[j].Order
	})
	return items
}

// HelpEntries returns the grouped shortcut entries generated from the ModeNormal binding table.
func HelpEntries() []HelpEntry {
	var entries []HelpEntry
	for _, b := range allBindings {
		if b.Mode != ModeNormal || b.HelpKey == "" || b.HelpDesc == "" {
			continue
		}
		entries = append(entries, HelpEntry{
			Group: b.Group,
			Key:   b.HelpKey,
			Desc:  b.HelpDesc,
		})
	}
	return entries
}
