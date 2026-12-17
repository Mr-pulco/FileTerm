package ui

import (
	"encoding/json"
	"fileterm/internal/fs"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// Model is the root Bubble Tea model for FileTerm.
type Model struct {
	Width       int
	Height      int
	Panes       [2]*Pane
	TabGroups   [2][]*Pane
	ActiveTabs  [2]int
	ActivePane  int
	Split       bool
	ShowSidebar bool
	ShowPreview bool
	DiffMode    bool
	LeftDiff    map[string]fs.DiffKind
	RightDiff   map[string]fs.DiffKind
	SFTP        *fs.SFTPManager

	SidebarItems   []SidebarItem
	SidebarWidth   int
	SidebarFocused bool
	SidebarCursor  int
	ToolbarFocused bool
	ToolbarCursor  int
	SplitRatio     float64
	PreviewWidth   int
	Resizing       string // "", "sidebar", "split", "preview"

	Clipboard Clipboard
	Drag      DragState
	PaneDrag  PaneDragState
	CtxMenu   ContextMenu
	Clicks    ClickTracker

	Modal            ModalKind
	Input            textinput.Model
	ModalTitle       string
	ModalHint        string
	ModalPaths       []string
	Props            *fs.ItemProperties
	Favorites        []string
	ActiveTheme      Theme
	ThemeEd          ThemeEditorState
	Search           SearchState
	Editor           EditorState
	DiskUsage        DiskUsageState
	Shell            ShellState
	ShellCmdCache    []string
	ShellHistory     []string
	SFTPUI           SFTPUIState
	SFTPPasswords    map[string]string // in-memory session passwords (never persisted)
	BulkRename       BulkRenameState
	FileDiff         FileDiffState
	Progress         ProgressState
	TransferQueue    []QueuedTransfer
	PendingHostKey   *fs.UnknownHostKeyError
	Watcher          *DirWatcher
	HelpScroll       int
	UndoStack        []UndoEntry
	TextSelectMode   bool
	AutoSaveOnFocus  bool
	TerminalHWND     uintptr
	FocusPollActive  bool
	Palette          PaletteState
	Term             TermDrawerState
	GitUI            GitUIState
	SyncUI           SyncUIState
	HashVerifyResult string

	Preview    PreviewState
	PDFCache   map[string]PreviewState
	StatusMsg  string
	StatusErr  bool
	StatusTime time.Time

	HitTargets []HitTarget
	HoverIdx   int // index into HitTargets or -1
}

// NewModel initializes the FileTerm application model.
func NewModel(startDir string) *Model {
	explicitStart := startDir != ""
	if startDir == "" {
		if wd, err := os.Getwd(); err == nil {
			startDir = wd
		} else if home, err := os.UserHomeDir(); err == nil {
			startDir = home
		} else {
			startDir = "."
		}
	}
	absStart, err := filepath.Abs(startDir)
	if err == nil {
		startDir = absStart
	}

	secondDir := startDir
	if home, err := os.UserHomeDir(); err == nil {
		secondDir = home
	}

	ti := textinput.New()
	ti.CharLimit = 512
	ti.SetWidth(50)

	loadedTheme := LoadTheme()
	ApplyTheme(loadedTheme)
	sftpMgr := fs.NewSFTPManager()
	p0 := NewPane(startDir)
	p0.SFTP = sftpMgr
	p1 := NewPane(secondDir)
	p1.SFTP = sftpMgr

	m := &Model{
		Width:         120,
		Height:        36,
		Panes:         [2]*Pane{p0, p1},
		TabGroups:     [2][]*Pane{{p0}, {p1}},
		ActiveTabs:    [2]int{0, 0},
		ActivePane:    0,
		Split:         true,
		ShowSidebar:   true,
		ShowPreview:   false,
		SidebarWidth:  22,
		SplitRatio:    0.5,
		PreviewWidth:  44,
		Input:         ti,
		HoverIdx:      -1,
		ActiveTheme:   loadedTheme,
		Favorites:     loadFavorites(),
		SFTP:          sftpMgr,
		SFTPPasswords: make(map[string]string),
		Watcher:       NewDirWatcher(),
	}

	if !explicitStart {
		if sess := loadSession(); sess != nil {
			if len(sess.TermHistory) > 0 {
				m.Term.History = append([]string(nil), sess.TermHistory...)
				m.Term.HistIdx = len(m.Term.History)
			}
			m.Split = sess.Split
			m.ShowSidebar = sess.ShowSidebar
			m.ShowPreview = sess.ShowPreview
			m.AutoSaveOnFocus = sess.AutoSaveOnFocus
			if sess.SidebarWidth >= 14 && sess.SidebarWidth <= 45 {
				m.SidebarWidth = sess.SidebarWidth
			}
			if sess.SplitRatio >= 0.2 && sess.SplitRatio <= 0.8 {
				m.SplitRatio = sess.SplitRatio
			}
			if sess.PreviewWidth >= 20 && sess.PreviewWidth <= 90 {
				m.PreviewWidth = sess.PreviewWidth
			}
			if sess.ActivePane == 0 || sess.ActivePane == 1 {
				m.ActivePane = sess.ActivePane
			}
			if !m.Split {
				m.ActivePane = 0
			}
			for g := 0; g < 2; g++ {
				var tabs []*Pane
				for _, tp := range sess.TabPaths[g] {
					if isRestorablePath(tp) {
						np := NewPane(tp)
						np.SFTP = sftpMgr
						tabs = append(tabs, np)
					}
				}
				if len(tabs) > 0 {
					m.TabGroups[g] = tabs
					idx := sess.ActiveTabs[g]
					if idx < 0 || idx >= len(tabs) {
						idx = 0
					}
					m.ActiveTabs[g] = idx
					m.Panes[g] = tabs[idx]
				}
			}
		}
	}

	m.buildSidebar()
	m.syncWatcher()
	m.updatePreview()
	m.rebuildLayout()
	return m
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.Watcher.WaitCmd(), m.fetchGitStatusCmd(0), m.fetchGitStatusCmd(1))
}

func (m *Model) syncWatcher() {
	if m.Watcher == nil {
		return
	}
	if m.Split {
		m.Watcher.SetPaths(m.Panes[0].Path, m.Panes[1].Path)
	} else {
		m.Watcher.SetPaths(m.Panes[0].Path)
	}
}

func (m *Model) activePane() *Pane {
	return m.Panes[m.ActivePane]
}

func (m *Model) inactivePane() *Pane {
	if m.ActivePane == 0 {
		return m.Panes[1]
	}
	return m.Panes[0]
}

func (m *Model) setStatus(msg string, isErr bool) {
	m.StatusMsg = msg
	m.StatusErr = isErr
	m.StatusTime = time.Now()
}

func (m *Model) buildSidebar() {
	var items []SidebarItem
	items = append(items, SidebarItem{Label: "ACCÈS RAPIDE", IsHeader: true})
	for _, ql := range fs.GetQuickLinks() {
		items = append(items, SidebarItem{
			Label: ql.Label,
			Icon:  ql.Icon,
			Path:  ql.Path,
		})
	}
	items = append(items, SidebarItem{Label: "LECTEURS", IsHeader: true})
	for _, drv := range fs.GetDrives() {
		items = append(items, SidebarItem{
			Label:   drv,
			Icon:    "◉",
			Path:    drv,
			IsDrive: true,
		})
	}
	if len(m.Favorites) > 0 {
		items = append(items, SidebarItem{Label: "FAVORIS", IsHeader: true})
		for _, fav := range m.Favorites {
			items = append(items, SidebarItem{
				Label: filepath.Base(fav),
				Icon:  "★",
				Path:  fav,
				IsFav: true,
			})
		}
	}
	if profs := fs.LoadSFTPProfiles(); len(profs) > 0 {
		items = append(items, SidebarItem{Label: "SFTP / SSH", IsHeader: true})
		for _, prof := range profs {
			start := prof.StartDir
			if start == "" {
				start = "/"
			}
			items = append(items, SidebarItem{
				Label:  prof.Name,
				Icon:   "⇄",
				Path:   fs.FormatSFTPPath(prof.Name, start),
				IsSFTP: true,
			})
		}
	}
	m.SidebarItems = items
	m.clampSidebarCursor(1)
}

func (m *Model) clampSidebarCursor(dir int) {
	if len(m.SidebarItems) == 0 {
		m.SidebarCursor = 0
		return
	}
	if m.SidebarCursor < 0 {
		m.SidebarCursor = 0
	}
	if m.SidebarCursor >= len(m.SidebarItems) {
		m.SidebarCursor = len(m.SidebarItems) - 1
	}
	if !m.SidebarItems[m.SidebarCursor].IsHeader {
		return
	}
	if dir == 0 {
		dir = 1
	}
	for step := 0; step < len(m.SidebarItems); step++ {
		next := m.SidebarCursor + dir
		if next < 0 || next >= len(m.SidebarItems) {
			break
		}
		m.SidebarCursor = next
		if !m.SidebarItems[m.SidebarCursor].IsHeader {
			return
		}
	}
	// Fallback: find any non-header item
	for i, it := range m.SidebarItems {
		if !it.IsHeader {
			m.SidebarCursor = i
			return
		}
	}
}

func (m *Model) isFavorite(path string) bool {
	clean := filepath.Clean(path)
	for _, f := range m.Favorites {
		if filepath.Clean(f) == clean {
			return true
		}
	}
	return false
}

func favoritesConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fileterm", "favorites.json"), nil
}

func loadFavorites() []string {
	p, err := favoritesConfigPath()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var favs []string
	if err := json.Unmarshal(data, &favs); err != nil {
		return nil
	}
	return favs
}

func saveFavorites(favs []string) {
	p, err := favoritesConfigPath()
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if data, err := json.MarshalIndent(favs, "", "  "); err == nil {
		_ = os.WriteFile(p, data, 0o644)
	}
}

func (m Model) computeTermHeight(toolbarH int) int {
	if !m.Term.Open {
		return 0
	}
	termH := m.Term.Height
	if termH <= 0 {
		termH = 10
	}
	if maxH := m.Height - toolbarH - 8; termH > maxH {
		termH = maxH
	}
	if termH < 5 {
		termH = 5
	}
	return termH
}

func (m Model) computePreviewViewport() (availW, availH, pixW, pixH int) {
	_, toolbarH := m.renderToolbar()
	termH := m.computeTermHeight(toolbarH)
	bodyH := m.Height - toolbarH - 1 - termH
	if bodyH < 8 {
		bodyH = 8
	}
	_, _, _, previewW := m.computeBodyWidths()
	availW = previewW - 3
	if availW < 10 {
		availW = m.PreviewWidth - 3
	}
	availH = bodyH - 7
	if availH < 4 {
		availH = 4
	}
	pixW = availW * 8
	pixH = availH * 16
	if pixW < 40 {
		pixW = 40
	}
	if pixH < 40 {
		pixH = 40
	}
	return
}

// computeBodyWidths computes exact column widths for Sidebar, Pane 0, Pane 1, and Preview.
func (m Model) computeBodyWidths() (sidebarW, pane0W, pane1W, previewW int) {
	remW := m.Width

	if m.ShowSidebar && remW > 45 {
		sw := m.SidebarWidth
		if sw < 14 {
			sw = 14
		}
		if sw > 45 {
			sw = 45
		}
		if remW-sw < 35 {
			sw = remW - 35
		}
		sidebarW = sw
		remW -= sw
	}

	if m.ShowPreview && remW > 55 {
		pw := m.PreviewWidth
		if pw < 18 {
			pw = 18
		}
		if pw > 90 {
			pw = 90
		}
		if remW-pw < 35 {
			pw = remW - 35
		}
		previewW = pw
		remW -= pw
	}

	if m.Split && remW >= 40 {
		ratio := m.SplitRatio
		if ratio < 0.2 {
			ratio = 0.2
		}
		if ratio > 0.8 {
			ratio = 0.8
		}
		pane0W = int(float64(remW) * ratio)
		if pane0W < 18 {
			pane0W = 18
		}
		if remW-pane0W < 18 {
			pane0W = remW - 18
		}
		pane1W = remW - pane0W
	} else {
		pane0W = remW
	}
	return
}

func (m *Model) refreshAll() {
	m.Panes[0].Refresh()
	if m.Split {
		m.Panes[1].Refresh()
	}
	m.syncWatcher()
	if m.DiffMode && m.Split {
		m.LeftDiff, m.RightDiff = fs.CompareEntries(m.Panes[0].Filtered, m.Panes[1].Filtered)
	} else {
		m.LeftDiff = nil
		m.RightDiff = nil
	}
	m.updatePreview()
}

func (m *Model) newTab() {
	idx := m.ActivePane
	cur := m.Panes[idx]
	np := NewPane(cur.Path)
	np.SFTP = m.SFTP
	np.ShowHidden = cur.ShowHidden
	np.SortBy = cur.SortBy
	np.SortAsc = cur.SortAsc
	np.Refresh()
	np.GitBranch = cur.GitBranch
	np.GitStatus = cur.GitStatus
	m.TabGroups[idx] = append(m.TabGroups[idx], np)
	m.ActiveTabs[idx] = len(m.TabGroups[idx]) - 1
	m.Panes[idx] = np
	m.setStatus("Nouvel onglet ouvert", false)
}

func (m *Model) closeTab() {
	idx := m.ActivePane
	if len(m.TabGroups[idx]) <= 1 {
		return
	}
	t := m.ActiveTabs[idx]
	m.TabGroups[idx] = append(m.TabGroups[idx][:t], m.TabGroups[idx][t+1:]...)
	if m.ActiveTabs[idx] >= len(m.TabGroups[idx]) {
		m.ActiveTabs[idx] = len(m.TabGroups[idx]) - 1
	}
	m.Panes[idx] = m.TabGroups[idx][m.ActiveTabs[idx]]
}

func (m *Model) selectTab(paneIdx, tabIdx int) {
	if paneIdx < 0 || paneIdx > 1 || tabIdx < 0 || tabIdx >= len(m.TabGroups[paneIdx]) {
		return
	}
	m.ActivePane = paneIdx
	m.ActiveTabs[paneIdx] = tabIdx
	m.Panes[paneIdx] = m.TabGroups[paneIdx][tabIdx]
}

func (m *Model) swapPanes() {
	if !m.Split {
		return
	}
	m.TabGroups[0], m.TabGroups[1] = m.TabGroups[1], m.TabGroups[0]
	m.ActiveTabs[0], m.ActiveTabs[1] = m.ActiveTabs[1], m.ActiveTabs[0]
	m.Panes[0], m.Panes[1] = m.Panes[1], m.Panes[0]
	m.LeftDiff, m.RightDiff = m.RightDiff, m.LeftDiff
	if m.ActivePane == 0 {
		m.ActivePane = 1
	} else {
		m.ActivePane = 0
	}
}

func (m *Model) updatePreview() tea.Cmd {
	if !m.ShowPreview {
		if m.Preview.SixelDrawn {
			m.Preview.SixelDrawn = false
			m.Preview.SixelData = ""
			m.Preview.SixelSeq++
			return tea.ClearScreen
		}
		return nil
	}
	cur := m.activePane().CurrentEntry()
	if cur == nil {
		wasDrawn := m.Preview.SixelDrawn
		seq := m.Preview.SixelSeq + 1
		m.Preview = PreviewState{SixelSeq: seq}
		if wasDrawn {
			return tea.ClearScreen
		}
		return nil
	}
	if m.Preview.Path == cur.Path && m.Preview.Entry != nil &&
		m.Preview.Entry.Size == cur.Size &&
		m.Preview.Entry.ModTime.Equal(cur.ModTime) &&
		m.Preview.Entry.IsDir == cur.IsDir {
		return nil
	}
	wasDrawn := m.Preview.SixelDrawn
	nextSeq := m.Preview.SixelSeq + 1
	m.Preview = PreviewState{
		Path:     cur.Path,
		Entry:    cur,
		IsDir:    cur.IsDir,
		SixelSeq: nextSeq,
	}
	clearIfNeeded := func(c tea.Cmd) tea.Cmd {
		if wasDrawn {
			if c != nil {
				return tea.Batch(tea.ClearScreen, c)
			}
			return tea.ClearScreen
		}
		return c
	}
	if fs.IsSFTPPath(cur.Path) {
		m.Preview.Lines = []string{"[Élément SFTP distant]", "Appuyez sur Entrée pour ouvrir", "ou Copiez/Glissez vers un panneau local."}
		return clearIfNeeded(nil)
	}
	if cur.Path == fs.RecycleBinPath {
		m.Preview.Lines = []string{"[Corbeille Windows]", "Appuyez sur Entrée pour ouvrir."}
		return clearIfNeeded(nil)
	}
	if archPath, innerPath, ok := fs.ParseArchivePath(cur.Path); ok {
		if cur.IsDir {
			sub, err := fs.ReadArchiveDir(archPath, innerPath, m.activePane().ShowHidden, fs.SortByName, true)
			if err != nil {
				m.Preview.Err = err.Error()
				return clearIfNeeded(nil)
			}
			var lines []string
			for i, e := range sub {
				if i >= 60 {
					lines = append(lines, "…")
					break
				}
				lines = append(lines, e.Icon()+" "+e.Name)
			}
			m.Preview.Lines = lines
			return clearIfNeeded(nil)
		}
		raw, err := fs.ReadArchiveFile(archPath, innerPath, 16384)
		if err != nil {
			m.Preview.Err = err.Error()
			return clearIfNeeded(nil)
		}
		if strings.ToLower(cur.Ext) == ".json" {
			if jLines, ok := formatJSONPreview(raw); ok {
				m.Preview.Lines = jLines
				m.Preview.IsRawANSI = true
				return clearIfNeeded(nil)
			}
		}
		if strings.ToLower(cur.Ext) == ".csv" || strings.ToLower(cur.Ext) == ".tsv" {
			sep := ','
			if strings.ToLower(cur.Ext) == ".tsv" {
				sep = '\t'
			}
			if cLines, ok := formatCSVPreview(raw, sep); ok {
				m.Preview.Lines = cLines
				return clearIfNeeded(nil)
			}
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		lines := strings.Split(text, "\n")
		if isCodePreviewExt(cur.Ext) {
			m.Preview.Lines = formatCodePreview(lines, strings.ToLower(cur.Ext), m.PreviewWidth-2)
			m.Preview.IsRawANSI = true
		} else {
			m.Preview.Lines = lines
		}
		return clearIfNeeded(nil)
	}
	if cur.IsDir {
		var sub []fs.Entry
		var err error
		if prof, rPath, ok := fs.ParseSFTPPath(cur.Path); ok && m.SFTP != nil {
			sub, err = m.SFTP.ReadDir(prof, rPath, m.activePane().ShowHidden, fs.SortByName, true)
		} else {
			sub, err = fs.ReadDir(cur.Path, m.activePane().ShowHidden, fs.SortByName, true)
		}
		if err != nil {
			m.Preview.Err = err.Error()
			return clearIfNeeded(nil)
		}
		lines := make([]string, 0, len(sub))
		for i, e := range sub {
			if i >= 60 {
				lines = append(lines, "…")
				break
			}
			lines = append(lines, e.Icon()+" "+e.Name)
		}
		m.Preview.Lines = lines
		return clearIfNeeded(nil)
	}
	if !fs.IsSFTPPath(cur.Path) && fs.IsArchiveExt(cur.Ext) {
		lines, err := fs.ListArchive(cur.Path, 80)
		if err == nil {
			m.Preview.Lines = append([]string{"[Contenu de l'archive]"}, lines...)
			return clearIfNeeded(nil)
		}
	}
	availW, availH, pixW, pixH := m.computePreviewViewport()
	useSixel := supportsSixel()

	if isImageExt(cur.Ext) {
		if useSixel {
			if m.PDFCache != nil {
				if cached, ok := m.PDFCache[cur.Path]; ok && cached.SixelData != "" {
					m.Preview.Lines = cached.Lines
					m.Preview.SixelData = cached.SixelData
					m.Preview.SixelSeq++
					seq := m.Preview.SixelSeq
					return clearIfNeeded(scheduleSixelDraw(seq))
				}
			}
			m.Preview.Lines = []string{"⏳ Chargement aperçu HD..."}
			p := cur.Path
			return clearIfNeeded(func() tea.Msg {
				sixel, sw, sh, err := encodeImageSixel(p, pixW, pixH)
				if err != nil {
					lines, ok := formatImagePreview(p, availW, availH)
					return pdfPreviewMsg{Path: p, Lines: lines, IsRawANSI: true, Ok: ok}
				}
				hdr := fmt.Sprintf("Image %dx%d", sw, sh)
				if ex, exErr := fs.ExtractEXIF(p); exErr == nil {
					if sum := ex.Summary(); sum != "" {
						hdr += " · " + sum
					}
				}
				return pdfPreviewMsg{Path: p, Lines: []string{hdr}, SixelData: sixel, Ok: true}
			})
		}
		if imgLines, ok := formatImagePreview(cur.Path, availW, availH); ok {
			m.Preview.Lines = imgLines
			m.Preview.IsRawANSI = true
			return clearIfNeeded(nil)
		}
	}
	lowerExt := strings.ToLower(cur.Ext)
	if lowerExt == ".pdf" {
		return m.loadPDFPreviewPage(cur.Path, 0, wasDrawn)
	}
	renderRTLIfSixel := func(hdr string, textLines []string) (tea.Cmd, bool) {
		if !useSixel {
			return nil, false
		}
		hasRtl := false
		for _, ln := range textLines {
			if hasRTL(ln) {
				hasRtl = true
				break
			}
		}
		if !hasRtl {
			return nil, false
		}
		if m.PDFCache != nil {
			if cached, ok := m.PDFCache[cur.Path]; ok && cached.SixelData != "" {
				m.Preview.Lines = cached.Lines
				m.Preview.SixelData = cached.SixelData
				m.Preview.SixelSeq++
				return clearIfNeeded(scheduleSixelDraw(m.Preview.SixelSeq)), true
			}
		}
		m.Preview.Lines = []string{"⏳ Rendu aperçu Arabe/Farsi..."}
		p := cur.Path
		bgHex := m.ActiveTheme.Bg
		fgHex := m.ActiveTheme.Text
		cpLines := append([]string(nil), textLines...)
		return clearIfNeeded(func() tea.Msg {
			var outLines []string
			if hdr != "" {
				outLines = []string{hdr}
			}
			tmpFile, err := os.CreateTemp("", "fileterm-rtl-*.png")
			if err == nil {
				tmpPNG := tmpFile.Name()
				tmpFile.Close()
				defer os.Remove(tmpPNG)
				if rerr := fs.RenderRTLTextPNG(cpLines, tmpPNG, pixW, pixH, bgHex, fgHex); rerr == nil {
					if sixel, _, _, serr := encodeImageSixel(tmpPNG, pixW, pixH); serr == nil {
						return pdfPreviewMsg{Path: p, Lines: outLines, SixelData: sixel, Ok: true}
					}
				}
			}
			return pdfPreviewMsg{Path: p, Lines: cpLines, Ok: true}
		}), true
	}

	if lowerExt == ".docx" {
		if docLines, ok := formatDocxPreview(cur.Path); ok {
			if cmd, handled := renderRTLIfSixel("Document Word (.docx)", docLines[2:]); handled {
				return cmd
			}
			m.Preview.Lines = docLines
			return clearIfNeeded(nil)
		}
	}
	if lowerExt == ".doc" {
		if docLines, ok := formatDocPreview(cur.Path); ok {
			if cmd, handled := renderRTLIfSixel("Document Word (.doc)", docLines[2:]); handled {
				return cmd
			}
			m.Preview.Lines = docLines
			return clearIfNeeded(nil)
		}
	}
	if lowerExt == ".xlsx" {
		if xlLines, ok := formatXLSXPreview(cur.Path); ok {
			m.Preview.Lines = xlLines
			return clearIfNeeded(nil)
		}
	}
	if fs.IsEXIFExt(lowerExt) && !isImageExt(lowerExt) {
		if ex, err := fs.ExtractEXIF(cur.Path); err == nil {
			m.Preview.Lines = append([]string{"Métadonnées EXIF / RAW", strings.Repeat("─", 24)}, ex.FormatLines()...)
			return clearIfNeeded(nil)
		}
	}
	if lowerExt == ".json" || lowerExt == ".csv" || lowerExt == ".tsv" {
		if raw, err := os.ReadFile(cur.Path); err == nil && len(raw) <= 256*1024 {
			if lowerExt == ".json" {
				if jLines, ok := formatJSONPreview(raw); ok {
					m.Preview.Lines = jLines
					m.Preview.IsRawANSI = true
					return clearIfNeeded(nil)
				}
			} else {
				sep := ','
				if lowerExt == ".tsv" {
					sep = '\t'
				}
				if cLines, ok := formatCSVPreview(raw, sep); ok {
					m.Preview.Lines = cLines
					return clearIfNeeded(nil)
				}
			}
		}
	}
	var lines []string
	var isBin bool
	var err error
	if prof, rPath, ok := fs.ParseSFTPPath(cur.Path); ok && m.SFTP != nil {
		lines, isBin, err = m.SFTP.ReadPreview(prof, rPath, 8192)
	} else {
		lines, isBin, err = fs.ReadPreview(cur.Path, 8192)
	}
	if err != nil {
		m.Preview.Err = err.Error()
		return clearIfNeeded(nil)
	}
	m.Preview.IsBinary = isBin
	if isBin && !fs.IsSFTPPath(cur.Path) && !fs.IsArchivePath(cur.Path) {
		var hexLines []string
		var total int64
		var ok bool
		if m.Preview.BinStringsMode {
			hexLines, total, ok = formatStringsPreview(cur.Path, m.Preview.HexOffset, 4096)
		} else {
			hexLines, total, ok = formatHexPreview(cur.Path, m.Preview.HexOffset, 512)
		}
		if ok {
			m.Preview.Lines = hexLines
			m.Preview.HexTotal = total
			return clearIfNeeded(nil)
		}
	}
	if !isBin {
		if cmd, handled := renderRTLIfSixel("", lines); handled {
			return cmd
		}
	}
	if !isBin && isCodePreviewExt(cur.Ext) {
		m.Preview.Lines = formatCodePreview(lines, strings.ToLower(cur.Ext), m.PreviewWidth-2)
		m.Preview.IsRawANSI = true
	} else {
		m.Preview.Lines = lines
	}
	return clearIfNeeded(nil)
}

type pdfPreviewMsg struct {
	Path      string
	Page      int
	Pages     int
	Lines     []string
	IsRawANSI bool
	SixelData string
	Ok        bool
}

func (m *Model) loadPDFPreviewPage(p string, pageIdx int, wasDrawn bool) tea.Cmd {
	if pageIdx < 0 {
		pageIdx = 0
	}
	m.Preview.PDFPage = pageIdx
	cacheKey := fmt.Sprintf("%s#p%d", p, pageIdx)
	if m.PDFCache != nil {
		if cached, ok := m.PDFCache[cacheKey]; ok {
			m.Preview.Lines = cached.Lines
			m.Preview.IsRawANSI = cached.IsRawANSI
			m.Preview.SixelData = cached.SixelData
			m.Preview.PDFPages = cached.PDFPages
			if cached.SixelData != "" {
				m.Preview.SixelSeq++
				c := scheduleSixelDraw(m.Preview.SixelSeq)
				if wasDrawn {
					return tea.Batch(tea.ClearScreen, c)
				}
				return c
			}
			if wasDrawn {
				return tea.ClearScreen
			}
			return nil
		}
	}
	availW, availH, pixW, pixH := m.computePreviewViewport()
	useSixel := supportsSixel()
	m.Preview.Lines = []string{fmt.Sprintf("⏳ Rendu PDF p.%d...", pageIdx+1)}
	m.Preview.SixelData = ""
	cmd := func() tea.Msg {
		if useSixel {
			tmpFile, err := os.CreateTemp("", "fileterm-pdf-*.png")
			if err == nil {
				tmpPNG := tmpFile.Name()
				tmpFile.Close()
				defer os.Remove(tmpPNG)
				if pages, rerr := fs.RenderPDFPageIndex(p, pageIdx, tmpPNG); rerr == nil {
					if sixel, _, _, serr := encodeImageSixel(tmpPNG, pixW, pixH); serr == nil {
						hdr := fmt.Sprintf("PDF · p.%d", pageIdx+1)
						if pages > 0 {
							hdr = fmt.Sprintf("PDF · p.%d/%d  [Alt+PgUp/Dn]", pageIdx+1, pages)
						}
						return pdfPreviewMsg{Path: p, Page: pageIdx, Pages: pages, Lines: []string{hdr}, SixelData: sixel, Ok: true}
					}
				}
			}
		}
		lines, isRaw, ok := formatPDFPagePreview(p, pageIdx, availW, availH)
		return pdfPreviewMsg{Path: p, Page: pageIdx, Lines: lines, IsRawANSI: isRaw, Ok: ok}
	}
	if wasDrawn {
		return tea.Batch(tea.ClearScreen, cmd)
	}
	return cmd
}

type sixelDrawMsg struct {
	Seq int
}

func scheduleSixelDraw(seq int) tea.Cmd {
	return tea.Tick(25*time.Millisecond, func(time.Time) tea.Msg {
		return sixelDrawMsg{Seq: seq}
	})
}

type toolbarBtnDef struct {
	label  string
	action string
	active bool
	rect   Rect
}

func (m Model) toolbarItems() []toolbarBtnDef {
	return []toolbarBtnDef{
		{label: " ← ", action: "back"},
		{label: " → ", action: "forward"},
		{label: " ↑ ", action: "up"},
		{label: " ↻ ", action: "refresh"},
		{label: " ◫ Split ", action: "toggle_split", active: m.Split},
		{label: " ≗ Diff ", action: "toggle_diff", active: m.DiffMode},
		{label: " ◧ Barre ", action: "toggle_sidebar", active: m.ShowSidebar},
		{label: " ◉ Aperçu ", action: "toggle_preview", active: m.ShowPreview},
		{label: " ¶ Texte ", action: "toggle_text_select", active: m.TextSelectMode},
		{label: " >_ Term ", action: "toggle_term", active: m.Term.Open},
		{label: " .* Cachés ", action: "toggle_hidden", active: m.activePane().ShowHidden},
		{label: " ⌕ Chercher ", action: "search"},
		{label: " ◔ Disque ", action: "diskusage"},
		{label: " ⇄ SFTP ", action: "sftp"},
		{label: " ⎇ Git Init ", action: "git_init"},
		{label: " +Dossier ", action: "mkdir"},
		{label: " +Fichier ", action: "newfile"},
		{label: " ✎ Éditer ", action: "edit"},
		{label: " ▶ Exécuter ", action: "run"},
		{label: " Copier ", action: "copy"},
		{label: " Couper ", action: "cut"},
		{label: " Coller ", action: "paste", active: m.Clipboard.Op != ClipNone},
		{label: " Suppr ", action: "delete"},
		{label: " ◐ Thème ", action: "theme"},
		{label: " ? Aide ", action: "help"},
	}
}

// computeToolbarRows wraps toolbar buttons across as many rows as needed for width.
// Returns positioned buttons (per row) and total toolbar height.
func (m Model) computeToolbarRows(width int) ([][]toolbarBtnDef, int) {
	items := m.toolbarItems()
	if width < 10 {
		return nil, 1
	}
	var rows [][]toolbarBtnDef
	var curRow []toolbarBtnDef
	tx := 1
	rowIdx := 1 // row 0 is top padding

	for _, b := range items {
		w := runeWidth(b.label)
		if tx > 1 && tx+w >= width {
			rows = append(rows, curRow)
			curRow = nil
			rowIdx += 2 // 1 blank spacer line between wrapped toolbar rows
			tx = 1
		}
		b.rect = Rect{X: tx, Y: rowIdx, W: w, H: 1}
		curRow = append(curRow, b)
		tx += w + 1
	}
	if len(curRow) > 0 {
		rows = append(rows, curRow)
	}
	if len(rows) == 0 {
		return nil, 1
	}
	return rows, len(rows)*2 + 1
}

// rebuildLayout calculates exact screen Rects for every clickable/droppable element
// and updates each Pane's ListHeight so scrolling and hit-testing match View() 1:1.
func (m *Model) rebuildLayout() {
	m.HitTargets = m.HitTargets[:0]
	if m.Width < 20 || m.Height < 10 {
		return
	}

	// 1. Responsive Toolbar (1 or more rows)
	tbRows, toolbarH := m.computeToolbarRows(m.Width)
	for _, row := range tbRows {
		for _, b := range row {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   b.rect,
				Kind:   "toolbar",
				Action: b.action,
			})
		}
	}

	bodyY := toolbarH
	termH := m.computeTermHeight(toolbarH)
	bodyH := m.Height - toolbarH - 1 - termH
	if bodyH < 5 {
		bodyH = 5
	}

	// 2. Horizontal split of body: [Sidebar] [Pane 0] [Pane 1] [Preview]
	sidebarW, pane0W, pane1W, previewW := m.computeBodyWidths()
	curX := 0

	if sidebarW > 0 {
		innerX := curX + 1
		innerY := bodyY + 1
		innerW := sidebarW - 2
		innerH := bodyH - 2
		for i, item := range m.SidebarItems {
			if i >= innerH {
				break
			}
			if item.IsHeader {
				continue
			}
			action := "cd"
			if item.IsFav {
				action = "cd_fav"
			} else if item.IsSFTP {
				action = "sftp_connect"
			}
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:      Rect{X: innerX, Y: innerY + i, W: innerW, H: 1},
				Kind:      "sidebar",
				Action:    action,
				Path:      item.Path,
				CanDrop:   true,
				DropLabel: item.Label,
			})
		}
		curX += sidebarW
	}

	paneWidths := []int{pane0W}
	if pane1W > 0 {
		paneWidths = append(paneWidths, pane1W)
	}

	for pIdx, pw := range paneWidths {
		pane := m.Panes[pIdx]
		innerX := curX + 1
		innerY := bodyY + 1
		innerW := pw - 2
		innerH := bodyH - 2
		if innerH < 3 {
			innerH = 3
		}

		// Inside each pane:
		// Optional Tab bar (1 line if > 1 tab)
		// Breadcrumb / Path bar
		// Column headers (Nom | Taille | Date)
		// File rows
		tabBarH := 0
		if len(m.TabGroups[pIdx]) > 1 {
			tabBarH = 1
		}
		listH := innerH - 2 - tabBarH
		if listH < 1 {
			listH = 1
		}
		pane.ListHeight = listH
		pane.EnsureVisible()

		// Whole pane as fallback drop target & focus target (registered first so rows/headers/breadcrumbs sit on top)
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect:      Rect{X: curX, Y: bodyY, W: pw, H: bodyH},
			Kind:      "pane",
			PaneIdx:   pIdx,
			Path:      pane.Path,
			CanDrop:   true,
			DropLabel: filepath.Base(pane.Path),
		})

		// Top border grab handle to drag-and-swap panes
		if len(paneWidths) == 2 {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:    Rect{X: curX + 1, Y: bodyY, W: pw - 2, H: 1},
				Kind:    "pane_grab",
				PaneIdx: pIdx,
			})
		}

		if tabBarH > 0 {
			tx := innerX
			for ti, tp := range m.TabGroups[pIdx] {
				name := filepath.Base(tp.Path)
				if fs.IsSFTPPath(tp.Path) {
					name = strings.TrimPrefix(tp.Path, "sftp://")
				}
				if runeWidth(name) > 14 {
					name = string([]rune(name)[:13]) + "…"
				}
				lbl := " " + name + " "
				tw := runeWidth(lbl)
				if tx+tw > innerX+innerW {
					break
				}
				m.HitTargets = append(m.HitTargets, HitTarget{
					Rect:    Rect{X: tx, Y: innerY, W: tw, H: 1},
					Kind:    "pane_tab",
					PaneIdx: pIdx,
					RowIdx:  ti,
				})
				tx += tw + 1
			}
		}

		// Breadcrumb segments
		m.registerBreadcrumbTargets(pIdx, innerX, innerY+tabBarH, innerW)

		// Column header click targets (sort)
		headerY := innerY + tabBarH + 1
		sizeW := 11
		dateW := 15
		if innerW < 44 {
			dateW = 0
		}
		if innerW < 28 {
			sizeW = 0
		}
		nameW := innerW - sizeW - dateW
		if nameW < 8 {
			nameW = innerW
			sizeW = 0
			dateW = 0
		}
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect:    Rect{X: innerX, Y: headerY, W: nameW, H: 1},
			Kind:    "header",
			Action:  "sort_name",
			PaneIdx: pIdx,
		})
		if sizeW > 0 {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:    Rect{X: innerX + nameW, Y: headerY, W: sizeW, H: 1},
				Kind:    "header",
				Action:  "sort_size",
				PaneIdx: pIdx,
			})
		}
		if dateW > 0 {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:    Rect{X: innerX + nameW + sizeW, Y: headerY, W: dateW, H: 1},
				Kind:    "header",
				Action:  "sort_date",
				PaneIdx: pIdx,
			})
		}

		// File rows
		listY := innerY + tabBarH + 2
		for r := 0; r < listH; r++ {
			entryIdx := pane.Scroll + r
			if entryIdx >= len(pane.Filtered) {
				break
			}
			entry := pane.Filtered[entryIdx]
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:      Rect{X: innerX, Y: listY + r, W: innerW, H: 1},
				Kind:      "row",
				PaneIdx:   pIdx,
				RowIdx:    entryIdx,
				Path:      entry.Path,
				CanDrop:   entry.IsDir,
				DropLabel: entry.Name,
			})
		}

		curX += pw
	}

	// Register vertical border resize handles (2 cells wide on each divider)
	if sidebarW > 0 {
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect:   Rect{X: sidebarW - 1, Y: bodyY, W: 2, H: bodyH},
			Kind:   "resize",
			Action: "sidebar",
		})
	}
	if pane1W > 0 {
		splitX := sidebarW + pane0W
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect:   Rect{X: splitX - 1, Y: bodyY, W: 2, H: bodyH},
			Kind:   "resize",
			Action: "split",
		})
	}
	if previewW > 0 {
		prevX := sidebarW + pane0W + pane1W
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect:   Rect{X: prevX - 1, Y: bodyY, W: 2, H: bodyH},
			Kind:   "resize",
			Action: "preview",
		})
	}

	// Theme configurator modal hit targets
	if m.Modal == ModalTheme {
		presets := BuiltinThemes()
		slots := ThemeSlots()
		bw := 74
		bh := 22
		if bw > m.Width-2 {
			bw = m.Width - 2
		}
		if bh > m.Height-2 {
			bh = m.Height - 2
		}
		bx := (m.Width - bw) / 2
		by := (m.Height - bh) / 2
		if bx < 0 {
			bx = 0
		}
		if by < 0 {
			by = 0
		}
		// Inner origin: +1 border, +2 left padding, +1 top padding, +2 title/separator
		ix := bx + 3
		iy := by + 4
		leftW := 28
		rightX := ix + leftW + 2
		rightW := bw - 6 - leftW - 2

		for i := range presets {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   Rect{X: ix, Y: iy + i, W: leftW, H: 1},
				Kind:   "theme_preset",
				RowIdx: i,
			})
		}
		for i := range slots {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   Rect{X: rightX, Y: iy + i, W: rightW, H: 1},
				Kind:   "theme_slot",
				RowIdx: i,
			})
		}
		btnY := by + bh - 3
		m.HitTargets = append(m.HitTargets,
			HitTarget{Rect: Rect{X: ix, Y: btnY, W: 15, H: 1}, Kind: "theme_btn", Action: "save"},
			HitTarget{Rect: Rect{X: ix + 17, Y: btnY, W: 17, H: 1}, Kind: "theme_btn", Action: "reset"},
			HitTarget{Rect: Rect{X: ix + 36, Y: btnY, W: 11, H: 1}, Kind: "theme_btn", Action: "cancel"},
		)
	}

	// Search modal hit targets
	if m.Modal == ModalSearch {
		bw := 84
		bh := 26
		if bw > m.Width-2 {
			bw = m.Width - 2
		}
		if bh > m.Height-2 {
			bh = m.Height - 2
		}
		bx := (m.Width - bw) / 2
		by := (m.Height - bh) / 2
		if bx < 0 {
			bx = 0
		}
		if by < 0 {
			by = 0
		}
		innerW := bw - 6
		ix := bx + 3
		// Mode toggle button on title line (by + 2)
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect:   Rect{X: ix + innerW - 20, Y: by + 2, W: 20, H: 1},
			Kind:   "search_mode",
			Action: "toggle_mode",
		})
		// Results list starts at by + 6
		listY := by + 6
		listH := bh - 9
		if listH < 3 {
			listH = 3
		}
		for r := 0; r < listH; r++ {
			idx := m.Search.Scroll + r
			if idx >= len(m.Search.Results) {
				break
			}
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   Rect{X: ix, Y: listY + r, W: innerW, H: 1},
				Kind:   "search_row",
				RowIdx: idx,
			})
		}
	}

	// Text editor modal hit targets
	if m.Modal == ModalEditor {
		bw := m.Width - 4
		bh := m.Height - 2
		if bw < 30 {
			bw = m.Width
		}
		if bh < 12 {
			bh = m.Height
		}
		bx := (m.Width - bw) / 2
		by := (m.Height - bh) / 2
		innerW := bw - 6
		ix := bx + 3
		tabH := 0
		if len(m.Editor.Tabs) > 0 {
			tabH = 2
		}
		areaH := bh - 7 - tabH
		if areaH < 4 {
			areaH = 4
		}
		// Header buttons on line by + 2
		codeW := m.editorCodeWidth()
		expW := m.editorExplorerWidth()
		bodyX := ix
		if expW > 0 {
			bodyX += expW + 1
		}
		bodyY := by + 4 + tabH
		m.HitTargets = append(m.HitTargets,
			HitTarget{Rect: Rect{X: ix + innerW - 100, Y: by + 2, W: 6, H: 1}, Kind: "editor_btn", Action: "eol"},
			HitTarget{Rect: Rect{X: ix + innerW - 92, Y: by + 2, W: 13, H: 1}, Kind: "editor_btn", Action: "encoding"},
			HitTarget{Rect: Rect{X: ix + innerW - 77, Y: by + 2, W: 15, H: 1}, Kind: "editor_btn", Action: "files"},
			HitTarget{Rect: Rect{X: ix + innerW - 60, Y: by + 2, W: 10, H: 1}, Kind: "editor_btn", Action: "diff"},
			HitTarget{Rect: Rect{X: ix + innerW - 48, Y: by + 2, W: 15, H: 1}, Kind: "editor_btn", Action: "outline"},
			HitTarget{Rect: Rect{X: ix + innerW - 31, Y: by + 2, W: 19, H: 1}, Kind: "editor_btn", Action: "save"},
			HitTarget{Rect: Rect{X: ix + innerW - 10, Y: by + 2, W: 10, H: 1}, Kind: "editor_btn", Action: "close"},
			HitTarget{Rect: Rect{X: bodyX, Y: bodyY, W: codeW, H: areaH}, Kind: "editor_body"},
		)
		if tabH > 0 {
			tx := ix
			for i, tab := range m.Editor.Tabs {
				lbl := " " + tab.FileName
				if tab.Dirty {
					lbl += "*"
				}
				lbl += " "
				tw := runeWidth(lbl)
				if tx+tw+3 > ix+innerW {
					break
				}
				m.HitTargets = append(m.HitTargets,
					HitTarget{Rect: Rect{X: tx, Y: by + 4, W: tw, H: 1}, Kind: "editor_btn", Action: "tab_select", RowIdx: i},
					HitTarget{Rect: Rect{X: tx + tw, Y: by + 4, W: 2, H: 1}, Kind: "editor_btn", Action: "tab_close", RowIdx: i},
				)
				tx += tw + 3
			}
			if tx+3 <= ix+innerW {
				m.HitTargets = append(m.HitTargets, HitTarget{
					Rect: Rect{X: tx, Y: by + 4, W: 3, H: 1}, Kind: "editor_btn", Action: "tab_new",
				})
			}
		}
		if innerW >= 76 && !m.Editor.ConfirmClose && !m.Editor.SearchOpen && !m.Editor.DiffOpen && !m.Editor.GoToLineOpen && !m.Editor.WrapLimitOpen && !m.Editor.SaveAsOpen && !m.Editor.ExplorerFocus {
			fy := by + bh - 3
			m.HitTargets = append(m.HitTargets,
				HitTarget{Rect: Rect{X: ix + innerW - 38, Y: fy, W: 11, H: 1}, Kind: "editor_btn", Action: "autosave"},
				HitTarget{Rect: Rect{X: ix + innerW - 26, Y: fy, W: 6, H: 1}, Kind: "editor_btn", Action: "wrap"},
				HitTarget{Rect: Rect{X: ix + innerW - 19, Y: fy, W: 6, H: 1}, Kind: "editor_btn", Action: "wrap_limit"},
				HitTarget{Rect: Rect{X: ix + innerW - 12, Y: fy, W: 4, H: 1}, Kind: "editor_btn", Action: "whitespace"},
				HitTarget{Rect: Rect{X: ix + innerW - 7, Y: fy, W: 7, H: 1}, Kind: "editor_btn", Action: "indent"},
			)
		}
		if expW > 0 {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect: Rect{X: ix, Y: bodyY, W: expW, H: areaH},
				Kind: "editor_explorer_bg",
			})
			maxRows := areaH - 2
			if !m.Editor.ExplorerIsGit && !fs.IsSFTPPath(m.Editor.ExplorerDir) && !fs.IsArchivePath(m.Editor.ExplorerDir) && areaH > 5 {
				maxRows -= 2
				m.HitTargets = append(m.HitTargets, HitTarget{
					Rect:   Rect{X: ix + 1, Y: bodyY + areaH - 2, W: expW - 2, H: 1},
					Kind:   "editor_btn",
					Action: "exp_git_init",
				})
			}
			if maxRows < 1 {
				maxRows = 1
			}
			for i := 0; i < maxRows && m.Editor.ExplorerScroll+i < len(m.Editor.ExplorerEntries); i++ {
				m.HitTargets = append(m.HitTargets, HitTarget{
					Rect:   Rect{X: ix, Y: bodyY + 2 + i, W: expW, H: 1},
					Kind:   "editor_explorer_row",
					RowIdx: m.Editor.ExplorerScroll + i,
				})
			}
		}
		if m.Editor.OutlineOpen && innerW >= 50 {
			outX := bodyX + codeW + 1
			outW := ix + innerW - outX
			maxRows := areaH - 2
			if !m.Editor.ExplorerIsGit && !fs.IsSFTPPath(m.Editor.ExplorerDir) && !fs.IsArchivePath(m.Editor.ExplorerDir) && areaH > 5 {
				maxRows -= 2
				m.HitTargets = append(m.HitTargets, HitTarget{
					Rect:   Rect{X: ix + 1, Y: by + 4 + areaH - 2, W: expW - 2, H: 1},
					Kind:   "editor_btn",
					Action: "exp_git_init",
				})
			}
			if maxRows < 1 {
				maxRows = 1
			}
			for i := 0; i < maxRows && m.Editor.OutlineScroll+i < len(m.Editor.Symbols); i++ {
				m.HitTargets = append(m.HitTargets, HitTarget{
					Rect:   Rect{X: outX, Y: bodyY + 2 + i, W: outW, H: 1},
					Kind:   "editor_outline_row",
					RowIdx: m.Editor.OutlineScroll + i,
				})
			}
		}
		if m.Editor.EncodingMenuOpen {
			menuW := 28
			menuX := ix + innerW - 92
			if menuX+menuW > bx+bw-2 {
				menuX = bx + bw - 2 - menuW
			}
			if menuX < bx+1 {
				menuX = bx + 1
			}
			menuY := by + 3
			for i := range fs.AllTextEncodings {
				m.HitTargets = append(m.HitTargets, HitTarget{
					Rect:   Rect{X: menuX + 1, Y: menuY + 1 + i, W: menuW - 2, H: 1},
					Kind:   "editor_btn",
					Action: "encoding_item",
					RowIdx: i,
				})
			}
		}
	}

	// DiskUsage modal hit targets
	if m.Modal == ModalDiskUsage {
		bw, bh := 82, 24
		if bw > m.Width-2 {
			bw = m.Width - 2
		}
		if bh > m.Height-2 {
			bh = m.Height - 2
		}
		bx := (m.Width - bw) / 2
		by := (m.Height - bh) / 2
		innerW := bw - 6
		ix := bx + 3
		listY := by + 4
		listH := bh - 7
		if listH < 3 {
			listH = 3
		}
		for r := 0; r < listH; r++ {
			idx := m.DiskUsage.Scroll + r
			if idx >= len(m.DiskUsage.Items) {
				break
			}
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   Rect{X: ix, Y: listY + r, W: innerW, H: 1},
				Kind:   "du_row",
				RowIdx: idx,
			})
		}
	}

	// SFTP modal hit targets
	if m.Modal == ModalSFTP && !m.SFTPUI.Adding && !m.SFTPUI.PassMode && !m.SFTPUI.TunnelMode {
		bw, bh := 78, 20
		if bw > m.Width-2 {
			bw = m.Width - 2
		}
		if bh > m.Height-2 {
			bh = m.Height - 2
		}
		bx := (m.Width - bw) / 2
		by := (m.Height - bh) / 2
		innerW := bw - 6
		ix := bx + 3
		listY := by + 4
		for i := range m.SFTPUI.Profiles {
			if i >= bh-8 {
				break
			}
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   Rect{X: ix, Y: listY + i, W: innerW, H: 1},
				Kind:   "sftp_row",
				RowIdx: i,
			})
		}
		btnY := by + bh - 3
		m.HitTargets = append(m.HitTargets,
			HitTarget{Rect: Rect{X: ix, Y: btnY, W: 15, H: 1}, Kind: "sftp_btn", Action: "connect"},
			HitTarget{Rect: Rect{X: ix + 17, Y: btnY, W: 13, H: 1}, Kind: "sftp_btn", Action: "tunnels"},
			HitTarget{Rect: Rect{X: ix + 32, Y: btnY, W: 13, H: 1}, Kind: "sftp_btn", Action: "new"},
			HitTarget{Rect: Rect{X: ix + 47, Y: btnY, W: 12, H: 1}, Kind: "sftp_btn", Action: "edit"},
			HitTarget{Rect: Rect{X: ix + 61, Y: btnY, W: 11, H: 1}, Kind: "sftp_btn", Action: "delete"},
		)
	}
	// Command Palette modal hit targets
	if m.Modal == ModalCmdPalette {
		bw, bh := 74, 20
		if bw > m.Width-2 {
			bw = m.Width - 2
		}
		if bh > m.Height-2 {
			bh = m.Height - 2
		}
		bx := (m.Width - bw) / 2
		by := (m.Height - bh) / 2
		listY := by + 4
		listH := bh - 7
		if listH < 3 {
			listH = 3
		}
		start := m.Palette.Scroll
		if m.Palette.Cursor < start {
			start = m.Palette.Cursor
		}
		if m.Palette.Cursor >= start+listH {
			start = m.Palette.Cursor - listH + 1
		}
		for i := 0; i < listH && start+i < len(m.Palette.Filtered); i++ {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   Rect{X: bx + 2, Y: listY + i, W: bw - 4, H: 1},
				Kind:   "palette_row",
				RowIdx: start + i,
			})
		}
	}

	// Bottom terminal drawer hit target
	if m.Term.Open && termH > 0 {
		termY := bodyY + bodyH
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect: Rect{X: 0, Y: termY, W: m.Width, H: termH},
			Kind: "term_drawer",
		})
	}

	// Context menu targets (highest priority, added last so reverse lookup finds them first)
	if m.CtxMenu.Open {
		mw := 34
		mh := len(m.CtxMenu.Items) + 2
		mx, my := m.CtxMenu.X, m.CtxMenu.Y
		if mx+mw > m.Width {
			mx = m.Width - mw
		}
		if my+mh > m.Height {
			my = m.Height - mh
		}
		if mx < 0 {
			mx = 0
		}
		if my < 0 {
			my = 0
		}
		for i, item := range m.CtxMenu.Items {
			m.HitTargets = append(m.HitTargets, HitTarget{
				Rect:   Rect{X: mx + 1, Y: my + 1 + i, W: mw - 2, H: 1},
				Kind:   "ctx_item",
				Action: item.Action,
				RowIdx: i,
			})
		}
		if m.CtxMenu.SubOpen && m.CtxMenu.SubParentIdx >= 0 && m.CtxMenu.SubParentIdx < len(m.CtxMenu.Items) {
			subItems := m.CtxMenu.Items[m.CtxMenu.SubParentIdx].SubItems
			if len(subItems) > 0 {
				sw := 28
				sh := len(subItems) + 2
				sx := mx + mw - 1
				if sx+sw > m.Width {
					sx = mx - sw + 1
				}
				if sx < 0 {
					sx = 0
				}
				sy := my + m.CtxMenu.SubParentIdx
				if sy+sh > m.Height {
					sy = m.Height - sh
				}
				if sy < 0 {
					sy = 0
				}
				m.CtxMenu.SubX = sx
				m.CtxMenu.SubY = sy
				for j, sub := range subItems {
					m.HitTargets = append(m.HitTargets, HitTarget{
						Rect:   Rect{X: sx + 1, Y: sy + 1 + j, W: sw - 2, H: 1},
						Kind:   "ctx_subitem",
						Action: sub.Action,
						RowIdx: j,
					})
				}
			}
		}
	}
}

func visibleBreadcrumbSegs(p string) ([]breadSeg, bool) {
	segs := splitBreadcrumb(p)
	if len(segs) > 3 {
		return segs[len(segs)-3:], true
	}
	return segs, false
}

func (m *Model) registerBreadcrumbTargets(paneIdx, x, y, maxW int) {
	segs, truncated := visibleBreadcrumbSegs(m.Panes[paneIdx].Path)
	cx := x
	if truncated {
		if cx+4 <= x+maxW {
			cx += 4 // "… › "
		}
	}
	for i, seg := range segs {
		label := seg.label
		sepW := 0
		if i > 0 {
			sepW = 3 // " › "
		}
		w := runeWidth(label)
		if cx+sepW+w > x+maxW {
			break
		}
		if i > 0 {
			cx += 3
		}
		m.HitTargets = append(m.HitTargets, HitTarget{
			Rect:      Rect{X: cx, Y: y, W: w, H: 1},
			Kind:      "breadcrumb",
			Action:    "cd",
			PaneIdx:   paneIdx,
			Path:      seg.path,
			CanDrop:   true,
			DropLabel: seg.label,
		})
		cx += w
	}
}

type breadSeg struct {
	label string
	path  string
}

func splitBreadcrumb(p string) []breadSeg {
	if p == fs.RecycleBinPath {
		return []breadSeg{{label: "♲ Corbeille", path: fs.RecycleBinPath}}
	}
	if prof, rPath, ok := fs.ParseSFTPPath(p); ok {
		segs := []breadSeg{{label: "⇄ " + prof, path: fs.FormatSFTPPath(prof, "/")}}
		if rPath != "/" {
			parts := strings.Split(strings.TrimPrefix(rPath, "/"), "/")
			acc := "/"
			for _, part := range parts {
				if part == "" {
					continue
				}
				acc = acc + "/" + part
				segs = append(segs, breadSeg{label: part, path: fs.FormatSFTPPath(prof, acc)})
			}
		}
		return segs
	}
	clean := filepath.Clean(p)
	vol := filepath.VolumeName(clean)
	var segs []breadSeg
	if vol != "" {
		root := vol + string(filepath.Separator)
		segs = append(segs, breadSeg{label: vol, path: root})
		rest := strings.TrimPrefix(clean, root)
		if rest != "" && rest != clean {
			parts := strings.Split(rest, string(filepath.Separator))
			acc := root
			for _, part := range parts {
				if part == "" {
					continue
				}
				acc = filepath.Join(acc, part)
				segs = append(segs, breadSeg{label: part, path: acc})
			}
		}
		return segs
	}
	// Unix-style
	segs = append(segs, breadSeg{label: "/", path: "/"})
	rest := strings.TrimPrefix(clean, "/")
	if rest != "" {
		parts := strings.Split(rest, "/")
		acc := "/"
		for _, part := range parts {
			if part == "" {
				continue
			}
			acc = filepath.Join(acc, part)
			segs = append(segs, breadSeg{label: part, path: acc})
		}
	}
	return segs
}

// hitTest returns the topmost HitTarget containing (x, y), or nil.
func (m *Model) hitTest(x, y int) *HitTarget {
	for i := len(m.HitTargets) - 1; i >= 0; i-- {
		if m.HitTargets[i].Rect.Contains(x, y) {
			t := m.HitTargets[i]
			return &t
		}
	}
	return nil
}

// dropHitTest returns the most specific droppable HitTarget under (x, y).
func (m *Model) dropHitTest(x, y int) *HitTarget {
	for i := len(m.HitTargets) - 1; i >= 0; i-- {
		t := m.HitTargets[i]
		if t.CanDrop && t.Rect.Contains(x, y) {
			return &t
		}
	}
	return nil
}
