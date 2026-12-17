package tui

import (
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Theme holds all lipgloss styles as immutable value fields for a UI color scheme.
type Theme struct {
	Name string
	Dark bool

	Header       lipgloss.Style
	Brand        lipgloss.Style
	Muted        lipgloss.Style
	Accent       lipgloss.Style
	PlayingPill  lipgloss.Style
	PausedPill   lipgloss.Style
	SleptPill    lipgloss.Style
	Card         lipgloss.Style
	CardTitle    lipgloss.Style
	Border       lipgloss.Style
	Cursor       lipgloss.Style
	SelectedRow  lipgloss.Style
	NormalRow    lipgloss.Style
	MutePill     lipgloss.Style
	SoloPill     lipgloss.Style
	SliderFill   lipgloss.Style
	SliderThumb  lipgloss.Style
	SliderEmpty  lipgloss.Style
	MeterLow     lipgloss.Style
	MeterHigh    lipgloss.Style
	ActivePreset lipgloss.Style
	PresetNum    lipgloss.Style
	TimerFocus   lipgloss.Style
	TimerBreak   lipgloss.Style
	ProgressFill lipgloss.Style
	ProgressDim  lipgloss.Style
	Sparkline    lipgloss.Style
	Footer       lipgloss.Style
	Error        lipgloss.Style
	HelpHeader   lipgloss.Style
	HelpKey      lipgloss.Style
	HelpDesc     lipgloss.Style

	SceneFrame  lipgloss.Style
	SceneSky    lipgloss.Style
	SceneWarm   lipgloss.Style
	SceneFire   lipgloss.Style
	SceneWater  lipgloss.Style
	SceneAccent lipgloss.Style
	SceneGlow   lipgloss.Style
	SceneFocus  lipgloss.Style
	scene       sceneColors
}

// Sky from zenith to horizon, cliff silhouette and two bands of lantern light.
type sceneColors struct {
	sky               [4]lipgloss.Color
	rock, halo, light lipgloss.Color
}

type themePalette struct {
	name      string
	dark      bool
	fg        string
	muted     string
	accent    string
	border    string
	green     string
	amber     string
	red       string
	teal      string
	dimFill   string
	highlight string
	scene     sceneColors
}

var themePalettes = []themePalette{
	{
		name:      "dusk",
		dark:      true,
		fg:        "#CDD6F4",
		muted:     "#6C7086",
		accent:    "#89B4FA",
		border:    "#45475A",
		green:     "#A6E3A1",
		amber:     "#F9E2AF",
		red:       "#F38BA8",
		teal:      "#94E2D5",
		dimFill:   "#313244",
		highlight: "#B4BEFE",
		scene: sceneColors{
			sky:  [4]lipgloss.Color{"#151830", "#202549", "#30365B", "#514361"},
			rock: "#101123", halo: "#50425e", light: "#796059",
		},
	},
	{
		name:      "paper",
		dark:      false,
		fg:        "#4C4F69",
		muted:     "#7C7F93",
		accent:    "#1E66F5",
		border:    "#BCC0CC",
		green:     "#40A02B",
		amber:     "#DF8E1D",
		red:       "#D20F39",
		teal:      "#179299",
		dimFill:   "#CCD0DA",
		highlight: "#7287FD",
		scene: sceneColors{
			sky:  [4]lipgloss.Color{"#C3C9EA", "#D2D5EF", "#E3DFF1", "#F1DEDF"},
			rock: "#484664", halo: "#FFEACB", light: "#FFF6D8",
		},
	},
	{
		name:      "forest",
		dark:      true,
		fg:        "#DCE7D8",
		muted:     "#78909C",
		accent:    "#81C784",
		border:    "#3E5641",
		green:     "#AED581",
		amber:     "#FFD54F",
		red:       "#E57373",
		teal:      "#80CBC4",
		dimFill:   "#2A3B2C",
		highlight: "#A5D6A7",
		scene: sceneColors{
			sky:  [4]lipgloss.Color{"#0F2026", "#183339", "#214646", "#42544B"},
			rock: "#0C1919", halo: "#493D23", light: "#70542A",
		},
	},
	{
		name:      "ember",
		dark:      true,
		fg:        "#F5E6DC",
		muted:     "#8D7B75",
		accent:    "#FFB74D",
		border:    "#5C4033",
		green:     "#AED581",
		amber:     "#FFD54F",
		red:       "#E57373",
		teal:      "#FF8A65",
		dimFill:   "#3E2A23",
		highlight: "#FFCC80",
		scene: sceneColors{
			sky:  [4]lipgloss.Color{"#201822", "#342133", "#492E3D", "#69403D"},
			rock: "#180F19", halo: "#5A3020", light: "#854522",
		},
	},
	{
		name:      "slate",
		dark:      true,
		fg:        "#E2E8F0",
		muted:     "#64748B",
		accent:    "#7DD3FC",
		border:    "#475569",
		green:     "#86EFAC",
		amber:     "#FDE047",
		red:       "#FCA5A5",
		teal:      "#5EEAD4",
		dimFill:   "#334155",
		highlight: "#93C5FD",
		scene: sceneColors{
			sky:  [4]lipgloss.Color{"#0D1426", "#152540", "#233953", "#414966"},
			rock: "#080F1c", halo: "#463635", light: "#725238",
		},
	},
	{
		name:      "mist",
		dark:      false,
		fg:        "#1E293B",
		muted:     "#64748B",
		accent:    "#0284C7",
		border:    "#94A3B8",
		green:     "#0D9488",
		amber:     "#D97706",
		red:       "#DC2626",
		teal:      "#0891B2",
		dimFill:   "#CBD5E1",
		highlight: "#0369A1",
		scene: sceneColors{
			sky:  [4]lipgloss.Color{"#AAD1E1", "#C1DFEA", "#D8E9EF", "#F2E6E2"},
			rock: "#25384A", halo: "#FFE6C4", light: "#FFF4D3",
		},
	},
}

// ThemeNames returns the names of all built-in themes in cycle order.
func ThemeNames() []string {
	names := make([]string, len(themePalettes))
	for i, p := range themePalettes {
		names[i] = p.name
	}
	return names
}

// DefaultThemeName returns "dusk" for dark terminals or "paper" for light terminals.
func DefaultThemeName() string {
	if lipgloss.HasDarkBackground() {
		return "dusk"
	}
	return "paper"
}

// GetTheme returns the named theme (case-insensitive) respecting NO_COLOR.
func GetTheme(name string) (Theme, bool) {
	norm := strings.ToLower(strings.TrimSpace(name))
	noColor := os.Getenv("NO_COLOR") != ""
	for _, p := range themePalettes {
		if p.name == norm {
			return buildTheme(p, noColor), true
		}
	}
	return Theme{}, false
}

func resolveTheme(name string) (Theme, int) {
	if name != "" {
		if th, ok := GetTheme(name); ok {
			return th, themeIndex(th.Name)
		}
	}
	def := DefaultThemeName()
	th, _ := GetTheme(def)
	return th, themeIndex(th.Name)
}

func themeIndex(name string) int {
	for i, p := range themePalettes {
		if p.name == name {
			return i
		}
	}
	return 0
}

func buildTheme(p themePalette, noColor bool) Theme {
	if noColor {
		return Theme{
			Name:         p.name,
			Dark:         p.dark,
			Header:       lipgloss.NewStyle(),
			Brand:        lipgloss.NewStyle().Bold(true),
			Muted:        lipgloss.NewStyle().Faint(true),
			Accent:       lipgloss.NewStyle().Bold(true),
			PlayingPill:  lipgloss.NewStyle().Bold(true),
			PausedPill:   lipgloss.NewStyle().Faint(true),
			SleptPill:    lipgloss.NewStyle().Faint(true),
			Card:         lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1),
			CardTitle:    lipgloss.NewStyle().Bold(true),
			Border:       lipgloss.NewStyle().Faint(true),
			Cursor:       lipgloss.NewStyle().Bold(true),
			SelectedRow:  lipgloss.NewStyle().Bold(true),
			NormalRow:    lipgloss.NewStyle(),
			MutePill:     lipgloss.NewStyle().Bold(true).Reverse(true),
			SoloPill:     lipgloss.NewStyle().Bold(true).Underline(true),
			SliderFill:   lipgloss.NewStyle(),
			SliderThumb:  lipgloss.NewStyle().Bold(true),
			SliderEmpty:  lipgloss.NewStyle().Faint(true),
			MeterLow:     lipgloss.NewStyle(),
			MeterHigh:    lipgloss.NewStyle().Bold(true),
			ActivePreset: lipgloss.NewStyle().Bold(true).Underline(true),
			PresetNum:    lipgloss.NewStyle().Bold(true),
			TimerFocus:   lipgloss.NewStyle().Bold(true),
			TimerBreak:   lipgloss.NewStyle().Bold(true),
			ProgressFill: lipgloss.NewStyle(),
			ProgressDim:  lipgloss.NewStyle().Faint(true),
			Sparkline:    lipgloss.NewStyle(),
			Footer:       lipgloss.NewStyle().Faint(true),
			Error:        lipgloss.NewStyle().Bold(true),
			HelpHeader:   lipgloss.NewStyle().Bold(true).Underline(true),
			HelpKey:      lipgloss.NewStyle().Bold(true),
			HelpDesc:     lipgloss.NewStyle(),
			SceneFrame:   lipgloss.NewStyle().Faint(true),
			SceneSky:     lipgloss.NewStyle().Faint(true),
			SceneWarm:    lipgloss.NewStyle().Bold(true),
			SceneFire:    lipgloss.NewStyle().Bold(true),
			SceneWater:   lipgloss.NewStyle(),
			SceneAccent:  lipgloss.NewStyle().Bold(true),
			SceneGlow:    lipgloss.NewStyle().Bold(true),
			SceneFocus:   lipgloss.NewStyle(),
		}
	}

	fg := lipgloss.Color(p.fg)
	muted := lipgloss.Color(p.muted)
	accent := lipgloss.Color(p.accent)
	border := lipgloss.Color(p.border)
	green := lipgloss.Color(p.green)
	amber := lipgloss.Color(p.amber)
	red := lipgloss.Color(p.red)
	teal := lipgloss.Color(p.teal)
	dimFill := lipgloss.Color(p.dimFill)
	highlight := lipgloss.Color(p.highlight)

	return Theme{
		Name:         p.name,
		Dark:         p.dark,
		Header:       lipgloss.NewStyle().Foreground(fg),
		Brand:        lipgloss.NewStyle().Foreground(accent).Bold(true),
		Muted:        lipgloss.NewStyle().Foreground(muted),
		Accent:       lipgloss.NewStyle().Foreground(accent).Bold(true),
		PlayingPill:  lipgloss.NewStyle().Foreground(green).Bold(true),
		PausedPill:   lipgloss.NewStyle().Foreground(amber).Bold(true),
		SleptPill:    lipgloss.NewStyle().Foreground(highlight).Bold(true),
		Card:         lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1),
		CardTitle:    lipgloss.NewStyle().Foreground(accent).Bold(true),
		Border:       lipgloss.NewStyle().Foreground(border),
		Cursor:       lipgloss.NewStyle().Foreground(accent).Bold(true),
		SelectedRow:  lipgloss.NewStyle().Foreground(fg).Bold(true),
		NormalRow:    lipgloss.NewStyle().Foreground(fg),
		MutePill:     lipgloss.NewStyle().Foreground(red).Bold(true),
		SoloPill:     lipgloss.NewStyle().Foreground(amber).Bold(true),
		SliderFill:   lipgloss.NewStyle().Foreground(accent),
		SliderThumb:  lipgloss.NewStyle().Foreground(highlight).Bold(true),
		SliderEmpty:  lipgloss.NewStyle().Foreground(dimFill),
		MeterLow:     lipgloss.NewStyle().Foreground(teal),
		MeterHigh:    lipgloss.NewStyle().Foreground(amber),
		ActivePreset: lipgloss.NewStyle().Foreground(accent).Bold(true),
		PresetNum:    lipgloss.NewStyle().Foreground(highlight).Bold(true),
		TimerFocus:   lipgloss.NewStyle().Foreground(green).Bold(true),
		TimerBreak:   lipgloss.NewStyle().Foreground(teal).Bold(true),
		ProgressFill: lipgloss.NewStyle().Foreground(green),
		ProgressDim:  lipgloss.NewStyle().Foreground(dimFill),
		Sparkline:    lipgloss.NewStyle().Foreground(teal),
		Footer:       lipgloss.NewStyle().Foreground(muted),
		Error:        lipgloss.NewStyle().Foreground(red).Bold(true),
		HelpHeader:   lipgloss.NewStyle().Foreground(accent).Bold(true),
		HelpKey:      lipgloss.NewStyle().Foreground(highlight).Bold(true),
		HelpDesc:     lipgloss.NewStyle().Foreground(fg),
		SceneFrame:   lipgloss.NewStyle().Foreground(border),
		SceneSky:     lipgloss.NewStyle().Foreground(muted),
		SceneWarm:    lipgloss.NewStyle().Foreground(amber),
		SceneFire:    lipgloss.NewStyle().Foreground(red).Bold(true),
		SceneWater:   lipgloss.NewStyle().Foreground(teal),
		SceneAccent:  lipgloss.NewStyle().Foreground(accent),
		SceneGlow:    lipgloss.NewStyle().Foreground(highlight).Bold(true),
		SceneFocus:   lipgloss.NewStyle().Foreground(green),
		scene:        p.scene,
	}
}
