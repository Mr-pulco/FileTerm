package ui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

// Theme defines the complete color palette for FileTerm.
type Theme struct {
	Name      string `json:"name"`
	Bg        string `json:"bg"`
	Surface   string `json:"surface"`
	Border    string `json:"border"`
	Active    string `json:"active"`
	Accent    string `json:"accent"`
	Green     string `json:"green"`
	Yellow    string `json:"yellow"`
	Red       string `json:"red"`
	Text      string `json:"text"`
	Muted     string `json:"muted"`
	SelectBg  string `json:"select_bg"`
	CursorBg  string `json:"cursor_bg"`
	DropBg    string `json:"drop_bg"`
	ToolbarBg string `json:"toolbar_bg"`
}

var (
	colBg        color.Color
	colSurface   color.Color
	colBorder    color.Color
	colActive    color.Color
	colAccent    color.Color
	colGreen     color.Color
	colYellow    color.Color
	colRed       color.Color
	colText      color.Color
	colMuted     color.Color
	colSelectBg  color.Color
	colCursorBg  color.Color
	colDropBg    color.Color
	colToolbarBg color.Color

	styleToolbarBtn      lipgloss.Style
	styleToolbarBtnHover lipgloss.Style
	styleHeader          lipgloss.Style
	styleDirName         lipgloss.Style
	styleFileName        lipgloss.Style
	styleMuted           lipgloss.Style
	styleCut             lipgloss.Style
)

// BuiltinThemes returns the curated list of built-in themes.
func BuiltinThemes() []Theme {
	return []Theme{
		{
			Name:      "Tokyo Night",
			Bg:        "#1a1b26",
			Surface:   "#24283b",
			Border:    "#3b4261",
			Active:    "#7aa2f7",
			Accent:    "#bb9af7",
			Green:     "#9ece6a",
			Yellow:    "#e0af68",
			Red:       "#f7768e",
			Text:      "#c0caf5",
			Muted:     "#565f89",
			SelectBg:  "#2e3c64",
			CursorBg:  "#364a82",
			DropBg:    "#2a4d3e",
			ToolbarBg: "#16161e",
		},
		{
			Name:      "Catppuccin Mocha",
			Bg:        "#1e1e2e",
			Surface:   "#313244",
			Border:    "#45475a",
			Active:    "#89b4fa",
			Accent:    "#cba6f7",
			Green:     "#a6e3a1",
			Yellow:    "#f9e2af",
			Red:       "#f38ba8",
			Text:      "#cdd6f4",
			Muted:     "#6c7086",
			SelectBg:  "#3b3f5c",
			CursorBg:  "#45475a",
			DropBg:    "#2c4c3e",
			ToolbarBg: "#181825",
		},
		{
			Name:      "Dracula",
			Bg:        "#282a36",
			Surface:   "#343746",
			Border:    "#44475a",
			Active:    "#bd93f9",
			Accent:    "#ff79c6",
			Green:     "#50fa7b",
			Yellow:    "#f1fa8c",
			Red:       "#ff5555",
			Text:      "#f8f8f2",
			Muted:     "#6272a4",
			SelectBg:  "#44475a",
			CursorBg:  "#4d5170",
			DropBg:    "#2a4d3a",
			ToolbarBg: "#21222c",
		},
		{
			Name:      "Nord",
			Bg:        "#2e3440",
			Surface:   "#3b4252",
			Border:    "#4c566a",
			Active:    "#88c0d0",
			Accent:    "#81a1c1",
			Green:     "#a3be8c",
			Yellow:    "#ebcb8b",
			Red:       "#bf616a",
			Text:      "#eceff4",
			Muted:     "#616e88",
			SelectBg:  "#434c5e",
			CursorBg:  "#4c566a",
			DropBg:    "#364d42",
			ToolbarBg: "#242933",
		},
		{
			Name:      "Gruvbox Dark",
			Bg:        "#282828",
			Surface:   "#3c3836",
			Border:    "#504945",
			Active:    "#fe8019",
			Accent:    "#d3869b",
			Green:     "#b8bb26",
			Yellow:    "#fabd2f",
			Red:       "#fb4934",
			Text:      "#ebdbb2",
			Muted:     "#928374",
			SelectBg:  "#504945",
			CursorBg:  "#665c54",
			DropBg:    "#3c4c28",
			ToolbarBg: "#1d2021",
		},
		{
			Name:      "Matrix Ops",
			Bg:        "#0a0f0a",
			Surface:   "#111b11",
			Border:    "#1f3b1f",
			Active:    "#00ff66",
			Accent:    "#00d4aa",
			Green:     "#39ff14",
			Yellow:    "#aaff00",
			Red:       "#ff3355",
			Text:      "#c8ffd4",
			Muted:     "#3b6e4c",
			SelectBg:  "#163820",
			CursorBg:  "#1e4d2b",
			DropBg:    "#0f5229",
			ToolbarBg: "#050805",
		},
		{
			Name:      "Catppuccin Latte (Clair)",
			Bg:        "#eff1f5",
			Surface:   "#ccd0da",
			Border:    "#9ca0b0",
			Active:    "#1e66f5",
			Accent:    "#8839ef",
			Green:     "#40a02b",
			Yellow:    "#df8e1d",
			Red:       "#d20f39",
			Text:      "#4c4f69",
			Muted:     "#7c7f93",
			SelectBg:  "#bcc0cc",
			CursorBg:  "#acb0be",
			DropBg:    "#bfe0c2",
			ToolbarBg: "#dce0e8",
		},
		{
			Name:      "One Dark Pro",
			Bg:        "#282c34",
			Surface:   "#21252b",
			Border:    "#3e4451",
			Active:    "#61afef",
			Accent:    "#c678dd",
			Green:     "#98c379",
			Yellow:    "#e5c07b",
			Red:       "#e06c75",
			Text:      "#abb2bf",
			Muted:     "#5c6370",
			SelectBg:  "#2c313c",
			CursorBg:  "#383e4a",
			DropBg:    "#27442d",
			ToolbarBg: "#1b1f23",
		},
		{
			Name:      "Monokai Pro",
			Bg:        "#2d2a2e",
			Surface:   "#383539",
			Border:    "#5b595c",
			Active:    "#ffd866",
			Accent:    "#ab9df2",
			Green:     "#a9dc76",
			Yellow:    "#fc9867",
			Red:       "#ff6188",
			Text:      "#fcfcfa",
			Muted:     "#727072",
			SelectBg:  "#403e41",
			CursorBg:  "#4f4c50",
			DropBg:    "#344731",
			ToolbarBg: "#221f22",
		},
		{
			Name:      "Rosé Pine",
			Bg:        "#191724",
			Surface:   "#1f1d2e",
			Border:    "#403d52",
			Active:    "#ebbcba",
			Accent:    "#c4a7e7",
			Green:     "#9ccfd8",
			Yellow:    "#f6c177",
			Red:       "#eb6f92",
			Text:      "#e0def4",
			Muted:     "#6e6a86",
			SelectBg:  "#26233a",
			CursorBg:  "#312d47",
			DropBg:    "#233c44",
			ToolbarBg: "#12101a",
		},
		{
			Name:      "Kanagawa",
			Bg:        "#1f1f28",
			Surface:   "#2a2a37",
			Border:    "#54546d",
			Active:    "#7e9cd8",
			Accent:    "#957fb8",
			Green:     "#98bb6c",
			Yellow:    "#e6c384",
			Red:       "#e46876",
			Text:      "#dcd7ba",
			Muted:     "#727169",
			SelectBg:  "#2d4f67",
			CursorBg:  "#363646",
			DropBg:    "#2b3d28",
			ToolbarBg: "#16161d",
		},
		{
			Name:      "Everforest Dark",
			Bg:        "#2d353b",
			Surface:   "#343f44",
			Border:    "#4f585e",
			Active:    "#a7c080",
			Accent:    "#d699b6",
			Green:     "#83c092",
			Yellow:    "#dbbc7f",
			Red:       "#e67e80",
			Text:      "#d3c6aa",
			Muted:     "#859289",
			SelectBg:  "#3d484d",
			CursorBg:  "#475258",
			DropBg:    "#364d3b",
			ToolbarBg: "#232a2e",
		},
		{
			Name:      "Synthwave '84",
			Bg:        "#262335",
			Surface:   "#2a2139",
			Border:    "#495495",
			Active:    "#36f9f6",
			Accent:    "#ff7edb",
			Green:     "#72f1b8",
			Yellow:    "#fede5d",
			Red:       "#fe4450",
			Text:      "#ffffff",
			Muted:     "#848bbd",
			SelectBg:  "#3b2e58",
			CursorBg:  "#463465",
			DropBg:    "#1e4d45",
			ToolbarBg: "#171520",
		},
		{
			Name:      "Solarized Dark",
			Bg:        "#002b36",
			Surface:   "#073642",
			Border:    "#586e75",
			Active:    "#268bd2",
			Accent:    "#6c71c4",
			Green:     "#859900",
			Yellow:    "#b58900",
			Red:       "#dc322f",
			Text:      "#93a1a1",
			Muted:     "#657b83",
			SelectBg:  "#0a404f",
			CursorBg:  "#0e4c5c",
			DropBg:    "#194226",
			ToolbarBg: "#00212b",
		},
	}
}

// ApplyTheme applies a Theme to all active Lipgloss colors and styles.
func ApplyTheme(t Theme) {
	colBg = lipgloss.Color(t.Bg)
	colSurface = lipgloss.Color(t.Surface)
	colBorder = lipgloss.Color(t.Border)
	colActive = lipgloss.Color(t.Active)
	colAccent = lipgloss.Color(t.Accent)
	colGreen = lipgloss.Color(t.Green)
	colYellow = lipgloss.Color(t.Yellow)
	colRed = lipgloss.Color(t.Red)
	colText = lipgloss.Color(t.Text)
	colMuted = lipgloss.Color(t.Muted)
	colSelectBg = lipgloss.Color(t.SelectBg)
	colCursorBg = lipgloss.Color(t.CursorBg)
	colDropBg = lipgloss.Color(t.DropBg)
	colToolbarBg = lipgloss.Color(t.ToolbarBg)

	styleToolbarBtn = lipgloss.NewStyle().
		Foreground(colText).
		Background(colSurface)

	styleToolbarBtnHover = lipgloss.NewStyle().
		Foreground(colBg).
		Background(colActive).
		Bold(true)

	styleHeader = lipgloss.NewStyle().
		Foreground(colMuted).
		Bold(true)

	styleDirName = lipgloss.NewStyle().
		Foreground(colActive).
		Bold(true)

	styleFileName = lipgloss.NewStyle().
		Foreground(colText)

	styleMuted = lipgloss.NewStyle().
		Foreground(colMuted)

	styleCut = lipgloss.NewStyle().
		Foreground(colMuted).
		Italic(true)
}

func themeConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fileterm", "theme.json"), nil
}

// SaveTheme persists the theme configuration to disk.
func SaveTheme(t Theme) error {
	p, err := themeConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// LoadTheme loads the saved theme or falls back to the first built-in theme.
func LoadTheme() Theme {
	def := BuiltinThemes()[0]
	p, err := themeConfigPath()
	if err != nil {
		return def
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return def
	}
	var t Theme
	if err := json.Unmarshal(data, &t); err != nil || !IsValidHex(t.Bg) {
		return def
	}
	return t
}

var hexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// IsValidHex validates a #RRGGBB color string.
func IsValidHex(s string) bool {
	return hexRe.MatchString(strings.TrimSpace(s))
}

// ThemeSlot describes a single customizable color field in a Theme.
type ThemeSlot struct {
	Label string
	Get   func(*Theme) string
	Set   func(*Theme, string) error
}

// ThemeSlots returns all editable color fields in display order.
func ThemeSlots() []ThemeSlot {
	setHex := func(dst *string, val string) error {
		v := strings.TrimSpace(val)
		if !strings.HasPrefix(v, "#") {
			v = "#" + v
		}
		if !IsValidHex(v) {
			return fmt.Errorf("code hex invalide (attendu #RRGGBB)")
		}
		*dst = strings.ToLower(v)
		return nil
	}
	return []ThemeSlot{
		{Label: "Fond principal", Get: func(t *Theme) string { return t.Bg }, Set: func(t *Theme, v string) error { return setHex(&t.Bg, v) }},
		{Label: "Surface / Modale", Get: func(t *Theme) string { return t.Surface }, Set: func(t *Theme, v string) error { return setHex(&t.Surface, v) }},
		{Label: "Bordure inactive", Get: func(t *Theme) string { return t.Border }, Set: func(t *Theme, v string) error { return setHex(&t.Border, v) }},
		{Label: "Couleur active", Get: func(t *Theme) string { return t.Active }, Set: func(t *Theme, v string) error { return setHex(&t.Active, v) }},
		{Label: "Accentuation", Get: func(t *Theme) string { return t.Accent }, Set: func(t *Theme, v string) error { return setHex(&t.Accent, v) }},
		{Label: "Succès / Dépôt", Get: func(t *Theme) string { return t.Green }, Set: func(t *Theme, v string) error { return setHex(&t.Green, v) }},
		{Label: "Chemin / Breadcrumb", Get: func(t *Theme) string { return t.Yellow }, Set: func(t *Theme, v string) error { return setHex(&t.Yellow, v) }},
		{Label: "Erreur / Danger", Get: func(t *Theme) string { return t.Red }, Set: func(t *Theme, v string) error { return setHex(&t.Red, v) }},
		{Label: "Texte principal", Get: func(t *Theme) string { return t.Text }, Set: func(t *Theme, v string) error { return setHex(&t.Text, v) }},
		{Label: "Texte discret", Get: func(t *Theme) string { return t.Muted }, Set: func(t *Theme, v string) error { return setHex(&t.Muted, v) }},
		{Label: "Fond sélection", Get: func(t *Theme) string { return t.SelectBg }, Set: func(t *Theme, v string) error { return setHex(&t.SelectBg, v) }},
		{Label: "Fond curseur", Get: func(t *Theme) string { return t.CursorBg }, Set: func(t *Theme, v string) error { return setHex(&t.CursorBg, v) }},
		{Label: "Fond glisser-déposer", Get: func(t *Theme) string { return t.DropBg }, Set: func(t *Theme, v string) error { return setHex(&t.DropBg, v) }},
		{Label: "Barre outils/statut", Get: func(t *Theme) string { return t.ToolbarBg }, Set: func(t *Theme, v string) error { return setHex(&t.ToolbarBg, v) }},
	}
}
