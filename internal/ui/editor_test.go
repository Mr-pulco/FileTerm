package ui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestEditorDuplicateAndBackspace(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "test.txt")
	_ = os.WriteFile(f, []byte(""), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openEditor(f)

	for _, r := range "test" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	for i := 0; i < 4; i++ {
		m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	}
	if m.Editor.Code.LineCount() != 5 {
		t.Fatalf("expected 5 lines, got %d", m.Editor.Code.LineCount())
	}

	// Delete "test" (4 backspaces) -> row 4 col 0
	for i := 0; i < 4; i++ {
		m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	if m.Editor.Code.Row != 4 || m.Editor.Code.Col != 0 || len(m.Editor.Code.Lines[4]) != 0 {
		t.Fatalf("after 4 backspaces expected row=4 col=0 empty, got row=%d col=%d line=%q",
			m.Editor.Code.Row, m.Editor.Code.Col, string(m.Editor.Code.Lines[4]))
	}

	// 1 backspace at col 0 -> merges to row 3 col 4
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.Editor.Code.Row != 3 || m.Editor.Code.Col != 4 || m.Editor.Code.LineCount() != 4 {
		t.Fatalf("after 5th backspace expected row=3 col=4 lines=4, got row=%d col=%d lines=%d",
			m.Editor.Code.Row, m.Editor.Code.Col, m.Editor.Code.LineCount())
	}

	// Next backspace -> deletes 't' on row 3 ("tes")
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if string(m.Editor.Code.Lines[3]) != "tes" || m.Editor.Code.Col != 3 {
		t.Fatalf("after 6th backspace expected row 3 == 'tes' col=3, got %q col=%d",
			string(m.Editor.Code.Lines[3]), m.Editor.Code.Col)
	}

	// Undo / Redo
	if !m.Editor.Code.Undo() || string(m.Editor.Code.Lines[3]) != "test" {
		t.Fatalf("expected Undo to restore 'test'")
	}
	if !m.Editor.Code.Redo() || string(m.Editor.Code.Lines[3]) != "tes" {
		t.Fatalf("expected Redo to restore 'tes'")
	}

	// FindNext & ReplaceAll
	m.Editor.Code.SetValue("foo bar\nfoo baz")
	if !m.Editor.Code.FindNext("baz") || m.Editor.Code.Row != 1 || m.Editor.Code.Col != 4 {
		t.Fatalf("expected FindNext('baz') at row 1 col 4, got row=%d col=%d", m.Editor.Code.Row, m.Editor.Code.Col)
	}
	if cnt := m.Editor.Code.ReplaceAll("foo", "qux"); cnt != 2 || m.Editor.Code.Value() != "qux bar\nqux baz" {
		t.Fatalf("expected ReplaceAll count=2, got %d val=%q", cnt, m.Editor.Code.Value())
	}
}

func TestEditorMultiOccurrences(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "multi.go")
	_ = os.WriteFile(f, []byte("foo := foo + foobar\nprintln(foo)\n"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openEditor(f)

	// Cursor on "foo" at row 0 col 1
	m.Editor.Code.Row = 0
	m.Editor.Code.Col = 1
	m.Update(tea.KeyPressMsg{Code: tea.KeyF2})

	if !m.Editor.Code.MultiActive || len(m.Editor.Code.MultiSpots) != 3 {
		t.Fatalf("expected 3 whole-word occurrences of 'foo', got active=%v count=%d",
			m.Editor.Code.MultiActive, len(m.Editor.Code.MultiSpots))
	}

	// Type "baz" -> replaces all 3 occurrences of "foo" with "baz", leaving "foobar" untouched
	for _, r := range "baz" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	want := "baz := baz + foobar\nprintln(baz)\n"
	if got := m.Editor.Code.Value(); got != want {
		t.Fatalf("after multi-typing 'baz', got %q, want %q", got, want)
	}

	// Move left once, backspace -> removes 'a' -> "bz"
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	want2 := "bz := bz + foobar\nprintln(bz)\n"
	if got := m.Editor.Code.Value(); got != want2 {
		t.Fatalf("after multi-left + backspace, got %q, want %q", got, want2)
	}

	// Esc exits multi-occurrence mode without closing editor
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.Editor.Code.MultiActive || m.Modal != ModalEditor {
		t.Fatalf("expected Esc to exit multi-occur and stay in editor, active=%v modal=%v",
			m.Editor.Code.MultiActive, m.Modal)
	}

	// Render check to ensure View() does not panic with multi-cursors
	m.Editor.Code.StartMultiOccurrencesFor("bz", false)
	if v := m.Editor.Code.View(); v == "" {
		t.Fatalf("expected non-empty editor view")
	}
}

func TestEditorSelectAll(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "all.txt")
	_ = os.WriteFile(f, []byte("ligne 1\nligne 2\n"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openEditor(f)

	// Ctrl+A selects all
	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if !m.Editor.Code.AllSelected {
		t.Fatalf("expected AllSelected after Ctrl+A")
	}
	if v := m.Editor.Code.View(); v == "" {
		t.Fatalf("expected non-empty view")
	}

	// Esc deselects without closing editor
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.Editor.Code.AllSelected || m.Modal != ModalEditor {
		t.Fatalf("expected Esc to clear AllSelected and keep editor open")
	}

	// Ctrl+A + Backspace deletes all, Ctrl+Z restores
	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := m.Editor.Code.Value(); got != "" {
		t.Fatalf("expected empty text after Ctrl+A + Backspace, got %q", got)
	}
	m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.Editor.Code.Value(); got != "ligne 1\nligne 2\n" {
		t.Fatalf("expected Undo to restore original text, got %q", got)
	}

	// Ctrl+A + typing replaces all
	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if got := m.Editor.Code.Value(); got != "x" || m.Editor.Code.AllSelected {
		t.Fatalf("expected 'x' and AllSelected=false, got %q selected=%v", got, m.Editor.Code.AllSelected)
	}
}

func TestEditorPasteMsg(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "paste.txt")
	_ = os.WriteFile(f, []byte("hello world"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openEditor(f)

	// Select all and paste multi-line text via tea.PasteMsg (Windows Terminal Ctrl+V)
	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	m.Update(tea.PasteMsg{Content: "ligne A\r\nligne B"})
	if got := m.Editor.Code.Value(); got != "ligne A\nligne B" {
		t.Fatalf("after PasteMsg, got %q", got)
	}
	if m.Editor.Code.AllSelected {
		t.Fatalf("expected AllSelected cleared after paste")
	}

	// Single Ctrl+Z undoes the entire paste
	m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.Editor.Code.Value(); got != "hello world" {
		t.Fatalf("expected Undo to restore 'hello world', got %q", got)
	}
}

func TestEditorRangeSelIndentGoToDiff(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "code.go")
	_ = os.WriteFile(f, []byte("alpha\nbeta\ngamma\n"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openEditor(f)

	// Shift+Down selects from (0,0) to (1,0), plus Shift+Right -> (1,2)
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	if !m.Editor.Code.HasSelection() || m.Editor.Code.SelectedText() != "alpha\nbe" {
		t.Fatalf("unexpected selection %q", m.Editor.Code.SelectedText())
	}

	// Tab indents lines 0..1, Shift+Tab dedents
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := m.Editor.Code.Value(); got != "  alpha\n  beta\ngamma\n" {
		t.Fatalf("after Tab indent, got %q", got)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if got := m.Editor.Code.Value(); got != "alpha\nbeta\ngamma\n" {
		t.Fatalf("after Shift+Tab dedent, got %q", got)
	}

	// Ctrl+G GoToLine 2:3
	m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	for _, r := range "2:3" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.Editor.Code.Row != 1 || m.Editor.Code.Col != 2 {
		t.Fatalf("expected cursor at row=1 col=2, got row=%d col=%d", m.Editor.Code.Row, m.Editor.Code.Col)
	}

	// Edit & open Diff (Alt+D)
	m.Update(tea.KeyPressMsg{Code: 'Z', Text: "Z"})
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})
	if !m.Editor.DiffOpen || len(m.Editor.DiffLines) == 0 {
		t.Fatalf("expected DiffOpen with diff lines")
	}
	if v := m.View().Content; v == "" {
		t.Fatalf("expected non-empty diff modal view")
	}
}

func TestTermHistSearchAndHexPreview(t *testing.T) {
	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "sample.bin")
	_ = os.WriteFile(binPath, []byte{0x4d, 0x5a, 0x90, 0x00, 0x41, 0x42}, 0o644)

	lines, total, ok := formatHexPreview(binPath, 0, 512)
	if !ok || total != 6 || len(lines) < 2 {
		t.Fatalf("expected hex preview ok=true total=6 lines>=2, got ok=%v total=%d lines=%d", ok, total, len(lines))
	}

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Term.Open = true
	m.Term.Focused = true
	m.Term.History = []string{"git status", "go test ./...", "dir"}

	// Ctrl+R reverse-i-search for "test" -> Tab fills Input
	m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	for _, r := range "test" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.Term.HistSearchOpen || m.Term.Input != "go test ./..." {
		t.Fatalf("expected Input='go test ./...', got %q open=%v", m.Term.Input, m.Term.HistSearchOpen)
	}
}

func TestEditorDoubleAndTripleClick(t *testing.T) {
	ce := NewCodeEditor("hello world_123\nsecond line\n", ".txt", 60, 10)
	gw := ce.gutterWidth()

	// Double-click on "world_123" (col ~8 -> relX = gw + 8, relY = 0)
	ce.SelectWordAt(gw+8, 0)
	if !ce.HasSelection() || ce.SelectedText() != "world_123" {
		t.Fatalf("expected double-click to select 'world_123', got %q", ce.SelectedText())
	}

	// Triple-click on line 0 (relY = 0)
	ce.SelectLineAt(0)
	if !ce.HasSelection() || ce.SelectedText() != "hello world_123\n" {
		t.Fatalf("expected triple-click to select full line 0, got %q", ce.SelectedText())
	}
}

func TestEditorWordMoveLineRegexFormatAndQueue(t *testing.T) {
	// Word navigation, word delete, line move
	ce := NewCodeEditor("alpha beta gamma\nsecond line\n", ".go", 60, 10)
	ce.MoveWordRight()
	if ce.Col != 6 {
		t.Fatalf("expected Col=6 after MoveWordRight, got %d", ce.Col)
	}
	ce.SelectMoveWordRight()
	if ce.SelectedText() != "beta " {
		t.Fatalf("expected selected 'beta ', got %q", ce.SelectedText())
	}
	ce.MoveWordLeft()
	ce.MoveWordRight()
	ce.DeleteWordBackward()
	if ce.Value() != "alpha gamma\nsecond line\n" {
		t.Fatalf("after DeleteWordBackward, got %q", ce.Value())
	}

	// MoveLines down
	ce.Row = 0
	ce.Col = 0
	ce.MoveLines(true)
	if ce.Value() != "second line\nalpha gamma\n" || ce.Row != 1 {
		t.Fatalf("after MoveLines(true), got %q row=%d", ce.Value(), ce.Row)
	}

	// Regex & Case-sensitive search
	ce.SetValue("Foo\nfoo\nf123o\n")
	if ok, err := ce.FindNextOpts(`f\d+o`, true, true); err != nil || !ok || ce.Row != 2 {
		t.Fatalf("expected regex FindNextOpts at row 2, got ok=%v row=%d err=%v", ok, ce.Row, err)
	}

	// FormatBuffer (JSON)
	je := NewCodeEditor(`{"b":1,"a":2}`, ".json", 60, 10)
	if _, err := je.FormatBuffer(); err != nil {
		t.Fatalf("FormatBuffer JSON failed: %v", err)
	}
	if je.Value() != "{\n  \"a\": 2,\n  \"b\": 1\n}\n" {
		t.Fatalf("unexpected formatted JSON: %q", je.Value())
	}

	// FormatStringsPreview
	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "str.bin")
	_ = os.WriteFile(binPath, []byte{0x00, 0x01, 'H', 'e', 'l', 'l', 'o', 'W', 'o', 'r', 'l', 'd', 0x00}, 0o644)
	sLines, _, ok := formatStringsPreview(binPath, 0, 4096)
	if !ok || len(sLines) < 2 {
		t.Fatalf("expected strings preview >= 2 lines, got ok=%v len=%d", ok, len(sLines))
	}

	// TransferQueue enqueue when Progress.Active
	m := NewModel(tmp)
	m.Progress.Active = true
	src := filepath.Join(tmp, "a.txt")
	_ = os.WriteFile(src, []byte("hi"), 0o644)
	m.startTransferOp("Copie", []string{src}, tmp, true, false)
	if len(m.TransferQueue) != 1 {
		t.Fatalf("expected 1 queued transfer, got %d", len(m.TransferQueue))
	}
}

func TestEditorExplorerAndSFTPHitTargets(t *testing.T) {
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "sub")
	_ = os.MkdirAll(sub, 0o755)
	f1 := filepath.Join(tmp, "a.txt")
	f2 := filepath.Join(sub, "b.txt")
	_ = os.WriteFile(f1, []byte("file a"), 0o644)
	_ = os.WriteFile(f2, []byte("file b"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m.openEditor(f1)

	// Ctrl+B opens IDE file explorer in editor
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if !m.Editor.ExplorerOpen || len(m.Editor.ExplorerEntries) == 0 {
		t.Fatalf("expected ExplorerOpen with entries")
	}
	// Find "sub" and open it, then open "b.txt"
	for i, e := range m.Editor.ExplorerEntries {
		if e.Name == "sub" {
			m.openExplorerEntry(i)
			break
		}
	}
	for i, e := range m.Editor.ExplorerEntries {
		if e.Name == "b.txt" {
			m.openExplorerEntry(i)
			break
		}
	}
	if m.Editor.Path != f2 || m.Editor.Code.Value() != "file b" {
		t.Fatalf("expected editor to open %s, got %s (%q)", f2, m.Editor.Path, m.Editor.Code.Value())
	}

	// Verify ModalSFTP hit targets match new [Tunnels t] / [Édit e] layout
	m.Modal = ModalSFTP
	m.rebuildLayout()
	bw, bh := 78, 20
	ix := (m.Width-bw)/2 + 3
	btnY := (m.Height-bh)/2 + bh - 3
	if ht := m.hitTest(ix+18, btnY); ht == nil || ht.Action != "tunnels" {
		t.Fatalf("expected hit target 'tunnels' at ix+18, got %+v", ht)
	}
	if ht := m.hitTest(ix+48, btnY); ht == nil || ht.Action != "edit" {
		t.Fatalf("expected hit target 'edit' at ix+48, got %+v", ht)
	}
}

func TestSFTPFormCursorPasteAndExplorerBack(t *testing.T) {
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "child")
	_ = os.MkdirAll(sub, 0o755)
	f := filepath.Join(sub, "note.txt")
	_ = os.WriteFile(f, []byte("hi"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m.openEditor(f)

	// Open Explorer (Ctrl+B): should include ".." and go back to tmp on Left
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if len(m.Editor.ExplorerEntries) == 0 || m.Editor.ExplorerEntries[0].Name != ".." {
		t.Fatalf("expected '..' first entry in Explorer, got %+v", m.Editor.ExplorerEntries)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.Editor.ExplorerDir != tmp {
		t.Fatalf("expected Left in explorer to go to %s, got %s", tmp, m.Editor.ExplorerDir)
	}

	// Test SFTP connection editor cursor navigation + PasteMsg
	m.Modal = ModalSFTP
	m.SFTPUI.Adding = true
	m.SFTPUI.FieldIdx = 1
	m.SFTPUI.Fields[1] = "10.0.2"
	m.SFTPUI.FieldCursor = len([]rune("10.0.2"))
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m.Update(tea.PasteMsg{Content: "0."})
	if m.SFTPUI.Fields[1] != "10.0.0.2" {
		t.Fatalf("expected '10.0.0.2' after Left+PasteMsg, got %q", m.SFTPUI.Fields[1])
	}

	// Test PasteMsg in ModalFilter (m.Input)
	m.openModal(ModalFilter, "Filtrer", "", nil)
	m.Update(tea.PasteMsg{Content: "abc"})
	if m.Input.Value() != "abc" {
		t.Fatalf("expected ModalFilter Input='abc', got %q", m.Input.Value())
	}
}

func TestEditorExplorerCreateDirFileAndContextMenu(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "init.txt")
	_ = os.WriteFile(f, []byte("init"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m.openEditor(f)

	// Open Explorer and create a folder via F7
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyF7})
	for _, r := range "newdir" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if st, err := os.Stat(filepath.Join(tmp, "newdir")); err != nil || !st.IsDir() {
		t.Fatalf("expected newdir folder created, err=%v", err)
	}

	// Create a file via 'n', verify Backspace works in ExplorerInputMode
	m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	for _, r := range "created.txtx" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.Editor.ExplorerInput != "created.txt" {
		t.Fatalf("expected Backspace in ExplorerInputMode to yield 'created.txt', got %q", m.Editor.ExplorerInput)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, err := os.Stat(filepath.Join(tmp, "created.txt")); err != nil {
		t.Fatalf("expected created.txt created, err=%v", err)
	}

	// Context menu opens for explorer and hitTest prioritizes ctx_item over editor_explorer_row
	m.openExplorerContextMenu(10, 10, 1)
	m.rebuildLayout()
	if !m.CtxMenu.Open || len(m.CtxMenu.Items) < 4 {
		t.Fatalf("expected explorer CtxMenu open with items, got open=%v len=%d", m.CtxMenu.Open, len(m.CtxMenu.Items))
	}
	if ht := m.hitTest(12, 11); ht == nil || ht.Kind != "ctx_item" || ht.Action != "exp_newfile" {
		t.Fatalf("expected ctx_item 'exp_newfile' at (12,11), got %+v", ht)
	}
	// Clicking ctx_item activates ExplorerInputMode="newfile"
	m.Update(tea.MouseClickMsg{X: 12, Y: 11, Button: tea.MouseLeft})
	if m.CtxMenu.Open || m.Editor.ExplorerInputMode != "newfile" {
		t.Fatalf("expected click on 'Nouveau fichier' to open newfile input, CtxOpen=%v mode=%q",
			m.CtxMenu.Open, m.Editor.ExplorerInputMode)
	}
}

func TestConfirmDeleteEverywhere(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "keep.txt")
	_ = os.WriteFile(f, []byte("keep"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m.openEditor(f)
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	// Select keep.txt (index 1 after "..")
	for i, e := range m.Editor.ExplorerEntries {
		if e.Name == "keep.txt" {
			m.Editor.ExplorerCursor = i
			break
		}
	}

	// Pressing Delete enters confirm_del without deleting immediately
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.Editor.ExplorerInputMode != "confirm_del" {
		t.Fatalf("expected confirm_del mode, got %q", m.Editor.ExplorerInputMode)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatalf("file should not be deleted before confirmation: %v", err)
	}
	// Pressing 'n' cancels
	m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if m.Editor.ExplorerInputMode != "" {
		t.Fatalf("expected confirm_del cleared on 'n'")
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatalf("file should still exist after cancel: %v", err)
	}
}

func TestEditorDeleteLine(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "del.txt")
	_ = os.WriteFile(f, []byte("alpha\nbeta\ngamma\n"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openEditor(f)

	// Move to line 1 ("beta") and delete with Alt+K
	m.Editor.Code.Row = 1
	m.Editor.Code.Col = 2
	m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModAlt})
	if m.Editor.Code.Value() != "alpha\ngamma\n" {
		t.Fatalf("expected 'alpha\\ngamma\\n', got %q", m.Editor.Code.Value())
	}

	// Undo restores "beta"
	m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if m.Editor.Code.Value() != "alpha\nbeta\ngamma\n" {
		t.Fatalf("undo failed, got %q", m.Editor.Code.Value())
	}
}

func TestEditorEncodingMenuAndSave(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "bom.txt")
	_ = os.WriteFile(f, []byte{0xEF, 0xBB, 0xBF, 'h', 'i'}, 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.openEditor(f)

	if m.Editor.Encoding != "utf8-bom" {
		t.Fatalf("expected utf8-bom on open, got %q", m.Editor.Encoding)
	}

	// Open encoding menu with F8 and pick 1 (UTF-8 sans BOM)
	m.Update(tea.KeyPressMsg{Code: tea.KeyF8})
	if !m.Editor.EncodingMenuOpen {
		t.Fatalf("expected EncodingMenuOpen true after F8")
	}
	m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	if m.Editor.EncodingMenuOpen || m.Editor.Encoding != "utf8" || !m.Editor.Dirty {
		t.Fatalf("expected utf8 & Dirty=true, got enc=%q dirty=%v open=%v", m.Editor.Encoding, m.Editor.Dirty, m.Editor.EncodingMenuOpen)
	}
	if !m.saveEditor() {
		t.Fatalf("saveEditor failed")
	}
	raw, _ := os.ReadFile(f)
	if string(raw) != "hi" {
		t.Fatalf("expected BOM stripped on save, got %x", raw)
	}
}

func TestEditorTabsAndEOL(t *testing.T) {
	tmp := t.TempDir()
	f1 := filepath.Join(tmp, "a.txt")
	f2 := filepath.Join(tmp, "b.txt")
	_ = os.WriteFile(f1, []byte("one\ntwo"), 0o644)
	_ = os.WriteFile(f2, []byte("three\nfour"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.openEditor(f1)
	m.openEditor(f2)
	if len(m.Editor.Tabs) != 2 || m.Editor.ActiveTab != 1 || m.Editor.FileName != "b.txt" {
		t.Fatalf("expected 2 tabs with b.txt active, got len=%d active=%d name=%q", len(m.Editor.Tabs), m.Editor.ActiveTab, m.Editor.FileName)
	}

	// Switch to tab 0, toggle CRLF with Alt+L, save
	m.switchEditorTab(0)
	if m.Editor.FileName != "a.txt" {
		t.Fatalf("expected a.txt active, got %q", m.Editor.FileName)
	}
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModAlt})
	if !m.Editor.UseCRLF || !m.Editor.Dirty {
		t.Fatalf("expected UseCRLF=true and Dirty=true")
	}
	if !m.saveEditor() {
		t.Fatalf("saveEditor failed")
	}
	raw, _ := os.ReadFile(f1)
	if string(raw) != "one\r\ntwo" {
		t.Fatalf("expected CRLF saved, got %q", string(raw))
	}

	// Close tab 0 -> b.txt remains open
	m.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if len(m.Editor.Tabs) != 1 || m.Editor.FileName != "b.txt" || m.Modal != ModalEditor {
		t.Fatalf("expected 1 tab b.txt open, got len=%d name=%q modal=%v", len(m.Editor.Tabs), m.Editor.FileName, m.Modal)
	}

	// Max 7 tabs limit
	for i := 0; i < 10; i++ {
		m.newEditorTab()
	}
	if len(m.Editor.Tabs) != maxEditorTabs {
		t.Fatalf("expected max %d tabs, got %d", maxEditorTabs, len(m.Editor.Tabs))
	}

	// AutoSaveOnFocus saves dirty file on BlurMsg and tab switch
	m.switchEditorTab(0)
	m.AutoSaveOnFocus = false
	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt})
	if !m.AutoSaveOnFocus {
		t.Fatalf("expected Alt+A to enable AutoSaveOnFocus")
	}
	m.Editor.Code.SetValue("autosaved!")
	m.updateEditorDirty()
	m.Update(tea.BlurMsg{})
	if m.Editor.Dirty {
		t.Fatalf("expected BlurMsg to auto-save and clear Dirty")
	}
	savedBytes, _ := os.ReadFile(f2)
	if string(savedBytes) != "autosaved!" {
		t.Fatalf("expected f2 saved on blur, got %q", string(savedBytes))
	}
}

func TestEditorWrapWhitespaceIndentBracketSortLint(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "test.json")
	_ = os.WriteFile(f, []byte("{\"a\": [1, 2]}\n"), 0o644)

	m := NewModel(tmp)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openEditor(f)

	// WordWrap, Whitespace, Indent toggles
	m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModAlt})
	m.Update(tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
	m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
	if !m.Editor.Code.WordWrap || !m.Editor.Code.ShowWhitespace || m.Editor.Code.IndentSize != 4 {
		t.Fatalf("expected wrap/ws/indent=4, got wrap=%v ws=%v ind=%d", m.Editor.Code.WordWrap, m.Editor.Code.ShowWhitespace, m.Editor.Code.IndentSize)
	}

	// Matching bracket jump: '{' at (0,0) -> '}' at (0,12)
	m.Editor.Code.Row, m.Editor.Code.Col = 0, 0
	if !m.Editor.Code.JumpToMatchingBracket() || m.Editor.Code.Col != 12 {
		t.Fatalf("expected JumpToMatchingBracket col=12, got col=%d", m.Editor.Code.Col)
	}

	// SortLines + dedup
	m.Editor.Code.SetValue("b\na\nb\n")
	m.Editor.Code.SortLines(true)
	if m.Editor.Code.Value() != "\na\nb" {
		t.Fatalf("expected sorted dedup lines, got %q", m.Editor.Code.Value())
	}

	// AddNextOccurrence + CountMatches
	m.Editor.Code.SetValue("foo bar foo\nfoo")
	m.Editor.Code.Row, m.Editor.Code.Col = 0, 1
	if cnt := m.Editor.Code.AddNextOccurrence(); cnt != 1 {
		t.Fatalf("expected 1 spot on first AddNextOccurrence, got %d", cnt)
	}
	if cnt := m.Editor.Code.AddNextOccurrence(); cnt != 2 {
		t.Fatalf("expected 2 spots on second AddNextOccurrence, got %d", cnt)
	}
	cur, tot := m.Editor.Code.CountMatches("foo", true, false)
	if tot != 3 || cur < 1 {
		t.Fatalf("expected CountMatches (cur>=1, tot=3), got cur=%d tot=%d", cur, tot)
	}

	// WrapCol limit wraps line into multiple visual lines
	m.Editor.Code.SetValue("1234567890123456789012345")
	m.Editor.Code.WordWrap = true
	m.Editor.Code.WrapCol = 10
	if vls := m.Editor.Code.visualLines(m.Editor.Code.effectiveWrapWidth()); len(vls) != 3 {
		t.Fatalf("expected 3 wrapped visual lines at WrapCol=10, got %d", len(vls))
	}

	// Ctrl+T creates a new tab and Alt+Left switches back
	m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	if len(m.Editor.Tabs) != 2 || m.Editor.FileName != "Sans titre" {
		t.Fatalf("expected Ctrl+T to create 'Sans titre' tab, got len=%d name=%q", len(m.Editor.Tabs), m.Editor.FileName)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	if m.Editor.ActiveTab != 0 {
		t.Fatalf("expected Alt+Left to switch back to tab 0, got %d", m.Editor.ActiveTab)
	}
}
