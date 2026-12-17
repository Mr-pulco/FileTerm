package ui

import (
	"encoding/json"
	"fmt"
	"go/format"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type editorSnapshot struct {
	Lines [][]rune
	Row   int
	Col   int
}

type editorOccur struct {
	Row int
	Col int
}

// CodeEditor is a lightweight code editor with auto-closing pairs,
// smart auto-indentation, undo/redo, search/replace, multi-occurrence editing, and syntax highlighting.
type CodeEditor struct {
	Lines     [][]rune
	Row       int
	Col       int
	ScrollY   int
	ScrollX   int
	Width     int
	Height    int
	Ext       string
	undoStack []editorSnapshot
	redoStack []editorSnapshot

	MultiActive   bool
	MultiSelected bool
	MultiQuery    string
	MultiLen      int
	MultiOffset   int
	MultiSpots    []editorOccur
	MultiPrimary  int

	AllSelected  bool
	SelActive    bool
	SelAnchorRow int
	SelAnchorCol int
	PassiveQuery string

	WordWrap       bool
	WrapCol        int
	ShowWhitespace bool
	IndentSize     int
	IndentTabs     bool
}

func (e CodeEditor) effectiveWrapWidth() int {
	tw := e.textWidth()
	if e.WrapCol > 0 && e.WrapCol < tw {
		return e.WrapCol
	}
	return tw
}

type visLine struct {
	row      int
	startCol int
	endCol   int
	isFirst  bool
}

// IndentUnit returns the configured indentation string ("  ", "    ", or "\t").
func (e *CodeEditor) IndentUnit() string {
	if e.IndentTabs {
		return "\t"
	}
	n := e.IndentSize
	if n != 4 {
		n = 2
	}
	return strings.Repeat(" ", n)
}

// IndentLabel returns a compact label for the current indentation mode.
func (e *CodeEditor) IndentLabel() string {
	if e.IndentTabs {
		return "Tab"
	}
	if e.IndentSize == 4 {
		return "4 esp"
	}
	return "2 esp"
}

// NewCodeEditor initializes a CodeEditor with text content and file extension.
func NewCodeEditor(content, ext string, width, height int) CodeEditor {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "")
	rawLines := strings.Split(normalized, "\n")
	lines := make([][]rune, len(rawLines))
	for i, l := range rawLines {
		lines[i] = []rune(l)
	}
	if len(lines) == 0 {
		lines = [][]rune{{}}
	}
	return CodeEditor{
		Lines:      lines,
		Ext:        strings.ToLower(ext),
		Width:      width,
		Height:     height,
		IndentSize: 2,
	}
}

func cloneLines(lines [][]rune) [][]rune {
	cp := make([][]rune, len(lines))
	for i, l := range lines {
		cp[i] = append([]rune(nil), l...)
	}
	return cp
}

func (e *CodeEditor) pushUndo() {
	snap := editorSnapshot{
		Lines: cloneLines(e.Lines),
		Row:   e.Row,
		Col:   e.Col,
	}
	e.undoStack = append(e.undoStack, snap)
	if len(e.undoStack) > 100 {
		e.undoStack = e.undoStack[len(e.undoStack)-100:]
	}
	e.redoStack = nil
}

// Undo reverts the last edit.
func (e *CodeEditor) Undo() bool {
	if len(e.undoStack) == 0 {
		return false
	}
	e.redoStack = append(e.redoStack, editorSnapshot{
		Lines: cloneLines(e.Lines),
		Row:   e.Row,
		Col:   e.Col,
	})
	last := e.undoStack[len(e.undoStack)-1]
	e.undoStack = e.undoStack[:len(e.undoStack)-1]
	e.Lines = last.Lines
	e.Row = last.Row
	e.Col = last.Col
	e.ClearSelection()
	e.ClearMultiOccurrences()
	e.ensureVisible()
	return true
}

// Redo reapplies the last undone edit.
func (e *CodeEditor) Redo() bool {
	if len(e.redoStack) == 0 {
		return false
	}
	e.undoStack = append(e.undoStack, editorSnapshot{
		Lines: cloneLines(e.Lines),
		Row:   e.Row,
		Col:   e.Col,
	})
	last := e.redoStack[len(e.redoStack)-1]
	e.redoStack = e.redoStack[:len(e.redoStack)-1]
	e.Lines = last.Lines
	e.Row = last.Row
	e.Col = last.Col
	e.ClearSelection()
	e.ClearMultiOccurrences()
	e.ensureVisible()
	return true
}

// FindNext searches for query starting after the current cursor position (wrapping around).
func (e *CodeEditor) FindNext(query string) bool {
	if query == "" {
		return false
	}
	qLower := strings.ToLower(query)
	n := len(e.Lines)
	for offset := 0; offset <= n; offset++ {
		r := (e.Row + offset) % n
		lineStr := strings.ToLower(string(e.Lines[r]))
		startCol := 0
		if offset == 0 {
			// Start searching after current Col in byte offset
			byteOff := len(string(e.Lines[r][:e.Col]))
			if byteOff < len(lineStr) {
				startCol = byteOff + 1
			} else {
				continue
			}
		}
		if idx := strings.Index(lineStr[startCol:], qLower); idx >= 0 {
			bytePos := startCol + idx
			runeCol := len([]rune(lineStr[:bytePos]))
			e.Row = r
			e.Col = runeCol
			e.ensureVisible()
			return true
		}
	}
	return false
}

// ReplaceCurrent replaces the match at the cursor if it matches query, then jumps to next.
func (e *CodeEditor) ReplaceCurrent(query, repl string) bool {
	if query == "" {
		return false
	}
	qRunes := []rune(query)
	line := e.Lines[e.Row]
	if e.Col+len(qRunes) <= len(line) && strings.EqualFold(string(line[e.Col:e.Col+len(qRunes)]), query) {
		e.pushUndo()
		rRunes := []rune(repl)
		newLine := make([]rune, 0, len(line)-len(qRunes)+len(rRunes))
		newLine = append(newLine, line[:e.Col]...)
		newLine = append(newLine, rRunes...)
		newLine = append(newLine, line[e.Col+len(qRunes):]...)
		e.Lines[e.Row] = newLine
		e.Col += len(rRunes)
		e.ensureVisible()
		e.FindNext(query)
		return true
	}
	return e.FindNext(query)
}

// ReplaceAll replaces all case-insensitive occurrences of query with repl.
func (e *CodeEditor) ReplaceAll(query, repl string) int {
	if query == "" {
		return 0
	}
	qLower := strings.ToLower(query)
	qRunesLen := len([]rune(query))
	rRunes := []rune(repl)
	count := 0
	pushed := false

	for r, line := range e.Lines {
		s := string(line)
		sLower := strings.ToLower(s)
		if !strings.Contains(sLower, qLower) {
			continue
		}
		if !pushed {
			e.pushUndo()
			pushed = true
		}
		var out []rune
		i := 0
		for i < len(line) {
			if i+qRunesLen <= len(line) && strings.EqualFold(string(line[i:i+qRunesLen]), query) {
				out = append(out, rRunes...)
				i += qRunesLen
				count++
			} else {
				out = append(out, line[i])
				i++
			}
		}
		e.Lines[r] = out
	}
	e.ensureVisible()
	return count
}

// SetSize updates the viewport dimensions.
func (e *CodeEditor) SetSize(w, h int) {
	if w < 10 {
		w = 10
	}
	if h < 3 {
		h = 3
	}
	e.Width = w
	e.Height = h
	e.ensureVisible()
}

// Value returns the full text joined by LF.
func (e *CodeEditor) Value() string {
	out := make([]string, len(e.Lines))
	for i, l := range e.Lines {
		out[i] = string(l)
	}
	return strings.Join(out, "\n")
}

// SetValue replaces the editor content and clamps the cursor.
func (e *CodeEditor) SetValue(content string) {
	rawLines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	lines := make([][]rune, len(rawLines))
	for i, l := range rawLines {
		lines[i] = []rune(l)
	}
	if len(lines) == 0 {
		lines = [][]rune{{}}
	}
	e.Lines = lines
	e.Row = 0
	e.Col = 0
	e.ScrollY = 0
	e.ScrollX = 0
	e.ClearSelection()
	e.ClearMultiOccurrences()
}

// HasSelection reports whether any text (all or a range) is selected.
func (e *CodeEditor) HasSelection() bool {
	if e.AllSelected {
		return true
	}
	if !e.SelActive {
		return false
	}
	return e.SelAnchorRow != e.Row || e.SelAnchorCol != e.Col
}

// ClearSelection clears any active selection.
func (e *CodeEditor) ClearSelection() {
	e.AllSelected = false
	e.SelActive = false
}

// SelectAll selects the entire text in the editor.
func (e *CodeEditor) SelectAll() {
	e.ClearMultiOccurrences()
	e.SelActive = false
	e.AllSelected = true
}

// SelectionRange returns the ordered (startRow, startCol, endRow, endCol) of the current selection.
func (e *CodeEditor) SelectionRange() (r1, c1, r2, c2 int, ok bool) {
	if e.AllSelected {
		lastR := len(e.Lines) - 1
		return 0, 0, lastR, len(e.Lines[lastR]), true
	}
	if !e.SelActive || (e.SelAnchorRow == e.Row && e.SelAnchorCol == e.Col) {
		return 0, 0, 0, 0, false
	}
	r1, c1 = e.SelAnchorRow, e.SelAnchorCol
	r2, c2 = e.Row, e.Col
	if r1 > r2 || (r1 == r2 && c1 > c2) {
		r1, c1, r2, c2 = r2, c2, r1, c1
	}
	return r1, c1, r2, c2, true
}

// SelectedText returns the currently selected text.
func (e *CodeEditor) SelectedText() string {
	r1, c1, r2, c2, ok := e.SelectionRange()
	if !ok {
		return ""
	}
	if r1 == r2 {
		return string(e.Lines[r1][c1:c2])
	}
	var b strings.Builder
	b.WriteString(string(e.Lines[r1][c1:]))
	for r := r1 + 1; r < r2; r++ {
		b.WriteByte('\n')
		b.WriteString(string(e.Lines[r]))
	}
	b.WriteByte('\n')
	b.WriteString(string(e.Lines[r2][:c2]))
	return b.String()
}

func (e *CodeEditor) deleteSelectionNoUndo() bool {
	r1, c1, r2, c2, ok := e.SelectionRange()
	if !ok {
		e.ClearSelection()
		return false
	}
	if e.AllSelected {
		e.Lines = [][]rune{{}}
		e.Row = 0
		e.Col = 0
		e.ClearSelection()
		return true
	}
	before := append([]rune(nil), e.Lines[r1][:c1]...)
	after := append([]rune(nil), e.Lines[r2][c2:]...)
	merged := append(before, after...)
	newLines := make([][]rune, 0, len(e.Lines)-(r2-r1))
	newLines = append(newLines, e.Lines[:r1]...)
	newLines = append(newLines, merged)
	newLines = append(newLines, e.Lines[r2+1:]...)
	e.Lines = newLines
	e.Row = r1
	e.Col = c1
	e.ClearSelection()
	return true
}

// DeleteSelection deletes the selected range (pushing an undo snapshot).
func (e *CodeEditor) DeleteSelection() bool {
	if !e.HasSelection() {
		return false
	}
	e.pushUndo()
	e.deleteSelectionNoUndo()
	e.ensureVisible()
	return true
}

// ClearAll deletes all text in the editor (pushing an undo snapshot).
func (e *CodeEditor) ClearAll() {
	e.pushUndo()
	e.Lines = [][]rune{{}}
	e.Row = 0
	e.Col = 0
	e.ClearSelection()
	e.ensureVisible()
}

// LineCount returns the total number of lines.
func (e *CodeEditor) LineCount() int {
	return len(e.Lines)
}

func (e *CodeEditor) gutterWidth() int {
	digits := len(fmt.Sprintf("%d", len(e.Lines)))
	if digits < 2 {
		digits = 2
	}
	return digits + 2 // " 1 "
}

func (e *CodeEditor) textWidth() int {
	w := e.Width - e.gutterWidth()
	if w < 4 {
		w = 4
	}
	return w
}

func (e *CodeEditor) ensureVisible() {
	if e.Row < 0 {
		e.Row = 0
	}
	if e.Row >= len(e.Lines) {
		e.Row = len(e.Lines) - 1
	}
	if e.Col < 0 {
		e.Col = 0
	}
	if e.Col > len(e.Lines[e.Row]) {
		e.Col = len(e.Lines[e.Row])
	}

	tw := e.textWidth()
	if e.WordWrap {
		e.ScrollX = 0
		visIdx := e.visualRowOf(e.Row, e.Col, e.effectiveWrapWidth())
		if visIdx < e.ScrollY {
			e.ScrollY = visIdx
		}
		if visIdx >= e.ScrollY+e.Height {
			e.ScrollY = visIdx - e.Height + 1
		}
		if e.ScrollY < 0 {
			e.ScrollY = 0
		}
		return
	}

	if e.Row < e.ScrollY {
		e.ScrollY = e.Row
	}
	if e.Row >= e.ScrollY+e.Height {
		e.ScrollY = e.Row - e.Height + 1
	}
	if e.ScrollY < 0 {
		e.ScrollY = 0
	}

	if e.Col < e.ScrollX {
		e.ScrollX = e.Col
	}
	if e.Col >= e.ScrollX+tw {
		e.ScrollX = e.Col - tw + 1
	}
	if e.ScrollX < 0 {
		e.ScrollX = 0
	}
}

var autoPairs = map[rune]rune{
	'(':  ')',
	'{':  '}',
	'[':  ']',
	'"':  '"',
	'\'': '\'',
	'`':  '`',
}

var closingChars = map[rune]bool{
	')':  true,
	'}':  true,
	']':  true,
	'"':  true,
	'\'': true,
	'`':  true,
}

// InsertRune inserts a character with auto-closing pairs and skip-over.
// Control characters (< 0x20 or 0x7f) are ignored so binary/control bytes are never inserted.
func (e *CodeEditor) InsertRune(r rune) {
	if r < 0x20 || r == 0x7f || !unicode.IsPrint(r) && r != ' ' {
		return
	}
	if e.HasSelection() {
		e.DeleteSelection()
	}
	if e.MultiActive {
		e.MultiInsertRune(r)
		return
	}
	line := e.Lines[e.Row]

	// Skip-over if typing a closing delimiter that is already under cursor
	if closingChars[r] && e.Col < len(line) && line[e.Col] == r {
		e.Col++
		e.ensureVisible()
		return
	}

	// Auto-pair opening delimiter
	if closeR, isOpen := autoPairs[r]; isOpen {
		// For quotes, don't auto-pair if immediately preceded by an alphanumeric char (e.g. don't)
		if (r == '\'' || r == '"') && e.Col > 0 && unicode.IsLetter(line[e.Col-1]) {
			e.insertRawRune(r)
			return
		}
		newLine := make([]rune, 0, len(line)+2)
		newLine = append(newLine, line[:e.Col]...)
		newLine = append(newLine, r, closeR)
		newLine = append(newLine, line[e.Col:]...)
		e.pushUndo()
		e.Lines[e.Row] = newLine
		e.Col++
		e.ensureVisible()
		return
	}

	e.insertRawRune(r)
}

func (e *CodeEditor) insertRawRune(r rune) {
	if r < 0x20 || r == 0x7f {
		return
	}
	e.pushUndo()
	line := e.Lines[e.Row]
	newLine := make([]rune, 0, len(line)+1)
	newLine = append(newLine, line[:e.Col]...)
	newLine = append(newLine, r)
	newLine = append(newLine, line[e.Col:]...)
	e.Lines[e.Row] = newLine
	e.Col++
	e.ensureVisible()
}

// InsertString inserts a string (e.g. spaces/tab or pasted text) at the cursor.
func (e *CodeEditor) InsertString(s string) {
	if e.AllSelected {
		e.ClearAll()
	}
	for _, r := range s {
		if r == '\n' {
			e.InsertNewline()
		} else if r != '\r' {
			e.insertRawRune(r)
		}
	}
}

// Paste inserts arbitrary (possibly multi-line) text at the cursor with a single undo step.
func (e *CodeEditor) Paste(s string) {
	if s == "" {
		return
	}
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	// Filter control characters except newline and tab
	var clean strings.Builder
	clean.Grow(len(norm))
	for _, r := range norm {
		if r == '\n' || r == '\t' || (r >= 0x20 && r != 0x7f) {
			clean.WriteRune(r)
		}
	}
	text := clean.String()
	if text == "" {
		return
	}

	if e.MultiActive && !strings.Contains(text, "\n") {
		rs := []rune(text)
		if e.MultiSelected {
			e.multiApplyEdit(0, e.MultiLen, rs)
		} else {
			e.multiApplyEdit(e.MultiOffset, 0, rs)
		}
		return
	}
	e.ClearMultiOccurrences()

	e.pushUndo()
	if e.HasSelection() {
		e.deleteSelectionNoUndo()
	}

	parts := strings.Split(text, "\n")
	curLine := e.Lines[e.Row]
	before := append([]rune(nil), curLine[:e.Col]...)
	after := append([]rune(nil), curLine[e.Col:]...)

	if len(parts) == 1 {
		ins := []rune(parts[0])
		newLine := make([]rune, 0, len(before)+len(ins)+len(after))
		newLine = append(newLine, before...)
		newLine = append(newLine, ins...)
		newLine = append(newLine, after...)
		e.Lines[e.Row] = newLine
		e.Col += len(ins)
		e.ensureVisible()
		return
	}

	firstLine := append(before, []rune(parts[0])...)
	lastPart := []rune(parts[len(parts)-1])
	lastLine := append(append([]rune(nil), lastPart...), after...)

	newLines := make([][]rune, 0, len(e.Lines)+len(parts)-1)
	newLines = append(newLines, e.Lines[:e.Row]...)
	newLines = append(newLines, firstLine)
	for i := 1; i < len(parts)-1; i++ {
		newLines = append(newLines, []rune(parts[i]))
	}
	newLines = append(newLines, lastLine)
	newLines = append(newLines, e.Lines[e.Row+1:]...)

	e.Lines = newLines
	e.Row += len(parts) - 1
	e.Col = len(lastPart)
	e.ensureVisible()
}

// InsertNewline inserts a newline with smart auto-indentation and block expansion.
func (e *CodeEditor) InsertNewline() {
	if e.HasSelection() {
		e.DeleteSelection()
	}
	e.pushUndo()
	line := e.Lines[e.Row]
	before := line[:e.Col]
	after := line[e.Col:]

	// Compute leading whitespace of current line
	var indent []rune
	for _, r := range line {
		if r == ' ' || r == '\t' {
			indent = append(indent, r)
		} else {
			break
		}
	}

	// Check last non-space char before cursor
	var prevChar rune
	for i := len(before) - 1; i >= 0; i-- {
		if before[i] != ' ' && before[i] != '\t' {
			prevChar = before[i]
			break
		}
	}
	// Check first non-space char after cursor
	var nextChar rune
	for i := 0; i < len(after); i++ {
		if after[i] != ' ' && after[i] != '\t' {
			nextChar = after[i]
			break
		}
	}

	// Smart block expansion: {|} or [|] or (|) + Enter -> 3 lines
	isBlockPair := (prevChar == '{' && nextChar == '}') ||
		(prevChar == '[' && nextChar == ']') ||
		(prevChar == '(' && nextChar == ')')

	if isBlockPair {
		innerIndent := append(append([]rune(nil), indent...), ' ', ' ')
		closeLine := append(append([]rune(nil), indent...), after...)

		e.Lines[e.Row] = append([]rune(nil), before...)
		newLines := make([][]rune, 0, len(e.Lines)+2)
		newLines = append(newLines, e.Lines[:e.Row+1]...)
		newLines = append(newLines, innerIndent)
		newLines = append(newLines, closeLine)
		newLines = append(newLines, e.Lines[e.Row+1:]...)
		e.Lines = newLines
		e.Row++
		e.Col = len(innerIndent)
		e.ensureVisible()
		return
	}

	// Increase indent if line ends with {, [, (, or :
	extra := []rune(nil)
	if prevChar == '{' || prevChar == '[' || prevChar == '(' || prevChar == ':' {
		extra = []rune{' ', ' '}
	}

	newIndent := append(append([]rune(nil), indent...), extra...)
	nextLine := append(newIndent, after...)

	e.Lines[e.Row] = append([]rune(nil), before...)
	newLines := make([][]rune, 0, len(e.Lines)+1)
	newLines = append(newLines, e.Lines[:e.Row+1]...)
	newLines = append(newLines, nextLine)
	newLines = append(newLines, e.Lines[e.Row+1:]...)
	e.Lines = newLines
	e.Row++
	e.Col = len(newIndent)
	e.ensureVisible()
}

// Backspace deletes the character (or empty auto-pair) before the cursor.
// On a blank auto-indented line, it dedents or merges directly with the line above.
func (e *CodeEditor) Backspace() {
	if e.HasSelection() {
		e.DeleteSelection()
		return
	}
	if e.MultiActive {
		e.MultiBackspace()
		return
	}
	if e.Col == 0 && e.Row == 0 {
		return
	}
	e.pushUndo()
	if e.Col > 0 {
		line := e.Lines[e.Row]
		// Check if line up to cursor is purely whitespace and nothing follows
		onlyWS := e.Col == len(line)
		if onlyWS {
			for i := 0; i < e.Col; i++ {
				if line[i] != ' ' && line[i] != '\t' {
					onlyWS = false
					break
				}
			}
		}
		if onlyWS && e.Row > 0 {
			// Merge directly with previous line in a single Backspace
			prevLen := len(e.Lines[e.Row-1])
			e.Lines = append(e.Lines[:e.Row], e.Lines[e.Row+1:]...)
			e.Row--
			e.Col = prevLen
			e.ensureVisible()
			return
		}

		prev := line[e.Col-1]
		// Delete matching closing pair if cursor is right between () {} [] "" '' ``
		if closeR, isOpen := autoPairs[prev]; isOpen && e.Col < len(line) && line[e.Col] == closeR {
			newLine := make([]rune, 0, len(line)-2)
			newLine = append(newLine, line[:e.Col-1]...)
			newLine = append(newLine, line[e.Col+1:]...)
			e.Lines[e.Row] = newLine
			e.Col--
			e.ensureVisible()
			return
		}
		newLine := make([]rune, 0, len(line)-1)
		newLine = append(newLine, line[:e.Col-1]...)
		newLine = append(newLine, line[e.Col:]...)
		e.Lines[e.Row] = newLine
		e.Col--
		e.ensureVisible()
		return
	}
	if e.Row > 0 {
		prevLen := len(e.Lines[e.Row-1])
		e.Lines[e.Row-1] = append(e.Lines[e.Row-1], e.Lines[e.Row]...)
		e.Lines = append(e.Lines[:e.Row], e.Lines[e.Row+1:]...)
		e.Row--
		e.Col = prevLen
		e.ensureVisible()
	}
}

// Delete removes the character under the cursor.
func (e *CodeEditor) Delete() {
	if e.HasSelection() {
		e.DeleteSelection()
		return
	}
	if e.MultiActive {
		e.MultiDelete()
		return
	}
	line := e.Lines[e.Row]
	if e.Col == len(line) && e.Row == len(e.Lines)-1 {
		return
	}
	e.pushUndo()
	if e.Col < len(line) {
		newLine := make([]rune, 0, len(line)-1)
		newLine = append(newLine, line[:e.Col]...)
		newLine = append(newLine, line[e.Col+1:]...)
		e.Lines[e.Row] = newLine
		e.ensureVisible()
		return
	}
	if e.Row < len(e.Lines)-1 {
		e.Lines[e.Row] = append(line, e.Lines[e.Row+1]...)
		e.Lines = append(e.Lines[:e.Row+1], e.Lines[e.Row+2:]...)
		e.ensureVisible()
	}
}

// DuplicateLine duplicates the current line below (Ctrl+D).
func (e *CodeEditor) DuplicateLine() {
	e.pushUndo()
	dup := append([]rune(nil), e.Lines[e.Row]...)
	newLines := make([][]rune, 0, len(e.Lines)+1)
	newLines = append(newLines, e.Lines[:e.Row+1]...)
	newLines = append(newLines, dup)
	newLines = append(newLines, e.Lines[e.Row+1:]...)
	e.Lines = newLines
	e.Row++
	e.ensureVisible()
}

// DeleteLine deletes the current line or all selected lines (Ctrl+Shift+K).
func (e *CodeEditor) DeleteLine() {
	r1, _, r2, c2, ok := e.SelectionRange()
	if !ok {
		r1, r2 = e.Row, e.Row
	} else if c2 == 0 && r2 > r1 {
		r2--
	}
	e.pushUndo()
	e.AllSelected = false
	e.ClearSelection()
	if r1 == 0 && r2 >= len(e.Lines)-1 {
		e.Lines = [][]rune{{}}
		e.Row = 0
		e.Col = 0
		e.ensureVisible()
		return
	}
	newLines := make([][]rune, 0, len(e.Lines)-(r2-r1+1))
	newLines = append(newLines, e.Lines[:r1]...)
	newLines = append(newLines, e.Lines[r2+1:]...)
	e.Lines = newLines
	if r1 >= len(e.Lines) {
		e.Row = len(e.Lines) - 1
	} else {
		e.Row = r1
	}
	if e.Col > len(e.Lines[e.Row]) {
		e.Col = len(e.Lines[e.Row])
	}
	e.ensureVisible()
}

// ToggleComment toggles // or # or REM comment on the current line.
func (e *CodeEditor) ToggleComment() {
	e.pushUndo()
	prefix := "// "
	switch e.Ext {
	case ".py", ".sh", ".ps1", ".yaml", ".yml", ".toml", ".ini", ".conf":
		prefix = "# "
	case ".bat", ".cmd":
		prefix = "REM "
	}
	pRunes := []rune(prefix)
	line := e.Lines[e.Row]
	s := string(line)
	trimmed := strings.TrimLeft(s, " \t")
	indentLen := len([]rune(s)) - len([]rune(trimmed))
	if strings.HasPrefix(trimmed, strings.TrimSpace(prefix)) {
		cut := len(pRunes)
		if !strings.HasPrefix(trimmed, prefix) {
			cut = len([]rune(strings.TrimSpace(prefix)))
		}
		newLine := append([]rune(nil), line[:indentLen]...)
		rest := []rune(trimmed)
		if cut <= len(rest) {
			newLine = append(newLine, rest[cut:]...)
		}
		e.Lines[e.Row] = newLine
	} else {
		newLine := make([]rune, 0, len(line)+len(pRunes))
		newLine = append(newLine, line[:indentLen]...)
		newLine = append(newLine, pRunes...)
		newLine = append(newLine, line[indentLen:]...)
		e.Lines[e.Row] = newLine
	}
	e.ensureVisible()
}

func (e *CodeEditor) moveLeftNoClear() {
	if e.Col > 0 {
		e.Col--
	} else if e.Row > 0 {
		e.Row--
		e.Col = len(e.Lines[e.Row])
	}
	e.ensureVisible()
}

func (e *CodeEditor) moveRightNoClear() {
	if e.Col < len(e.Lines[e.Row]) {
		e.Col++
	} else if e.Row < len(e.Lines)-1 {
		e.Row++
		e.Col = 0
	}
	e.ensureVisible()
}

func (e *CodeEditor) moveUpNoClear(n int) {
	e.Row -= n
	e.ensureVisible()
}

func (e *CodeEditor) moveDownNoClear(n int) {
	e.Row += n
	e.ensureVisible()
}

func (e *CodeEditor) moveHomeNoClear() {
	indent := 0
	for _, r := range e.Lines[e.Row] {
		if r == ' ' || r == '\t' {
			indent++
		} else {
			break
		}
	}
	if e.Col != indent && indent > 0 {
		e.Col = indent
	} else {
		e.Col = 0
	}
	e.ensureVisible()
}

func (e *CodeEditor) moveEndNoClear() {
	e.Col = len(e.Lines[e.Row])
	e.ensureVisible()
}

// MoveLeft moves the cursor left one rune.
func (e *CodeEditor) MoveLeft() {
	e.ClearSelection()
	e.moveLeftNoClear()
}

// MoveRight moves the cursor right one rune.
func (e *CodeEditor) MoveRight() {
	e.ClearSelection()
	e.moveRightNoClear()
}

// MoveUp moves the cursor up by n lines.
func (e *CodeEditor) MoveUp(n int) {
	e.ClearSelection()
	e.moveUpNoClear(n)
}

// MoveDown moves the cursor down by n lines.
func (e *CodeEditor) MoveDown(n int) {
	e.ClearSelection()
	e.moveDownNoClear(n)
}

// MoveHome moves the cursor to the start of the line (smart toggle indent/0).
func (e *CodeEditor) MoveHome() {
	e.ClearSelection()
	e.moveHomeNoClear()
}

// MoveEnd moves the cursor to the end of the line.
func (e *CodeEditor) MoveEnd() {
	e.ClearSelection()
	e.moveEndNoClear()
}

func (e *CodeEditor) startOrExtendSel(move func()) {
	if e.AllSelected {
		e.AllSelected = false
		e.SelActive = true
		e.SelAnchorRow = 0
		e.SelAnchorCol = 0
	} else if !e.SelActive {
		e.SelActive = true
		e.SelAnchorRow = e.Row
		e.SelAnchorCol = e.Col
	}
	move()
	if e.Row == e.SelAnchorRow && e.Col == e.SelAnchorCol {
		e.SelActive = false
	}
}

// SelectMoveLeft extends selection left by one rune.
func (e *CodeEditor) SelectMoveLeft() { e.startOrExtendSel(e.moveLeftNoClear) }

// SelectMoveRight extends selection right by one rune.
func (e *CodeEditor) SelectMoveRight() { e.startOrExtendSel(e.moveRightNoClear) }

// SelectMoveUp extends selection up by n lines.
func (e *CodeEditor) SelectMoveUp(n int) {
	e.startOrExtendSel(func() { e.moveUpNoClear(n) })
}

// SelectMoveDown extends selection down by n lines.
func (e *CodeEditor) SelectMoveDown(n int) {
	e.startOrExtendSel(func() { e.moveDownNoClear(n) })
}

// SelectMoveHome extends selection to line start.
func (e *CodeEditor) SelectMoveHome() { e.startOrExtendSel(e.moveHomeNoClear) }

// SelectMoveEnd extends selection to line end.
func (e *CodeEditor) SelectMoveEnd() { e.startOrExtendSel(e.moveEndNoClear) }

// IndentLines indents or dedents the selected lines (or current line).
func (e *CodeEditor) IndentLines(dedent bool) {
	r1, _, r2, c2, ok := e.SelectionRange()
	if !ok {
		r1, r2 = e.Row, e.Row
	} else if c2 == 0 && r2 > r1 {
		r2--
	}
	e.pushUndo()
	indUnit := []rune(e.IndentUnit())
	step := len(indUnit)
	for r := r1; r <= r2; r++ {
		line := e.Lines[r]
		if dedent {
			cut := 0
			if len(line) > 0 && line[0] == '\t' {
				cut = 1
			} else {
				maxCut := e.IndentSize
				if maxCut != 4 {
					maxCut = 2
				}
				for cut < maxCut && cut < len(line) && line[cut] == ' ' {
					cut++
				}
			}
			if cut > 0 {
				e.Lines[r] = append([]rune(nil), line[cut:]...)
				if r == e.Row {
					e.Col -= cut
					if e.Col < 0 {
						e.Col = 0
					}
				}
				if e.SelActive && r == e.SelAnchorRow {
					e.SelAnchorCol -= cut
					if e.SelAnchorCol < 0 {
						e.SelAnchorCol = 0
					}
				}
			}
		} else {
			newLine := make([]rune, 0, step+len(line))
			newLine = append(newLine, indUnit...)
			newLine = append(newLine, line...)
			e.Lines[r] = newLine
			if r == e.Row {
				e.Col += step
			}
			if e.SelActive && r == e.SelAnchorRow {
				e.SelAnchorCol += step
			}
		}
	}
	e.ensureVisible()
}

func (e CodeEditor) visualLines(tw int) []visLine {
	if tw < 1 {
		tw = 1
	}
	out := make([]visLine, 0, len(e.Lines))
	for r, line := range e.Lines {
		if len(line) == 0 {
			out = append(out, visLine{row: r, startCol: 0, endCol: 0, isFirst: true})
			continue
		}
		for s := 0; s < len(line); s += tw {
			end := s + tw
			if end > len(line) {
				end = len(line)
			}
			out = append(out, visLine{row: r, startCol: s, endCol: end, isFirst: s == 0})
		}
	}
	return out
}

func (e CodeEditor) visualRowOf(row, col, tw int) int {
	if tw < 1 {
		tw = 1
	}
	vis := 0
	for r := 0; r < row && r < len(e.Lines); r++ {
		n := len(e.Lines[r])
		if n == 0 {
			vis++
		} else {
			vis += (n + tw - 1) / tw
		}
	}
	if row >= 0 && row < len(e.Lines) && col > 0 {
		n := len(e.Lines[row])
		if col > n {
			col = n
		}
		chunk := col / tw
		maxChunks := 0
		if n > 0 {
			maxChunks = (n - 1) / tw
		}
		if chunk > maxChunks {
			chunk = maxChunks
		}
		vis += chunk
	}
	return vis
}

func (e *CodeEditor) positionAt(relX, relY int) {
	if e.WordWrap {
		vlines := e.visualLines(e.effectiveWrapWidth())
		if len(vlines) == 0 {
			return
		}
		idx := e.ScrollY + relY
		if idx < 0 {
			idx = 0
		}
		if idx >= len(vlines) {
			idx = len(vlines) - 1
		}
		vl := vlines[idx]
		e.Row = vl.row
		col := vl.startCol + (relX - e.gutterWidth())
		if col < vl.startCol {
			col = vl.startCol
		}
		if col > vl.endCol {
			col = vl.endCol
		}
		e.Col = col
		e.ensureVisible()
		return
	}
	targetRow := e.ScrollY + relY
	if targetRow < 0 {
		targetRow = 0
	}
	if targetRow >= len(e.Lines) {
		targetRow = len(e.Lines) - 1
	}
	e.Row = targetRow
	col := e.ScrollX + (relX - e.gutterWidth())
	if col < 0 {
		col = 0
	}
	if col > len(e.Lines[e.Row]) {
		col = len(e.Lines[e.Row])
	}
	e.Col = col
	e.ensureVisible()
}

// ClickAt positions the cursor from coordinates relative to the editor viewport.
func (e *CodeEditor) ClickAt(relX, relY int) {
	e.ClearSelection()
	e.ClearMultiOccurrences()
	e.positionAt(relX, relY)
}

// DragTo extends selection while dragging the mouse in the editor viewport.
func (e *CodeEditor) DragTo(relX, relY int) {
	e.startOrExtendSel(func() { e.positionAt(relX, relY) })
}

// SelectWordAt selects the word under (relX, relY) on double-click.
func (e *CodeEditor) SelectWordAt(relX, relY int) {
	e.ClearMultiOccurrences()
	e.ClearSelection()
	e.positionAt(relX, relY)
	line := e.Lines[e.Row]
	if len(line) == 0 {
		return
	}
	pos := e.Col
	if pos >= len(line) {
		pos = len(line) - 1
	}
	if isOccurWordChar(line[pos]) {
		start := pos
		for start > 0 && isOccurWordChar(line[start-1]) {
			start--
		}
		end := pos + 1
		for end < len(line) && isOccurWordChar(line[end]) {
			end++
		}
		e.SelActive = true
		e.SelAnchorRow = e.Row
		e.SelAnchorCol = start
		e.Col = end
	} else if e.Col < len(line) {
		e.SelActive = true
		e.SelAnchorRow = e.Row
		e.SelAnchorCol = e.Col
		e.Col = e.Col + 1
	}
	e.ensureVisible()
}

// SelectLineAt selects the entire line at relY on triple-click.
func (e *CodeEditor) SelectLineAt(relY int) {
	e.ClearMultiOccurrences()
	e.ClearSelection()
	targetRow := e.ScrollY + relY
	if targetRow < 0 {
		targetRow = 0
	}
	if targetRow >= len(e.Lines) {
		targetRow = len(e.Lines) - 1
	}
	e.SelActive = true
	e.SelAnchorRow = targetRow
	e.SelAnchorCol = 0
	if targetRow < len(e.Lines)-1 {
		e.Row = targetRow + 1
		e.Col = 0
	} else {
		e.Row = targetRow
		e.Col = len(e.Lines[targetRow])
	}
	e.ensureVisible()
}

// GoToLine moves the cursor to a 1-based line and column number.
func (e *CodeEditor) GoToLine(lineNum, colNum int) {
	e.ClearSelection()
	e.ClearMultiOccurrences()
	if lineNum < 1 {
		lineNum = 1
	}
	if lineNum > len(e.Lines) {
		lineNum = len(e.Lines)
	}
	e.Row = lineNum - 1
	if colNum < 1 {
		colNum = 1
	}
	e.Col = colNum - 1
	if e.Col > len(e.Lines[e.Row]) {
		e.Col = len(e.Lines[e.Row])
	}
	e.ensureVisible()
}

func isOccurWordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

// WordAtCursor returns the identifier/word under or immediately before the cursor and its start column.
func (e *CodeEditor) WordAtCursor() (string, int) {
	if e.Row < 0 || e.Row >= len(e.Lines) {
		return "", 0
	}
	line := e.Lines[e.Row]
	if len(line) == 0 {
		return "", 0
	}
	pos := e.Col
	if pos >= len(line) || !isOccurWordChar(line[pos]) {
		if pos > 0 && isOccurWordChar(line[pos-1]) {
			pos--
		} else {
			return "", 0
		}
	}
	start := pos
	for start > 0 && isOccurWordChar(line[start-1]) {
		start--
	}
	end := pos + 1
	for end < len(line) && isOccurWordChar(line[end]) {
		end++
	}
	return string(line[start:end]), start
}

// ClearMultiOccurrences exits multi-occurrence editing mode.
func (e *CodeEditor) ClearMultiOccurrences() {
	e.MultiActive = false
	e.MultiSelected = false
	e.MultiQuery = ""
	e.MultiLen = 0
	e.MultiOffset = 0
	e.MultiSpots = nil
	e.MultiPrimary = 0
}

// StartMultiOccurrences selects all whole-word occurrences of the word at the cursor.
func (e *CodeEditor) StartMultiOccurrences() int {
	word, _ := e.WordAtCursor()
	if word == "" {
		return 0
	}
	return e.StartMultiOccurrencesFor(word, true)
}

// StartMultiOccurrencesFor selects all occurrences of query in the document for live simultaneous editing.
func (e *CodeEditor) StartMultiOccurrencesFor(query string, wholeWord bool) int {
	qRunes := []rune(query)
	if len(qRunes) == 0 {
		return 0
	}
	qLen := len(qRunes)
	var spots []editorOccur
	primary := 0
	foundExact := false

	for r, line := range e.Lines {
		for c := 0; c <= len(line)-qLen; {
			match := true
			for k := 0; k < qLen; k++ {
				if line[c+k] != qRunes[k] {
					match = false
					break
				}
			}
			if match && wholeWord {
				if c > 0 && isOccurWordChar(line[c-1]) {
					match = false
				}
				if c+qLen < len(line) && isOccurWordChar(line[c+qLen]) {
					match = false
				}
			}
			if match {
				if !foundExact && r == e.Row && e.Col >= c && e.Col <= c+qLen {
					primary = len(spots)
					foundExact = true
				}
				spots = append(spots, editorOccur{Row: r, Col: c})
				c += qLen
			} else {
				c++
			}
		}
	}

	if len(spots) == 0 {
		return 0
	}

	e.MultiActive = true
	e.MultiSelected = true
	e.MultiQuery = query
	e.MultiLen = qLen
	e.MultiOffset = qLen
	e.MultiSpots = spots
	e.MultiPrimary = primary
	e.Row = spots[primary].Row
	e.Col = spots[primary].Col + qLen
	e.ensureVisible()
	return len(spots)
}

func (e *CodeEditor) multiApplyEdit(startOffset, delLen int, insert []rune) {
	if !e.MultiActive || len(e.MultiSpots) == 0 {
		return
	}
	e.pushUndo()
	delta := len(insert) - delLen

	// Process each row's spots right-to-left so earlier column indices remain valid during splicing,
	// then update each spot's Col by idxInRow * delta.
	i := 0
	for i < len(e.MultiSpots) {
		row := e.MultiSpots[i].Row
		j := i
		for j < len(e.MultiSpots) && e.MultiSpots[j].Row == row {
			j++
		}
		line := e.Lines[row]
		for k := j - 1; k >= i; k-- {
			pos := e.MultiSpots[k].Col + startOffset
			if pos < 0 {
				pos = 0
			}
			if pos > len(line) {
				pos = len(line)
			}
			end := pos + delLen
			if end > len(line) {
				end = len(line)
			}
			newLine := make([]rune, 0, len(line)-(end-pos)+len(insert))
			newLine = append(newLine, line[:pos]...)
			newLine = append(newLine, insert...)
			newLine = append(newLine, line[end:]...)
			line = newLine
		}
		e.Lines[row] = line
		for k := i; k < j; k++ {
			e.MultiSpots[k].Col += (k - i) * delta
		}
		i = j
	}

	e.MultiLen += delta
	if e.MultiLen < 0 {
		e.MultiLen = 0
	}
	e.MultiOffset = startOffset + len(insert)
	if e.MultiOffset < 0 {
		e.MultiOffset = 0
	}
	if e.MultiOffset > e.MultiLen {
		e.MultiOffset = e.MultiLen
	}
	e.MultiSelected = false

	p := e.MultiSpots[e.MultiPrimary]
	e.Row = p.Row
	e.Col = p.Col + e.MultiOffset
	e.ensureVisible()
}

// MultiInsertRune inserts a rune across all active occurrence cursors.
func (e *CodeEditor) MultiInsertRune(r rune) {
	if r < 0x20 || r == 0x7f || !unicode.IsPrint(r) && r != ' ' {
		return
	}
	if e.MultiSelected {
		e.multiApplyEdit(0, e.MultiLen, []rune{r})
		return
	}
	e.multiApplyEdit(e.MultiOffset, 0, []rune{r})
}

// MultiBackspace deletes the selected occurrences or the rune before each cursor.
func (e *CodeEditor) MultiBackspace() {
	if e.MultiSelected {
		e.multiApplyEdit(0, e.MultiLen, nil)
		return
	}
	if e.MultiOffset > 0 {
		e.multiApplyEdit(e.MultiOffset-1, 1, nil)
	}
}

// MultiDelete deletes the selected occurrences or the rune after each cursor.
func (e *CodeEditor) MultiDelete() {
	if e.MultiSelected {
		e.multiApplyEdit(0, e.MultiLen, nil)
		return
	}
	if e.MultiOffset < e.MultiLen {
		e.multiApplyEdit(e.MultiOffset, 1, nil)
	}
}

// MultiMoveLeft moves all occurrence cursors left within their occurrence.
func (e *CodeEditor) MultiMoveLeft() {
	if !e.MultiActive || len(e.MultiSpots) == 0 {
		return
	}
	if e.MultiSelected {
		e.MultiSelected = false
		e.MultiOffset = 0
	} else if e.MultiOffset > 0 {
		e.MultiOffset--
	}
	p := e.MultiSpots[e.MultiPrimary]
	e.Row = p.Row
	e.Col = p.Col + e.MultiOffset
	e.ensureVisible()
}

// MultiMoveRight moves all occurrence cursors right within their occurrence.
func (e *CodeEditor) MultiMoveRight() {
	if !e.MultiActive || len(e.MultiSpots) == 0 {
		return
	}
	if e.MultiSelected {
		e.MultiSelected = false
		e.MultiOffset = e.MultiLen
	} else if e.MultiOffset < e.MultiLen {
		e.MultiOffset++
	}
	p := e.MultiSpots[e.MultiPrimary]
	e.Row = p.Row
	e.Col = p.Col + e.MultiOffset
	e.ensureVisible()
}

func (e *CodeEditor) moveWordLeftNoClear() {
	if e.Col == 0 {
		if e.Row > 0 {
			e.Row--
			e.Col = len(e.Lines[e.Row])
		}
		e.ensureVisible()
		return
	}
	line := e.Lines[e.Row]
	c := e.Col
	for c > 0 && !isOccurWordChar(line[c-1]) {
		c--
	}
	for c > 0 && isOccurWordChar(line[c-1]) {
		c--
	}
	e.Col = c
	e.ensureVisible()
}

func (e *CodeEditor) moveWordRightNoClear() {
	line := e.Lines[e.Row]
	if e.Col >= len(line) {
		if e.Row < len(e.Lines)-1 {
			e.Row++
			e.Col = 0
		}
		e.ensureVisible()
		return
	}
	c := e.Col
	for c < len(line) && isOccurWordChar(line[c]) {
		c++
	}
	for c < len(line) && !isOccurWordChar(line[c]) {
		c++
	}
	e.Col = c
	e.ensureVisible()
}

// MoveWordLeft moves the cursor to the previous word boundary.
func (e *CodeEditor) MoveWordLeft() {
	e.ClearSelection()
	e.moveWordLeftNoClear()
}

// MoveWordRight moves the cursor to the next word boundary.
func (e *CodeEditor) MoveWordRight() {
	e.ClearSelection()
	e.moveWordRightNoClear()
}

// SelectMoveWordLeft extends selection to the previous word boundary.
func (e *CodeEditor) SelectMoveWordLeft() { e.startOrExtendSel(e.moveWordLeftNoClear) }

// SelectMoveWordRight extends selection to the next word boundary.
func (e *CodeEditor) SelectMoveWordRight() { e.startOrExtendSel(e.moveWordRightNoClear) }

// DeleteWordBackward deletes the word (or whitespace) before the cursor.
func (e *CodeEditor) DeleteWordBackward() {
	if e.HasSelection() {
		e.DeleteSelection()
		return
	}
	if e.Col == 0 {
		e.Backspace()
		return
	}
	line := e.Lines[e.Row]
	c := e.Col
	for c > 0 && !isOccurWordChar(line[c-1]) {
		c--
	}
	for c > 0 && isOccurWordChar(line[c-1]) {
		c--
	}
	e.pushUndo()
	newLine := make([]rune, 0, len(line)-(e.Col-c))
	newLine = append(newLine, line[:c]...)
	newLine = append(newLine, line[e.Col:]...)
	e.Lines[e.Row] = newLine
	e.Col = c
	e.ensureVisible()
}

// MoveLines moves the current line or selected block up or down by one row.
func (e *CodeEditor) MoveLines(down bool) {
	r1, _, r2, c2, ok := e.SelectionRange()
	if !ok {
		r1, r2 = e.Row, e.Row
	} else if c2 == 0 && r2 > r1 {
		r2--
	}
	if down {
		if r2 >= len(e.Lines)-1 {
			return
		}
		e.pushUndo()
		below := e.Lines[r2+1]
		copy(e.Lines[r1+1:r2+2], e.Lines[r1:r2+1])
		e.Lines[r1] = below
		e.Row++
		if e.SelActive {
			e.SelAnchorRow++
		}
	} else {
		if r1 <= 0 {
			return
		}
		e.pushUndo()
		above := e.Lines[r1-1]
		copy(e.Lines[r1-1:r2], e.Lines[r1:r2+1])
		e.Lines[r2] = above
		e.Row--
		if e.SelActive {
			e.SelAnchorRow--
		}
	}
	e.ensureVisible()
}

func compileSearchPattern(query string, matchCase, useRegex bool) (*regexp.Regexp, error) {
	pat := query
	if !useRegex {
		pat = regexp.QuoteMeta(query)
	}
	if !matchCase {
		pat = "(?i)" + pat
	}
	return regexp.Compile(pat)
}

// FindNextOpts searches for query with optional case sensitivity and regex.
func (e *CodeEditor) FindNextOpts(query string, matchCase, useRegex bool) (bool, error) {
	if query == "" {
		return false, nil
	}
	re, err := compileSearchPattern(query, matchCase, useRegex)
	if err != nil {
		return false, err
	}
	n := len(e.Lines)
	for offset := 0; offset <= n; offset++ {
		r := (e.Row + offset) % n
		lineStr := string(e.Lines[r])
		startByte := 0
		if offset == 0 {
			byteOff := len(string(e.Lines[r][:e.Col]))
			if byteOff < len(lineStr) {
				startByte = byteOff + 1
			} else {
				continue
			}
		}
		if loc := re.FindStringIndex(lineStr[startByte:]); loc != nil {
			bytePos := startByte + loc[0]
			runeCol := len([]rune(lineStr[:bytePos]))
			e.ClearSelection()
			e.Row = r
			e.Col = runeCol
			e.ensureVisible()
			return true, nil
		}
	}
	return false, nil
}

// ReplaceCurrentOpts replaces the match at the cursor if it matches, then advances.
func (e *CodeEditor) ReplaceCurrentOpts(query, repl string, matchCase, useRegex bool) (bool, error) {
	if query == "" {
		return false, nil
	}
	re, err := compileSearchPattern(query, matchCase, useRegex)
	if err != nil {
		return false, err
	}
	lineStr := string(e.Lines[e.Row])
	byteOff := len(string(e.Lines[e.Row][:e.Col]))
	if loc := re.FindStringIndex(lineStr[byteOff:]); loc != nil && loc[0] == 0 {
		e.pushUndo()
		matchEnd := byteOff + loc[1]
		newStr := lineStr[:byteOff] + repl + lineStr[matchEnd:]
		e.Lines[e.Row] = []rune(newStr)
		e.Col += len([]rune(repl))
		e.ensureVisible()
		_, _ = e.FindNextOpts(query, matchCase, useRegex)
		return true, nil
	}
	return e.FindNextOpts(query, matchCase, useRegex)
}

// ReplaceAllOpts replaces all occurrences of query with repl using case/regex options.
func (e *CodeEditor) ReplaceAllOpts(query, repl string, matchCase, useRegex bool) (int, error) {
	if query == "" {
		return 0, nil
	}
	re, err := compileSearchPattern(query, matchCase, useRegex)
	if err != nil {
		return 0, err
	}
	count := 0
	pushed := false
	for r, line := range e.Lines {
		s := string(line)
		locs := re.FindAllStringIndex(s, -1)
		if len(locs) == 0 {
			continue
		}
		if !pushed {
			e.pushUndo()
			pushed = true
		}
		count += len(locs)
		e.Lines[r] = []rune(re.ReplaceAllString(s, repl))
	}
	e.ensureVisible()
	return count, nil
}

// FormatBuffer formats the buffer according to its extension (.go via gofmt, .json via MarshalIndent,
// otherwise trims trailing whitespace).
func (e *CodeEditor) FormatBuffer() (string, error) {
	val := e.Value()
	var formatted string
	label := "Espaces fin de ligne nettoyés"
	switch e.Ext {
	case ".go":
		b, err := format.Source([]byte(val))
		if err != nil {
			return "", fmt.Errorf("gofmt: %w", err)
		}
		formatted = string(b)
		label = "Formaté (gofmt)"
	case ".json":
		var v any
		if err := json.Unmarshal([]byte(val), &v); err != nil {
			return "", fmt.Errorf("JSON invalide: %w", err)
		}
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return "", err
		}
		formatted = string(b) + "\n"
		label = "Formaté (JSON)"
	default:
		lines := strings.Split(val, "\n")
		for i, ln := range lines {
			lines[i] = strings.TrimRight(ln, " \t")
		}
		formatted = strings.Join(lines, "\n")
	}
	if formatted == val {
		return "Déjà formaté", nil
	}
	e.pushUndo()
	curRow, curCol := e.Row, e.Col
	e.SetValue(formatted)
	if curRow >= len(e.Lines) {
		curRow = len(e.Lines) - 1
	}
	e.Row = curRow
	if curCol > len(e.Lines[e.Row]) {
		curCol = len(e.Lines[e.Row])
	}
	e.Col = curCol
	e.ensureVisible()
	return label, nil
}

// FindMatchingBracket returns the cursor bracket and its matching partner, if any.
func (e CodeEditor) FindMatchingBracket() (r1, c1, r2, c2 int, ok bool) {
	if e.Row < 0 || e.Row >= len(e.Lines) {
		return 0, 0, 0, 0, false
	}
	line := e.Lines[e.Row]
	c1 = -1
	for _, cand := range []int{e.Col, e.Col - 1} {
		if cand >= 0 && cand < len(line) {
			switch line[cand] {
			case '(', ')', '[', ']', '{', '}':
				c1 = cand
			}
			if c1 != -1 {
				break
			}
		}
	}
	if c1 == -1 {
		return 0, 0, 0, 0, false
	}
	openCh := line[c1]
	var targetCh rune
	forward := true
	switch openCh {
	case '(':
		targetCh = ')'
	case '[':
		targetCh = ']'
	case '{':
		targetCh = '}'
	case ')':
		targetCh = '('
		forward = false
	case ']':
		targetCh = '['
		forward = false
	case '}':
		targetCh = '{'
		forward = false
	}
	depth := 1
	if forward {
		limit := e.Row + 5000
		if limit > len(e.Lines) {
			limit = len(e.Lines)
		}
		for r := e.Row; r < limit; r++ {
			startC := 0
			if r == e.Row {
				startC = c1 + 1
			}
			for c := startC; c < len(e.Lines[r]); c++ {
				ch := e.Lines[r][c]
				if ch == openCh {
					depth++
				} else if ch == targetCh {
					depth--
					if depth == 0 {
						return e.Row, c1, r, c, true
					}
				}
			}
		}
	} else {
		limit := e.Row - 5000
		if limit < 0 {
			limit = 0
		}
		for r := e.Row; r >= limit; r-- {
			startC := len(e.Lines[r]) - 1
			if r == e.Row {
				startC = c1 - 1
			}
			for c := startC; c >= 0; c-- {
				ch := e.Lines[r][c]
				if ch == openCh {
					depth++
				} else if ch == targetCh {
					depth--
					if depth == 0 {
						return e.Row, c1, r, c, true
					}
				}
			}
		}
	}
	return 0, 0, 0, 0, false
}

// JumpToMatchingBracket moves the cursor to the matching bracket under the cursor.
func (e *CodeEditor) JumpToMatchingBracket() bool {
	_, _, r2, c2, ok := e.FindMatchingBracket()
	if !ok {
		return false
	}
	e.ClearSelection()
	e.Row = r2
	e.Col = c2
	e.ensureVisible()
	return true
}

// AddNextOccurrence adds the next occurrence of the selected text or word under cursor to MultiSpots.
func (e *CodeEditor) AddNextOccurrence() int {
	if !e.MultiActive {
		var query string
		var startR, startC int
		if e.HasSelection() {
			r1, c1, r2, c2, ok := e.SelectionRange()
			if !ok || r1 != r2 || c2 <= c1 {
				return 0
			}
			query = string(e.Lines[r1][c1:c2])
			startR, startC = r1, c1
		} else {
			w, sc := e.WordAtCursor()
			if w == "" {
				return 0
			}
			query = w
			startR, startC = e.Row, sc
		}
		e.ClearSelection()
		e.AllSelected = false
		e.MultiActive = true
		e.MultiSelected = true
		e.MultiQuery = query
		e.MultiLen = len([]rune(query))
		e.MultiOffset = e.MultiLen
		e.MultiSpots = []editorOccur{{Row: startR, Col: startC}}
		e.MultiPrimary = 0
		return 1
	}

	qRunes := []rune(e.MultiQuery)
	qLen := len(qRunes)
	if qLen == 0 || len(e.MultiSpots) == 0 {
		return 0
	}
	last := e.MultiSpots[len(e.MultiSpots)-1]
	hasSpot := func(r, c int) bool {
		for _, sp := range e.MultiSpots {
			if sp.Row == r && sp.Col == c {
				return true
			}
		}
		return false
	}
	n := len(e.Lines)
	for step := 0; step <= n; step++ {
		r := (last.Row + step) % n
		startC := 0
		if step == 0 {
			startC = last.Col + qLen
		}
		line := e.Lines[r]
		for c := startC; c+qLen <= len(line); c++ {
			if step == n && c >= last.Col {
				break
			}
			if string(line[c:c+qLen]) == e.MultiQuery && !hasSpot(r, c) {
				e.MultiSpots = append(e.MultiSpots, editorOccur{Row: r, Col: c})
				e.MultiPrimary = len(e.MultiSpots) - 1
				e.Row = r
				e.Col = c + qLen
				e.ensureVisible()
				return len(e.MultiSpots)
			}
		}
	}
	return len(e.MultiSpots)
}

// CountMatches returns the 1-based index of the current/next match and total match count.
func (e CodeEditor) CountMatches(query string, matchCase, useRegex bool) (current, total int) {
	if query == "" {
		return 0, 0
	}
	var re *regexp.Regexp
	if useRegex {
		pat := query
		if !matchCase {
			pat = "(?i)" + pat
		}
		var err error
		re, err = regexp.Compile(pat)
		if err != nil {
			return 0, 0
		}
	}
	qRunesLen := len([]rune(query))
	for r, line := range e.Lines {
		s := string(line)
		if useRegex {
			locs := re.FindAllStringIndex(s, -1)
			for _, loc := range locs {
				total++
				runeStart := len([]rune(s[:loc[0]]))
				if current == 0 && (r > e.Row || (r == e.Row && runeStart >= e.Col)) {
					current = total
				}
			}
			continue
		}
		for i := 0; i+qRunesLen <= len(line); {
			sub := string(line[i : i+qRunesLen])
			matched := sub == query
			if !matchCase {
				matched = strings.EqualFold(sub, query)
			}
			if matched {
				total++
				if current == 0 && (r > e.Row || (r == e.Row && i >= e.Col)) {
					current = total
				}
				i += qRunesLen
			} else {
				i++
			}
		}
	}
	if current == 0 && total > 0 {
		current = 1
	}
	return current, total
}

// SortLines sorts the selected lines (or all lines if no selection), optionally deduplicating.
func (e *CodeEditor) SortLines(dedup bool) int {
	r1, _, r2, c2, ok := e.SelectionRange()
	if !ok {
		r1, r2 = 0, len(e.Lines)-1
	} else if c2 == 0 && r2 > r1 {
		r2--
	}
	if r2 <= r1 {
		return 0
	}
	e.pushUndo()
	e.AllSelected = false
	e.ClearSelection()
	block := make([]string, 0, r2-r1+1)
	for r := r1; r <= r2; r++ {
		block = append(block, string(e.Lines[r]))
	}
	sort.Strings(block)
	if dedup {
		uniq := make([]string, 0, len(block))
		for i, s := range block {
			if i == 0 || s != block[i-1] {
				uniq = append(uniq, s)
			}
		}
		block = uniq
	}
	newBlock := make([][]rune, len(block))
	for i, s := range block {
		newBlock[i] = []rune(s)
	}
	newLines := make([][]rune, 0, len(e.Lines)-(r2-r1+1)+len(newBlock))
	newLines = append(newLines, e.Lines[:r1]...)
	newLines = append(newLines, newBlock...)
	newLines = append(newLines, e.Lines[r2+1:]...)
	e.Lines = newLines
	e.Row = r1
	if e.Col > len(e.Lines[e.Row]) {
		e.Col = len(e.Lines[e.Row])
	}
	e.ensureVisible()
	return len(newBlock)
}
