package ui

import (
	"fileterm/internal/fs"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// PaletteItem represents one executable entry in the Command Palette.
type PaletteItem struct {
	Label    string
	Category string
	Shortcut string
	Action   string
	Arg      string
}

// PaletteState tracks the Command Palette modal.
type PaletteState struct {
	Query    string
	All      []PaletteItem
	Filtered []PaletteItem
	Cursor   int
	Scroll   int
}

func (m *Model) openCmdPalette() {
	var all []PaletteItem
	actions := []PaletteItem{
		{Category: "Affichage", Label: "Basculer Split double panneau", Shortcut: "s", Action: "toggle_split"},
		{Category: "Affichage", Label: "Basculer Barre latérale gauche", Shortcut: "Ctrl+B", Action: "toggle_sidebar"},
		{Category: "Affichage", Label: "Basculer Panneau d'aperçu", Shortcut: "p", Action: "toggle_preview"},
		{Category: "Affichage", Label: "Basculer Fichiers cachés", Shortcut: ".", Action: "toggle_hidden"},
		{Category: "Affichage", Label: "Basculer Mode Diff Split", Shortcut: "d", Action: "toggle_diff"},
		{Category: "Affichage", Label: "Basculer Mode Sélection Texte", Shortcut: "F9", Action: "toggle_text_select"},
		{Category: "Terminal", Label: "Ouvrir / Fermer tiroir terminal intégré", Shortcut: "Ctrl+J", Action: "toggle_term"},
		{Category: "Terminal", Label: "Exécuter commande PowerShell rapide", Shortcut: ":", Action: "shell"},
		{Category: "Terminal", Label: "Exécuter le script / binaire courant", Shortcut: "x", Action: "run"},
		{Category: "Fichiers", Label: "Nouvel onglet", Shortcut: "Ctrl+T", Action: "new_tab"},
		{Category: "Fichiers", Label: "Fermer l'onglet actif", Shortcut: "Ctrl+W", Action: "close_tab"},
		{Category: "Fichiers", Label: "Nouveau dossier", Shortcut: "F7", Action: "mkdir"},
		{Category: "Fichiers", Label: "Nouveau fichier", Shortcut: "Ctrl+N", Action: "newfile"},
		{Category: "Fichiers", Label: "Renommer / Renommage en masse", Shortcut: "F2", Action: "rename"},
		{Category: "Fichiers", Label: "Éditer dans FileTerm", Shortcut: "F4", Action: "edit"},
		{Category: "Fichiers", Label: "Permissions (chmod)", Action: "chmod"},
		{Category: "Fichiers", Label: "Propriétés détaillées & SHA-256 / EXIF", Shortcut: "Alt+Entrée", Action: "properties"},
		{Category: "Fichiers", Label: "Annuler la dernière opération (Undo)", Shortcut: "Ctrl+Z", Action: "undo_file"},
		{Category: "Outils", Label: "Recherche rapide récursive", Shortcut: "Ctrl+F", Action: "search"},
		{Category: "Outils", Label: "Analyseur d'espace disque", Shortcut: "u", Action: "diskusage"},
		{Category: "Outils", Label: "Gestionnaire SFTP / SSH", Shortcut: "Ctrl+G", Action: "sftp"},
		{Category: "Outils", Label: "Comparer deux fichiers (Diff)", Shortcut: "v", Action: "file_diff"},
		{Category: "Outils", Label: "Panneau Git interactif (stage, commit, push)", Shortcut: "Alt+G", Action: "git_panel"},
		{Category: "Outils", Label: "Synchronisation différentielle Local ↔ SFTP", Shortcut: "Ctrl+Shift+S", Action: "sync_panes"},
		{Category: "Outils", Label: "Initialiser dépôt Git", Action: "git_init"},
		{Category: "Apparence", Label: "Configurateur de thème", Shortcut: "t", Action: "theme"},
		{Category: "Aide", Label: "Raccourcis clavier & souris", Shortcut: "?", Action: "help"},
	}
	all = append(all, actions...)

	for _, th := range BuiltinThemes() {
		all = append(all, PaletteItem{
			Category: "Thème",
			Label:    "Appliquer thème : " + th.Name,
			Action:   "palette_theme",
			Arg:      th.Name,
		})
	}
	for _, fav := range m.Favorites {
		all = append(all, PaletteItem{
			Category: "Favori",
			Label:    fav,
			Action:   "palette_cd",
			Arg:      fav,
		})
	}
	for _, prof := range fs.LoadSFTPProfiles() {
		all = append(all, PaletteItem{
			Category: "SFTP",
			Label:    "Connecter " + prof.Name + " (" + prof.Host + ")",
			Action:   "sftp_connect_side",
			Arg:      prof.Name,
		})
	}

	m.Palette = PaletteState{
		All:      all,
		Filtered: all,
	}
	m.Modal = ModalCmdPalette
}

func (m *Model) filterPalette() {
	q := fs.FoldAccents(strings.TrimSpace(m.Palette.Query))
	if q == "" {
		m.Palette.Filtered = m.Palette.All
	} else {
		var pref, sub []PaletteItem
		for _, it := range m.Palette.All {
			hay := fs.FoldAccents(it.Category + " " + it.Label + " " + it.Shortcut)
			if strings.HasPrefix(fs.FoldAccents(it.Label), q) {
				pref = append(pref, it)
			} else if strings.Contains(hay, q) {
				sub = append(sub, it)
			}
		}
		m.Palette.Filtered = append(pref, sub...)
	}
	if m.Palette.Cursor >= len(m.Palette.Filtered) {
		m.Palette.Cursor = len(m.Palette.Filtered) - 1
	}
	if m.Palette.Cursor < 0 {
		m.Palette.Cursor = 0
	}
	m.Palette.Scroll = 0
}

func (m *Model) executePaletteItem(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.Palette.Filtered) {
		return nil
	}
	it := m.Palette.Filtered[idx]
	m.Modal = ModalNone
	switch it.Action {
	case "palette_theme":
		for _, th := range BuiltinThemes() {
			if th.Name == it.Arg {
				m.ActiveTheme = th
				ApplyTheme(th)
				_ = SaveTheme(th)
				m.setStatus("Thème appliqué: "+th.Name, false)
				break
			}
		}
		return nil
	case "palette_cd":
		return m.navigatePane(m.ActivePane, it.Arg)
	case "undo_file":
		return m.undoLastFileOp()
	default:
		return m.execActionArg(it.Action, it.Arg, m.ActivePane)
	}
}

func (m *Model) handleCmdPaletteKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.Modal = ModalNone
		return nil
	case "up":
		if m.Palette.Cursor > 0 {
			m.Palette.Cursor--
		}
		return nil
	case "down":
		if m.Palette.Cursor < len(m.Palette.Filtered)-1 {
			m.Palette.Cursor++
		}
		return nil
	case "enter":
		return m.executePaletteItem(m.Palette.Cursor)
	case "backspace":
		rs := []rune(m.Palette.Query)
		if len(rs) > 0 {
			m.Palette.Query = string(rs[:len(rs)-1])
			m.filterPalette()
		}
		return nil
	default:
		if msg.Text != "" {
			for _, r := range msg.Text {
				if r >= 0x20 && r != 0x7f {
					m.Palette.Query += string(r)
				}
			}
			m.filterPalette()
		} else if msg.Code == tea.KeySpace {
			m.Palette.Query += " "
			m.filterPalette()
		}
		return nil
	}
}
