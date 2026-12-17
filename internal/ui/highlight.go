package ui

import (
	"fmt"
	"image/color"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
)

type tokKind int

const (
	tokNormal tokKind = iota
	tokKeyword
	tokString
	tokComment
	tokNumber
	tokTypeOrKey
	tokBracket
)

// View renders the CodeEditor viewport with line numbers, syntax highlighting, and cursor.
func (e CodeEditor) View() string {
	gw := e.gutterWidth()
	tw := e.textWidth()
	numFmt := fmt.Sprintf("%%%dd ", gw-2)
	selR1, selC1, selR2, selC2, hasSel := e.SelectionRange()
	br1, bc1, br2, bc2, hasBracket := e.FindMatchingBracket()

	var passiveRunes []rune
	passiveWhole := false
	if !e.MultiActive && !hasSel {
		if e.PassiveQuery != "" {
			passiveRunes = []rune(strings.ToLower(e.PassiveQuery))
		} else if w, _ := e.WordAtCursor(); len([]rune(w)) >= 2 {
			passiveRunes = []rune(w)
			passiveWhole = true
		}
	}

	var vlines []visLine
	if e.WordWrap {
		vlines = e.visualLines(e.effectiveWrapWidth())
	}

	outLines := make([]string, 0, e.Height)
	for r := 0; r < e.Height; r++ {
		var lineIdx, startCol, endCol int
		isFirst := true
		if e.WordWrap {
			vi := e.ScrollY + r
			if vi >= len(vlines) {
				gutter := lipgloss.NewStyle().Background(colSurface).Foreground(colMuted).
					Render(padRight("~", gw))
				blank := lipgloss.NewStyle().Background(colSurface).
					Render(strings.Repeat(" ", tw))
				outLines = append(outLines, gutter+blank)
				continue
			}
			vl := vlines[vi]
			lineIdx, startCol, endCol, isFirst = vl.row, vl.startCol, vl.endCol, vl.isFirst
		} else {
			lineIdx = e.ScrollY + r
			if lineIdx >= len(e.Lines) {
				gutter := lipgloss.NewStyle().Background(colSurface).Foreground(colMuted).
					Render(padRight("~", gw))
				blank := lipgloss.NewStyle().Background(colSurface).
					Render(strings.Repeat(" ", tw))
				outLines = append(outLines, gutter+blank)
				continue
			}
			startCol = e.ScrollX
			endCol = len(e.Lines[lineIdx])
		}

		isCurRow := lineIdx == e.Row
		rowBg := colSurface
		if isCurRow {
			rowBg = colCursorBg
		}

		// Gutter
		gStyle := lipgloss.NewStyle().Background(rowBg).Foreground(colMuted)
		if isCurRow {
			gStyle = gStyle.Foreground(colActive).Bold(true)
		}
		var gutter string
		if isFirst {
			gutter = gStyle.Render(" " + fmt.Sprintf(numFmt, lineIdx+1))
		} else {
			gutter = gStyle.Render(strings.Repeat(" ", gw))
		}

		line := e.Lines[lineIdx]
		kinds := tokenizeLine(line, e.Ext)

		rowStyles := [7]lipgloss.Style{
			lipgloss.NewStyle().Background(rowBg).Foreground(colText),
			lipgloss.NewStyle().Background(rowBg).Foreground(colAccent).Bold(true),
			lipgloss.NewStyle().Background(rowBg).Foreground(colGreen),
			lipgloss.NewStyle().Background(rowBg).Foreground(colMuted).Italic(true),
			lipgloss.NewStyle().Background(rowBg).Foreground(colYellow),
			lipgloss.NewStyle().Background(rowBg).Foreground(colActive),
			lipgloss.NewStyle().Background(rowBg).Foreground(colYellow).Bold(true),
		}
		cursorStyle := lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
		multiSelStyle := lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
		multiEditStyle := lipgloss.NewStyle().Background(colBorder).Foreground(colText).Underline(true)
		passiveStyle := lipgloss.NewStyle().Background(colSelectBg).Foreground(colText)
		wsStyle := lipgloss.NewStyle().Background(rowBg).Foreground(colBorder)
		bracketMatchStyle := lipgloss.NewStyle().Background(colSelectBg).Foreground(colYellow).Bold(true).Underline(true)

		var rowSpots []editorOccur
		if e.MultiActive {
			for _, sp := range e.MultiSpots {
				if sp.Row == lineIdx {
					rowSpots = append(rowSpots, sp)
				}
			}
		}

		var passiveMask []bool
		if len(passiveRunes) > 0 && len(line) >= len(passiveRunes) {
			pLen := len(passiveRunes)
			for c := 0; c <= len(line)-pLen; {
				match := true
				for k := 0; k < pLen; k++ {
					lr := line[c+k]
					pr := passiveRunes[k]
					if !passiveWhole {
						lr = unicode.ToLower(lr)
					}
					if lr != pr {
						match = false
						break
					}
				}
				if match && passiveWhole {
					if (c > 0 && isOccurWordChar(line[c-1])) || (c+pLen < len(line) && isOccurWordChar(line[c+pLen])) {
						match = false
					}
				}
				if match {
					if passiveMask == nil {
						passiveMask = make([]bool, len(line))
					}
					for k := 0; k < pLen; k++ {
						passiveMask[c+k] = true
					}
					c += pLen
				} else {
					c++
				}
			}
		}

		var b strings.Builder
		visCount := 0
		var spanBuf strings.Builder
		spanKind := tokKind(-1)
		flushSpan := func() {
			if spanBuf.Len() > 0 && spanKind >= 0 && int(spanKind) < len(rowStyles) {
				b.WriteString(rowStyles[spanKind].Render(spanBuf.String()))
				spanBuf.Reset()
			}
			spanKind = -1
		}

		eolMultiCursor := false
		for _, sp := range rowSpots {
			if !e.MultiSelected && sp.Col+e.MultiOffset == len(line) {
				eolMultiCursor = true
				break
			}
		}

		for c := startCol; c < endCol && visCount < tw; c++ {
			origCh := line[c]
			ch := origCh
			if ch == '\t' {
				if e.ShowWhitespace {
					ch = '→'
				} else {
					ch = ' '
				}
			} else if ch == ' ' && e.ShowWhitespace {
				ch = '·'
			}
			k := tokNormal
			if c < len(kinds) {
				k = kinds[c]
			}

			isMultiCursor := false
			inMultiOccur := false
			for _, sp := range rowSpots {
				if !e.MultiSelected && c == sp.Col+e.MultiOffset {
					isMultiCursor = true
					break
				}
				if c >= sp.Col && c < sp.Col+e.MultiLen {
					inMultiOccur = true
				}
			}

			inRangeSel := false
			if hasSel && lineIdx >= selR1 && lineIdx <= selR2 {
				if lineIdx > selR1 && lineIdx < selR2 {
					inRangeSel = true
				} else if selR1 == selR2 {
					inRangeSel = c >= selC1 && c < selC2
				} else if lineIdx == selR1 {
					inRangeSel = c >= selC1
				} else if lineIdx == selR2 {
					inRangeSel = c < selC2
				}
			}

			isBracketMatch := hasBracket && ((lineIdx == br1 && c == bc1) || (lineIdx == br2 && c == bc2))

			if isMultiCursor || (isCurRow && c == e.Col && (!e.MultiActive || !e.MultiSelected) && !hasSel) {
				flushSpan()
				b.WriteString(cursorStyle.Render(string(ch)))
			} else if inRangeSel || inMultiOccur {
				flushSpan()
				if inRangeSel || e.MultiSelected {
					b.WriteString(multiSelStyle.Render(string(ch)))
				} else {
					b.WriteString(multiEditStyle.Render(string(ch)))
				}
			} else if isBracketMatch {
				flushSpan()
				b.WriteString(bracketMatchStyle.Render(string(ch)))
			} else if passiveMask != nil && passiveMask[c] {
				flushSpan()
				b.WriteString(passiveStyle.Render(string(ch)))
			} else if e.ShowWhitespace && (origCh == ' ' || origCh == '\t') {
				flushSpan()
				b.WriteString(wsStyle.Render(string(ch)))
			} else {
				if k != spanKind {
					flushSpan()
					spanKind = k
				}
				spanBuf.WriteRune(ch)
			}
			visCount++
		}
		flushSpan()

		// Cursor at end-of-line (or on last wrapped segment of line)
		showEOLCursor := (!e.WordWrap && len(line) >= startCol) || (e.WordWrap && endCol == len(line) && (len(line) == 0 || len(line) > startCol || endCol == startCol))
		if showEOLCursor && ((isCurRow && e.Col == len(line) && !hasSel) || eolMultiCursor) && visCount < tw {
			b.WriteString(cursorStyle.Render(" "))
			visCount++
		}

		if visCount < tw {
			b.WriteString(lipgloss.NewStyle().Background(rowBg).Render(strings.Repeat(" ", tw-visCount)))
		}

		outLines = append(outLines, gutter+b.String())
	}
	return strings.Join(outLines, "\n")
}

func renderEditorRune(r rune, k tokKind, rowBg color.Color, isCursor bool) string {
	if isCursor {
		return lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true).Render(string(r))
	}
	st := lipgloss.NewStyle().Background(rowBg)
	switch k {
	case tokComment:
		st = st.Foreground(colMuted).Italic(true)
	case tokString:
		st = st.Foreground(colGreen)
	case tokKeyword:
		st = st.Foreground(colAccent).Bold(true)
	case tokNumber:
		st = st.Foreground(colYellow)
	case tokTypeOrKey:
		st = st.Foreground(colActive)
	case tokBracket:
		st = st.Foreground(colYellow).Bold(true)
	default:
		st = st.Foreground(colText)
	}
	return st.Render(string(r))
}

func tokenizeLine(line []rune, ext string) []tokKind {
	n := len(line)
	kinds := make([]tokKind, n)
	if n == 0 {
		return kinds
	}

	s := string(line)
	trimmed := strings.TrimSpace(s)

	// Markdown headings
	if ext == ".md" && strings.HasPrefix(trimmed, "#") {
		for i := range kinds {
			kinds[i] = tokTypeOrKey
		}
		return kinds
	}

	// Batch / INI whole-line comments
	if (ext == ".bat" || ext == ".cmd") && (strings.HasPrefix(strings.ToUpper(trimmed), "REM ") || strings.HasPrefix(trimmed, "::") || strings.HasPrefix(trimmed, "@REM ")) {
		for i := range kinds {
			kinds[i] = tokComment
		}
		return kinds
	}
	if (ext == ".ini" || ext == ".conf") && (strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#")) {
		for i := range kinds {
			kinds[i] = tokComment
		}
		return kinds
	}

	kwSet := keywordsForExt(ext)
	hashComment := ext == ".py" || ext == ".sh" || ext == ".bash" || ext == ".zsh" || ext == ".ps1" || ext == ".psm1" || ext == ".psd1" || ext == ".yaml" || ext == ".yml" || ext == ".toml" || ext == ".rb"
	isMarkup := ext == ".html" || ext == ".htm" || ext == ".xml" || ext == ".svg"

	if isMarkup {
		i := 0
		for i < n {
			if i+3 < n && string(line[i:i+4]) == "<!--" {
				end := n
				for j := i + 4; j+2 < n; j++ {
					if string(line[j:j+3]) == "-->" {
						end = j + 3
						break
					}
				}
				for j := i; j < end; j++ {
					kinds[j] = tokComment
				}
				i = end
				continue
			}
			if line[i] == '<' {
				kinds[i] = tokBracket
				i++
				if i < n && (line[i] == '/' || line[i] == '!' || line[i] == '?') {
					kinds[i] = tokBracket
					i++
				}
				for i < n && (isIdentChar(line[i]) || line[i] == ':') {
					kinds[i] = tokKeyword
					i++
				}
				for i < n && line[i] != '>' {
					if line[i] == '"' || line[i] == '\'' {
						q := line[i]
						kinds[i] = tokString
						i++
						for i < n && line[i] != q {
							kinds[i] = tokString
							i++
						}
						if i < n {
							kinds[i] = tokString
							i++
						}
						continue
					}
					if isIdentStart(line[i]) {
						kinds[i] = tokTypeOrKey
						i++
						for i < n && isIdentChar(line[i]) {
							kinds[i] = tokTypeOrKey
							i++
						}
						continue
					}
					if line[i] == '=' || line[i] == '/' {
						kinds[i] = tokBracket
					}
					i++
				}
				if i < n && line[i] == '>' {
					kinds[i] = tokBracket
					i++
				}
				continue
			}
			i++
		}
		return kinds
	}

	i := 0
	for i < n {
		r := line[i]

		// Line comments: // or #
		if (r == '/' && i+1 < n && line[i+1] == '/') || (hashComment && r == '#') {
			for j := i; j < n; j++ {
				kinds[j] = tokComment
			}
			break
		}

		// Strings: "...", '...', `...`
		if r == '"' || r == '\'' || r == '`' {
			quote := r
			start := i
			i++
			for i < n {
				if line[i] == '\\' && quote != '`' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == quote {
					i++
					break
				}
				i++
			}
			tok := tokString
			// In JSON, a string followed by ':' is a key
			if ext == ".json" {
				for k := i; k < n; k++ {
					if line[k] == ' ' || line[k] == '\t' {
						continue
					}
					if line[k] == ':' {
						tok = tokTypeOrKey
					}
					break
				}
			}
			for j := start; j < i; j++ {
				kinds[j] = tok
			}
			continue
		}

		// Brackets
		if r == '{' || r == '}' || r == '(' || r == ')' || r == '[' || r == ']' {
			kinds[i] = tokBracket
			i++
			continue
		}

		// Numbers
		if unicode.IsDigit(r) && (i == 0 || !isIdentChar(line[i-1])) {
			start := i
			for i < n && (unicode.IsDigit(line[i]) || line[i] == '.' || line[i] == 'x' || line[i] == 'X' || (line[i] >= 'a' && line[i] <= 'f') || (line[i] >= 'A' && line[i] <= 'F')) {
				i++
			}
			for j := start; j < i; j++ {
				kinds[j] = tokNumber
			}
			continue
		}

		// Identifiers / Keywords
		if isIdentStart(r) {
			start := i
			i++
			for i < n && isIdentChar(line[i]) {
				i++
			}
			word := string(line[start:i])
			key := word
			if ext == ".bat" || ext == ".cmd" || ext == ".ps1" {
				key = strings.ToLower(word)
			}
			if kwSet[key] {
				for j := start; j < i; j++ {
					kinds[j] = tokKeyword
				}
			} else if ext == ".go" && unicode.IsUpper(line[start]) {
				for j := start; j < i; j++ {
					kinds[j] = tokTypeOrKey
				}
			} else if i < n && line[i] == '(' {
				for j := start; j < i; j++ {
					kinds[j] = tokTypeOrKey
				}
			}
			continue
		}

		i++
	}

	return kinds
}

func isIdentStart(r rune) bool {
	return unicode.IsLetter(r) || r == '_' || r == '$' || r == '@'
}

func isIdentChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '$' || r == '@'
}

func keywordsForExt(ext string) map[string]bool {
	switch ext {
	case ".go":
		return map[string]bool{
			"package": true, "import": true, "func": true, "return": true, "var": true, "const": true,
			"type": true, "struct": true, "interface": true, "if": true, "else": true, "for": true,
			"range": true, "switch": true, "case": true, "default": true, "break": true, "continue": true,
			"defer": true, "go": true, "chan": true, "select": true, "map": true, "make": true,
			"len": true, "cap": true, "append": true, "nil": true, "true": true, "false": true,
			"string": true, "int": true, "int64": true, "bool": true, "byte": true, "rune": true, "error": true,
		}
	case ".js", ".ts", ".jsx", ".tsx":
		return map[string]bool{
			"import": true, "export": true, "from": true, "function": true, "const": true, "let": true,
			"var": true, "return": true, "if": true, "else": true, "for": true, "while": true,
			"switch": true, "case": true, "default": true, "break": true, "continue": true,
			"async": true, "await": true, "try": true, "catch": true, "throw": true, "new": true,
			"class": true, "extends": true, "interface": true, "type": true, "null": true,
			"undefined": true, "true": true, "false": true, "this": true,
		}
	case ".py":
		return map[string]bool{
			"def": true, "class": true, "return": true, "import": true, "from": true, "as": true,
			"if": true, "elif": true, "else": true, "for": true, "while": true, "in": true,
			"not": true, "and": true, "or": true, "is": true, "try": true, "except": true,
			"finally": true, "with": true, "async": true, "await": true, "yield": true,
			"pass": true, "break": true, "continue": true, "None": true, "True": true, "False": true,
			"self": true, "lambda": true,
		}
	case ".json":
		return map[string]bool{"true": true, "false": true, "null": true}
	case ".bat", ".cmd":
		return map[string]bool{
			"echo": true, "off": true, "on": true, "set": true, "if": true, "else": true,
			"for": true, "in": true, "do": true, "goto": true, "call": true, "exit": true,
			"start": true, "cd": true, "dir": true, "copy": true, "move": true, "del": true,
			"mkdir": true, "exist": true, "not": true, "pause": true, "setlocal": true, "endlocal": true,
		}
	case ".ps1", ".psm1", ".psd1", ".sh", ".bash", ".zsh":
		return map[string]bool{
			"function": true, "param": true, "if": true, "else": true, "elseif": true,
			"foreach": true, "for": true, "while": true, "switch": true, "return": true,
			"try": true, "catch": true, "finally": true, "exit": true, "export": true,
			"local": true, "then": true, "fi": true, "done": true, "do": true, "in": true,
			"true": true, "false": true, "null": true,
			"Write-Host": true, "Write-Output": true, "Get-ChildItem": true, "Set-Location": true,
		}
	case ".sql":
		return map[string]bool{
			"SELECT": true, "FROM": true, "WHERE": true, "INSERT": true, "INTO": true,
			"UPDATE": true, "SET": true, "DELETE": true, "CREATE": true, "TABLE": true,
			"DROP": true, "ALTER": true, "JOIN": true, "LEFT": true, "INNER": true,
			"ON": true, "GROUP": true, "BY": true, "ORDER": true, "LIMIT": true,
			"select": true, "from": true, "where": true, "insert": true, "update": true, "delete": true,
		}
	case ".css", ".scss":
		return map[string]bool{
			"color": true, "background": true, "display": true, "flex": true, "grid": true,
			"margin": true, "padding": true, "border": true, "width": true, "height": true,
			"font-size": true, "position": true, "import": true, "media": true,
		}
	default:
		return map[string]bool{
			"if": true, "else": true, "for": true, "while": true, "return": true,
			"func": true, "function": true, "def": true, "class": true, "true": true, "false": true, "null": true,
		}
	}
}
