package ui

import (
	"fileterm/internal/fs"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	tea "charm.land/bubbletea/v2"
)

// SyncUIState tracks the differential sync modal (Local <-> SFTP or Local <-> Local).
type SyncUIState struct {
	SrcDir   string
	DstDir   string
	Items    []fs.SyncPlanItem
	Cursor   int
	Scroll   int
	Scanning bool
	Running  bool
	Err      string
}

type syncPlanMsg struct {
	SrcDir string
	DstDir string
	Items  []fs.SyncPlanItem
	Err    error
}

type syncDoneMsg struct {
	Count int
	Err   error
}

func (m *Model) openSyncModal() tea.Cmd {
	if !m.Split {
		m.setStatus("Activez le mode Split (s) pour synchroniser deux panneaux", true)
		return nil
	}
	src := m.Panes[m.ActivePane].Path
	dst := m.inactivePane().Path
	return m.computeSyncCmd(src, dst)
}

func (m *Model) computeSyncCmd(src, dst string) tea.Cmd {
	m.SyncUI = SyncUIState{
		SrcDir:   src,
		DstDir:   dst,
		Scanning: true,
	}
	m.Modal = ModalSync
	sftpMgr := m.SFTP
	return func() tea.Msg {
		items, err := fs.ComputeSyncPlan(src, dst, sftpMgr, 4)
		return syncPlanMsg{SrcDir: src, DstDir: dst, Items: items, Err: err}
	}
}

func (m *Model) handleSyncModalKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.SyncUI.Running {
		return nil
	}
	switch msg.String() {
	case "esc", "q":
		m.Modal = ModalNone
	case "tab":
		return m.computeSyncCmd(m.SyncUI.DstDir, m.SyncUI.SrcDir)
	case "up", "k":
		if m.SyncUI.Cursor > 0 {
			m.SyncUI.Cursor--
		}
	case "down", "j":
		if m.SyncUI.Cursor < len(m.SyncUI.Items)-1 {
			m.SyncUI.Cursor++
		}
	case " ":
		if m.SyncUI.Cursor >= 0 && m.SyncUI.Cursor < len(m.SyncUI.Items) {
			m.SyncUI.Items[m.SyncUI.Cursor].Selected = !m.SyncUI.Items[m.SyncUI.Cursor].Selected
		}
	case "enter":
		if m.SyncUI.Scanning || len(m.SyncUI.Items) == 0 {
			return nil
		}
		m.SyncUI.Running = true
		items := append([]fs.SyncPlanItem(nil), m.SyncUI.Items...)
		sftpMgr := m.SFTP
		return func() tea.Msg {
			cnt, err := fs.ExecuteSyncPlan(items, sftpMgr)
			return syncDoneMsg{Count: cnt, Err: err}
		}
	}
	return nil
}

func (m Model) overlaySyncModal(base string) string {
	bw, bh := 84, 24
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	var selCount int
	var selBytes int64
	for _, it := range m.SyncUI.Items {
		if it.Selected {
			selCount++
			selBytes += it.Size
		}
	}
	lines := []string{
		styleDirName.Render(padRight("SYNCHRONISATION DIFFÉRENTIELLE (Local ↔ SFTP)", innerW)),
		styleMuted.Render(padRight("De  : "+m.SyncUI.SrcDir, innerW)),
		styleMuted.Render(padRight("Vers: "+m.SyncUI.DstDir, innerW)),
		styleMuted.Render(strings.Repeat("─", innerW)),
	}
	listH := bh - 9
	if listH < 3 {
		listH = 3
	}
	if m.SyncUI.Scanning {
		lines = append(lines, styleDirName.Render(padRight("⏳ Analyse des différences en cours...", innerW)))
		for i := 1; i < listH; i++ {
			lines = append(lines, strings.Repeat(" ", innerW))
		}
	} else if m.SyncUI.Err != "" {
		lines = append(lines, lipgloss.NewStyle().Foreground(colRed).Render(padRight("Erreur: "+m.SyncUI.Err, innerW)))
		for i := 1; i < listH; i++ {
			lines = append(lines, strings.Repeat(" ", innerW))
		}
	} else if len(m.SyncUI.Items) == 0 {
		lines = append(lines, styleMuted.Render(padRight("✓ Dossiers déjà synchronisés (aucune différence)", innerW)))
		for i := 1; i < listH; i++ {
			lines = append(lines, strings.Repeat(" ", innerW))
		}
	} else {
		start := m.SyncUI.Scroll
		if m.SyncUI.Cursor < start {
			start = m.SyncUI.Cursor
		}
		if m.SyncUI.Cursor >= start+listH {
			start = m.SyncUI.Cursor - listH + 1
		}
		for i := 0; i < listH; i++ {
			idx := start + i
			if idx >= len(m.SyncUI.Items) {
				lines = append(lines, strings.Repeat(" ", innerW))
				continue
			}
			it := m.SyncUI.Items[idx]
			chk := "[ ]"
			if it.Selected {
				chk = "[✓]"
			}
			rowStr := fmt.Sprintf(" %s %s %-44s %10s", chk, it.Kind.Symbol(), it.RelPath, fs.FormatSize(it.Size))
			st := styleFileName
			if idx == m.SyncUI.Cursor {
				st = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			}
			lines = append(lines, st.Render(padRight(rowStr, innerW)))
		}
	}

	footer := fmt.Sprintf("%d sélectionné(s) (%s) | Tab:Inverser  Espace:Cocher  Entrée:Synchroniser  Échap:Fermer", selCount, fs.FormatSize(selBytes))
	if m.SyncUI.Running {
		footer = "⏳ Synchronisation en cours..."
	}
	lines = append(lines, styleMuted.Render(padRight(footer, innerW)))

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}
