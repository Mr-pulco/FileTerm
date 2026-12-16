package ui

import (
	"fileterm/internal/fs"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestModelNavigationAndDragDrop(t *testing.T) {
	tmp := t.TempDir()
	leftDir := filepath.Join(tmp, "left")
	rightDir := filepath.Join(tmp, "right")
	_ = os.MkdirAll(leftDir, 0o755)
	_ = os.MkdirAll(rightDir, 0o755)
	_ = fs.CreateFile(leftDir, "alpha.txt")
	_ = fs.CreateFile(leftDir, "beta.txt")

	m := NewModel(leftDir)
	m.Panes[1] = NewPane(rightDir)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})

	if !m.Split || m.ActivePane != 0 {
		t.Fatalf("expected split=true and activePane=0")
	}

	// Tab switches pane
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.ActivePane != 1 {
		t.Fatalf("expected activePane=1 after Tab, got %d", m.ActivePane)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})

	// Find first row HitTarget in pane 0
	var row0 *HitTarget
	var pane1 *HitTarget
	for i := range m.HitTargets {
		ht := m.HitTargets[i]
		if ht.Kind == "row" && ht.PaneIdx == 0 && ht.RowIdx == 0 {
			row0 = &ht
		}
		if ht.Kind == "pane" && ht.PaneIdx == 1 {
			pane1 = &ht
		}
	}
	if row0 == nil || pane1 == nil {
		t.Fatalf("expected row0 and pane1 hit targets")
	}

	// Simulate drag-and-drop from row0 (alpha.txt) to pane1 (rightDir)
	m.Update(tea.MouseClickMsg{
		X:      row0.Rect.X + 1,
		Y:      row0.Rect.Y,
		
		Button: tea.MouseLeft,
	})
	m.Update(tea.MouseMotionMsg{
		X: pane1.Rect.X + 5,
		Y: pane1.Rect.Y + 5,
	})
	if !m.Drag.Active {
		t.Fatalf("expected drag to become active after motion")
	}
	_, cmd := m.Update(tea.MouseReleaseMsg{
		X:      pane1.Rect.X + 5,
		Y:      pane1.Rect.Y + 5,
		
		Button: tea.MouseLeft,
	})
	for cmd != nil {
		msg := cmd()
		_, cmd = m.Update(msg)
	}

	if _, err := os.Stat(filepath.Join(rightDir, "alpha.txt")); err != nil {
		t.Fatalf("expected alpha.txt to be moved to rightDir, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(leftDir, "alpha.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected alpha.txt to be removed from leftDir")
	}

	// Render View() to ensure no panics
	out := m.View().Content
	if len(out) == 0 {
		t.Fatalf("View() returned empty string")
	}

	// Right-click on pane 0 (beta.txt) -> open context menu, hover "Compresser vers" submenu, click ZIP
	var betaRow *HitTarget
	for i := range m.HitTargets {
		ht := m.HitTargets[i]
		if ht.Kind == "row" && ht.PaneIdx == 0 && ht.RowIdx == 0 {
			betaRow = &ht
			break
		}
	}
	if betaRow == nil {
		t.Fatalf("expected beta.txt row")
	}
	m.Update(tea.MouseClickMsg{
		X:      betaRow.Rect.X + 1,
		Y:      betaRow.Rect.Y,
		
		Button: tea.MouseRight,
	})
	if !m.CtxMenu.Open {
		t.Fatalf("expected context menu to open on right click")
	}

	// Trigger Properties action and render
	m.execAction("properties", 0)
	if m.Modal != ModalProperties || m.Props == nil {
		t.Fatalf("expected ModalProperties to open")
	}
	if len(m.View().Content) == 0 {
		t.Fatalf("View() with ModalProperties returned empty")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Trigger Compress ZIP
	m.execActionArg("compress", string(fs.FormatZip), 0)
	if _, err := os.Stat(filepath.Join(leftDir, "beta.zip")); err != nil {
		t.Fatalf("expected beta.zip to be created, err=%v", err)
	}

	// Open Theme Configurator, switch preset, edit hex color, render
	m.Update(tea.KeyPressMsg{Code: 't', Text: string('t')})
	if m.Modal != ModalTheme {
		t.Fatalf("expected ModalTheme to open on 't'")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.ActiveTheme.Name != BuiltinThemes()[1].Name {
		t.Fatalf("expected preset switch to %s, got %s", BuiltinThemes()[1].Name, m.ActiveTheme.Name)
	}
	slots := ThemeSlots()
	if err := slots[0].Set(&m.ActiveTheme, "#112233"); err != nil {
		t.Fatalf("expected valid hex set, got %v", err)
	}
	if m.ActiveTheme.Bg != "#112233" {
		t.Fatalf("expected Bg #112233, got %s", m.ActiveTheme.Bg)
	}
	if len(m.View().Content) == 0 {
		t.Fatalf("View() with ModalTheme returned empty")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Narrow window responsiveness: toolbar wraps instead of dropping buttons
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	_, tbRows := m.computeToolbarRows(60)
	if tbRows < 2 {
		t.Fatalf("expected toolbar to wrap onto >= 2 rows at width 60, got %d", tbRows)
	}
	foundTheme, foundHelp := false, false
	for _, ht := range m.HitTargets {
		if ht.Kind == "toolbar" && ht.Action == "theme" {
			foundTheme = true
		}
		if ht.Kind == "toolbar" && ht.Action == "help" {
			foundHelp = true
		}
	}
	if !foundTheme || !foundHelp {
		t.Fatalf("expected theme and help toolbar buttons to remain accessible at width 60")
	}

	// Test integrated text editor on a .json file
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	jsonPath := filepath.Join(rightDir, "config.json")
	_ = os.WriteFile(jsonPath, []byte("{\"ok\":true}"), 0o644)
	m.openEditor(jsonPath)
	if m.Modal != ModalEditor {
		t.Fatalf("expected ModalEditor to open")
	}
	m.Editor.Code.SetValue("{\"ok\":false}")
	if !m.saveEditor() {
		t.Fatalf("expected saveEditor to succeed")
	}
	savedBytes, _ := os.ReadFile(jsonPath)
	if string(savedBytes) != "{\"ok\":false}" {
		t.Fatalf("expected updated json on disk, got %q", string(savedBytes))
	}
	if len(m.View().Content) == 0 {
		t.Fatalf("View() with ModalEditor returned empty")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.Modal != ModalNone {
		t.Fatalf("expected ModalEditor to close on Esc after save")
	}

	// Test CodeEditor auto-closing braces & smart Enter indentation
	ce := NewCodeEditor("func main() ", ".go", 60, 15)
	ce.MoveEnd()
	ce.InsertRune('{')
	if ce.Value() != "func main() {}" {
		t.Fatalf("expected auto-closed braces, got %q", ce.Value())
	}
	ce.InsertNewline()
	expected := "func main() {\n  \n}"
	if ce.Value() != expected || ce.Row != 1 || ce.Col != 2 {
		t.Fatalf("expected smart block expansion %q (row=1, col=2), got %q (row=%d, col=%d)", expected, ce.Value(), ce.Row, ce.Col)
	}

	// Test single-press Backspace merging from empty line and deleting on line above
	ce2 := NewCodeEditor("abc\n", ".txt", 60, 15)
	ce2.Row = 1
	ce2.Col = 0
	ce2.Backspace()
	if ce2.Value() != "abc" || ce2.Row != 0 || ce2.Col != 3 {
		t.Fatalf("expected 1st backspace to jump to row 0 col 3, got %q (row=%d, col=%d)", ce2.Value(), ce2.Row, ce2.Col)
	}
	ce2.Backspace()
	if ce2.Value() != "ab" || ce2.Row != 0 || ce2.Col != 2 {
		t.Fatalf("expected 2nd backspace to delete 'c', got %q (row=%d, col=%d)", ce2.Value(), ce2.Row, ce2.Col)
	}

	// Test DuplicateLine + Backspace via m.Update
	m.openEditor(jsonPath)
	m.Editor.Code.SetValue("  hello")
	m.Editor.Code.MoveEnd()
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}) // row 1: "  hello", col 7
	if m.Editor.Code.LineCount() != 2 || m.Editor.Code.Row != 1 {
		t.Fatalf("expected 2 lines after Ctrl+D")
	}
	for i := 0; i < 5; i++ { // delete "hello" -> "  " at col 2
		m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	// Single backspace on blank indented line must merge to row 0 col 7
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.Editor.Code.Row != 0 || m.Editor.Code.Col != 7 || m.Editor.Code.LineCount() != 1 {
		t.Fatalf("expected single backspace to merge duplicated indented line, got row=%d col=%d lines=%d", m.Editor.Code.Row, m.Editor.Code.Col, m.Editor.Code.LineCount())
	}
	// Next backspace must immediately delete 'o'
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.Editor.Code.Value() != "  hell" {
		t.Fatalf("expected next backspace to delete 'o', got %q", m.Editor.Code.Value())
	}
	m.Editor.Dirty = false
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Test Ctrl+N -> ModalNewFile
	m.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.Modal != ModalNewFile {
		t.Fatalf("expected ModalNewFile on Ctrl+N, got %v", m.Modal)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Test add & remove favorite
	m.Favorites = nil
	m.execActionArg("remove_favorite", rightDir, 0)
	m.Favorites = append(m.Favorites, rightDir)
	m.buildSidebar()
	if !m.isFavorite(rightDir) {
		t.Fatalf("expected rightDir in favorites")
	}
	m.execActionArg("remove_favorite", rightDir, 0)
	if m.isFavorite(rightDir) {
		t.Fatalf("expected rightDir removed from favorites")
	}

	// Test panel resizing (keyboard & mouse border drag)
	origRatio := m.SplitRatio
	m.Update(tea.KeyPressMsg{Code: ']', Text: string(']')})
	if m.SplitRatio <= origRatio {
		t.Fatalf("expected SplitRatio to increase on ']', got %.2f", m.SplitRatio)
	}
	origSW := m.SidebarWidth
	m.Update(tea.KeyPressMsg{Code: '>', Text: string('>')})
	if m.SidebarWidth <= origSW {
		t.Fatalf("expected SidebarWidth to increase on '>', got %d", m.SidebarWidth)
	}

	// Test Tabs (Ctrl+T / Ctrl+W) and DiffMode ('d')
	m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	if len(m.TabGroups[0]) != 2 || m.ActiveTabs[0] != 1 {
		t.Fatalf("expected 2 tabs in pane 0, got %d", len(m.TabGroups[0]))
	}
	if len(m.View().Content) == 0 {
		t.Fatalf("View() with tab bar returned empty")
	}
	m.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if len(m.TabGroups[0]) != 1 {
		t.Fatalf("expected 1 tab after Ctrl+W, got %d", len(m.TabGroups[0]))
	}
	m.Update(tea.KeyPressMsg{Code: 'd', Text: string('d')})
	if !m.DiffMode {
		t.Fatalf("expected DiffMode true after 'd'")
	}

	// Test BulkRename name computation
	br := BulkRenameState{Find: "old", Replace: "new", Prefix: "v{nn}_"}
	if got := computeBulkNewName("old_file.txt", 0, br); got != "v01_new_file.txt" {
		t.Fatalf("expected v01_new_file.txt, got %q", got)
	}

	// Test drag-and-swap panes (excluding left sidebar)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	p0Before := m.Panes[0].Path
	p1Before := m.Panes[1].Path
	var grab0, target1 *HitTarget
	for i := range m.HitTargets {
		ht := m.HitTargets[i]
		if ht.Kind == "pane_grab" && ht.PaneIdx == 0 {
			grab0 = &ht
		}
		if ht.Kind == "pane" && ht.PaneIdx == 1 {
			target1 = &ht
		}
	}
	if grab0 == nil || target1 == nil {
		t.Fatalf("expected pane_grab and pane targets")
	}
	m.Update(tea.MouseClickMsg{X: grab0.Rect.X + 2, Y: grab0.Rect.Y,  Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: target1.Rect.X + 5, Y: target1.Rect.Y + 5, })
	if !m.PaneDrag.Active {
		t.Fatalf("expected PaneDrag to be active")
	}
	m.Update(tea.MouseReleaseMsg{X: target1.Rect.X + 5, Y: target1.Rect.Y + 5,  Button: tea.MouseLeft})
	if m.Panes[0].Path != p1Before || m.Panes[1].Path != p0Before {
		t.Fatalf("expected panes to swap (%s <-> %s), got (%s, %s)", p0Before, p1Before, m.Panes[0].Path, m.Panes[1].Path)
	}

	// Test keyboard navigation in Left Sidebar
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if !m.SidebarFocused {
		t.Fatalf("expected SidebarFocused true on Shift+Tab")
	}
	curIdx := m.SidebarCursor
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.SidebarCursor == curIdx || m.SidebarItems[m.SidebarCursor].IsHeader {
		t.Fatalf("expected SidebarCursor to move to next non-header item")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.SidebarFocused {
		t.Fatalf("expected SidebarFocused false on Esc")
	}

	// Test keyboard navigation in Top Toolbar
	m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	if !m.ToolbarFocused {
		t.Fatalf("expected ToolbarFocused true on 'm'")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.ToolbarCursor != 1 {
		t.Fatalf("expected ToolbarCursor == 1, got %d", m.ToolbarCursor)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.ToolbarFocused {
		t.Fatalf("expected ToolbarFocused false on Esc")
	}

	// Test grayscale ANSI conversion for background behind modals
	gray := toGrayscaleANSI("\x1b[38;2;100;200;50mhi\x1b[0m")
	if gray != "\x1b[38;2;122;122;122mhi\x1b[0m" {
		t.Fatalf("unexpected grayscale conversion: %q", gray)
	}
}
