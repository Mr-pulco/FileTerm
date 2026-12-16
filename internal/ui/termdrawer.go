package ui

import (
	"bufio"
	"fileterm/internal/fs"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

type termProc struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	outCh  chan string
	active bool
}

// TermDrawerState tracks the persistent bottom PowerShell / SSH terminal drawer.
type TermDrawerState struct {
	Open            bool
	Focused         bool
	Height          int
	Input           string
	Lines           []string
	Scroll          int
	History         []string
	HistIdx         int
	Dir             string
	HistSearchOpen  bool
	HistSearchQuery string
	HistSearchIdx   int
	SSHProfile      string
	SSHDir          string
	proc            *termProc
}

type termOutputMsg struct {
	Line   string
	Closed bool
}

type termSSHOutputMsg struct {
	Lines []string
	Err   error
}

func waitTermOutputCmd(ch chan string) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		ln, ok := <-ch
		if !ok {
			return termOutputMsg{Closed: true}
		}
		return termOutputMsg{Line: ln}
	}
}

func (m *Model) ensureTermProcess() tea.Cmd {
	if m.Term.proc == nil {
		m.Term.proc = &termProc{}
	}
	tp := m.Term.proc
	tp.mu.Lock()
	if tp.active && tp.stdin != nil {
		tp.mu.Unlock()
		return nil
	}
	tp.mu.Unlock()

	dir := m.activePane().Path
	if dir == "" || dir == fs.RecycleBinPath || fs.IsSFTPPath(dir) || fs.IsArchivePath(dir) {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home
		}
	}

	exe := "pwsh"
	if _, err := exec.LookPath("pwsh"); err != nil {
		exe = "powershell"
	}
	cmd := exec.Command(exe, "-NoLogo", "-NoProfile", "-NoExit", "-Command", "-")
	cmd.Dir = dir

	stdin, err := cmd.StdinPipe()
	if err != nil {
		m.Term.Lines = append(m.Term.Lines, "Erreur stdin: "+err.Error())
		return nil
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		m.Term.Lines = append(m.Term.Lines, "Erreur stdout: "+err.Error())
		return nil
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		stdin.Close()
		m.Term.Lines = append(m.Term.Lines, "Erreur stderr: "+err.Error())
		return nil
	}
	if err := cmd.Start(); err != nil {
		m.Term.Lines = append(m.Term.Lines, "Erreur démarrage shell: "+err.Error())
		return nil
	}

	ch := make(chan string, 128)
	var wg sync.WaitGroup
	wg.Add(2)
	readPipe := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 4096), 256*1024)
		for sc.Scan() {
			raw := sc.Text()
			if !utf8.ValidString(raw) {
				raw = strings.ToValidUTF8(raw, "?")
			}
			clean := ansiEscapeRe.ReplaceAllString(raw, "")
			clean = strings.ReplaceAll(clean, "\r", "")
			clean = strings.ReplaceAll(clean, "\t", "  ")
			ch <- clean
		}
	}
	go readPipe(stdout)
	go readPipe(stderr)
	go func() {
		wg.Wait()
		_ = cmd.Wait()
		close(ch)
	}()

	tp.mu.Lock()
	tp.cmd = cmd
	tp.stdin = stdin
	tp.outCh = ch
	tp.active = true
	m.Term.Dir = dir
	if m.Term.Height <= 0 {
		m.Term.Height = 10
	}
	tp.mu.Unlock()

	m.Term.Lines = append(m.Term.Lines, fmt.Sprintf("Session %s démarrée dans %s", exe, dir))
	// Force UTF-8 encoding in the PowerShell session so accented characters and guillemets render cleanly
	_, _ = io.WriteString(stdin, "[Console]::InputEncoding=[System.Text.Encoding]::UTF8; [Console]::OutputEncoding=[System.Text.Encoding]::UTF8; $OutputEncoding=[System.Text.Encoding]::UTF8\n")
	return waitTermOutputCmd(ch)
}

func (m *Model) closeTermProcess() {
	if m.Term.proc == nil {
		return
	}
	tp := m.Term.proc
	tp.mu.Lock()
	stdin := tp.stdin
	cmd := tp.cmd
	tp.stdin = nil
	tp.cmd = nil
	tp.active = false
	tp.mu.Unlock()
	if stdin != nil {
		_, _ = io.WriteString(stdin, "exit\n")
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (m *Model) toggleTermDrawer() tea.Cmd {
	m.Term.Open = !m.Term.Open
	if !m.Term.Open {
		m.Term.Focused = false
		return nil
	}
	m.Term.Focused = true
	if m.Term.Height <= 0 {
		m.Term.Height = 10
	}
	cmd := m.ensureTermProcess()
	// Sync directory if pane is on a local directory
	curDir := m.activePane().Path
	if curDir != "" && curDir != fs.RecycleBinPath && !fs.IsSFTPPath(curDir) && !fs.IsArchivePath(curDir) && curDir != m.Term.Dir {
		m.syncTermDir(curDir)
	}
	return cmd
}

func (m *Model) syncTermDir(dir string) {
	if m.Term.proc == nil {
		return
	}
	tp := m.Term.proc
	tp.mu.Lock()
	stdin := tp.stdin
	active := tp.active
	tp.mu.Unlock()
	if !active || stdin == nil {
		return
	}
	esc := strings.ReplaceAll(dir, "'", "''")
	_, _ = io.WriteString(stdin, fmt.Sprintf("Set-Location -LiteralPath '%s'\n", esc))
	m.Term.Dir = dir
	m.Term.Lines = append(m.Term.Lines, "→ cd "+dir)
	m.clampTermScroll()
}

func (m *Model) clampTermScroll() {
	bodyH := m.Term.Height - 3
	if bodyH < 1 {
		bodyH = 1
	}
	if len(m.Term.Lines) > 500 {
		m.Term.Lines = m.Term.Lines[len(m.Term.Lines)-500:]
	}
	maxScroll := len(m.Term.Lines) - bodyH
	if maxScroll < 0 {
		maxScroll = 0
	}
	m.Term.Scroll = maxScroll
}

func (m *Model) findTermHistoryMatch(startFrom int) int {
	q := strings.ToLower(m.Term.HistSearchQuery)
	if len(m.Term.History) == 0 {
		return -1
	}
	if startFrom >= len(m.Term.History) {
		startFrom = len(m.Term.History) - 1
	}
	for i := startFrom; i >= 0; i-- {
		if q == "" || strings.Contains(strings.ToLower(m.Term.History[i]), q) {
			return i
		}
	}
	return -1
}

func (m *Model) toggleTermSSH() {
	if m.Term.SSHProfile != "" {
		m.Term.SSHProfile = ""
		m.Term.SSHDir = ""
		m.Term.Lines = append(m.Term.Lines, "→ Retour au shell local PowerShell")
		m.clampTermScroll()
		return
	}
	prof, rdir, ok := fs.ParseSFTPPath(m.activePane().Path)
	if !ok || m.SFTP == nil || !m.SFTP.IsConnected(prof) {
		for _, p := range fs.LoadSFTPProfiles() {
			if m.SFTP != nil && m.SFTP.IsConnected(p.Name) {
				prof = p.Name
				rdir = p.StartDir
				ok = true
				break
			}
		}
	}
	if !ok || prof == "" {
		m.setStatus("Aucun profil SFTP connecté pour le shell SSH", true)
		return
	}
	if rdir == "" {
		rdir = "/"
	}
	m.Term.SSHProfile = prof
	m.Term.SSHDir = rdir
	m.Term.Lines = append(m.Term.Lines, fmt.Sprintf("→ Shell SSH actif sur %s (%s)", prof, rdir))
	m.clampTermScroll()
}

func (m *Model) runTermCommand(cmdStr string) tea.Cmd {
	if cmdStr == "" {
		return nil
	}
	if cmdStr == "clear" || cmdStr == "cls" {
		m.Term.Lines = nil
		m.Term.Scroll = 0
		return nil
	}
	if len(m.Term.History) == 0 || m.Term.History[len(m.Term.History)-1] != cmdStr {
		m.Term.History = append(m.Term.History, cmdStr)
		if len(m.Term.History) > 200 {
			m.Term.History = m.Term.History[len(m.Term.History)-200:]
		}
	}
	m.Term.HistIdx = len(m.Term.History)

	if m.Term.SSHProfile != "" && m.SFTP != nil && m.SFTP.IsConnected(m.Term.SSHProfile) {
		prof := m.Term.SSHProfile
		rdir := m.Term.SSHDir
		m.Term.Lines = append(m.Term.Lines, fmt.Sprintf("[%s:%s]$ %s", prof, rdir, cmdStr))
		m.clampTermScroll()
		if strings.HasPrefix(cmdStr, "cd ") {
			target := strings.TrimSpace(strings.TrimPrefix(cmdStr, "cd "))
			if target != "" {
				if strings.HasPrefix(target, "/") {
					m.Term.SSHDir = target
				} else if target == ".." {
					idx := strings.LastIndex(strings.TrimSuffix(rdir, "/"), "/")
					if idx <= 0 {
						m.Term.SSHDir = "/"
					} else {
						m.Term.SSHDir = rdir[:idx]
					}
				} else {
					m.Term.SSHDir = strings.TrimSuffix(rdir, "/") + "/" + target
				}
			}
			return nil
		}
		sftpMgr := m.SFTP
		return func() tea.Msg {
			out, err := sftpMgr.RunCommand(prof, rdir, cmdStr)
			out = ansiEscapeRe.ReplaceAllString(out, "")
			out = strings.ReplaceAll(out, "\r", "")
			var lines []string
			for _, ln := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
				if ln != "" {
					lines = append(lines, ln)
				}
			}
			return termSSHOutputMsg{Lines: lines, Err: err}
		}
	}

	m.Term.Lines = append(m.Term.Lines, "PS> "+cmdStr)
	m.clampTermScroll()

	c := m.ensureTermProcess()
	var stdin io.WriteCloser
	if m.Term.proc != nil {
		m.Term.proc.mu.Lock()
		stdin = m.Term.proc.stdin
		m.Term.proc.mu.Unlock()
	}
	if stdin != nil {
		_, _ = io.WriteString(stdin, cmdStr+"\n")
	}
	return c
}

func (m *Model) handleTermDrawerKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.Term.HistSearchOpen {
		switch msg.String() {
		case "esc":
			m.Term.HistSearchOpen = false
			return nil
		case "ctrl+r":
			start := m.Term.HistSearchIdx - 1
			if idx := m.findTermHistoryMatch(start); idx >= 0 {
				m.Term.HistSearchIdx = idx
			}
			return nil
		case "tab", "right":
			if m.Term.HistSearchIdx >= 0 && m.Term.HistSearchIdx < len(m.Term.History) {
				m.Term.Input = m.Term.History[m.Term.HistSearchIdx]
			}
			m.Term.HistSearchOpen = false
			return nil
		case "enter":
			cmdStr := m.Term.Input
			if m.Term.HistSearchIdx >= 0 && m.Term.HistSearchIdx < len(m.Term.History) {
				cmdStr = m.Term.History[m.Term.HistSearchIdx]
			}
			m.Term.HistSearchOpen = false
			m.Term.Input = ""
			return m.runTermCommand(strings.TrimSpace(cmdStr))
		case "backspace":
			rs := []rune(m.Term.HistSearchQuery)
			if len(rs) > 0 {
				m.Term.HistSearchQuery = string(rs[:len(rs)-1])
				m.Term.HistSearchIdx = m.findTermHistoryMatch(len(m.Term.History) - 1)
			}
			return nil
		default:
			if msg.Text != "" {
				for _, r := range msg.Text {
					if r >= 0x20 && r != 0x7f {
						m.Term.HistSearchQuery += string(r)
					}
				}
				m.Term.HistSearchIdx = m.findTermHistoryMatch(len(m.Term.History) - 1)
			} else if msg.Code == tea.KeySpace {
				m.Term.HistSearchQuery += " "
				m.Term.HistSearchIdx = m.findTermHistoryMatch(len(m.Term.History) - 1)
			}
			return nil
		}
	}

	switch msg.String() {
	case "ctrl+j", "ctrl+`":
		return m.toggleTermDrawer()
	case "alt+s":
		m.toggleTermSSH()
		return nil
	case "ctrl+r":
		m.Term.HistSearchOpen = true
		m.Term.HistSearchQuery = ""
		m.Term.HistSearchIdx = m.findTermHistoryMatch(len(m.Term.History) - 1)
		return nil
	case "esc":
		m.Term.Focused = false
		return nil
	case "pgup":
		m.Term.Scroll -= 4
		if m.Term.Scroll < 0 {
			m.Term.Scroll = 0
		}
		return nil
	case "pgdown":
		m.Term.Scroll += 4
		bodyH := m.Term.Height - 3
		if bodyH < 1 {
			bodyH = 1
		}
		if maxS := len(m.Term.Lines) - bodyH; maxS >= 0 && m.Term.Scroll > maxS {
			m.Term.Scroll = maxS
		}
		return nil
	case "up":
		if len(m.Term.History) > 0 {
			if m.Term.HistIdx <= 0 {
				m.Term.HistIdx = len(m.Term.History) - 1
			} else {
				m.Term.HistIdx--
			}
			m.Term.Input = m.Term.History[m.Term.HistIdx]
		}
		return nil
	case "down":
		if len(m.Term.History) > 0 && m.Term.HistIdx >= 0 {
			if m.Term.HistIdx < len(m.Term.History)-1 {
				m.Term.HistIdx++
				m.Term.Input = m.Term.History[m.Term.HistIdx]
			} else {
				m.Term.HistIdx = len(m.Term.History)
				m.Term.Input = ""
			}
		}
		return nil
	case "enter":
		cmdStr := strings.TrimSpace(m.Term.Input)
		m.Term.Input = ""
		m.Term.HistIdx = len(m.Term.History)
		return m.runTermCommand(cmdStr)
	case "backspace":
		rs := []rune(m.Term.Input)
		if len(rs) > 0 {
			m.Term.Input = string(rs[:len(rs)-1])
		}
		return nil
	default:
		if msg.Text != "" {
			for _, r := range msg.Text {
				if r >= 0x20 && r != 0x7f {
					m.Term.Input += string(r)
				}
			}
		} else if msg.Code == tea.KeySpace {
			m.Term.Input += " "
		}
		return nil
	}
}
