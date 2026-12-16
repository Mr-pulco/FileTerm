package ui

import (
	"fileterm/internal/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Pane represents one file browser panel (left or right).
type Pane struct {
	Path       string
	History    []string
	HistoryIdx int
	Entries    []fs.Entry
	Filtered   []fs.Entry
	Cursor     int
	Scroll     int
	Selected   map[string]bool
	AnchorIdx  int
	SortBy     fs.SortField
	SortAsc    bool
	ShowHidden bool
	FilterText string
	Err        string
	ListHeight int
	GitBranch  string
	GitStatus  map[string]string
	SFTP       *fs.SFTPManager
}

// NewPane creates a pane initialized at startPath.
func NewPane(startPath string) *Pane {
	clean := startPath
	if !fs.IsSFTPPath(startPath) && !fs.IsArchivePath(startPath) {
		clean = filepath.Clean(startPath)
	}
	p := &Pane{
		Path:       clean,
		History:    []string{clean},
		HistoryIdx: 0,
		Selected:   make(map[string]bool),
		AnchorIdx:  -1,
		SortBy:     fs.SortByName,
		SortAsc:    true,
		ShowHidden: false,
		ListHeight: 20,
	}
	p.Refresh()
	return p
}

// Refresh reloads entries from disk (or SFTP/archive) and applies filter/cursor clamping.
func (p *Pane) Refresh() {
	var entries []fs.Entry
	var err error
	if prof, rPath, ok := fs.ParseSFTPPath(p.Path); ok && p.SFTP != nil {
		entries, err = p.SFTP.ReadDir(prof, rPath, p.ShowHidden, p.SortBy, p.SortAsc)
		p.GitBranch = ""
		p.GitStatus = nil
	} else if archPath, innerDir, ok := fs.ParseArchivePath(p.Path); ok {
		entries, err = fs.ReadArchiveDir(archPath, innerDir, p.ShowHidden, p.SortBy, p.SortAsc)
		p.GitBranch = ""
		p.GitStatus = nil
	} else {
		entries, err = fs.ReadDir(p.Path, p.ShowHidden, p.SortBy, p.SortAsc)
		p.GitBranch = ""
		p.GitStatus = nil
	}
	if err != nil {
		p.Err = err.Error()
		p.Entries = nil
		p.Filtered = nil
		p.Cursor = 0
		p.Scroll = 0
		return
	}
	p.Err = ""
	p.Entries = entries
	p.ApplyFilter()
}

// ApplyFilter filters Entries using FilterText and clamps Cursor/Scroll.
func (p *Pane) ApplyFilter() {
	if p.FilterText == "" {
		p.Filtered = p.Entries
	} else {
		q := fs.FoldAccents(p.FilterText)
		filtered := make([]fs.Entry, 0, len(p.Entries))
		for _, e := range p.Entries {
			if strings.Contains(fs.FoldAccents(e.Name), q) {
				filtered = append(filtered, e)
			}
		}
		p.Filtered = filtered
	}
	p.ClampCursor()
}

// Navigate changes the pane directory and records history.
func (p *Pane) Navigate(target string) {
	clean := target
	if !fs.IsSFTPPath(target) && !fs.IsArchivePath(target) {
		clean = filepath.Clean(target)
	}
	if clean == p.Path {
		p.Refresh()
		return
	}
	// Truncate forward history
	if p.HistoryIdx < len(p.History)-1 {
		p.History = p.History[:p.HistoryIdx+1]
	}
	p.History = append(p.History, clean)
	p.HistoryIdx = len(p.History) - 1
	p.Path = clean
	p.FilterText = ""
	p.Selected = make(map[string]bool)
	p.AnchorIdx = -1
	p.Cursor = 0
	p.Scroll = 0
	p.Refresh()
}

// CanGoBack returns true if back history exists.
func (p *Pane) CanGoBack() bool {
	return p.HistoryIdx > 0
}

// CanGoForward returns true if forward history exists.
func (p *Pane) CanGoForward() bool {
	return p.HistoryIdx < len(p.History)-1
}

// GoBack navigates to the previous directory in history.
func (p *Pane) GoBack() {
	if !p.CanGoBack() {
		return
	}
	p.HistoryIdx--
	p.Path = p.History[p.HistoryIdx]
	p.FilterText = ""
	p.Selected = make(map[string]bool)
	p.Cursor = 0
	p.Scroll = 0
	p.Refresh()
}

// GoForward navigates to the next directory in history.
func (p *Pane) GoForward() {
	if !p.CanGoForward() {
		return
	}
	p.HistoryIdx++
	p.Path = p.History[p.HistoryIdx]
	p.FilterText = ""
	p.Selected = make(map[string]bool)
	p.Cursor = 0
	p.Scroll = 0
	p.Refresh()
}

// GoUp navigates to the parent directory and selects the previous folder name.
func (p *Pane) GoUp() {
	if p.Path == fs.RecycleBinPath {
		if home, err := os.UserHomeDir(); err == nil {
			p.Navigate(filepath.Join(home, "Desktop"))
		}
		return
	}
	if archPath, innerPath, ok := fs.ParseArchivePath(p.Path); ok {
		var parent, prevName string
		if innerPath == "/" || innerPath == "" {
			parent = filepath.Dir(archPath)
			prevName = filepath.Base(archPath)
		} else {
			parent = fs.FormatArchivePath(archPath, path.Dir(innerPath))
			prevName = path.Base(innerPath)
		}
		p.Navigate(parent)
		for i, e := range p.Filtered {
			if e.Name == prevName {
				p.Cursor = i
				p.EnsureVisible()
				break
			}
		}
		return
	}
	if prof, rPath, ok := fs.ParseSFTPPath(p.Path); ok {
		if rPath == "/" {
			return
		}
		parent := fs.FormatSFTPPath(prof, path.Dir(rPath))
		prevName := path.Base(rPath)
		p.Navigate(parent)
		for i, e := range p.Filtered {
			if e.Name == prevName {
				p.Cursor = i
				p.EnsureVisible()
				break
			}
		}
		return
	}
	parent := filepath.Dir(p.Path)
	if parent == p.Path {
		return
	}
	prevName := filepath.Base(p.Path)
	p.Navigate(parent)
	for i, e := range p.Filtered {
		if e.Name == prevName {
			p.Cursor = i
			p.EnsureVisible()
			break
		}
	}
}

// CurrentEntry returns the entry under the cursor, or nil.
func (p *Pane) CurrentEntry() *fs.Entry {
	if len(p.Filtered) == 0 || p.Cursor < 0 || p.Cursor >= len(p.Filtered) {
		return nil
	}
	e := p.Filtered[p.Cursor]
	return &e
}

// TargetPaths returns selected paths, or the cursor entry path if nothing is selected.
func (p *Pane) TargetPaths() []string {
	if len(p.Selected) > 0 {
		paths := make([]string, 0, len(p.Selected))
		for _, e := range p.Filtered {
			if p.Selected[e.Path] {
				paths = append(paths, e.Path)
			}
		}
		if len(paths) > 0 {
			return paths
		}
	}
	if cur := p.CurrentEntry(); cur != nil {
		return []string{cur.Path}
	}
	return nil
}

// ToggleSelect toggles selection on the given index.
func (p *Pane) ToggleSelect(idx int) {
	if idx < 0 || idx >= len(p.Filtered) {
		return
	}
	path := p.Filtered[idx].Path
	if p.Selected[path] {
		delete(p.Selected, path)
	} else {
		p.Selected[path] = true
	}
	p.AnchorIdx = idx
}

// SelectRange selects all entries between AnchorIdx and idx.
func (p *Pane) SelectRange(idx int) {
	if len(p.Filtered) == 0 {
		return
	}
	if p.AnchorIdx < 0 || p.AnchorIdx >= len(p.Filtered) {
		p.AnchorIdx = p.Cursor
	}
	start, end := p.AnchorIdx, idx
	if start > end {
		start, end = end, start
	}
	if start < 0 {
		start = 0
	}
	if end >= len(p.Filtered) {
		end = len(p.Filtered) - 1
	}
	for i := start; i <= end; i++ {
		p.Selected[p.Filtered[i].Path] = true
	}
}

// SelectAll selects all filtered entries.
func (p *Pane) SelectAll() {
	for _, e := range p.Filtered {
		p.Selected[e.Path] = true
	}
}

// ClearSelection clears all selected entries.
func (p *Pane) ClearSelection() {
	p.Selected = make(map[string]bool)
}

// ClampCursor keeps Cursor and Scroll within valid bounds.
func (p *Pane) ClampCursor() {
	if len(p.Filtered) == 0 {
		p.Cursor = 0
		p.Scroll = 0
		return
	}
	if p.Cursor < 0 {
		p.Cursor = 0
	}
	if p.Cursor >= len(p.Filtered) {
		p.Cursor = len(p.Filtered) - 1
	}
	p.EnsureVisible()
}

// EnsureVisible adjusts Scroll so Cursor is visible within ListHeight.
func (p *Pane) EnsureVisible() {
	h := p.ListHeight
	if h < 1 {
		h = 1
	}
	if p.Cursor < p.Scroll {
		p.Scroll = p.Cursor
	}
	if p.Cursor >= p.Scroll+h {
		p.Scroll = p.Cursor - h + 1
	}
	maxScroll := len(p.Filtered) - h
	if maxScroll < 0 {
		maxScroll = 0
	}
	if p.Scroll > maxScroll {
		p.Scroll = maxScroll
	}
	if p.Scroll < 0 {
		p.Scroll = 0
	}
}

// MoveCursor moves the cursor by delta rows.
func (p *Pane) MoveCursor(delta int) {
	if len(p.Filtered) == 0 {
		return
	}
	p.Cursor += delta
	p.ClampCursor()
}

// ScrollBy scrolls the viewport without moving the cursor if possible, or clamps.
func (p *Pane) ScrollBy(delta int) {
	if len(p.Filtered) == 0 {
		return
	}
	h := p.ListHeight
	if h < 1 {
		h = 1
	}
	maxScroll := len(p.Filtered) - h
	if maxScroll < 0 {
		maxScroll = 0
	}
	p.Scroll += delta
	if p.Scroll < 0 {
		p.Scroll = 0
	}
	if p.Scroll > maxScroll {
		p.Scroll = maxScroll
	}
}

// ToggleSort cycles or reverses the sort field.
func (p *Pane) ToggleSort(field fs.SortField) {
	if p.SortBy == field {
		p.SortAsc = !p.SortAsc
	} else {
		p.SortBy = field
		p.SortAsc = true
	}
	p.Refresh()
}

// SelectedStats returns count and total size of selected items.
func (p *Pane) SelectedStats() (int, int64) {
	if len(p.Selected) == 0 {
		return 0, 0
	}
	var count int
	var total int64
	for _, e := range p.Filtered {
		if p.Selected[e.Path] {
			count++
			if !e.IsDir {
				total += e.Size
			}
		}
	}
	return count, total
}
