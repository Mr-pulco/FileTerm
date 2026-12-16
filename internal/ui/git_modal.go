package ui

import (
	"fileterm/internal/fs"
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// GitUIState tracks the interactive Git modal.
type GitUIState struct {
	RepoRoot      string
	Branch        string
	Files         []fs.GitFileEntry
	Cursor        int
	Scroll        int
	InputMode     string // "", "commit", "branch"
	Input         string
	Status        string
	Err           string
	SecretWarning string
	Busy          bool
}

type gitOpMsg struct {
	Out string
	Err error
}

func (m *Model) openGitModal() {
	root, branch, files, err := fs.GetGitDetailedStatus(m.activePane().Path)
	if err != nil {
		m.setStatus("Git: "+err.Error(), true)
		return
	}
	m.GitUI = GitUIState{
		RepoRoot: root,
		Branch:   branch,
		Files:    files,
	}
	m.Modal = ModalGit
}

func (m *Model) refreshGitModal() {
	if m.GitUI.RepoRoot == "" {
		return
	}
	root, branch, files, err := fs.GetGitDetailedStatus(m.GitUI.RepoRoot)
	if err != nil {
		m.GitUI.Err = err.Error()
		return
	}
	m.GitUI.RepoRoot = root
	m.GitUI.Branch = branch
	m.GitUI.Files = files
	if m.GitUI.Cursor >= len(files) {
		m.GitUI.Cursor = len(files) - 1
	}
	if m.GitUI.Cursor < 0 {
		m.GitUI.Cursor = 0
	}
	m.refreshAll()
	_ = m.fetchGitStatusCmd(m.ActivePane)
}

func (m *Model) handleGitModalKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.GitUI.InputMode != "" {
		switch msg.String() {
		case "esc":
			m.GitUI.InputMode = ""
			m.GitUI.Input = ""
			m.GitUI.SecretWarning = ""
		case "enter":
			val := strings.TrimSpace(m.GitUI.Input)
			mode := m.GitUI.InputMode
			m.GitUI.InputMode = ""
			m.GitUI.Input = ""
			if val == "" {
				return nil
			}
			root := m.GitUI.RepoRoot
			if mode == "commit" {
				m.GitUI.Busy = true
				m.GitUI.Status = "Commit en cours..."
				return func() tea.Msg {
					out, err := fs.GitCommit(root, val)
					return gitOpMsg{Out: out, Err: err}
				}
			}
			if mode == "branch" {
				create := false
				if strings.HasPrefix(val, "+") {
					create = true
					val = strings.TrimSpace(strings.TrimPrefix(val, "+"))
				}
				m.GitUI.Busy = true
				m.GitUI.Status = "Checkout " + val + "..."
				return func() tea.Msg {
					out, err := fs.GitCheckout(root, val, create)
					return gitOpMsg{Out: out, Err: err}
				}
			}
		case "backspace":
			rs := []rune(m.GitUI.Input)
			if len(rs) > 0 {
				m.GitUI.Input = string(rs[:len(rs)-1])
			}
		default:
			if msg.Text != "" {
				for _, r := range msg.Text {
					if r >= 0x20 && r != 0x7f {
						m.GitUI.Input += string(r)
					}
				}
			} else if msg.Code == tea.KeySpace {
				m.GitUI.Input += " "
			}
		}
		return nil
	}

	switch msg.String() {
	case "esc", "q":
		m.Modal = ModalNone
	case "up", "k":
		if m.GitUI.Cursor > 0 {
			m.GitUI.Cursor--
		}
	case "down", "j":
		if m.GitUI.Cursor < len(m.GitUI.Files)-1 {
			m.GitUI.Cursor++
		}
	case " ":
		if m.GitUI.Cursor >= 0 && m.GitUI.Cursor < len(m.GitUI.Files) {
			f := m.GitUI.Files[m.GitUI.Cursor]
			var err error
			if f.Staged && !f.Unstaged {
				err = fs.GitUnstage(m.GitUI.RepoRoot, f.RelPath)
			} else {
				err = fs.GitStage(m.GitUI.RepoRoot, f.RelPath)
			}
			if err != nil {
				m.GitUI.Err = err.Error()
			} else {
				m.GitUI.Err = ""
				m.refreshGitModal()
			}
		}
	case "a":
		if err := fs.GitStageAll(m.GitUI.RepoRoot); err != nil {
			m.GitUI.Err = err.Error()
		} else {
			m.GitUI.Err = ""
			m.refreshGitModal()
		}
	case "u":
		if err := fs.GitUnstageAll(m.GitUI.RepoRoot); err != nil {
			m.GitUI.Err = err.Error()
		} else {
			m.GitUI.Err = ""
			m.refreshGitModal()
		}
	case "c":
		m.GitUI.InputMode = "commit"
		m.GitUI.Input = ""
		m.GitUI.SecretWarning = ""
		var warnings []string
		for _, gf := range m.GitUI.Files {
			if gf.Staged || gf.Unstaged {
				full := filepath.Join(m.GitUI.RepoRoot, filepath.FromSlash(gf.RelPath))
				if hits := fs.ScanFileSecrets(full); len(hits) > 0 {
					warnings = append(warnings, fmt.Sprintf("%s (%s L%d)", gf.RelPath, hits[0].Rule, hits[0].Line))
				}
			}
		}
		if len(warnings) > 0 {
			m.GitUI.SecretWarning = "⚠ SECRET DÉTECTÉ: " + strings.Join(warnings, ", ")
		}
	case "b":
		m.GitUI.InputMode = "branch"
		m.GitUI.Input = ""
	case "p":
		m.GitUI.Busy = true
		m.GitUI.Status = "git pull..."
		root := m.GitUI.RepoRoot
		return func() tea.Msg {
			out, err := fs.GitPull(root)
			return gitOpMsg{Out: out, Err: err}
		}
	case "P":
		m.GitUI.Busy = true
		m.GitUI.Status = "git push..."
		root := m.GitUI.RepoRoot
		return func() tea.Msg {
			out, err := fs.GitPush(root)
			return gitOpMsg{Out: out, Err: err}
		}
	case "d":
		if m.GitUI.Cursor >= 0 && m.GitUI.Cursor < len(m.GitUI.Files) {
			f := m.GitUI.Files[m.GitUI.Cursor]
			lines, err := fs.GitFileDiff(m.GitUI.RepoRoot, f.RelPath, f.Staged && !f.Unstaged)
			if err != nil {
				m.GitUI.Err = err.Error()
			} else {
				m.FileDiff = FileDiffState{
					LeftName:  "HEAD:" + filepath.Base(f.RelPath),
					RightName: f.RelPath,
					Lines:     lines,
				}
				m.Modal = ModalFileDiff
			}
		}
	case "r":
		m.refreshGitModal()
	}
	return nil
}

func (m Model) overlayGitModal(base string) string {
	bw, bh := 82, 24
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	lines := []string{
		styleDirName.Render(padRight(fmt.Sprintf("GIT INTERACTIF — %s (branche: %s)", m.GitUI.RepoRoot, m.GitUI.Branch), innerW)),
		styleMuted.Render(strings.Repeat("─", innerW)),
	}
	listH := bh - 8
	if listH < 3 {
		listH = 3
	}
	if len(m.GitUI.Files) == 0 {
		lines = append(lines, styleMuted.Render(padRight("Arbre de travail propre (aucune modification)", innerW)))
		for i := 1; i < listH; i++ {
			lines = append(lines, strings.Repeat(" ", innerW))
		}
	} else {
		start := m.GitUI.Scroll
		if m.GitUI.Cursor < start {
			start = m.GitUI.Cursor
		}
		if m.GitUI.Cursor >= start+listH {
			start = m.GitUI.Cursor - listH + 1
		}
		for i := 0; i < listH; i++ {
			idx := start + i
			if idx >= len(m.GitUI.Files) {
				lines = append(lines, strings.Repeat(" ", innerW))
				continue
			}
			f := m.GitUI.Files[idx]
			mark := "[ ]"
			if f.Staged && f.Unstaged {
				mark = "[±]"
			} else if f.Staged {
				mark = "[✓]"
			}
			rowStr := fmt.Sprintf(" %s %-2s %s", mark, f.XY, f.RelPath)
			st := styleFileName
			if idx == m.GitUI.Cursor {
				st = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			} else if f.Staged {
				st = styleDirName
			}
			lines = append(lines, st.Render(padRight(rowStr, innerW)))
		}
	}

	surfBg := lipgloss.NewStyle().Background(colSurface)
	if m.GitUI.InputMode == "commit" {
		if m.GitUI.SecretWarning != "" {
			lines = append(lines, surfBg.Foreground(colRed).Bold(true).Render(padRight(m.GitUI.SecretWarning, innerW)))
		}
		lines = append(lines, surfBg.Foreground(colYellow).Bold(true).Render(padRight(" Message commit : "+m.GitUI.Input+"▏", innerW)))
	} else if m.GitUI.InputMode == "branch" {
		lines = append(lines, surfBg.Foreground(colYellow).Bold(true).Render(padRight(" Branche (+nom pour créer) : "+m.GitUI.Input+"▏", innerW)))
	} else if m.GitUI.Err != "" {
		lines = append(lines, surfBg.Foreground(colRed).Render(padRight("Erreur: "+m.GitUI.Err, innerW)))
	} else if m.GitUI.Status != "" {
		lines = append(lines, surfBg.Foreground(colMuted).Render(padRight(m.GitUI.Status, innerW)))
	} else {
		lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
	}
	lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("Espace:Stage a:Tout u:Reset c:Commit b:Branche p:Pull P:Push d:Diff Échap", innerW)))

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}
