package ui

import (
	"errors"
	"fileterm/internal/fs"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type focusCheckTickMsg struct{}

func autoSaveFocusPollCmd() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg {
		return focusCheckTickMsg{}
	})
}

func (m *Model) finishInteraction(wasOverlay bool, cmd tea.Cmd) tea.Cmd {
	pcmd := m.updatePreview()
	var scmd tea.Cmd
	if wasOverlay && m.Modal == ModalNone && !m.CtxMenu.Open && m.ShowPreview && m.Preview.SixelData != "" {
		m.Preview.SixelSeq++
		scmd = tea.Batch(tea.ClearScreen, scheduleSixelDraw(m.Preview.SixelSeq))
	} else if !wasOverlay && (m.Modal != ModalNone || m.CtxMenu.Open) && m.Preview.SixelDrawn {
		m.Preview.SixelDrawn = false
		m.Preview.SixelSeq++
		scmd = tea.ClearScreen
	}
	var fcmd tea.Cmd
	if m.AutoSaveOnFocus && m.Modal == ModalEditor && m.Editor.Dirty && m.Editor.Path != "" && m.TerminalHWND != 0 && !m.FocusPollActive {
		m.FocusPollActive = true
		fcmd = autoSaveFocusPollCmd()
	}
	m.rebuildLayout()
	return tea.Batch(cmd, pcmd, scmd, fcmd)
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		if m.Modal == ModalEditor {
			_, _, _, areaH := m.editorDimensions()
			m.Editor.Code.SetSize(m.editorCodeWidth(), areaH)
		}
		m.rebuildLayout()
		return m, nil

	case tea.BlurMsg:
		m.autoSaveEditorIfNeeded()
		return m, nil

	case focusCheckTickMsg:
		m.FocusPollActive = false
		if m.AutoSaveOnFocus && m.Modal == ModalEditor && m.Editor.Dirty && m.Editor.Path != "" && m.TerminalHWND != 0 {
			cur := fs.GetForegroundWindowHandle()
			if cur != 0 && cur != m.TerminalHWND {
				m.autoSaveEditorIfNeeded()
				m.rebuildLayout()
				return m, nil
			}
			m.FocusPollActive = true
			return m, autoSaveFocusPollCmd()
		}
		return m, nil

	case tea.KeyPressMsg:
		if hwnd := fs.GetForegroundWindowHandle(); hwnd != 0 {
			m.TerminalHWND = hwnd
		}
		wasOverlay := m.Modal != ModalNone || m.CtxMenu.Open
		cmd := m.handleKey(msg)
		return m, m.finishInteraction(wasOverlay, cmd)

	case tea.PasteMsg:
		return m, m.handlePasteMsg(msg)

	case tea.MouseMsg:
		if hwnd := fs.GetForegroundWindowHandle(); hwnd != 0 {
			m.TerminalHWND = hwnd
		}
		wasOverlay := m.Modal != ModalNone || m.CtxMenu.Open
		cmd := m.handleMouse(msg)
		return m, m.finishInteraction(wasOverlay, cmd)

	case pdfPreviewMsg:
		if msg.Ok {
			if m.PDFCache == nil {
				m.PDFCache = make(map[string]PreviewState)
			}
			if len(m.PDFCache) >= 24 {
				for k := range m.PDFCache {
					delete(m.PDFCache, k)
					break
				}
			}
			cacheKey := msg.Path
			if strings.HasSuffix(strings.ToLower(msg.Path), ".pdf") {
				cacheKey = fmt.Sprintf("%s#p%d", msg.Path, msg.Page)
			}
			m.PDFCache[cacheKey] = PreviewState{
				Lines:     msg.Lines,
				IsRawANSI: msg.IsRawANSI,
				SixelData: msg.SixelData,
				PDFPages:  msg.Pages,
			}
			if m.Preview.Path == msg.Path && (msg.Page == m.Preview.PDFPage || !strings.HasSuffix(strings.ToLower(msg.Path), ".pdf")) {
				m.Preview.Lines = msg.Lines
				m.Preview.IsRawANSI = msg.IsRawANSI
				m.Preview.SixelData = msg.SixelData
				m.Preview.PDFPages = msg.Pages
				if msg.SixelData != "" && m.ShowPreview && m.Modal == ModalNone && !m.CtxMenu.Open {
					m.Preview.SixelSeq++
					return m, scheduleSixelDraw(m.Preview.SixelSeq)
				}
			}
		} else if m.Preview.Path == msg.Path {
			m.Preview.Lines = []string{"[Impossible de prévisualiser le PDF]"}
			m.Preview.IsRawANSI = false
			m.Preview.SixelData = ""
		}
		return m, nil

	case sixelDrawMsg:
		if msg.Seq == m.Preview.SixelSeq && m.ShowPreview && m.Modal == ModalNone && !m.CtxMenu.Open && m.Preview.SixelData != "" {
			_, toolbarH := m.renderToolbar()
			sidebarW, pane0W, pane1W, previewW := m.computeBodyWidths()
			if previewW > 0 {
				col := sidebarW + pane0W + pane1W + 2 // 1-indexed inside left border
				row := toolbarH + 6
				if len(m.Preview.Lines) > 0 {
					row = toolbarH + 7 // below preview header line
				}
				seq := fmt.Sprintf("\x1b[s\x1b[%d;%dH%s\x1b[u", row, col, m.Preview.SixelData)
				_, _ = os.Stdout.WriteString(seq)
				m.Preview.SixelDrawn = true
			}
		}
		return m, nil

	case searchResultMsg:
		if msg.Seq == m.Search.Seq && m.Modal == ModalSearch {
			m.Search.Searching = false
			m.Search.Results = msg.Results
			m.Search.Elapsed = msg.Elapsed
			m.Search.Cursor = 0
			m.Search.Scroll = 0
			m.rebuildLayout()
		}
		return m, nil

	case runFinishedMsg:
		m.refreshAll()
		if msg.Err != nil {
			m.setStatus("Exécution terminée avec erreur: "+msg.Err.Error(), true)
		} else {
			m.setStatus("Exécuté: "+msg.Name, false)
		}
		m.rebuildLayout()
		return m, nil

	case diskUsageMsg:
		if msg.Seq == m.DiskUsage.Seq && m.Modal == ModalDiskUsage {
			m.DiskUsage.Scanning = false
			m.DiskUsage.Items = msg.Items
			m.DiskUsage.Total = msg.Total
			m.DiskUsage.Cursor = 0
			m.DiskUsage.Scroll = 0
			m.rebuildLayout()
		}
		return m, nil

	case shellOutputMsg:
		if m.Modal == ModalShellCmd {
			m.Shell.Running = false
			m.Shell.Output = msg.Lines
			m.Shell.Err = msg.Err
			m.Shell.Scroll = 0
			m.refreshAll()
			m.rebuildLayout()
		}
		return m, nil

	case psCmdCacheMsg:
		if len(msg.Cmds) > 0 {
			m.ShellCmdCache = msg.Cmds
			if m.Modal == ModalShellCmd {
				m.updateShellSuggestions()
			}
		}
		return m, nil

	case editorTabExpandMsg:
		if m.Modal == ModalEditor && wordPrefixAtCursor(m.Editor.Code) == msg.Prefix {
			seen := make(map[string]bool)
			var merged []CompletionItem
			for _, mt := range msg.Matches {
				if mt != "" && mt != msg.Prefix && !seen[mt] {
					seen[mt] = true
					kind := SymVar
					detail := "ps"
					if strings.HasPrefix(mt, "-") {
						kind = SymParam
						detail = "flag"
					}
					merged = append(merged, CompletionItem{Label: mt, Detail: detail, Kind: kind})
				}
			}
			for _, it := range m.Editor.CompItems {
				if !seen[it.Label] {
					seen[it.Label] = true
					merged = append(merged, it)
				}
			}
			if len(merged) > 8 {
				merged = merged[:8]
			}
			if len(merged) > 0 {
				m.Editor.CompItems = merged
				m.Editor.CompPrefix = msg.Prefix
				m.Editor.CompIdx = 0
				m.Editor.CompOpen = true
			}
		}
		return m, nil

	case psTabExpandMsg:
		if m.Modal == ModalShellCmd && m.Input.Value() == msg.Input && len(msg.Matches) > 0 {
			m.Shell.Suggestions = msg.Matches
			m.Shell.SuggIdx = 0
			m.applyShellCompletion(1)
		}
		return m, nil

	case sftpConnectMsg:
		m.SFTPUI.Connecting = false
		if msg.Err != nil {
			var unk *fs.UnknownHostKeyError
			if errors.As(msg.Err, &unk) {
				m.PendingHostKey = unk
				m.Modal = ModalSFTPHostKey
				m.rebuildLayout()
				return m, nil
			}
			errStr := msg.Err.Error()
			if (msg.Profile.AskPassword || msg.Profile.KeyPath == "") &&
				(strings.Contains(errStr, "unable to authenticate") || strings.Contains(errStr, "aucune méthode d'authentification")) {
				m.SFTPUI.Profiles = fs.LoadSFTPProfiles()
				for i, p := range m.SFTPUI.Profiles {
					if p.Name == msg.Profile.Name {
						m.SFTPUI.Cursor = i
						break
					}
				}
				m.SFTPUI.PassMode = true
				m.SFTPUI.Password = ""
				m.Modal = ModalSFTP
				m.setStatus("Mot de passe requis pour "+msg.Profile.Name, false)
				return m, nil
			}
			m.SFTPUI.ConnectErr = errStr
			m.SFTPUI.ConnectProf = msg.Profile
			m.Modal = ModalSFTPStatus
			m.setStatus("Erreur SFTP: "+errStr, true)
		} else {
			m.SFTPUI.ConnectErr = ""
			m.Modal = ModalNone
			start := msg.Profile.StartDir
			if start == "" {
				start = "/"
			}
			m.setStatus("Connecté SFTP: "+msg.Profile.Name, false)
			cmd := m.navigatePane(m.ActivePane, fs.FormatSFTPPath(msg.Profile.Name, start))
			m.rebuildLayout()
			return m, cmd
		}
		return m, nil

	case sftpDirMsg:
		if msg.Err != nil {
			m.setStatus("Erreur SFTP: "+msg.Err.Error(), true)
			return m, nil
		}
		p := m.Panes[msg.PaneIdx]
		p.Navigate(msg.Path)
		m.syncWatcher()
		m.setStatus("SFTP: "+msg.Path, false)
		m.updatePreview()
		m.rebuildLayout()
		return m, nil

	case fsChangedMsg:
		if m.Modal == ModalNone {
			m.refreshAll()
			m.rebuildLayout()
			return m, tea.Batch(m.Watcher.WaitCmd(), m.fetchAllGitStatusCmd())
		}
		return m, m.Watcher.WaitCmd()

	case gitStatusMsg:
		if msg.PaneIdx >= 0 && msg.PaneIdx <= 1 && m.Panes[msg.PaneIdx] != nil && m.Panes[msg.PaneIdx].Path == msg.Path {
			m.Panes[msg.PaneIdx].GitBranch = msg.Branch
			m.Panes[msg.PaneIdx].GitStatus = msg.Status
		}
		return m, nil

	case gitOpMsg:
		m.GitUI.Busy = false
		if msg.Err != nil {
			m.GitUI.Err = msg.Err.Error()
			m.GitUI.Status = ""
		} else {
			m.GitUI.Err = ""
			m.GitUI.Status = msg.Out
			if m.GitUI.Status == "" {
				m.GitUI.Status = "Opération Git réussie"
			}
			m.refreshGitModal()
		}
		return m, nil

	case syncPlanMsg:
		if m.Modal == ModalSync {
			m.SyncUI.Scanning = false
			if msg.Err != nil {
				m.SyncUI.Err = msg.Err.Error()
			} else {
				m.SyncUI.Err = ""
				m.SyncUI.Items = msg.Items
				m.SyncUI.Cursor = 0
				m.SyncUI.Scroll = 0
			}
		}
		return m, nil

	case syncDoneMsg:
		m.SyncUI.Running = false
		m.Modal = ModalNone
		if m.SFTP != nil {
			m.SFTP.InvalidateAll()
		}
		m.refreshAll()
		if msg.Err != nil {
			m.setStatus("Erreur Sync: "+msg.Err.Error(), true)
		} else {
			m.setStatus(fmt.Sprintf("Synchronisation terminée (%d fichier(s))", msg.Count), false)
		}
		return m, nil

	case termSSHOutputMsg:
		m.Term.Lines = append(m.Term.Lines, msg.Lines...)
		if msg.Err != nil {
			m.Term.Lines = append(m.Term.Lines, "Erreur SSH: "+msg.Err.Error())
		}
		m.clampTermScroll()
		return m, nil

	case termOutputMsg:
		if msg.Closed {
			if m.Term.proc != nil {
				m.Term.proc.mu.Lock()
				m.Term.proc.active = false
				m.Term.proc.mu.Unlock()
			}
			m.Term.Lines = append(m.Term.Lines, "[Session shell terminée]")
			m.clampTermScroll()
			return m, nil
		}
		m.Term.Lines = append(m.Term.Lines, msg.Line)
		m.clampTermScroll()
		var ch chan string
		if m.Term.proc != nil {
			ch = m.Term.proc.outCh
		}
		return m, waitTermOutputCmd(ch)

	case transferTickMsg:
		if m.Progress.Active {
			m.Progress.Done = msg.Done
			if elapsed := time.Since(m.Progress.StartTime).Seconds(); elapsed > 0.2 {
				m.Progress.SpeedBps = float64(m.Progress.Done) / elapsed
			}
			return m, pollTransferCmd(activeTransferCh)
		}
		return m, nil

	case transferDoneMsg:
		m.Progress = ProgressState{}
		if msg.ClearClip && msg.Err == nil {
			m.Clipboard = Clipboard{}
		}
		if msg.Err == nil && msg.Undo != nil {
			m.pushUndo(*msg.Undo)
		}
		m.refreshAll()
		m.rebuildLayout()
		if msg.Err != nil {
			m.setStatus(msg.Label+" interrompu: "+msg.Err.Error(), true)
		} else {
			m.setStatus(fmt.Sprintf("%s terminé (%d élément(s))", msg.Label, msg.Count), false)
		}
		if len(m.TransferQueue) > 0 {
			next := m.TransferQueue[0]
			m.TransferQueue = m.TransferQueue[1:]
			return m, m.startTransferOp(next.Label, next.Paths, next.DestDir, next.IsCopy, next.ClearClip)
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() == "f9" || (m.TextSelectMode && msg.String() == "esc") {
		m.TextSelectMode = !m.TextSelectMode
		if m.TextSelectMode {
			m.setStatus("Mode Sélection Texte activé (glisser pour copier, Échap ou F9 pour réactiver la souris)", false)
		} else {
			m.setStatus("Mode Souris UI réactivé", false)
		}
		return nil
	}

	// Context menu has priority over modals (e.g. editor explorer right-click)
	if m.CtxMenu.Open {
		return m.handleCtxMenuKey(msg)
	}

	// Modal input has priority
	if m.Modal != ModalNone {
		return m.handleModalKey(msg)
	}

	if msg.String() == "ctrl+shift+p" || msg.String() == "f1" {
		m.openCmdPalette()
		return nil
	}
	if msg.String() == "ctrl+j" || msg.String() == "ctrl+`" {
		return m.toggleTermDrawer()
	}
	if msg.String() == "ctrl+shift+s" {
		return m.openSyncModal()
	}

	if m.Term.Open && m.Term.Focused {
		return m.handleTermDrawerKey(msg)
	}

	p := m.activePane()

	// Keyboard navigation inside Top Toolbar
	if m.ToolbarFocused {
		items := m.toolbarItems()
		n := len(items)
		switch msg.String() {
		case "esc", "f10", "tab":
			m.ToolbarFocused = false
		case "left", "h":
			if m.ToolbarCursor > 0 {
				m.ToolbarCursor--
			} else if n > 0 {
				m.ToolbarCursor = n - 1
			}
		case "right", "l":
			if n > 0 {
				m.ToolbarCursor = (m.ToolbarCursor + 1) % n
			}
		case "up", "k":
			if m.ToolbarCursor >= 8 {
				m.ToolbarCursor -= 8
			}
		case "down", "j":
			if m.ToolbarCursor+8 < n {
				m.ToolbarCursor += 8
			}
		case "enter", " ":
			if m.ToolbarCursor >= 0 && m.ToolbarCursor < n {
				act := items[m.ToolbarCursor].action
				m.ToolbarFocused = false
				return m.execAction(act, m.ActivePane)
			}
		case "q", "ctrl+q":
			m.closeTermProcess()
			m.saveSession()
			return tea.Quit
		}
		return nil
	}

	// Keyboard navigation inside Left Sidebar
	if m.SidebarFocused && m.ShowSidebar {
		switch msg.String() {
		case "esc", "tab", "shift+tab":
			m.SidebarFocused = false
		case "ctrl+b":
			m.execAction("toggle_sidebar", m.ActivePane)
			m.SidebarFocused = false
		case "up", "k":
			if m.SidebarCursor > 0 {
				prev := m.SidebarCursor
				m.SidebarCursor--
				m.clampSidebarCursor(-1)
				if m.SidebarItems[m.SidebarCursor].IsHeader {
					m.SidebarCursor = prev
				}
			}
		case "down", "j":
			if m.SidebarCursor < len(m.SidebarItems)-1 {
				prev := m.SidebarCursor
				m.SidebarCursor++
				m.clampSidebarCursor(1)
				if m.SidebarItems[m.SidebarCursor].IsHeader {
					m.SidebarCursor = prev
				}
			}
		case "enter", "right", "l":
			if m.SidebarCursor >= 0 && m.SidebarCursor < len(m.SidebarItems) {
				it := m.SidebarItems[m.SidebarCursor]
				if !it.IsHeader {
					m.SidebarFocused = false
					if it.IsSFTP {
						for _, prof := range fs.LoadSFTPProfiles() {
							if prof.Name == it.Label {
								return m.connectSFTPProfile(prof, "")
							}
						}
					}
					return m.navigatePane(m.ActivePane, it.Path)
				}
			}
		case "e":
			if m.SidebarCursor >= 0 && m.SidebarCursor < len(m.SidebarItems) {
				it := m.SidebarItems[m.SidebarCursor]
				if it.IsSFTP {
					m.SidebarFocused = false
					return m.execActionArg("sftp_edit_side", it.Label, m.ActivePane)
				}
			}
		case "x":
			if m.SidebarCursor >= 0 && m.SidebarCursor < len(m.SidebarItems) {
				it := m.SidebarItems[m.SidebarCursor]
				if it.IsSFTP {
					m.SidebarFocused = false
					return m.execActionArg("sftp_disc_side", it.Label, m.ActivePane)
				}
			}
		case "delete", "d":
			if m.SidebarCursor >= 0 && m.SidebarCursor < len(m.SidebarItems) {
				it := m.SidebarItems[m.SidebarCursor]
				if it.IsFav {
					return m.execActionArg("remove_favorite", it.Path, m.ActivePane)
				}
				if it.IsSFTP {
					return m.execActionArg("sftp_del_side", it.Label, m.ActivePane)
				}
			}
		case "q", "ctrl+q":
			m.closeTermProcess()
			m.saveSession()
			return tea.Quit
		}
		return nil
	}

	switch msg.String() {
	case "q", "ctrl+c":
		if msg.String() == "ctrl+c" {
			// Copy if selection or entry exists; quit with 'q' or Ctrl+Q
			m.execAction("copy", m.ActivePane)
			return nil
		}
		m.closeTermProcess()
		m.saveSession()
		return tea.Quit
	case "ctrl+q":
		m.closeTermProcess()
		m.saveSession()
		return tea.Quit

	case "tab":
		if m.Split {
			if m.ActivePane == 0 {
				m.ActivePane = 1
			} else {
				m.ActivePane = 0
			}
		}
	case "shift+tab", "alt+0":
		if m.ShowSidebar {
			m.ToolbarFocused = false
			m.SidebarFocused = !m.SidebarFocused
			m.clampSidebarCursor(1)
		}
	case "f10", "m":
		m.SidebarFocused = false
		m.ToolbarFocused = !m.ToolbarFocused
		if m.ToolbarCursor >= len(m.toolbarItems()) {
			m.ToolbarCursor = 0
		}
	case "up", "k":
		p.MoveCursor(-1)
	case "down", "j":
		p.MoveCursor(1)
	case "shift+up":
		p.MoveCursor(-1)
		p.SelectRange(p.Cursor)
	case "shift+down":
		p.MoveCursor(1)
		p.SelectRange(p.Cursor)
	case "pgup":
		p.MoveCursor(-p.ListHeight)
	case "pgdown":
		p.MoveCursor(p.ListHeight)
	case "home", "g":
		p.Cursor = 0
		p.EnsureVisible()
	case "end", "G":
		p.Cursor = len(p.Filtered) - 1
		p.ClampCursor()

	case "enter", "right", "l":
		if cur := p.CurrentEntry(); cur != nil {
			isDir := cur.IsDir
			if !isDir && cur.IsSymlink {
				if prof, rPath, ok := fs.ParseSFTPPath(cur.Path); ok && m.SFTP != nil {
					if d, err := m.SFTP.StatIsDir(prof, rPath); err == nil {
						isDir = d
					}
				}
			}
			if isDir {
				return m.navigatePane(m.ActivePane, cur.Path)
			} else if fs.IsBrowsableArchive(cur.Path) {
				return m.navigatePane(m.ActivePane, fs.FormatArchivePath(cur.Path, "/"))
			} else if msg.String() == "enter" {
				if fs.IsArchivePath(cur.Path) {
					return m.execAction("edit", m.ActivePane)
				} else if !fs.IsSFTPPath(cur.Path) {
					if err := fs.OpenDefault(cur.Path); err != nil {
						m.setStatus("Erreur ouverture: "+err.Error(), true)
					} else {
						m.setStatus("Ouvert: "+cur.Name, false)
					}
				}
			}
		}
	case "backspace", "left", "h":
		p.GoUp()
		return m.fetchGitStatusCmd(m.ActivePane)
	case "alt+left":
		p.GoBack()
		return m.fetchGitStatusCmd(m.ActivePane)
	case "alt+right":
		p.GoForward()
		return m.fetchGitStatusCmd(m.ActivePane)
	case "alt+h":
		if m.ShowPreview && m.Preview.IsBinary && !fs.IsSFTPPath(m.Preview.Path) && !fs.IsArchivePath(m.Preview.Path) {
			m.Preview.BinStringsMode = !m.Preview.BinStringsMode
			m.Preview.HexOffset = 0
			var lines []string
			var total int64
			var ok bool
			if m.Preview.BinStringsMode {
				lines, total, ok = formatStringsPreview(m.Preview.Path, 0, 4096)
			} else {
				lines, total, ok = formatHexPreview(m.Preview.Path, 0, 512)
			}
			if ok {
				m.Preview.Lines = lines
				m.Preview.HexTotal = total
			}
			return nil
		}
	case "alt+pgup":
		if m.ShowPreview && strings.HasSuffix(strings.ToLower(m.Preview.Path), ".pdf") && m.Preview.PDFPage > 0 {
			return m.loadPDFPreviewPage(m.Preview.Path, m.Preview.PDFPage-1, m.Preview.SixelDrawn)
		}
		if m.ShowPreview && m.Preview.IsBinary && m.Preview.HexOffset > 0 {
			step := int64(512)
			if m.Preview.BinStringsMode {
				step = 4096
			}
			off := m.Preview.HexOffset - step
			if off < 0 {
				off = 0
			}
			m.Preview.HexOffset = off
			var hexLines []string
			var total int64
			var ok bool
			if m.Preview.BinStringsMode {
				hexLines, total, ok = formatStringsPreview(m.Preview.Path, off, 4096)
			} else {
				hexLines, total, ok = formatHexPreview(m.Preview.Path, off, 512)
			}
			if ok {
				m.Preview.Lines = hexLines
				m.Preview.HexTotal = total
			}
			return nil
		}
	case "alt+pgdown":
		if m.ShowPreview && strings.HasSuffix(strings.ToLower(m.Preview.Path), ".pdf") {
			next := m.Preview.PDFPage + 1
			if m.Preview.PDFPages == 0 || next < m.Preview.PDFPages {
				return m.loadPDFPreviewPage(m.Preview.Path, next, m.Preview.SixelDrawn)
			}
		}
		if m.ShowPreview && m.Preview.IsBinary {
			step := int64(512)
			if m.Preview.BinStringsMode {
				step = 4096
			}
			if m.Preview.HexOffset+step < m.Preview.HexTotal {
				off := m.Preview.HexOffset + step
				m.Preview.HexOffset = off
				var hexLines []string
				var total int64
				var ok bool
				if m.Preview.BinStringsMode {
					hexLines, total, ok = formatStringsPreview(m.Preview.Path, off, 4096)
				} else {
					hexLines, total, ok = formatHexPreview(m.Preview.Path, off, 512)
				}
				if ok {
					m.Preview.Lines = hexLines
					m.Preview.HexTotal = total
				}
			}
			return nil
		}

	case " ":
		if len(p.Filtered) > 0 {
			p.ToggleSelect(p.Cursor)
			p.MoveCursor(1)
		}
	case "ctrl+a":
		p.SelectAll()
	case "esc":
		if m.Progress.Active && m.Progress.Cancel != nil {
			m.Progress.Cancel()
			return nil
		}
		if p.FilterText != "" {
			p.FilterText = ""
			p.ApplyFilter()
		} else {
			p.ClearSelection()
		}

	case "ctrl+x":
		m.execAction("cut", m.ActivePane)
	case "ctrl+v":
		m.execAction("paste", m.ActivePane)
	case "ctrl+z":
		return m.undoLastFileOp()
	case "ctrl+shift+c":
		m.execAction("copy_path", m.ActivePane)
	case "alt+enter":
		m.execAction("properties", m.ActivePane)
	case "f2":
		m.execAction("rename", m.ActivePane)
	case "f4", "e":
		return m.execAction("edit", m.ActivePane)
	case "x":
		return m.execAction("run", m.ActivePane)
	case "f7":
		m.execAction("mkdir", m.ActivePane)
	case "ctrl+n", "f6":
		m.execAction("newfile", m.ActivePane)
	case "[":
		if m.Split {
			m.SplitRatio -= 0.05
			if m.SplitRatio < 0.2 {
				m.SplitRatio = 0.2
			}
		}
	case "]":
		if m.Split {
			m.SplitRatio += 0.05
			if m.SplitRatio > 0.8 {
				m.SplitRatio = 0.8
			}
		}
	case "<":
		if m.ShowSidebar && m.SidebarWidth > 14 {
			m.SidebarWidth -= 2
		}
	case ">":
		if m.ShowSidebar && m.SidebarWidth < 45 {
			m.SidebarWidth += 2
		}
	case "delete", "f8":
		m.execAction("delete", m.ActivePane)
	case "shift+delete":
		m.execAction("delete_perm", m.ActivePane)
	case "ctrl+t":
		m.newTab()
	case "ctrl+w":
		m.closeTab()
	case ":":
		m.execAction("shell", m.ActivePane)
	case "u":
		return m.execAction("diskusage", m.ActivePane)
	case "d":
		m.execAction("toggle_diff", m.ActivePane)
	case "v":
		m.openFileDiff()
	case "ctrl+g":
		m.execAction("sftp", m.ActivePane)
	case "f5", "ctrl+r":
		m.refreshAll()
		m.setStatus("Actualisé", false)

	case "ctrl+l":
		m.openModal(ModalGoToPath, "Aller au chemin", p.Path, nil)
	case "/":
		m.openModal(ModalFilter, "Filtrer les fichiers", p.FilterText, nil)
	case "ctrl+f", "ctrl+p", "f3":
		m.execAction("search", m.ActivePane)

	case "s":
		m.execAction("toggle_split", m.ActivePane)
	case "b", "ctrl+b":
		m.execAction("toggle_sidebar", m.ActivePane)
		if !m.ShowSidebar {
			m.SidebarFocused = false
		}
	case "p":
		m.execAction("toggle_preview", m.ActivePane)
	case ".":
		m.execAction("toggle_hidden", m.ActivePane)
	case "t":
		m.execAction("theme", m.ActivePane)
	case "alt+g":
		m.openGitModal()
	case "?":
		m.execAction("help", m.ActivePane)
	}
	return nil
}

func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	mouse := msg.Mouse()
	mx, my, btn, mod := mouse.X, mouse.Y, mouse.Button, mouse.Mod
	_, isPress := msg.(tea.MouseClickMsg)
	_, isMotion := msg.(tea.MouseMotionMsg)
	_, isRelease := msg.(tea.MouseReleaseMsg)
	_, isWheel := msg.(tea.MouseWheelMsg)
	ctrl := mod.Contains(tea.ModCtrl)
	shift := mod.Contains(tea.ModShift)

	// Context menu mouse handling (works over panes and over modals like editor explorer)
	if m.CtxMenu.Open {
		if cmd, handled := m.handleCtxMenuMouse(mx, my, btn, isPress, isMotion); handled {
			return cmd
		}
	}

	// If modal is open, handle theme/search/editor/du/sftp modal clicks or close help/properties
	if m.Modal != ModalNone {
		if m.Modal == ModalDiskUsage {
			if isWheel && btn == tea.MouseWheelUp && m.DiskUsage.Cursor > 0 {
				m.DiskUsage.Cursor--
				return nil
			}
			if isWheel && btn == tea.MouseWheelDown && m.DiskUsage.Cursor < len(m.DiskUsage.Items)-1 {
				m.DiskUsage.Cursor++
				return nil
			}
			if isPress && btn == tea.MouseLeft {
				t := m.hitTest(mx, my)
				if t != nil && t.Kind == "du_row" {
					m.DiskUsage.Cursor = t.RowIdx
					it := m.DiskUsage.Items[t.RowIdx]
					if it.IsDir {
						return m.openDiskUsageModal(it.Path)
					}
				}
			}
			return nil
		}
		if m.Modal == ModalSFTP && !m.SFTPUI.Adding && !m.SFTPUI.PassMode && !m.SFTPUI.TunnelMode {
			if isPress && btn == tea.MouseLeft {
				t := m.hitTest(mx, my)
				if m.Editor.EncodingMenuOpen && (t == nil || t.Kind != "editor_btn" || (t.Action != "encoding" && t.Action != "encoding_item")) {
					m.Editor.EncodingMenuOpen = false
					return nil
				}
				if t != nil {
					switch t.Kind {
					case "sftp_row":
						m.SFTPUI.Cursor = t.RowIdx
					case "sftp_btn":
						switch t.Action {
						case "connect":
							if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
								return m.connectSFTPProfile(m.SFTPUI.Profiles[m.SFTPUI.Cursor], "")
							}
						case "tunnels":
							m.SFTPUI.TunnelMode = true
							m.SFTPUI.TunnelAdding = false
							m.SFTPUI.TunnelCursor = 0
						case "new":
							m.SFTPUI.Adding = true
							m.SFTPUI.EditIdx = -1
							m.SFTPUI.FieldIdx = 0
							m.SFTPUI.Fields = [6]string{"", "", "22", "", "~/.ssh/id_ed25519", ""}
						case "edit":
							m.openSFTPEditForm(m.SFTPUI.Cursor)
						case "delete":
							if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
								m.SFTPUI.ConfirmDelete = true
							}
						}
					}
				}
			}
			return nil
		}
		if m.Modal == ModalEditor {
			if isWheel && btn == tea.MouseWheelUp {
				m.Editor.Code.MoveUp(3)
				return nil
			}
			if isWheel && btn == tea.MouseWheelDown {
				m.Editor.Code.MoveDown(3)
				return nil
			}
			if isRelease {
				m.Editor.Dragging = false
				return nil
			}
			if isMotion && m.Editor.Dragging {
				t := m.hitTest(mx, my)
				if t != nil && t.Kind == "editor_body" {
					m.Editor.Code.DragTo(mx-t.Rect.X, my-t.Rect.Y)
				}
				return nil
			}
			if isPress && btn == tea.MouseRight {
				t := m.hitTest(mx, my)
				if t != nil {
					switch t.Kind {
					case "editor_explorer_row":
						m.openExplorerContextMenu(mx, my, t.RowIdx)
					case "editor_explorer_bg":
						m.autoSaveEditorIfNeeded()
						m.openExplorerContextMenu(mx, my, -1)
					}
				}
				return nil
			}
			if isPress && btn == tea.MouseLeft {
				t := m.hitTest(mx, my)
				if m.Editor.EncodingMenuOpen && (t == nil || t.Kind != "editor_btn" || (t.Action != "encoding" && t.Action != "encoding_item")) {
					m.Editor.EncodingMenuOpen = false
					return nil
				}
				if t != nil {
					switch t.Kind {
					case "editor_btn":
						switch t.Action {
						case "eol":
							m.toggleEditorEOL()
						case "encoding":
							m.toggleEditorEncodingMenu()
						case "encoding_item":
							if t.RowIdx >= 0 && t.RowIdx < len(fs.AllTextEncodings) {
								m.applyEditorEncoding(fs.AllTextEncodings[t.RowIdx])
							}
						case "tab_select":
							m.switchEditorTab(t.RowIdx)
						case "tab_close":
							m.closeEditorTab(t.RowIdx)
						case "tab_new":
							m.newEditorTab()
						case "autosave":
							m.toggleEditorAutoSave()
						case "wrap":
							m.toggleWordWrap()
						case "wrap_limit":
							m.openWrapLimitInput()
						case "whitespace":
							m.toggleWhitespace()
						case "indent":
							m.cycleEditorIndent()
						case "files":
							m.autoSaveEditorIfNeeded()
							m.toggleEditorExplorer()
						case "exp_git_init":
							return m.initGitFromExplorer()
						case "diff":
							m.autoSaveEditorIfNeeded()
							m.Editor.CompOpen = false
							m.Editor.DiffOpen = !m.Editor.DiffOpen
							if m.Editor.DiffOpen {
								m.Editor.DiffLines = fs.ComputeLineDiffText(m.Editor.Original, m.Editor.Code.Value())
								m.Editor.DiffScroll = 0
							}
						case "outline":
							m.autoSaveEditorIfNeeded()
							m.toggleEditorOutline()
						case "save":
							m.saveEditor()
						case "close":
							m.autoSaveEditorIfNeeded()
							if m.Editor.Dirty {
								m.Editor.ConfirmClose = true
							} else {
								m.Modal = ModalNone
							}
						}
					case "editor_explorer_row":
						m.autoSaveEditorIfNeeded()
						m.openExplorerEntry(t.RowIdx)
					case "editor_outline_row":
						m.autoSaveEditorIfNeeded()
						m.jumpToOutlineSymbol(t.RowIdx)
					case "editor_body":
						m.Editor.ExplorerFocus = false
						m.Editor.OutlineFocus = false
						m.Editor.CompOpen = false
						relX, relY := mx-t.Rect.X, my-t.Rect.Y
						now := time.Now()
						dx := mx - m.Editor.LastClickX
						if dx < 0 {
							dx = -dx
						}
						if now.Sub(m.Editor.LastClickTime) <= 450*time.Millisecond && dx <= 1 && my == m.Editor.LastClickY {
							m.Editor.ClickCount++
						} else {
							m.Editor.ClickCount = 1
						}
						m.Editor.LastClickTime = now
						m.Editor.LastClickX = mx
						m.Editor.LastClickY = my
						switch ((m.Editor.ClickCount - 1) % 3) + 1 {
						case 2:
							m.Editor.Code.SelectWordAt(relX, relY)
							m.Editor.Dragging = false
						case 3:
							m.Editor.Code.SelectLineAt(relY)
							m.Editor.Dragging = false
						default:
							m.Editor.Code.ClickAt(relX, relY)
							m.Editor.Dragging = true
						}
					}
				}
			}
			return nil
		}
		if m.Modal == ModalCmdPalette {
			if isWheel && btn == tea.MouseWheelUp && m.Palette.Cursor > 0 {
				m.Palette.Cursor--
				return nil
			}
			if isWheel && btn == tea.MouseWheelDown && m.Palette.Cursor < len(m.Palette.Filtered)-1 {
				m.Palette.Cursor++
				return nil
			}
			if isPress && btn == tea.MouseLeft {
				t := m.hitTest(mx, my)
				if t != nil && t.Kind == "palette_row" {
					return m.executePaletteItem(t.RowIdx)
				}
			}
			return nil
		}
		if m.Modal == ModalSearch {
			if isWheel && btn == tea.MouseWheelUp {
				m.Search.Cursor--
				m.clampSearchCursor()
				return nil
			}
			if isWheel && btn == tea.MouseWheelDown {
				m.Search.Cursor++
				m.clampSearchCursor()
				return nil
			}
			if isPress && btn == tea.MouseLeft {
				t := m.hitTest(mx, my)
				if m.Editor.EncodingMenuOpen && (t == nil || t.Kind != "editor_btn" || (t.Action != "encoding" && t.Action != "encoding_item")) {
					m.Editor.EncodingMenuOpen = false
					return nil
				}
				if t != nil {
					switch t.Kind {
					case "search_mode":
						m.Search.ContentMode = !m.Search.ContentMode
						return m.triggerSearch()
					case "search_row":
						m.Search.Cursor = t.RowIdx
						m.jumpToSearchResult()
						return nil
					}
				}
			}
			return nil
		}
		if m.Modal == ModalTheme && isPress && btn == tea.MouseLeft {
			t := m.hitTest(mx, my)
			if t != nil {
				presets := BuiltinThemes()
				slots := ThemeSlots()
				switch t.Kind {
				case "theme_preset":
					if t.RowIdx >= 0 && t.RowIdx < len(presets) {
						m.ThemeEd.Column = 0
						m.ThemeEd.PresetIdx = t.RowIdx
						m.ThemeEd.EditingHex = false
						m.ActiveTheme = presets[t.RowIdx]
						ApplyTheme(m.ActiveTheme)
					}
				case "theme_slot":
					if t.RowIdx >= 0 && t.RowIdx < len(slots) {
						m.ThemeEd.Column = 1
						m.ThemeEd.SlotIdx = t.RowIdx
						curHex := slots[t.RowIdx].Get(&m.ActiveTheme)
						m.Input.Prompt = ""
						m.Input.CharLimit = 7
						m.Input.SetWidth(8)
						m.Input.SetValue(curHex)
						m.Input.CursorEnd()
						m.Input.Focus()
						m.ThemeEd.EditingHex = true
					}
				case "theme_btn":
					switch t.Action {
					case "save":
						if err := SaveTheme(m.ActiveTheme); err != nil {
							m.setStatus("Erreur sauvegarde thème: "+err.Error(), true)
						} else {
							m.setStatus("Thème sauvegardé: "+m.ActiveTheme.Name, false)
						}
						m.ThemeEd.EditingHex = false
						m.Modal = ModalNone
					case "reset":
						if m.ThemeEd.PresetIdx >= 0 && m.ThemeEd.PresetIdx < len(presets) {
							m.ActiveTheme = presets[m.ThemeEd.PresetIdx]
							ApplyTheme(m.ActiveTheme)
							m.ThemeEd.EditingHex = false
						}
					case "cancel":
						m.ActiveTheme = m.ThemeEd.Saved
						ApplyTheme(m.ActiveTheme)
						m.ThemeEd.EditingHex = false
						m.Modal = ModalNone
					}
				}
			}
			return nil
		}
		if m.Modal == ModalHelp {
			if isWheel && btn == tea.MouseWheelUp {
				if m.HelpScroll > 0 {
					m.HelpScroll--
				}
				return nil
			}
			if isWheel && btn == tea.MouseWheelDown {
				m.HelpScroll++
				return nil
			}
			if isPress && btn == tea.MouseLeft {
				m.Modal = ModalNone
			}
			return nil
		}
		if isPress && btn == tea.MouseLeft && m.Modal == ModalProperties {
			m.Modal = ModalNone
		}
		return nil
	}

	// Update hover index
	m.HoverIdx = -1
	for i := len(m.HitTargets) - 1; i >= 0; i-- {
		if m.HitTargets[i].Rect.Contains(mx, my) {
			m.HoverIdx = i
			break
		}
	}

	// Panel border resizing (mouse drag)
	if m.Resizing != "" {
		if isMotion {
			switch m.Resizing {
			case "sidebar":
				sw := mx + 1
				if sw < 14 {
					sw = 14
				}
				if sw > 45 {
					sw = 45
				}
				m.SidebarWidth = sw
			case "split":
				sidebarW, _, _, previewW := m.computeBodyWidths()
				remW := m.Width - sidebarW - previewW
				if remW > 0 {
					ratio := float64(mx-sidebarW) / float64(remW)
					if ratio < 0.2 {
						ratio = 0.2
					}
					if ratio > 0.8 {
						ratio = 0.8
					}
					m.SplitRatio = ratio
				}
			case "preview":
				pw := m.Width - mx
				if pw < 18 {
					pw = 18
				}
				if pw > 60 {
					pw = 60
				}
				m.PreviewWidth = pw
			}
			return nil
		}
		if isRelease {
			m.Resizing = ""
			return nil
		}
	}

	// Drag-and-swap file panes (excluding left sidebar)
	if m.PaneDrag.Pending || m.PaneDrag.Active {
		if isMotion {
			m.PaneDrag.MouseX = mx
			m.PaneDrag.MouseY = my
			if m.PaneDrag.Pending {
				dx := mx - m.PaneDrag.StartX
				dy := my - m.PaneDrag.StartY
				if dx < 0 {
					dx = -dx
				}
				if dy < 0 {
					dy = -dy
				}
				if dx+dy >= 2 {
					m.PaneDrag.Active = true
					m.PaneDrag.Pending = false
				}
			}
			if m.PaneDrag.Active {
				m.PaneDrag.TargetPane = -1
				if ht := m.hitTest(mx, my); ht != nil && (ht.Kind == "pane" || ht.Kind == "row" || ht.Kind == "header" || ht.Kind == "breadcrumb" || ht.Kind == "pane_grab" || ht.Kind == "pane_tab") {
					if ht.PaneIdx != m.PaneDrag.SourcePane {
						m.PaneDrag.TargetPane = ht.PaneIdx
					}
				}
			}
			return nil
		}
		if isRelease {
			if m.PaneDrag.Active && m.PaneDrag.TargetPane >= 0 && m.PaneDrag.TargetPane != m.PaneDrag.SourcePane {
				m.swapPanes()
				m.setStatus("Panneaux intervertis", false)
			} else if m.PaneDrag.Pending && m.PaneDrag.HeaderAction != "" {
				switch m.PaneDrag.HeaderAction {
				case "sort_name":
					m.Panes[m.PaneDrag.SourcePane].ToggleSort(fs.SortByName)
				case "sort_size":
					m.Panes[m.PaneDrag.SourcePane].ToggleSort(fs.SortBySize)
				case "sort_date":
					m.Panes[m.PaneDrag.SourcePane].ToggleSort(fs.SortByModTime)
				}
			}
			m.PaneDrag = PaneDragState{TargetPane: -1}
			return nil
		}
	}

	// Mouse wheel scrolling
	if isWheel && (btn == tea.MouseWheelUp || btn == tea.MouseWheelDown) {
		delta := -3
		if btn == tea.MouseWheelDown {
			delta = 3
		}
		t := m.hitTest(mx, my)
		targetPane := m.ActivePane
		if t != nil && (t.Kind == "row" || t.Kind == "pane" || t.Kind == "header" || t.Kind == "breadcrumb") {
			targetPane = t.PaneIdx
		}
		m.Panes[targetPane].ScrollBy(delta)
		return nil
	}

	// Drag-and-drop motion
	if isMotion && (m.Drag.Pending || m.Drag.Active) {
		m.Drag.MouseX = mx
		m.Drag.MouseY = my
		m.Drag.CopyMode = ctrl
		if m.Drag.Pending {
			dx := mx - m.Drag.StartX
			dy := my - m.Drag.StartY
			if dx < 0 {
				dx = -dx
			}
			if dy < 0 {
				dy = -dy
			}
			if dx+dy >= 2 {
				m.Drag.Active = true
				m.Drag.Pending = false
			}
		}
		if m.Drag.Active {
			m.Drag.HoverTarget = m.dropHitTest(mx, my)
		}
		return nil
	}

	// Drag-and-drop release
	if isRelease && (m.Drag.Pending || m.Drag.Active) {
		var cmd tea.Cmd
		if m.Drag.Active {
			m.Drag.CopyMode = ctrl
			cmd = m.finishDragDrop(mx, my)
		}
		m.Drag = DragState{}
		return cmd
	}

	// Right click -> Context menu (pane/row or sidebar favorite/sftp)
	if isPress && btn == tea.MouseRight {
		t := m.hitTest(mx, my)
		if t != nil && t.Kind == "sidebar" && t.Path == fs.RecycleBinPath {
			m.CtxMenu = ContextMenu{
				Open:    true,
				X:       mx,
				Y:       my,
				PaneIdx: m.ActivePane,
				Items: []ContextMenuItem{
					{Label: "Vider la corbeille", Action: "empty_rb", Danger: true},
					{Label: "Ouvrir dans l'Explorateur", Action: "open_rb_explorer"},
				},
				Hover:        0,
				SubParentIdx: -1,
				SubHover:     -1,
			}
			return nil
		}
		if t != nil && t.Kind == "sidebar" && t.Action == "cd_fav" {
			m.openSidebarFavContextMenu(mx, my, t.Path)
			return nil
		}
		if t != nil && t.Kind == "sidebar" && t.Action == "sftp_connect" {
			m.openSidebarSFTPContextMenu(mx, my, t.DropLabel)
			return nil
		}
		if t != nil && (t.Kind == "row" || t.Kind == "pane") {
			m.ActivePane = t.PaneIdx
			p := m.activePane()
			if t.Kind == "row" {
				p.Cursor = t.RowIdx
				p.EnsureVisible()
			}
			m.openContextMenu(mx, my, t.PaneIdx, t.Kind == "row")
		}
		return nil
	}

	// Left click
	if isPress && btn == tea.MouseLeft {
		t := m.hitTest(mx, my)
		if t == nil {
			return nil
		}
		if t.Kind != "term_drawer" {
			m.Term.Focused = false
		}
		switch t.Kind {
		case "term_drawer":
			m.Term.Focused = true
			return nil
		case "resize":
			m.Resizing = t.Action
			return nil

		case "toolbar":
			return m.execAction(t.Action, m.ActivePane)

		case "pane_tab":
			m.selectTab(t.PaneIdx, t.RowIdx)

		case "sidebar":
			if t.Action == "sftp_connect" {
				for _, prof := range fs.LoadSFTPProfiles() {
					if prof.Name == t.DropLabel {
						return m.connectSFTPProfile(prof, "")
					}
				}
			}
			return m.navigatePane(m.ActivePane, t.Path)

		case "breadcrumb":
			m.ActivePane = t.PaneIdx
			return m.navigatePane(t.PaneIdx, t.Path)

		case "header":
			m.ActivePane = t.PaneIdx
			if m.Split {
				m.PaneDrag = PaneDragState{
					Pending:      true,
					StartX:       mx,
					StartY:       my,
					MouseX:       mx,
					MouseY:       my,
					SourcePane:   t.PaneIdx,
					TargetPane:   -1,
					HeaderAction: t.Action,
				}
			} else {
				switch t.Action {
				case "sort_name":
					m.Panes[t.PaneIdx].ToggleSort(fs.SortByName)
				case "sort_size":
					m.Panes[t.PaneIdx].ToggleSort(fs.SortBySize)
				case "sort_date":
					m.Panes[t.PaneIdx].ToggleSort(fs.SortByModTime)
				}
			}

		case "pane_grab":
			m.ActivePane = t.PaneIdx
			if m.Split {
				m.PaneDrag = PaneDragState{
					Pending:    true,
					StartX:     mx,
					StartY:     my,
					MouseX:     mx,
					MouseY:     my,
					SourcePane: t.PaneIdx,
					TargetPane: -1,
				}
			}

		case "pane":
			m.ActivePane = t.PaneIdx

		case "row":
			m.ActivePane = t.PaneIdx
			p := m.Panes[t.PaneIdx]
			if t.RowIdx >= 0 && t.RowIdx < len(p.Filtered) {
				entry := p.Filtered[t.RowIdx]
				if ctrl {
					p.ToggleSelect(t.RowIdx)
					p.Cursor = t.RowIdx
				} else if shift {
					p.SelectRange(t.RowIdx)
					p.Cursor = t.RowIdx
				} else {
					p.Cursor = t.RowIdx
					// Double-click detection
					now := time.Now()
					if m.Clicks.LastPath == entry.Path && now.Sub(m.Clicks.LastTime) < 450*time.Millisecond {
						m.Clicks = ClickTracker{}
						isDir := entry.IsDir
						if !isDir && entry.IsSymlink {
							if prof, rPath, ok := fs.ParseSFTPPath(entry.Path); ok && m.SFTP != nil {
								if d, err := m.SFTP.StatIsDir(prof, rPath); err == nil {
									isDir = d
								}
							}
						}
						if isDir {
							return m.navigatePane(t.PaneIdx, entry.Path)
						} else if fs.IsBrowsableArchive(entry.Path) {
							return m.navigatePane(t.PaneIdx, fs.FormatArchivePath(entry.Path, "/"))
						} else if fs.IsArchivePath(entry.Path) {
							return m.execAction("edit", t.PaneIdx)
						} else if !fs.IsSFTPPath(entry.Path) {
							if err := fs.OpenDefault(entry.Path); err != nil {
								m.setStatus("Erreur ouverture: "+err.Error(), true)
							} else {
								m.setStatus("Ouvert: "+entry.Name, false)
							}
						}
						return nil
					}
					m.Clicks = ClickTracker{
						LastTime: now,
						LastX:    mx,
						LastY:    my,
						LastPath: entry.Path,
					}
				}
				p.EnsureVisible()

				// Prepare potential drag-and-drop
				paths := p.TargetPaths()
				if len(paths) > 0 {
					label := filepath.Base(paths[0])
					if len(paths) > 1 {
						label = fmt.Sprintf("%d éléments", len(paths))
					}
					m.Drag = DragState{
						Pending:    true,
						StartX:     mx,
						StartY:     my,
						MouseX:     mx,
						MouseY:     my,
						SourcePane: t.PaneIdx,
						Paths:      paths,
						Label:      label,
						CopyMode:   ctrl,
					}
				}
			}
		}
	}

	return nil
}

func isDragCopyOnly(paths []string, destDir string) bool {
	if fs.IsSFTPPath(destDir) || fs.IsArchivePath(destDir) {
		return true
	}
	for _, src := range paths {
		if fs.IsSFTPPath(src) || fs.IsArchivePath(src) {
			return true
		}
	}
	return false
}

func (m *Model) finishDragDrop(x, y int) tea.Cmd {
	target := m.dropHitTest(x, y)
	if target == nil || len(m.Drag.Paths) == 0 {
		return nil
	}
	destDir := target.Path
	if !fs.IsSFTPPath(destDir) {
		destDir = filepath.Clean(destDir)
	}
	// Do not drop onto one of the dragged items itself
	for _, src := range m.Drag.Paths {
		if src == destDir || (!fs.IsSFTPPath(src) && !fs.IsSFTPPath(destDir) && filepath.Clean(src) == destDir) {
			m.setStatus("Dépôt ignoré (cible identique à la source)", true)
			return nil
		}
	}

	copyMode := m.Drag.CopyMode || isDragCopyOnly(m.Drag.Paths, destDir)
	verb := "Déplacement"
	if copyMode {
		verb = "Copie"
	}
	return m.startTransferOp(verb, m.Drag.Paths, destDir, copyMode, false)
}

func (m *Model) handleCtxMenuKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if m.CtxMenu.SubOpen {
			m.CtxMenu.SubOpen = false
		} else {
			m.CtxMenu.Open = false
		}
	case "up", "k":
		if m.CtxMenu.SubOpen {
			if m.CtxMenu.SubHover > 0 {
				m.CtxMenu.SubHover--
			}
		} else if m.CtxMenu.Hover > 0 {
			m.CtxMenu.Hover--
		}
	case "down", "j":
		if m.CtxMenu.SubOpen && m.CtxMenu.SubParentIdx >= 0 {
			subs := m.CtxMenu.Items[m.CtxMenu.SubParentIdx].SubItems
			if m.CtxMenu.SubHover < len(subs)-1 {
				m.CtxMenu.SubHover++
			}
		} else if m.CtxMenu.Hover < len(m.CtxMenu.Items)-1 {
			m.CtxMenu.Hover++
		}
	case "right", "l":
		if !m.CtxMenu.SubOpen && m.CtxMenu.Hover >= 0 && m.CtxMenu.Hover < len(m.CtxMenu.Items) {
			item := m.CtxMenu.Items[m.CtxMenu.Hover]
			if !item.Disabled && len(item.SubItems) > 0 {
				m.CtxMenu.SubOpen = true
				m.CtxMenu.SubParentIdx = m.CtxMenu.Hover
				m.CtxMenu.SubHover = 0
			}
		}
	case "left", "h":
		if m.CtxMenu.SubOpen {
			m.CtxMenu.SubOpen = false
		}
	case "enter":
		if m.CtxMenu.SubOpen && m.CtxMenu.SubParentIdx >= 0 {
			subs := m.CtxMenu.Items[m.CtxMenu.SubParentIdx].SubItems
			if m.CtxMenu.SubHover >= 0 && m.CtxMenu.SubHover < len(subs) {
				sub := subs[m.CtxMenu.SubHover]
				m.CtxMenu.Open = false
				m.CtxMenu.SubOpen = false
				if !sub.Disabled {
					m.execActionArg(sub.Action, sub.Arg, m.CtxMenu.PaneIdx)
				}
			}
		} else if m.CtxMenu.Hover >= 0 && m.CtxMenu.Hover < len(m.CtxMenu.Items) {
			item := m.CtxMenu.Items[m.CtxMenu.Hover]
			if !item.Disabled && len(item.SubItems) > 0 {
				m.CtxMenu.SubOpen = true
				m.CtxMenu.SubParentIdx = m.CtxMenu.Hover
				m.CtxMenu.SubHover = 0
				return nil
			}
			m.CtxMenu.Open = false
			if !item.Disabled {
				return m.execActionArg(item.Action, item.Arg, m.CtxMenu.PaneIdx)
			}
		}
	default:
		key := strings.ToLower(msg.String())
		for _, item := range m.CtxMenu.Items {
			if item.Disabled || item.Action == "" || item.Shortcut == "" {
				continue
			}
			sc := strings.ToLower(item.Shortcut)
			if key == sc || (sc == "suppr" && key == "delete") {
				m.CtxMenu.Open = false
				m.CtxMenu.SubOpen = false
				return m.execActionArg(item.Action, item.Arg, m.CtxMenu.PaneIdx)
			}
		}
	}
	return nil
}

func (m *Model) handleCtxMenuMouse(mx, my int, btn tea.MouseButton, isPress, isMotion bool) (tea.Cmd, bool) {
	if isMotion {
		t := m.hitTest(mx, my)
		if t != nil && t.Kind == "ctx_subitem" {
			m.CtxMenu.SubHover = t.RowIdx
		} else if t != nil && t.Kind == "ctx_item" {
			m.CtxMenu.Hover = t.RowIdx
			m.CtxMenu.SubHover = -1
			item := m.CtxMenu.Items[t.RowIdx]
			if !item.Disabled && len(item.SubItems) > 0 {
				m.CtxMenu.SubOpen = true
				m.CtxMenu.SubParentIdx = t.RowIdx
			} else {
				m.CtxMenu.SubOpen = false
			}
		} else {
			m.CtxMenu.Hover = -1
			m.CtxMenu.SubHover = -1
		}
		return nil, true
	}
	if isPress && btn == tea.MouseLeft {
		t := m.hitTest(mx, my)
		if t != nil && t.Kind == "ctx_subitem" && m.CtxMenu.SubParentIdx >= 0 {
			subs := m.CtxMenu.Items[m.CtxMenu.SubParentIdx].SubItems
			if t.RowIdx >= 0 && t.RowIdx < len(subs) {
				sub := subs[t.RowIdx]
				m.CtxMenu.Open = false
				m.CtxMenu.SubOpen = false
				if !sub.Disabled {
					return m.execActionArg(sub.Action, sub.Arg, m.CtxMenu.PaneIdx), true
				}
			}
			return nil, true
		}
		if t != nil && t.Kind == "ctx_item" {
			item := m.CtxMenu.Items[t.RowIdx]
			if !item.Disabled && len(item.SubItems) > 0 {
				m.CtxMenu.SubOpen = true
				m.CtxMenu.SubParentIdx = t.RowIdx
				m.CtxMenu.SubHover = -1
				return nil, true
			}
			m.CtxMenu.Open = false
			m.CtxMenu.SubOpen = false
			if !item.Disabled {
				return m.execActionArg(item.Action, item.Arg, m.CtxMenu.PaneIdx), true
			}
			return nil, true
		}
		m.CtxMenu.Open = false
		m.CtxMenu.SubOpen = false
		return nil, false
	}
	if isPress && btn == tea.MouseRight {
		m.CtxMenu.Open = false
		m.CtxMenu.SubOpen = false
		return nil, false
	}
	return nil, true
}
