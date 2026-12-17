package ui

import (
	"fileterm/internal/fs"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"
)

func runeWidth(s string) int {
	return runewidth.StringWidth(s)
}

func wrapRunes(s string, maxW int) []string {
	if maxW <= 0 || s == "" {
		return []string{""}
	}
	var out []string
	var cur strings.Builder
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > maxW && w > 0 {
			out = append(out, cur.String())
			cur.Reset()
			w = 0
		}
		cur.WriteRune(r)
		w += rw
	}
	out = append(out, cur.String())
	return out
}

func padRight(s string, width int) string {
	w := runewidth.StringWidth(s)
	if w > width {
		return runewidth.Truncate(s, width, "…")
	}
	if w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

func padLeft(s string, width int) string {
	w := runewidth.StringWidth(s)
	if w > width {
		return runewidth.Truncate(s, width, "…")
	}
	if w < width {
		return strings.Repeat(" ", width-w) + s
	}
	return s
}

// View implements tea.Model.
func (m Model) View() tea.View {
	if m.Width < 20 || m.Height < 10 {
		v := tea.NewView("Terminal trop petit (min 20x10)")
		v.AltScreen = true
		return v
	}

	toolbar, toolbarH := m.renderToolbar()
	body := m.renderBody(toolbarH)
	status := m.renderStatusBar()

	screen := toolbar + "\n" + body + "\n" + status

	// Dim/grayscale background when a modal is in the foreground (except Theme configurator for live preview)
	if m.Modal != ModalNone && m.Modal != ModalTheme {
		screen = toGrayscaleANSI(screen)
	}

	// Overlay modal dialog if open
	if m.Modal != ModalNone {
		screen = m.overlayModal(screen)
	}

	// Overlay context menu if open (above modals too, e.g. editor explorer)
	if m.CtxMenu.Open {
		screen = m.overlayContextMenu(screen)
	}

	// Overlay drag-and-drop ghost badge if dragging
	if m.Drag.Active {
		screen = m.overlayDragGhost(screen)
	}
	if m.PaneDrag.Active {
		screen = m.overlayPaneDragGhost(screen)
	}

	v := tea.NewView(screen)
	v.AltScreen = true
	if m.TextSelectMode {
		v.MouseMode = tea.MouseModeNone
	} else {
		v.MouseMode = tea.MouseModeAllMotion
	}
	v.WindowTitle = "FileTerm"
	v.ReportFocus = true
	v.KeyboardEnhancements.ReportEventTypes = true
	return v
}

func (m Model) renderToolbar() (string, int) {
	rows, toolbarH := m.computeToolbarRows(m.Width)
	tbBg := lipgloss.NewStyle().Background(colToolbarBg)
	sp1 := tbBg.Render(" ")

	var renderedRows []string
	btnGlobalIdx := 0
	for _, row := range rows {
		var b strings.Builder
		b.WriteString(sp1)
		used := 1
		for _, btn := range row {
			w := runeWidth(btn.label)
			isHover := m.HoverIdx >= 0 && m.HoverIdx < len(m.HitTargets) &&
				m.HitTargets[m.HoverIdx].Kind == "toolbar" &&
				m.HitTargets[m.HoverIdx].Action == btn.action
			isKeySel := m.ToolbarFocused && btnGlobalIdx == m.ToolbarCursor

			st := styleToolbarBtn
			if btn.active {
				st = st.Foreground(colGreen).Bold(true)
			}
			if isHover || isKeySel {
				st = styleToolbarBtnHover
			}
			b.WriteString(st.Render(btn.label))
			b.WriteString(sp1)
			used += w + 1
			btnGlobalIdx++
		}
		if used < m.Width {
			b.WriteString(tbBg.Render(strings.Repeat(" ", m.Width-used)))
		}
		renderedRows = append(renderedRows, b.String())
	}
	spacer := tbBg.Render(strings.Repeat(" ", m.Width))
	return spacer + "\n" + strings.Join(renderedRows, "\n"+spacer+"\n") + "\n" + spacer, toolbarH
}

func (m Model) renderBody(toolbarH int) string {
	termH := m.computeTermHeight(toolbarH)
	bodyH := m.Height - toolbarH - 1 - termH
	if bodyH < 5 {
		bodyH = 5
	}
	sidebarW, pane0W, pane1W, previewW := m.computeBodyWidths()
	var cols []string

	if sidebarW > 0 {
		cols = append(cols, m.renderSidebar(sidebarW, bodyH))
	}
	if pane0W > 0 {
		cols = append(cols, m.renderPane(0, pane0W, bodyH))
	}
	if pane1W > 0 {
		cols = append(cols, m.renderPane(1, pane1W, bodyH))
	}
	if previewW > 0 {
		cols = append(cols, m.renderPreview(previewW, bodyH))
	}

	body := lipgloss.JoinHorizontal(lipgloss.Top, cols...)
	if termH > 0 {
		body += "\n" + m.renderTermDrawer(m.Width, termH)
	}
	return body
}

func (m Model) renderTermDrawer(w, h int) string {
	innerW := w - 4
	if innerW < 10 {
		innerW = 10
	}
	innerH := h - 2
	if innerH < 3 {
		innerH = 3
	}
	borderCol := colBorder
	titleCol := colAccent
	if m.Term.Focused {
		borderCol = colActive
		titleCol = colActive
	}
	modeHdr := fmt.Sprintf("TERMINAL INTÉGRÉ (%s)", m.Term.Dir)
	if m.Term.SSHProfile != "" {
		modeHdr = fmt.Sprintf("TERMINAL SSH [%s:%s]", m.Term.SSHProfile, m.Term.SSHDir)
	}
	surfBg := lipgloss.NewStyle().Background(colSurface)
	hdr := surfBg.Foreground(titleCol).Bold(true).
		Render(padRight(fmt.Sprintf("%s  [Ctrl+R:Hist  Alt+S:SSH/PS  Ctrl+J:Fermer  Échap:Panneaux]", modeHdr), innerW))

	outH := innerH - 2
	if outH < 1 {
		outH = 1
	}
	lines := []string{hdr}
	start := m.Term.Scroll
	if start < 0 {
		start = 0
	}
	for i := 0; i < outH; i++ {
		idx := start + i
		if idx < len(m.Term.Lines) {
			ln := strings.ReplaceAll(m.Term.Lines[idx], "\t", "  ")
			st := surfBg.Foreground(colText)
			if strings.HasPrefix(ln, "PS> ") || strings.HasPrefix(ln, "[") && strings.Contains(ln, "]$ ") {
				st = surfBg.Foreground(colActive).Bold(true)
			} else if strings.HasPrefix(ln, "→ ") {
				st = surfBg.Foreground(colMuted)
			} else if strings.HasPrefix(ln, "Erreur") {
				st = surfBg.Foreground(colRed)
			}
			lines = append(lines, st.Render(padRight(ln, innerW)))
		} else {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
		}
	}
	var prompt string
	if m.Term.HistSearchOpen {
		match := ""
		if m.Term.HistSearchIdx >= 0 && m.Term.HistSearchIdx < len(m.Term.History) {
			match = m.Term.History[m.Term.HistSearchIdx]
		}
		prompt = fmt.Sprintf("(reverse-i-search)`%s': %s", m.Term.HistSearchQuery, match)
	} else if m.Term.SSHProfile != "" {
		prompt = fmt.Sprintf("[%s]$ %s", m.Term.SSHProfile, m.Term.Input)
		if m.Term.Focused {
			prompt += "▏"
		}
	} else {
		prompt = fmt.Sprintf("PS> %s", m.Term.Input)
		if m.Term.Focused {
			prompt += "▏"
		}
	}
	lines = append(lines, surfBg.Foreground(colYellow).Bold(true).Render(padRight(prompt, innerW)))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		Background(colSurface).
		Foreground(colText).
		Padding(0, 1).
		Width(w).
		Height(h).
		Render(strings.Join(lines, "\n"))
}

func (m Model) renderSidebar(w, h int) string {
	innerW := w - 2
	innerH := h - 2
	activePath := filepath.Clean(m.activePane().Path)

	lines := make([]string, 0, innerH)
	for i, item := range m.SidebarItems {
		if i >= innerH {
			break
		}
		if item.IsHeader {
			lines = append(lines, styleHeader.Render(padRight(item.Label, innerW)))
			continue
		}
		icon := item.Icon
		isSFTPActive := item.IsSFTP && m.SFTP != nil && m.SFTP.IsConnected(item.Label)
		if isSFTPActive {
			icon = "●"
		}
		text := padRight(icon+" "+item.Label, innerW)
		isDropHover := m.Drag.Active && m.Drag.HoverTarget != nil &&
			m.Drag.HoverTarget.Kind == "sidebar" &&
			m.Drag.HoverTarget.Path == item.Path

		st := lipgloss.NewStyle().Foreground(colText)
		if isSFTPActive {
			st = st.Foreground(colGreen).Bold(true)
		} else if filepath.Clean(item.Path) == activePath {
			st = st.Foreground(colActive).Bold(true)
		}
		if m.SidebarFocused && i == m.SidebarCursor {
			st = st.Background(colCursorBg).Bold(true)
		}
		if isDropHover {
			st = st.Background(colDropBg).Foreground(colGreen).Bold(true)
		}
		lines = append(lines, st.Render(text))
	}
	for len(lines) < innerH {
		lines = append(lines, strings.Repeat(" ", innerW))
	}

	sbBorder := colBorder
	if m.SidebarFocused {
		sbBorder = colActive
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(sbBorder).
		Width(w).
		Height(h).
		Render(strings.Join(lines, "\n"))
	return box
}

func (m Model) renderPane(pIdx, w, h int) string {
	pane := m.Panes[pIdx]
	isActive := pIdx == m.ActivePane
	innerW := w - 2
	innerH := h - 2
	if innerH < 3 {
		innerH = 3
	}

	// 1. Breadcrumb line
	breadLine := m.renderBreadcrumb(pIdx, innerW)

	// 2. Column headers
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

	arrow := func(f fs.SortField) string {
		if pane.SortBy != f {
			return ""
		}
		if pane.SortAsc {
			return " ▴"
		}
		return " ▾"
	}
	hdr := styleHeader.Render(padRight("Nom"+arrow(fs.SortByName), nameW))
	if sizeW > 0 {
		hdr += styleHeader.Render(padLeft("Taille"+arrow(fs.SortBySize), sizeW-1) + " ")
	}
	if dateW > 0 {
		hdr += styleHeader.Render(padLeft("Date"+arrow(fs.SortByModTime), dateW))
	}

	// 3. File rows
	tabBarH := 0
	if len(m.TabGroups[pIdx]) > 1 {
		tabBarH = 1
	}
	listH := innerH - 2 - tabBarH
	if listH < 1 {
		listH = 1
	}
	rows := make([]string, 0, listH)

	if pane.Err != "" {
		rows = append(rows, lipgloss.NewStyle().Foreground(colRed).Render(padRight("Erreur: "+pane.Err, innerW)))
	} else if len(pane.Filtered) == 0 {
		msg := "(dossier vide)"
		if pane.FilterText != "" {
			msg = fmt.Sprintf("(aucun résultat pour « %s »)", pane.FilterText)
		}
		rows = append(rows, styleMuted.Render(padRight(msg, innerW)))
	} else {
		cutSet := make(map[string]bool)
		if m.Clipboard.Op == ClipCut {
			for _, cp := range m.Clipboard.Paths {
				cutSet[cp] = true
			}
		}

		for r := 0; r < listH; r++ {
			idx := pane.Scroll + r
			if idx >= len(pane.Filtered) {
				break
			}
			e := pane.Filtered[idx]
			isCursor := idx == pane.Cursor
			isSelected := pane.Selected[e.Path]
			isDropHover := m.Drag.Active && m.Drag.HoverTarget != nil &&
				m.Drag.HoverTarget.Kind == "row" &&
				m.Drag.HoverTarget.PaneIdx == pIdx &&
				m.Drag.HoverTarget.RowIdx == idx

			prefix := " "
			if isSelected {
				prefix = "✓"
			} else if m.DiffMode && m.Split {
				diffMap := m.LeftDiff
				if pIdx == 1 {
					diffMap = m.RightDiff
				}
				switch diffMap[e.Name] {
				case fs.DiffOnly:
					prefix = "+"
				case fs.DiffNewer:
					prefix = ">"
				case fs.DiffOlder:
					prefix = "<"
				case fs.DiffDiff:
					prefix = "≠"
				}
			} else if gs := pane.GitStatus[e.Name]; gs != "" {
				prefix = gs
			}
			nameCol := padRight(prefix+e.Icon()+" "+e.Name, nameW)
			sizeCol := ""
			if sizeW > 0 {
				if e.IsDir {
					sizeCol = padLeft("<DIR>", sizeW-1) + " "
				} else {
					sizeCol = padLeft(fs.FormatSize(e.Size), sizeW-1) + " "
				}
			}
			dateCol := ""
			if dateW > 0 {
				dateCol = padLeft(e.ModTime.Format("02/01/06 15:04"), dateW)
			}

			rowStr := nameCol + sizeCol + dateCol

			st := lipgloss.NewStyle()
			if cutSet[e.Path] {
				st = st.Foreground(colMuted).Italic(true)
			} else if e.IsDir {
				st = st.Foreground(colActive).Bold(true)
			} else {
				st = st.Foreground(colText)
			}

			if isSelected {
				st = st.Background(colSelectBg)
			}
			if isCursor && isActive {
				st = st.Background(colCursorBg).Bold(true)
			} else if isCursor {
				st = st.Background(colSurface)
			}
			if isDropHover {
				st = st.Background(colDropBg).Foreground(colGreen).Bold(true)
			} else if !isCursor && !isSelected && m.DiffMode && m.Split {
				diffMap := m.LeftDiff
				if pIdx == 1 {
					diffMap = m.RightDiff
				}
				switch diffMap[e.Name] {
				case fs.DiffOnly:
					st = st.Foreground(colGreen)
				case fs.DiffNewer:
					st = st.Foreground(colYellow)
				case fs.DiffOlder:
					st = st.Foreground(colMuted)
				case fs.DiffDiff:
					st = st.Foreground(colRed)
				}
			} else if !isCursor && !isSelected {
				if gs := pane.GitStatus[e.Name]; gs == "M" {
					st = st.Foreground(colYellow)
				} else if gs == "A" || gs == "?" {
					st = st.Foreground(colGreen)
				} else if gs == "D" {
					st = st.Foreground(colRed)
				}
			}

			rows = append(rows, st.Render(rowStr))
		}
	}

	for len(rows) < listH {
		rows = append(rows, strings.Repeat(" ", innerW))
	}

	content := breadLine + "\n" + hdr + "\n" + strings.Join(rows, "\n")
	if tabBarH > 0 {
		var tb strings.Builder
		used := 0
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
			if used+tw > innerW {
				break
			}
			tst := lipgloss.NewStyle().Background(colSurface).Foreground(colMuted)
			if ti == m.ActiveTabs[pIdx] {
				tst = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			}
			tb.WriteString(tst.Render(lbl))
			tb.WriteString(" ")
			used += tw + 1
		}
		if used < innerW {
			tb.WriteString(strings.Repeat(" ", innerW-used))
		}
		content = tb.String() + "\n" + content
	}

	borderColor := colBorder
	if isActive && !m.SidebarFocused {
		borderColor = colActive
	}
	if m.Drag.Active && m.Drag.HoverTarget != nil &&
		m.Drag.HoverTarget.Kind == "pane" &&
		m.Drag.HoverTarget.PaneIdx == pIdx {
		borderColor = colGreen
	}
	if m.PaneDrag.Active && m.PaneDrag.TargetPane == pIdx {
		borderColor = colGreen
	} else if m.PaneDrag.Active && m.PaneDrag.SourcePane == pIdx {
		borderColor = colYellow
	}

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Width(w).
		Height(h).
		Render(content)
}

func (m Model) renderBreadcrumb(pIdx, maxW int) string {
	pane := m.Panes[pIdx]
	segs, truncated := visibleBreadcrumbSegs(pane.Path)
	var b strings.Builder
	used := 0
	if truncated && maxW >= 4 {
		b.WriteString(styleMuted.Render("… › "))
		used += 4
	}
	for i, seg := range segs {
		label := seg.label
		sepW := 0
		if i > 0 {
			sepW = 3
		}
		w := runeWidth(label)
		if used+sepW+w > maxW {
			break
		}
		if i > 0 {
			b.WriteString(styleMuted.Render(" › "))
			used += 3
		}
		st := lipgloss.NewStyle().Foreground(colYellow).Bold(true)
		if m.Drag.Active && m.Drag.HoverTarget != nil &&
			m.Drag.HoverTarget.Kind == "breadcrumb" &&
			m.Drag.HoverTarget.PaneIdx == pIdx &&
			m.Drag.HoverTarget.Path == seg.path {
			st = st.Background(colDropBg).Foreground(colGreen)
		}
		b.WriteString(st.Render(label))
		used += w
	}
	if pane.GitBranch != "" {
		gb := fmt.Sprintf(" [%s]", pane.GitBranch)
		if used+runeWidth(gb) <= maxW {
			b.WriteString(lipgloss.NewStyle().Foreground(colGreen).Bold(true).Render(gb))
			used += runeWidth(gb)
		}
	}
	if pane.FilterText != "" {
		flt := fmt.Sprintf(" [/%s]", pane.FilterText)
		if used+runeWidth(flt) <= maxW {
			b.WriteString(lipgloss.NewStyle().Foreground(colAccent).Render(flt))
			used += runeWidth(flt)
		}
	}
	if used < maxW {
		b.WriteString(strings.Repeat(" ", maxW-used))
	}
	return b.String()
}

func (m Model) renderPreview(w, h int) string {
	innerW := w - 2
	innerH := h - 2
	lines := make([]string, 0, innerH)

	if m.Preview.Entry == nil {
		lines = append(lines, styleMuted.Render(padRight("Aucun aperçu", innerW)))
	} else {
		e := m.Preview.Entry
		lines = append(lines, styleDirName.Render(padRight(e.Icon()+" "+e.Name, innerW)))
		info := fs.FormatSize(e.Size)
		if e.IsDir {
			info = "Dossier"
		}
		lines = append(lines, styleMuted.Render(padRight(info+" · "+e.ModTime.Format("02/01/2006 15:04"), innerW)))
		lines = append(lines, styleMuted.Render(strings.Repeat("─", innerW)))

		if m.Preview.Err != "" {
			lines = append(lines, lipgloss.NewStyle().Foreground(colRed).Render(padRight(m.Preview.Err, innerW)))
		} else if m.Preview.IsBinary {
			lines = append(lines, styleMuted.Render(padRight("[Fichier binaire]", innerW)))
		} else if m.Preview.SixelData != "" {
			if len(m.Preview.Lines) > 0 {
				clean := sanitizePreviewLine(m.Preview.Lines[0])
				lines = append(lines, styleFileName.Render(padRight(clean, innerW)))
			}
		} else {
			for _, ln := range m.Preview.Lines {
				if len(lines) >= innerH {
					break
				}
				if m.Preview.IsRawANSI {
					if w := lipgloss.Width(ln); w < innerW {
						ln += strings.Repeat(" ", innerW-w)
					}
					lines = append(lines, ln)
				} else {
					clean := sanitizePreviewLine(ln)
					rtl := hasRTL(clean)
					renderLine := func(s string) string {
						if rtl {
							shaped := shapeBiDiLine(s)
							w := runewidth.StringWidth(shaped)
							if w < innerW {
								shaped = strings.Repeat(" ", innerW-w) + shaped
							} else if w > innerW {
								shaped = runewidth.Truncate(shaped, innerW, "")
							}
							return styleFileName.Render(shaped)
						}
						return styleFileName.Render(padRight(s, innerW))
					}
					if runewidth.StringWidth(clean) <= innerW {
						lines = append(lines, renderLine(clean))
					} else {
						words := strings.Split(clean, " ")
						var curLine strings.Builder
						var curW int
						for _, word := range words {
							ww := runewidth.StringWidth(word)
							if curW > 0 && curW+1+ww > innerW {
								lines = append(lines, renderLine(curLine.String()))
								if len(lines) >= innerH {
									curLine.Reset()
									break
								}
								curLine.Reset()
								curW = 0
							}
							if ww > innerW {
								for _, r := range word {
									rw := runewidth.RuneWidth(r)
									if curW+rw > innerW && curW > 0 {
										lines = append(lines, renderLine(curLine.String()))
										if len(lines) >= innerH {
											curLine.Reset()
											break
										}
										curLine.Reset()
										curW = 0
									}
									curLine.WriteRune(r)
									curW += rw
								}
							} else {
								if curW > 0 {
									curLine.WriteByte(' ')
									curW++
								}
								curLine.WriteString(word)
								curW += ww
							}
						}
						if curLine.Len() > 0 && len(lines) < innerH {
							lines = append(lines, renderLine(curLine.String()))
						}
					}
				}
			}
		}
	}
	for len(lines) < innerH {
		lines = append(lines, strings.Repeat(" ", innerW))
	}

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colBorder).
		Width(w).
		Height(h).
		Render(strings.Join(lines, "\n"))
}

func (m Model) renderStatusBar() string {
	pane := m.activePane()
	selCount, selSize := pane.SelectedStats()

	tbBg := lipgloss.NewStyle().Background(colToolbarBg)
	txtSt := tbBg.Foreground(colText)

	leftPlain := fmt.Sprintf(" %d éléments", len(pane.Filtered))
	if selCount > 0 {
		leftPlain += fmt.Sprintf(" | %d sélectionné(s) (%s)", selCount, fs.FormatSize(selSize))
	}
	if m.Clipboard.Op != ClipNone {
		op := "Copie"
		if m.Clipboard.Op == ClipCut {
			op = "Couper"
		}
		leftPlain += fmt.Sprintf(" | ⎘ %s (%d)", op, len(m.Clipboard.Paths))
	}

	statusPlain := ""
	statusStyled := ""
	if m.Progress.Active {
		pct := 0
		if m.Progress.Total > 0 {
			pct = int(float64(m.Progress.Done) * 100.0 / float64(m.Progress.Total))
			if pct > 100 {
				pct = 100
			}
		}
		barW := 10
		filled := pct * barW / 100
		bar := strings.Repeat("█", filled) + strings.Repeat("░", barW-filled)
		extra := ""
		if m.Progress.SpeedBps > 0 {
			mbps := m.Progress.SpeedBps / (1024 * 1024)
			etaStr := ""
			if rem := m.Progress.Total - m.Progress.Done; rem > 0 {
				secs := int(float64(rem) / m.Progress.SpeedBps)
				if secs >= 0 {
					etaStr = fmt.Sprintf(" ~%ds", secs)
				}
			}
			extra = fmt.Sprintf(" · %.1f Mo/s%s", mbps, etaStr)
		}
		qStr := ""
		if len(m.TransferQueue) > 0 {
			qStr = fmt.Sprintf(" (+%d)", len(m.TransferQueue))
		}
		pTxt := fmt.Sprintf(" %s [%s] %d%% (%s/%s%s)%s Échap:Annuler",
			m.Progress.Label, bar, pct, fs.FormatSize(m.Progress.Done), fs.FormatSize(m.Progress.Total), extra, qStr)
		statusPlain = " |" + pTxt
		statusStyled = txtSt.Render(" |") + tbBg.Foreground(colYellow).Bold(true).Render(pTxt)
	} else if m.StatusMsg != "" && time.Since(m.StatusTime) < 6*time.Second {
		statusPlain = " | " + m.StatusMsg
		st := tbBg.Foreground(colGreen)
		if m.StatusErr {
			st = tbBg.Foreground(colRed).Bold(true)
		}
		statusStyled = txtSt.Render(" | ") + st.Render(m.StatusMsg)
	}

	rightPlain := "Tab:Panneau  F2:Renommer  /:Filtrer  ?:Aide  q:Quitter "
	lw := runeWidth(leftPlain) + runeWidth(statusPlain)
	rw := runeWidth(rightPlain)

	if lw > m.Width {
		// Truncate cleanly on plain text when terminal is very narrow
		combined := padRight(leftPlain+statusPlain, m.Width)
		return txtSt.Render(combined)
	}

	gap := m.Width - lw - rw
	if gap < 1 {
		rightPlain = ""
		gap = m.Width - lw
	}
	if gap < 0 {
		gap = 0
	}

	return txtSt.Render(leftPlain) +
		statusStyled +
		tbBg.Render(strings.Repeat(" ", gap)) +
		txtSt.Render(rightPlain)
}

func (m Model) overlayContextMenu(base string) string {
	mw := 34
	lines := make([]string, 0, len(m.CtxMenu.Items))
	for i, item := range m.CtxMenu.Items {
		sc := item.Shortcut
		labelW := mw - 2 - runeWidth(sc) - 1
		txt := padRight(item.Label, labelW) + " " + sc
		st := lipgloss.NewStyle().Foreground(colText).Background(colSurface)
		if item.Danger {
			st = st.Foreground(colRed)
		}
		if item.Disabled {
			st = st.Foreground(colMuted)
		}
		if (i == m.CtxMenu.Hover || (m.CtxMenu.SubOpen && i == m.CtxMenu.SubParentIdx)) && !item.Disabled {
			st = st.Background(colActive).Foreground(colBg).Bold(true)
		}
		lines = append(lines, st.Render(txt))
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colActive).
		Background(colSurface).
		Render(strings.Join(lines, "\n"))

	mx, my := m.CtxMenu.X, m.CtxMenu.Y
	mh := len(m.CtxMenu.Items) + 2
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
	out := placeOverlay(mx, my, box, base)

	// Render submenu if open
	if m.CtxMenu.SubOpen && m.CtxMenu.SubParentIdx >= 0 && m.CtxMenu.SubParentIdx < len(m.CtxMenu.Items) {
		subItems := m.CtxMenu.Items[m.CtxMenu.SubParentIdx].SubItems
		if len(subItems) > 0 {
			sw := 28
			subLines := make([]string, 0, len(subItems))
			for j, sub := range subItems {
				txt := padRight(sub.Label, sw-2)
				st := lipgloss.NewStyle().Foreground(colText).Background(colSurface)
				if sub.Disabled {
					st = st.Foreground(colMuted)
				}
				if j == m.CtxMenu.SubHover && !sub.Disabled {
					st = st.Background(colActive).Foreground(colBg).Bold(true)
				}
				subLines = append(subLines, st.Render(txt))
			}
			subBox := lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colAccent).
				Background(colSurface).
				Render(strings.Join(subLines, "\n"))
			out = placeOverlay(m.CtxMenu.SubX, m.CtxMenu.SubY, subBox, out)
		}
	}
	return out
}

func (m Model) overlayDragGhost(base string) string {
	copyMode := m.Drag.CopyMode
	if !copyMode {
		destDir := ""
		if m.Drag.HoverTarget != nil {
			destDir = m.Drag.HoverTarget.Path
		}
		copyMode = isDragCopyOnly(m.Drag.Paths, destDir)
	}
	action := "Déplacer"
	bg := colActive
	if copyMode {
		action = "Copier"
		bg = colGreen
	}
	target := ""
	if m.Drag.HoverTarget != nil && m.Drag.HoverTarget.DropLabel != "" {
		target = " → " + m.Drag.HoverTarget.DropLabel
	}
	badge := lipgloss.NewStyle().
		Background(bg).
		Foreground(colBg).
		Bold(true).
		Padding(0, 1).
		Render(fmt.Sprintf("⇄ %s: %s%s", action, m.Drag.Label, target))

	gx := m.Drag.MouseX + 2
	gy := m.Drag.MouseY
	if gx+runeWidth(badge) >= m.Width {
		gx = m.Width - runeWidth(badge) - 1
	}
	if gx < 0 {
		gx = 0
	}
	if gy >= m.Height {
		gy = m.Height - 1
	}
	return placeOverlay(gx, gy, badge, base)
}

func (m Model) overlayPaneDragGhost(base string) string {
	srcLabel := "Panneau Gauche"
	if m.PaneDrag.SourcePane == 1 {
		srcLabel = "Panneau Droit"
	}
	txt := "⇄ Intervertir " + srcLabel
	if m.PaneDrag.TargetPane >= 0 {
		dstLabel := "Panneau Gauche"
		if m.PaneDrag.TargetPane == 1 {
			dstLabel = "Panneau Droit"
		}
		txt += " ↔ " + dstLabel
	}
	badge := lipgloss.NewStyle().
		Background(colYellow).
		Foreground(colBg).
		Bold(true).
		Padding(0, 1).
		Render(txt)
	gx := m.PaneDrag.MouseX + 2
	gy := m.PaneDrag.MouseY
	if gx+runeWidth(badge) >= m.Width {
		gx = m.Width - runeWidth(badge) - 1
	}
	if gx < 0 {
		gx = 0
	}
	if gy >= m.Height {
		gy = m.Height - 1
	}
	return placeOverlay(gx, gy, badge, base)
}

func (m Model) overlayModal(base string) string {
	if m.Modal == ModalTheme {
		return m.overlayThemeModal(base)
	}
	if m.Modal == ModalSearch {
		return m.overlaySearchModal(base)
	}
	if m.Modal == ModalEditor {
		return m.overlayEditorModal(base)
	}
	if m.Modal == ModalBulkRename {
		return m.overlayBulkRenameModal(base)
	}
	if m.Modal == ModalDiskUsage {
		return m.overlayDiskUsageModal(base)
	}
	if m.Modal == ModalShellCmd {
		return m.overlayShellModal(base)
	}
	if m.Modal == ModalCmdPalette {
		return m.overlayPaletteModal(base)
	}
	if m.Modal == ModalGit {
		return m.overlayGitModal(base)
	}
	if m.Modal == ModalSync {
		return m.overlaySyncModal(base)
	}
	if m.Modal == ModalSFTPStatus {
		return m.overlaySFTPStatusModal(base)
	}
	if m.Modal == ModalSFTP {
		return m.overlaySFTPModal(base)
	}
	if m.Modal == ModalFileDiff {
		return m.overlayFileDiffModal(base)
	}
	if m.Modal == ModalSFTPHostKey {
		return m.overlaySFTPHostKeyModal(base)
	}
	if m.Modal == ModalHelp {
		return m.overlayHelpModal(base)
	}
	var body string
	switch m.Modal {
	case ModalProperties:
		body = m.renderPropertiesBody()
	case ModalDeleteConfirm:
		body = fmt.Sprintf("%s\n\n%s\n\n[Entrée] Confirmer   [Échap] Annuler", m.ModalTitle, m.ModalHint)
	default:
		body = fmt.Sprintf("%s\n\n%s\n\n[Entrée] Valider   [Échap] Annuler", m.ModalTitle, m.Input.View())
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colActive).
		Background(colSurface).
		Foreground(colText).
		Padding(1, 2).
		Render(body)

	bw := lipgloss.Width(box)
	bh := lipgloss.Height(box)
	x := (m.Width - bw) / 2
	y := (m.Height - bh) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return placeOverlay(x, y, box, base)
}

func (m Model) renderPropertiesBody() string {
	if m.Props == nil {
		return "Aucune propriété disponible."
	}
	pr := m.Props
	lbl := lipgloss.NewStyle().Foreground(colMuted).Bold(true)
	val := lipgloss.NewStyle().Foreground(colText)

	row := func(k, v string) string {
		return lbl.Render(padRight(k, 16)) + " " + val.Render(v)
	}

	lines := []string{
		lipgloss.NewStyle().Foreground(colActive).Bold(true).Render("PROPRIÉTÉS : " + pr.Name),
		strings.Repeat("─", 54),
		row("Type :", pr.TypeLabel),
		row("Emplacement :", pr.ParentDir),
		row("Chemin :", pr.Path),
		row("Taille :", fmt.Sprintf("%s (%d octets)", fs.FormatSize(pr.Size), pr.Size)),
	}
	if pr.IsDir {
		lines = append(lines, row("Contenu :", fmt.Sprintf("%d fichier(s), %d dossier(s)", pr.FileCount, pr.DirCount)))
	}
	lines = append(lines,
		row("Modifié le :", pr.ModTime.Format("02/01/2006 15:04:05")),
		row("Permissions :", fmt.Sprintf("%s (%04o)", pr.Mode.String(), pr.Mode.Perm())),
		row("Attributs :", pr.Attributes),
	)
	if pr.SymlinkTarget != "" {
		lines = append(lines, row("Cible du lien :", pr.SymlinkTarget))
	}
	if pr.EXIF != "" {
		lines = append(lines, row("EXIF :", pr.EXIF))
	}
	if pr.SHA256 != "" {
		lines = append(lines, row("SHA-256 :", pr.SHA256))
	}
	if pr.SHA512 != "" {
		s5 := pr.SHA512
		if len(s5) > 48 {
			s5 = s5[:48] + "…"
		}
		lines = append(lines, row("SHA-512 :", s5))
	}
	if strings.HasPrefix(m.HashVerifyResult, "ok:") {
		lines = append(lines, lipgloss.NewStyle().Foreground(colGreen).Bold(true).Render(strings.TrimPrefix(m.HashVerifyResult, "ok:")))
	} else if strings.HasPrefix(m.HashVerifyResult, "bad:") {
		lines = append(lines, lipgloss.NewStyle().Foreground(colRed).Bold(true).Render(strings.TrimPrefix(m.HashVerifyResult, "bad:")))
	}
	hint := "[c] Chmod"
	if pr.SHA256 != "" || pr.SHA512 != "" {
		hint += "  [v] Vérifier hash"
	}
	if pr.HasZoneID {
		hint += "  [z] Débloquer"
	}
	hint += "  [Entrée / Échap] Fermer"
	lines = append(lines, "", styleMuted.Render(hint))
	return strings.Join(lines, "\n")
}

func (m Model) overlayThemeModal(base string) string {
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
	innerW := bw - 6 // 2 border + 4 padding
	innerH := bh - 4 // 2 border + 2 padding
	leftW := 28
	rightW := innerW - leftW - 2

	surfBg := lipgloss.NewStyle().Background(colSurface)
	gap2 := surfBg.Render("  ")
	gap1 := surfBg.Render(" ")

	title := surfBg.Foreground(colActive).Bold(true).
		Render(padRight("CONFIGURATEUR DE THÈME — "+m.ActiveTheme.Name, innerW))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	var bodyLines []string
	bodyLines = append(bodyLines, title, sep)

	rowsCount := len(slots)
	if len(presets) > rowsCount {
		rowsCount = len(presets)
	}
	maxRows := innerH - 4
	if rowsCount > maxRows {
		rowsCount = maxRows
	}

	for i := 0; i < rowsCount; i++ {
		// Left column: Preset
		leftCell := surfBg.Render(strings.Repeat(" ", leftW))
		if i < len(presets) {
			p := presets[i]
			mark := "  "
			if i == m.ThemeEd.PresetIdx {
				mark = "▸ "
			}
			st := surfBg.Foreground(colText)
			if m.ThemeEd.Column == 0 && i == m.ThemeEd.PresetIdx {
				st = st.Background(colActive).Foreground(colBg).Bold(true)
			} else if p.Name == m.ActiveTheme.Name {
				st = st.Foreground(colGreen).Bold(true)
			}
			leftCell = st.Render(padRight(mark+p.Name, leftW))
		}

		// Right column: Color slot
		rightCell := surfBg.Render(strings.Repeat(" ", rightW))
		if i < len(slots) {
			sl := slots[i]
			hexVal := sl.Get(&m.ActiveTheme)
			swatch := surfBg.Foreground(lipgloss.Color(hexVal)).Render("██")
			labelW := rightW - 12 // 2(swatch) + 1(space) + 1(space) + 8(hex)
			labelTxt := padRight(sl.Label, labelW)
			st := surfBg.Foreground(colText)
			if m.ThemeEd.Column == 1 && i == m.ThemeEd.SlotIdx {
				st = st.Background(colCursorBg).Bold(true)
			}
			if m.ThemeEd.Column == 1 && i == m.ThemeEd.SlotIdx && m.ThemeEd.EditingHex {
				rawVal := m.Input.Value()
				editBox := lipgloss.NewStyle().
					Background(colActive).
					Foreground(colBg).
					Bold(true).
					Render(padRight(rawVal+"▏", 8))
				rightCell = swatch + gap1 + st.Render(labelTxt+" ") + editBox
			} else {
				valTxt := padLeft(hexVal, 8)
				rightCell = swatch + gap1 + st.Render(labelTxt+" "+valTxt)
			}
		}

		bodyLines = append(bodyLines, leftCell+gap2+rightCell)
	}

	for len(bodyLines) < innerH-1 {
		bodyLines = append(bodyLines, surfBg.Render(strings.Repeat(" ", innerW)))
	}

	btnSave := lipgloss.NewStyle().Background(colGreen).Foreground(colBg).Bold(true).Render(" [Sauvegarder] ")
	btnReset := lipgloss.NewStyle().Background(colBorder).Foreground(colYellow).Bold(true).Render(" [Réinitialiser] ")
	btnCancel := lipgloss.NewStyle().Background(colBorder).Foreground(colRed).Bold(true).Render(" [Fermer] ")
	hint := surfBg.Foreground(colMuted).Render(" Tab:Col Entrée:Édit")
	footer := btnSave + gap2 + btnReset + gap2 + btnCancel + hint
	if rem := innerW - lipgloss.Width(footer); rem > 0 {
		footer += surfBg.Render(strings.Repeat(" ", rem))
	}
	bodyLines = append(bodyLines, footer)

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colActive).
		Background(colSurface).
		Foreground(colText).
		Padding(1, 2).
		Width(bw).
		Height(bh).
		Render(strings.Join(bodyLines, "\n"))

	bx := (m.Width - bw) / 2
	by := (m.Height - bh) / 2
	if bx < 0 {
		bx = 0
	}
	if by < 0 {
		by = 0
	}
	return placeOverlay(bx, by, box, base)
}

func (m Model) overlaySearchModal(base string) string {
	bw := 84
	bh := 26
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	listH := bh - 9
	if listH < 3 {
		listH = 3
	}

	surfBg := lipgloss.NewStyle().Background(colSurface)
	titleTxt := "RECHERCHE RAPIDE — " + filepath.Base(m.activePane().Path)
	modeLabel := " [Mode: Nom (Tab)]  "
	if m.Search.ContentMode {
		modeLabel = " [Mode: Contenu]    "
	}
	titleW := innerW - 20
	if titleW < 10 {
		titleW = 10
	}
	modeBtn := lipgloss.NewStyle().Background(colBorder).Foreground(colYellow).Bold(true).
		Render(padRight(modeLabel, 20))
	headerLine := surfBg.Foreground(colActive).Bold(true).Render(padRight(titleTxt, titleW)) + modeBtn

	// Input line (plain text cursor rendering to keep background uniform)
	qText := m.Input.Value()
	inputLine := lipgloss.NewStyle().Background(colCursorBg).Foreground(colText).Bold(true).
		Render(padRight(" ⌕ "+qText+"▏", innerW))

	// Info / stats line
	infoStr := "Tapez pour rechercher récursivement..."
	if m.Search.Searching {
		infoStr = "Recherche en cours..."
	} else if strings.TrimSpace(qText) != "" {
		infoStr = fmt.Sprintf("%d résultat(s) en %s", len(m.Search.Results), m.Search.Elapsed.Round(time.Millisecond))
	}
	infoLine := surfBg.Foreground(colMuted).Render(padRight(infoStr, innerW))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	var lines []string
	lines = append(lines, headerLine, inputLine, infoLine, sep)

	for r := 0; r < listH; r++ {
		idx := m.Search.Scroll + r
		if idx >= len(m.Search.Results) {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
			continue
		}
		res := m.Search.Results[idx]
		st := surfBg.Foreground(colText)
		if res.Entry.IsDir {
			st = surfBg.Foreground(colActive).Bold(true)
		}
		if idx == m.Search.Cursor {
			st = st.Background(colCursorBg).Bold(true)
		}

		label := res.Entry.Icon() + " " + res.RelPath
		if res.MatchLine > 0 {
			label = fmt.Sprintf("%s %s:%d  %s", res.Entry.Icon(), res.RelPath, res.MatchLine, res.Snippet)
		}
		lines = append(lines, st.Render(padRight(label, innerW)))
	}

	footer := surfBg.Foreground(colMuted).Render(padRight("Entrée/Clic:Aller au fichier  Tab:Nom/Contenu  ↑/↓:Naviguer  Échap:Fermer", innerW))
	lines = append(lines, footer)

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colActive).
		Background(colSurface).
		Foreground(colText).
		Padding(1, 2).
		Width(bw).
		Height(bh).
		Render(strings.Join(lines, "\n"))

	bx := (m.Width - bw) / 2
	by := (m.Height - bh) / 2
	if bx < 0 {
		bx = 0
	}
	if by < 0 {
		by = 0
	}
	return placeOverlay(bx, by, box, base)
}

func (m Model) overlayEditorModal(base string) string {
	bw, bh, innerW, areaH := m.editorDimensions()
	surfBg := lipgloss.NewStyle().Background(colSurface)
	gap2 := surfBg.Render("  ")

	dirtyMark := ""
	if m.Editor.Dirty {
		dirtyMark = " *"
	}
	titleTxt := fmt.Sprintf("✎ ÉDITEUR — %s%s", m.Editor.FileName, dirtyMark)
	titleW := innerW - 100
	if titleW < 10 {
		titleW = 10
	}
	titleStyle := surfBg.Foreground(colActive).Bold(true)
	if m.Editor.Dirty {
		titleStyle = surfBg.Foreground(colYellow).Bold(true)
	}
	eolTxt := " [LF] "
	if m.Editor.UseCRLF {
		eolTxt = "[CRLF]"
	}
	btnEOL := lipgloss.NewStyle().Background(colBorder).Foreground(colText).Bold(true).Render(eolTxt)
	encLabel := "[" + m.Editor.Encoding.ShortLabel() + "]"
	encPad := padRight(strings.Repeat(" ", (13-runeWidth(encLabel))/2)+encLabel, 13)
	encBg := colBorder
	encFg := colYellow
	if m.Editor.EncodingMenuOpen {
		encBg = colActive
		encFg = colBg
	}
	btnEnc := lipgloss.NewStyle().Background(encBg).Foreground(encFg).Bold(true).Render(encPad)
	filesBg := colBorder
	filesFg := colText
	if m.Editor.ExplorerOpen {
		filesBg = colActive
		filesFg = colBg
	}
	btnFiles := lipgloss.NewStyle().Background(filesBg).Foreground(filesFg).Bold(true).Render(" [Fichiers ^B] ")
	diffBg := colBorder
	diffFg := colText
	if m.Editor.DiffOpen {
		diffBg = colActive
		diffFg = colBg
	}
	btnDiff := lipgloss.NewStyle().Background(diffBg).Foreground(diffFg).Bold(true).Render("  [Diff]  ")
	outBg := colBorder
	outFg := colText
	if m.Editor.OutlineOpen {
		outBg = colActive
		outFg = colBg
	}
	btnOutline := lipgloss.NewStyle().Background(outBg).Foreground(outFg).Bold(true).Render(" [Symboles ^O] ")
	btnSave := lipgloss.NewStyle().Background(colGreen).Foreground(colBg).Bold(true).Render(" [Sauvegarder ^S]  ")
	btnClose := lipgloss.NewStyle().Background(colBorder).Foreground(colRed).Bold(true).Render(" [Fermer] ")
	headerLine := titleStyle.Render(padRight(titleTxt, titleW)) + btnEOL + gap2 + btnEnc + gap2 + btnFiles + gap2 + btnDiff + gap2 + btnOutline + gap2 + btnSave + gap2 + btnClose
	var tabBarLine string
	if len(m.Editor.Tabs) > 0 {
		var tb strings.Builder
		usedT := 0
		for i, tab := range m.Editor.Tabs {
			lbl := " " + tab.FileName
			if tab.Dirty {
				lbl += "*"
			}
			lbl += " "
			tw := runeWidth(lbl)
			if usedT+tw+3 > innerW {
				break
			}
			st := lipgloss.NewStyle().Background(colBorder).Foreground(colText)
			xSt := lipgloss.NewStyle().Background(colBorder).Foreground(colMuted)
			if i == m.Editor.ActiveTab {
				st = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
				xSt = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			}
			tb.WriteString(st.Render(lbl))
			tb.WriteString(xSt.Render("× "))
			tb.WriteString(surfBg.Render(" "))
			usedT += tw + 3
		}
		if usedT+3 <= innerW {
			tb.WriteString(lipgloss.NewStyle().Background(colBorder).Foreground(colGreen).Bold(true).Render(" + "))
			usedT += 3
		}
		if usedT < innerW {
			tb.WriteString(surfBg.Render(strings.Repeat(" ", innerW-usedT)))
		}
		tabBarLine = tb.String()
	}
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	var footerLine string
	if m.Editor.ConfirmClose {
		footerLine = lipgloss.NewStyle().Background(colRed).Foreground(colBg).Bold(true).
			Render(padRight("Modifications non enregistrées ! [O] Sauvegarder & Quitter  [N] Ignorer  [Échap] Retour", innerW))
	} else if m.Editor.WrapLimitOpen {
		footerLine = lipgloss.NewStyle().Background(colCursorBg).Foreground(colYellow).Bold(true).
			Render(padRight(" Limite wrap (0 = auto, ex: 80) : "+m.Editor.WrapLimitInput+"▏   [Entrée:Valider  Échap:Annuler]", innerW))
	} else if m.Editor.SaveAsOpen {
		footerLine = lipgloss.NewStyle().Background(colCursorBg).Foreground(colGreen).Bold(true).
			Render(padRight(" Enregistrer sous (nom ou chemin) : "+m.Editor.SaveAsInput+"▏   [Entrée:Valider  Échap:Annuler]", innerW))
	} else if m.Editor.SearchOpen {
		fSt := surfBg.Foreground(colText)
		rSt := surfBg.Foreground(colText)
		if !m.Editor.FocusReplace {
			fSt = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true)
		} else {
			rSt = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true)
		}
		flags := ""
		if m.Editor.FindMatchCase {
			flags += "[Aa]"
		} else {
			flags += " Aa "
		}
		if m.Editor.FindRegex {
			flags += "[.*]"
		} else {
			flags += " .* "
		}
		curMatch, totMatch := m.Editor.Code.CountMatches(m.Editor.FindQuery, m.Editor.FindMatchCase, m.Editor.FindRegex)
		matchBadge := ""
		if m.Editor.FindQuery != "" {
			if totMatch > 0 {
				matchBadge = fmt.Sprintf(" %d/%d ", curMatch, totMatch)
			} else {
				matchBadge = " 0/0 "
			}
		}
		if m.Editor.ReplaceMode {
			bar := fSt.Render(" Chercher: "+m.Editor.FindQuery+"▏ ") +
				surfBg.Foreground(colYellow).Bold(true).Render(matchBadge) +
				rSt.Render(" Remplacer: "+m.Editor.ReplaceText+"▏ ") +
				surfBg.Foreground(colActive).Render(" "+flags+" ") +
				surfBg.Foreground(colMuted).Render("Entrée:Suiv ^R:Remp ^A:Tout Alt+C/R:Opt ^L:Occur Échap:Fermer")
			footerLine = padRight(bar, innerW)
		} else {
			bar := fSt.Render(" Chercher: "+m.Editor.FindQuery+"▏ ") +
				surfBg.Foreground(colYellow).Bold(true).Render(matchBadge) +
				surfBg.Foreground(colActive).Render(" "+flags+" ") +
				surfBg.Foreground(colMuted).Render("Entrée:Suivant Alt+C:Casse Alt+R:Regex ^L:Occur Échap:Fermer")
			footerLine = padRight(bar, innerW)
		}
	} else if m.Editor.DiffOpen {
		status := fmt.Sprintf("DIFF AVANT SAUVEGARDE (%d lignes) | ↑/↓:Défiler  ^S:Sauvegarder  Échap/Alt+D:Retour",
			len(m.Editor.DiffLines))
		footerLine = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true).Render(padRight(status, innerW))
	} else if m.Editor.GoToLineOpen {
		bar := lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true).
			Render(" Aller à la ligne[:col]: "+m.Editor.GoToLineInput+"▏ ") +
			surfBg.Foreground(colMuted).Render(" Entrée:Aller  Échap:Fermer")
		footerLine = padRight(bar, innerW)
	} else if m.Editor.Code.AllSelected {
		status := fmt.Sprintf("TOUT SÉLECTIONNÉ (%d lignes) | ^C:Copier ^X:Couper Tab/Shift+Tab:Indenter Backspace:Effacer Échap:Désélectionner",
			m.Editor.Code.LineCount())
		footerLine = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true).Render(padRight(status, innerW))
	} else if m.Editor.Code.SelActive && m.Editor.Code.HasSelection() {
		status := fmt.Sprintf("SÉLECTION | L%d C%d | ^C:Copier ^X:Couper Tab/Shift+Tab:Indenter Backspace:Effacer Échap:Désélectionner",
			m.Editor.Code.Row+1, m.Editor.Code.Col+1)
		footerLine = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true).Render(padRight(status, innerW))
	} else if m.Editor.Code.MultiActive {
		status := fmt.Sprintf("MULTI-OCCUR (%d) «%s» | L%d C%d | Taper:Modifier  ←/→:Curseur  Échap/Entrée:Terminer",
			len(m.Editor.Code.MultiSpots), m.Editor.Code.MultiQuery, m.Editor.Code.Row+1, m.Editor.Code.Col+1)
		footerLine = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true).Render(padRight(status, innerW))
	} else if m.Editor.ExplorerOpen && m.Editor.ExplorerFocus {
		var status string
		if m.Editor.ExplorerInputMode == "confirm_empty_rb" {
			status = "Vider la corbeille définitivement ?  [O/Entrée] Oui   [N/Échap] Non"
			footerLine = lipgloss.NewStyle().Background(colRed).Foreground(colBg).Bold(true).Render(padRight(status, innerW))
		} else if m.Editor.ExplorerInputMode == "confirm_del" {
			name := ""
			if m.Editor.ExplorerCursor >= 0 && m.Editor.ExplorerCursor < len(m.Editor.ExplorerEntries) {
				name = m.Editor.ExplorerEntries[m.Editor.ExplorerCursor].Name
			}
			status = fmt.Sprintf("Supprimer « %s » ?  [O/Entrée] Oui   [N/Échap] Non", name)
			footerLine = lipgloss.NewStyle().Background(colRed).Foreground(colBg).Bold(true).Render(padRight(status, innerW))
		} else {
			if m.Editor.ExplorerInputMode != "" {
				status = "EXPLORATEUR | Entrée:Valider  ^V:Coller  ←/→:Curseur  Échap:Annuler"
			} else {
				status = "EXPLORATEUR | Entrée/→:Ouvrir  ←:Parent  n:Fichier  F7:Dossier  F2:Renom  Suppr:Effacer  Tab:Code"
			}
			footerLine = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true).Render(padRight(status, innerW))
		}
	} else {
		barBg := lipgloss.NewStyle().Background(colCursorBg)
		posBadge := lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true).
			Render(fmt.Sprintf(" L%d C%d · %d lignes ", m.Editor.Code.Row+1, m.Editor.Code.Col+1, m.Editor.Code.LineCount()))
		keySt := barBg.Foreground(colYellow).Bold(true)
		lblSt := barBg.Foreground(colText)
		divSt := barBg.Foreground(colMuted)
		hints := []struct{ k, l string }{
			{"^S", "Sauv"},
			{"^G", "Ligne"},
			{"^D", "Dupl"},
			{"Alt+K", "Suppr"},
			{"^K", "Comm"},
			{"^F", "Cherch"},
			{"Alt+J", "+Occur"},
			{"^]", "Paire"},
			{"Alt+D", "Diff"},
		}
		var rightStr string
		rightW := 0
		if innerW >= 76 {
			rightW = 38
			asSt := lipgloss.NewStyle().Background(colBorder).Foreground(colMuted)
			asTxt := " [Sav:^S]  "
			if m.AutoSaveOnFocus {
				asSt = lipgloss.NewStyle().Background(colGreen).Foreground(colBg).Bold(true)
				asTxt = "[Sav:Focus]"
			}
			wrapSt := lipgloss.NewStyle().Background(colBorder).Foreground(colMuted)
			if m.Editor.Code.WordWrap {
				wrapSt = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			}
			limTxt := "[Auto]"
			if m.Editor.Code.WrapCol > 0 {
				limTxt = padRight(fmt.Sprintf("[%dc]", m.Editor.Code.WrapCol), 6)
			}
			limSt := lipgloss.NewStyle().Background(colBorder).Foreground(colYellow)
			wsSt := lipgloss.NewStyle().Background(colBorder).Foreground(colMuted)
			if m.Editor.Code.ShowWhitespace {
				wsSt = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			}
			indSt := lipgloss.NewStyle().Background(colBorder).Foreground(colText)
			indLbl := "[" + m.Editor.Code.IndentLabel() + "]"
			if len(indLbl) < 7 {
				indLbl = padRight(" "+indLbl, 7)
			}
			sp := barBg.Render(" ")
			rightStr = asSt.Render(asTxt) + sp + wrapSt.Render("[Wrap]") + sp + limSt.Render(limTxt) + sp + wsSt.Render("[·→]") + sp + indSt.Render(indLbl)
		}
		availHints := innerW - rightW
		var sb strings.Builder
		sb.WriteString(posBadge)
		usedW := runeWidth(fmt.Sprintf(" L%d C%d · %d lignes ", m.Editor.Code.Row+1, m.Editor.Code.Col+1, m.Editor.Code.LineCount()))
		for _, h := range hints {
			segW := 2 + runeWidth(h.k) + 1 + runeWidth(h.l)
			if usedW+segW > availHints {
				break
			}
			sb.WriteString(divSt.Render("  "))
			sb.WriteString(keySt.Render(h.k))
			sb.WriteString(lblSt.Render(" " + h.l))
			usedW += segW
		}
		if usedW < availHints {
			sb.WriteString(barBg.Render(strings.Repeat(" ", availHints-usedW)))
		}
		sb.WriteString(rightStr)
		footerLine = sb.String()
	}

	var bodyView string
	if m.Editor.DiffOpen {
		diffOut := make([]string, areaH)
		for i := 0; i < areaH; i++ {
			idx := m.Editor.DiffScroll + i
			if idx >= len(m.Editor.DiffLines) {
				diffOut[i] = surfBg.Render(strings.Repeat(" ", innerW))
				continue
			}
			dl := m.Editor.DiffLines[idx]
			prefix := "  "
			fg := colText
			bg := colSurface
			switch dl.Op {
			case fs.LineDel:
				prefix = "- "
				fg = colRed
				bg = colCursorBg
			case fs.LineAdd:
				prefix = "+ "
				fg = colGreen
				bg = colCursorBg
			}
			lno := "    "
			if dl.LeftNo > 0 {
				lno = fmt.Sprintf("%4d", dl.LeftNo)
			} else if dl.RightNo > 0 {
				lno = fmt.Sprintf("%4d", dl.RightNo)
			}
			txt := strings.ReplaceAll(dl.Text, "\t", "  ")
			line := fmt.Sprintf("%s %s%s", lno, prefix, txt)
			diffOut[i] = lipgloss.NewStyle().Background(bg).Foreground(fg).Render(padRight(truncateAnsi(line, innerW), innerW))
		}
		bodyView = strings.Join(diffOut, "\n")
	} else {
		bodyView = m.Editor.Code.View()
		codeW := m.editorCodeWidth()
		expW := m.editorExplorerWidth()
		hasOutline := m.Editor.OutlineOpen && innerW >= 50
		if expW > 0 || hasOutline {
			codeLines := strings.Split(bodyView, "\n")
			var expLines []string
			if expW > 0 {
				expLines = m.renderEditorExplorer(expW, areaH)
			}
			var outLines []string
			outlineW := 0
			if hasOutline {
				outlineW = innerW - codeW - 1
				if expW > 0 {
					outlineW -= expW + 1
				}
				if outlineW > 2 {
					outLines = m.renderEditorOutline(outlineW, areaH)
				}
			}
			combined := make([]string, areaH)
			div := surfBg.Foreground(colBorder).Render("│")
			for i := 0; i < areaH; i++ {
				var rowStr string
				if expW > 0 {
					el := strings.Repeat(" ", expW)
					if i < len(expLines) {
						el = expLines[i]
					}
					rowStr += el + div
				}
				cl := ""
				if i < len(codeLines) {
					cl = codeLines[i]
				}
				rowStr += cl
				if outlineW > 2 {
					ol := strings.Repeat(" ", outlineW)
					if i < len(outLines) {
						ol = outLines[i]
					}
					rowStr += div + ol
				}
				combined[i] = rowStr
			}
			bodyView = strings.Join(combined, "\n")
		}
	}

	content := headerLine + "\n"
	if tabBarLine != "" {
		content += surfBg.Render(strings.Repeat(" ", innerW)) + "\n" + tabBarLine + "\n"
	}
	content += sep + "\n" + bodyView + "\n" + footerLine

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colActive).
		Background(colSurface).
		Foreground(colText).
		Padding(1, 2).
		Width(bw).
		Height(bh).
		Render(content)

	bx := (m.Width - bw) / 2
	by := (m.Height - bh) / 2
	if bx < 0 {
		bx = 0
	}
	if by < 0 {
		by = 0
	}
	out := placeOverlay(bx, by, box, base)

	if m.Editor.EncodingMenuOpen {
		menuW := 28
		menuX := bx + 3 + innerW - 92
		if menuX+menuW > bx+bw-2 {
			menuX = bx + bw - 2 - menuW
		}
		if menuX < bx+1 {
			menuX = bx + 1
		}
		menuY := by + 3
		var rows []string
		for i, enc := range fs.AllTextEncodings {
			mark := "  "
			if enc == m.Editor.Encoding {
				mark = "✓ "
			}
			line := fmt.Sprintf("%d. %s%s", i+1, mark, enc.Label())
			st := surfBg.Foreground(colText)
			if i == m.Editor.EncodingCursor {
				st = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			}
			rows = append(rows, st.Render(padRight(line, menuW-2)))
		}
		menuBox := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colActive).
			Background(colSurface).
			Render(strings.Join(rows, "\n"))
		out = placeOverlay(menuX, menuY, menuBox, out)
	}

	if m.Editor.CompOpen && len(m.Editor.CompItems) > 0 {
		popup := m.renderEditorCompletionPopup()
		pw := lipgloss.Width(popup)
		ph := lipgloss.Height(popup)
		expOff := 0
		if ew := m.editorExplorerWidth(); ew > 0 {
			expOff = ew + 1
		}
		curX := bx + 3 + expOff + m.Editor.Code.gutterWidth() + (m.Editor.Code.Col - m.Editor.Code.ScrollX)
		curY := by + 4 + (m.Editor.Code.Row - m.Editor.Code.ScrollY) + 1
		if curY+ph > by+bh-1 {
			curY = curY - ph - 1
		}
		if curX+pw > bx+bw-2 {
			curX = bx + bw - 2 - pw
		}
		if curX < bx+1 {
			curX = bx + 1
		}
		if curY < by+1 {
			curY = by + 1
		}
		out = placeOverlay(curX, curY, popup, out)
	}
	return out
}

func (m Model) renderEditorExplorer(w, h int) []string {
	surfBg := lipgloss.NewStyle().Background(colSurface)
	lines := make([]string, h)
	titleCol := colAccent
	if m.Editor.ExplorerFocus {
		titleCol = colActive
	}
	dirName := filepath.Base(m.Editor.ExplorerDir)
	if dirName == "" || dirName == "." {
		dirName = m.Editor.ExplorerDir
	}
	hdr := surfBg.Foreground(titleCol).Bold(true).Render(padRight(" ▸ "+dirName, w))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", w))
	lines[0] = hdr
	if h > 1 {
		if m.Editor.ExplorerInputMode == "confirm_empty_rb" {
			lines[1] = lipgloss.NewStyle().Background(colRed).Foreground(colBg).Bold(true).
				Render(padRight(" Vider ? [O/N]", w))
		} else if m.Editor.ExplorerInputMode == "confirm_del" {
			lines[1] = lipgloss.NewStyle().Background(colRed).Foreground(colBg).Bold(true).
				Render(padRight(" Suppr ? [O/N]", w))
		} else if m.Editor.ExplorerInputMode != "" {
			lbl := "Fich:"
			if m.Editor.ExplorerInputMode == "newdir" {
				lbl = "Doss:"
			} else if m.Editor.ExplorerInputMode == "rename" {
				lbl = "Nom:"
			}
			inp := renderWithCursor(m.Editor.ExplorerInput, m.Editor.ExplorerInputCursor, false)
			lines[1] = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true).
				Render(padRight(" "+lbl+inp, w))
		} else {
			lines[1] = sep
		}
	}
	showGitBtn := !m.Editor.ExplorerIsGit && !fs.IsSFTPPath(m.Editor.ExplorerDir) && !fs.IsArchivePath(m.Editor.ExplorerDir) && h > 5
	maxRows := h - 2
	if showGitBtn {
		maxRows -= 2
	}
	for i := 0; i < maxRows; i++ {
		idx := m.Editor.ExplorerScroll + i
		if idx >= len(m.Editor.ExplorerEntries) {
			lines[2+i] = surfBg.Render(strings.Repeat(" ", w))
			continue
		}
		ent := m.Editor.ExplorerEntries[idx]
		icon := "  "
		fg := colText
		if ent.Name == ".." {
			icon = "↰ "
			fg = colMuted
		} else if ent.IsDir {
			icon = "▸ "
			fg = colYellow
		} else if ent.Path == m.Editor.Path {
			icon = "● "
			fg = colGreen
		}
		st := surfBg.Foreground(fg)
		if idx == m.Editor.ExplorerCursor {
			bg := colCursorBg
			if m.Editor.ExplorerFocus {
				bg = colSelectBg
			}
			st = lipgloss.NewStyle().Background(bg).Foreground(colActive).Bold(true)
		}
		lines[2+i] = st.Render(padRight(" "+icon+ent.Name, w))
	}
	if showGitBtn {
		btn := lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true).
			Render(padRight("  ⎇ Initialiser Git (g)", w-2))
		lines[h-2] = surfBg.Render(" ") + btn + surfBg.Render(" ")
		lines[h-1] = surfBg.Render(strings.Repeat(" ", w))
	}
	return lines
}

func (m Model) renderEditorOutline(w, h int) []string {
	surfBg := lipgloss.NewStyle().Background(colSurface)
	lines := make([]string, 0, h)
	hdrColor := colAccent
	if m.Editor.OutlineFocus {
		hdrColor = colActive
	}
	lines = append(lines, lipgloss.NewStyle().Background(colSurface).Foreground(hdrColor).Bold(true).Render(padRight(" SYMBOLES & VARIABLES", w)))
	lines = append(lines, surfBg.Foreground(colMuted).Render(strings.Repeat("─", w)))

	listH := h - 2
	if listH < 1 {
		listH = 1
	}
	if len(m.Editor.Symbols) == 0 {
		lines = append(lines, surfBg.Foreground(colMuted).Render(padRight(" (aucun symbole)", w)))
	} else {
		start := m.Editor.OutlineScroll
		if m.Editor.OutlineCursor < start {
			start = m.Editor.OutlineCursor
		}
		if m.Editor.OutlineCursor >= start+listH {
			start = m.Editor.OutlineCursor - listH + 1
		}
		if start < 0 {
			start = 0
		}
		for i := 0; i < listH && start+i < len(m.Editor.Symbols); i++ {
			idx := start + i
			sym := m.Editor.Symbols[idx]
			lineTag := fmt.Sprintf(" L%d", sym.Line+1)
			text := fmt.Sprintf(" %s %s", sym.Kind.Icon(), sym.Name)
			if sym.Detail != "" {
				text += " " + sym.Detail
			}
			avail := w - len(lineTag)
			if avail < 4 {
				avail = 4
			}
			rowStr := padRight(text, avail) + lineTag
			var st lipgloss.Style
			if idx == m.Editor.OutlineCursor && m.Editor.OutlineFocus {
				st = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
			} else if sym.Line == m.Editor.Code.Row {
				st = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive)
			} else {
				fg := colText
				switch sym.Kind {
				case SymFunc:
					fg = colAccent
				case SymType:
					fg = colYellow
				case SymParam:
					fg = colGreen
				}
				st = surfBg.Foreground(fg)
			}
			lines = append(lines, st.Render(padRight(rowStr, w)))
		}
	}
	for len(lines) < h {
		lines = append(lines, surfBg.Render(strings.Repeat(" ", w)))
	}
	return lines
}

func (m Model) renderEditorCompletionPopup() string {
	pw := 42
	if pw > m.Width-6 {
		pw = m.Width - 6
	}
	if pw < 20 {
		pw = 20
	}
	rows := make([]string, 0, len(m.Editor.CompItems))
	for i, it := range m.Editor.CompItems {
		txt := fmt.Sprintf(" %s %s", it.Kind.Icon(), it.Label)
		if it.Detail != "" {
			txt += "  " + it.Detail
		}
		st := lipgloss.NewStyle().Background(colSurface).Foreground(colText)
		if i == m.Editor.CompIdx {
			st = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
		}
		rows = append(rows, st.Render(padRight(txt, pw)))
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colAccent).
		Background(colSurface).
		Render(strings.Join(rows, "\n"))
}

// placeOverlay composites fg onto bg at cell coordinates (x, y).
func placeOverlay(x, y int, fg, bg string) string {
	bgLines := strings.Split(bg, "\n")
	fgLines := strings.Split(fg, "\n")

	for i, fgLine := range fgLines {
		row := y + i
		if row < 0 || row >= len(bgLines) {
			continue
		}
		bgLine := bgLines[row]
		fgW := lipgloss.Width(fgLine)
		left := truncateAnsi(bgLine, x)
		leftW := lipgloss.Width(left)
		if leftW < x {
			left += strings.Repeat(" ", x-leftW)
		}
		right := dropAnsiPrefix(bgLine, x+fgW)
		bgLines[row] = left + fgLine + right
	}
	return strings.Join(bgLines, "\n")
}

// truncateAnsi truncates a string (possibly containing ANSI SGR codes) to maxW display cells.
func truncateAnsi(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	var out strings.Builder
	w := 0
	inEsc := false
	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			out.WriteRune(r)
			continue
		}
		if inEsc {
			out.WriteRune(r)
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}
		rw := runewidth.RuneWidth(r)
		if w+rw > maxW {
			break
		}
		out.WriteRune(r)
		w += rw
	}
	out.WriteString("\x1b[0m")
	return out.String()
}

// dropAnsiPrefix skips the first skipW display cells of s, preserving trailing text and active SGR styles.
func dropAnsiPrefix(s string, skipW int) string {
	if skipW <= 0 {
		return s
	}
	var out strings.Builder
	var sgrBuf strings.Builder
	var escSeq strings.Builder
	w := 0
	inEsc := false
	copying := false
	for _, r := range s {
		if copying {
			out.WriteRune(r)
			continue
		}
		if r == '\x1b' {
			inEsc = true
			escSeq.Reset()
			escSeq.WriteRune(r)
			continue
		}
		if inEsc {
			escSeq.WriteRune(r)
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
				if r == 'm' {
					seq := escSeq.String()
					if seq == "\x1b[0m" || seq == "\x1b[m" {
						sgrBuf.Reset()
					} else {
						sgrBuf.WriteString(seq)
					}
				}
			}
			continue
		}
		rw := runewidth.RuneWidth(r)
		if w+rw > skipW {
			copying = true
			out.WriteString("\x1b[0m")
			out.WriteString(sgrBuf.String())
			out.WriteRune(r)
			continue
		}
		w += rw
	}
	return out.String()
}

func (m Model) overlayBulkRenameModal(base string) string {
	bw, bh := 76, 22
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	surfBg := lipgloss.NewStyle().Background(colSurface)
	title := surfBg.Foreground(colActive).Bold(true).Render(padRight(fmt.Sprintf("RENOMMAGE EN MASSE (%d éléments)", len(m.BulkRename.Paths)), innerW))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	fields := []struct {
		lbl string
		val string
	}{
		{"Chercher :", m.BulkRename.Find},
		{"Remplacer :", m.BulkRename.Replace},
		{"Préfixe ({n}) :", m.BulkRename.Prefix},
		{"Suffixe ({n}) :", m.BulkRename.Suffix},
	}

	var lines []string
	lines = append(lines, title, sep)
	for i, f := range fields {
		st := surfBg.Foreground(colText)
		val := f.val
		if i == m.BulkRename.FieldIdx {
			st = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true)
			val += "▏"
		}
		lines = append(lines, st.Render(padRight(padRight(f.lbl, 16)+" "+val, innerW)))
	}
	lines = append(lines, sep, surfBg.Foreground(colMuted).Render(padRight("Aperçu :", innerW)))

	maxPrev := bh - 11
	if maxPrev < 2 {
		maxPrev = 2
	}
	for i, p := range m.BulkRename.Paths {
		if i >= maxPrev {
			break
		}
		oldName := filepath.Base(p)
		newName := computeBulkNewName(oldName, i, m.BulkRename)
		lines = append(lines, surfBg.Foreground(colGreen).Render(padRight(oldName+" → "+newName, innerW)))
	}
	for len(lines) < bh-5 {
		lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
	}
	lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("Tab/↑/↓:Champ  Entrée:Appliquer  Échap:Annuler", innerW)))

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func (m Model) overlayDiskUsageModal(base string) string {
	bw, bh := 82, 24
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	listH := bh - 7
	if listH < 3 {
		listH = 3
	}
	surfBg := lipgloss.NewStyle().Background(colSurface)
	title := surfBg.Foreground(colActive).Bold(true).Render(padRight(fmt.Sprintf("ANALYSEUR D'ESPACE — %s (%s)", m.DiskUsage.Root, fs.FormatSize(m.DiskUsage.Total)), innerW))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	var lines []string
	lines = append(lines, title, sep)
	if m.DiskUsage.Scanning {
		lines = append(lines, surfBg.Foreground(colYellow).Render(padRight("Analyse en cours...", innerW)))
	} else if len(m.DiskUsage.Items) == 0 {
		lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("(dossier vide)", innerW)))
	} else {
		for r := 0; r < listH; r++ {
			idx := m.DiskUsage.Scroll + r
			if idx >= len(m.DiskUsage.Items) {
				break
			}
			it := m.DiskUsage.Items[idx]
			barW := 14
			filled := int(it.Percent / 100.0 * float64(barW))
			if filled > barW {
				filled = barW
			}
			bar := strings.Repeat("█", filled) + strings.Repeat("░", barW-filled)
			icon := "•"
			if it.IsDir {
				icon = "▸"
			}
			nameW := innerW - barW - 22
			if nameW < 10 {
				nameW = 10
			}
			rowStr := fmt.Sprintf("%s %s %s %5.1f%% %s", icon, padRight(it.Name, nameW), bar, it.Percent, padLeft(fs.FormatSize(it.Size), 10))
			st := surfBg.Foreground(colText)
			if it.IsDir {
				st = surfBg.Foreground(colActive).Bold(true)
			}
			if idx == m.DiskUsage.Cursor {
				st = st.Background(colCursorBg).Bold(true)
			}
			lines = append(lines, st.Render(padRight(rowStr, innerW)))
		}
	}
	for len(lines) < bh-5 {
		lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
	}
	lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("Entrée/Clic:Explorer  Backspace:Parent  Échap:Fermer", innerW)))

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func (m Model) overlayShellModal(base string) string {
	bw, bh := 84, 24
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	outH := bh - 8
	if outH < 3 {
		outH = 3
	}
	surfBg := lipgloss.NewStyle().Background(colSurface)
	title := surfBg.Foreground(colActive).Bold(true).Render(padRight("COMMANDE RAPIDE — "+m.activePane().Path, innerW))
	inputLine := lipgloss.NewStyle().Background(colCursorBg).Foreground(colText).Bold(true).
		Render(padRight(" : "+m.Input.Value()+"▏", innerW))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	var lines []string
	lines = append(lines, title, inputLine)
	if len(m.Shell.Suggestions) > 0 {
		suggTxt := "Tab: " + strings.Join(m.Shell.Suggestions, "  ")
		lines = append(lines, surfBg.Foreground(colAccent).Render(padRight(suggTxt, innerW)))
		outH--
	}
	lines = append(lines, sep)
	if m.Shell.Running {
		lines = append(lines, surfBg.Foreground(colYellow).Render(padRight("Exécution en cours...", innerW)))
	} else if !m.Shell.HasRun {
		lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("Tapez une commande PowerShell et appuyez sur Entrée...", innerW)))
	} else {
		var wrapped []string
		for _, ln := range m.Shell.Output {
			wrapped = append(wrapped, wrapRunes(ln, innerW)...)
		}
		outSt := surfBg.Foreground(colText)
		if m.Shell.Err != "" {
			outSt = surfBg.Foreground(colRed)
		}
		for r := 0; r < outH; r++ {
			idx := m.Shell.Scroll + r
			if idx >= len(wrapped) {
				break
			}
			lines = append(lines, outSt.Render(padRight(wrapped[idx], innerW)))
		}
		if m.Shell.Err != "" && len(lines) < bh-5 {
			lines = append(lines, surfBg.Foreground(colRed).Bold(true).Render(padRight("Erreur: "+m.Shell.Err, innerW)))
		}
	}
	for len(lines) < bh-5 {
		lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
	}
	lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("Tab:Compléter  Entrée:Exécuter  Ctrl+↑/↓:Historique  ↑/↓:Défiler  Échap:Fermer", innerW)))

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func (m Model) overlayPaletteModal(base string) string {
	bw, bh := 74, 20
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	surfBg := lipgloss.NewStyle().Background(colSurface)
	lines := []string{
		surfBg.Foreground(colActive).Bold(true).Render(padRight("PALETTE DE COMMANDES (Ctrl+Shift+P / F1)", innerW)),
		lipgloss.NewStyle().Background(colCursorBg).Foreground(colText).Render(padRight(" > "+m.Palette.Query+"▏", innerW)),
		surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
	}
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
	for i := 0; i < listH; i++ {
		idx := start + i
		if idx >= len(m.Palette.Filtered) {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
			continue
		}
		it := m.Palette.Filtered[idx]
		sc := ""
		if it.Shortcut != "" {
			sc = " [" + it.Shortcut + "]"
		}
		left := fmt.Sprintf(" %-10s %s", it.Category, it.Label)
		avail := innerW - len([]rune(sc))
		if avail < 8 {
			avail = 8
		}
		rowStr := padRight(left, avail) + sc
		st := surfBg.Foreground(colText)
		if idx == m.Palette.Cursor {
			st = lipgloss.NewStyle().Background(colActive).Foreground(colBg).Bold(true)
		}
		lines = append(lines, st.Render(padRight(rowStr, innerW)))
	}
	lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("↑/↓:Choisir  Entrée:Exécuter  Échap:Fermer", innerW)))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func (m Model) overlaySFTPStatusModal(base string) string {
	bw := 64
	if bw > m.Width-4 {
		bw = m.Width - 4
	}
	if bw < 32 {
		bw = 32
	}
	innerW := bw - 6
	surfBg := lipgloss.NewStyle().Background(colSurface)
	prof := m.SFTPUI.ConnectProf
	port := prof.Port
	if port <= 0 {
		port = 22
	}
	target := fmt.Sprintf("%s@%s:%d", prof.User, prof.Host, port)

	borderCol := colActive
	var lines []string
	if m.SFTPUI.Connecting {
		lines = []string{
			surfBg.Foreground(colActive).Bold(true).Render(padRight("CONNEXION SFTP / SSH", innerW)),
			surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
			surfBg.Foreground(colYellow).Bold(true).Render(padRight("⏳ Connexion en cours à "+prof.Name+"...", innerW)),
			surfBg.Foreground(colMuted).Render(padRight("Cible : "+target, innerW)),
			"",
			surfBg.Foreground(colMuted).Render(padRight("[Échap] Masquer", innerW)),
		}
	} else {
		borderCol = colRed
		lines = []string{
			surfBg.Foreground(colRed).Bold(true).Render(padRight("✕ ÉCHEC DE CONNEXION SFTP", innerW)),
			surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
			surfBg.Foreground(colText).Bold(true).Render(padRight("Profil : "+prof.Name+" ("+target+")", innerW)),
			"",
		}
		// Wrap error message across lines
		errRunes := []rune(m.SFTPUI.ConnectErr)
		for len(errRunes) > 0 {
			n := innerW
			if n > len(errRunes) {
				n = len(errRunes)
			}
			lines = append(lines, surfBg.Foreground(colRed).Render(padRight(string(errRunes[:n]), innerW)))
			errRunes = errRunes[n:]
		}
		lines = append(lines, "", surfBg.Foreground(colMuted).Render(padRight("[r] Réessayer   [Entrée / Échap] Fermer", innerW)))
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		Background(colSurface).
		Foreground(colText).
		Padding(1, 2).
		Width(bw).
		Render(strings.Join(lines, "\n"))

	bh := lipgloss.Height(box)
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func renderWithCursor(s string, cur int, mask bool) string {
	rs := []rune(s)
	if mask {
		for i := range rs {
			rs[i] = '*'
		}
	}
	if cur < 0 || cur > len(rs) {
		cur = len(rs)
	}
	return string(rs[:cur]) + "▏" + string(rs[cur:])
}

func (m Model) overlaySFTPModal(base string) string {
	bw, bh := 78, 20
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	innerW := bw - 6
	surfBg := lipgloss.NewStyle().Background(colSurface)
	gap2 := surfBg.Render("  ")

	var lines []string
	if m.SFTPUI.TunnelMode {
		if m.SFTPUI.TunnelAdding {
			lines = append(lines,
				surfBg.Foreground(colActive).Bold(true).Render(padRight("NOUVEAU TUNNEL SSH (-L / -R / -D)", innerW)),
				surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
			)
			profVal := m.SFTPUI.TunnelProfile
			if profVal == "" {
				profVal = "(aucun profil connecté)"
			}
			kindNames := []string{"Local (-L : local → distant)", "Distant (-R : distant → local)", "Dynamique SOCKS5 (-D : proxy local)"}
			kindVal := kindNames[m.SFTPUI.TunnelKindIdx]
			rows := []struct {
				lbl string
				val string
			}{
				{"Profil SSH :", profVal},
				{"Type :", kindVal},
				{"Adresse locale :", m.SFTPUI.TunnelFields[0]},
			}
			if m.SFTPUI.TunnelKindIdx != 2 {
				rows = append(rows, struct {
					lbl string
					val string
				}{"Adresse distante :", m.SFTPUI.TunnelFields[1]})
			}
			for i, r := range rows {
				st := surfBg.Foreground(colText)
				v := r.val
				if i == m.SFTPUI.TunnelFieldIdx {
					st = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true)
					if i >= 2 {
						v = renderWithCursor(v, m.SFTPUI.FieldCursor, false)
					}
				}
				lines = append(lines, st.Render(padRight(padRight(r.lbl, 19)+" "+v, innerW)))
			}
			if m.SFTPUI.TunnelKindIdx == 2 {
				hint := fmt.Sprintf("SOCKS5 prêt : socks5://%s (navigateur / curl)", m.SFTPUI.TunnelFields[0])
				lines = append(lines, surfBg.Foreground(colGreen).Render(padRight(truncateAnsi(hint, innerW), innerW)))
			}
			for len(lines) < bh-5 {
				lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
			}
			lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("←/→:Curseur/Option  Tab:Champ  ^V:Coller  Entrée:Démarrer  Échap:Annuler", innerW)))
		} else {
			tunnels := m.SFTP.ListTunnels()
			lines = append(lines,
				surfBg.Foreground(colActive).Bold(true).Render(padRight(fmt.Sprintf("TUNNELS SSH ACTIFS (%d)", len(tunnels)), innerW)),
				surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
			)
			if len(tunnels) == 0 {
				lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("(aucun tunnel actif — 'n' pour créer -L / -R / -D)", innerW)))
			} else {
				for i, tn := range tunnels {
					if i >= bh-8 {
						break
					}
					st := surfBg.Foreground(colGreen)
					if i == m.SFTPUI.TunnelCursor {
						st = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true)
					}
					row := fmt.Sprintf("● %-3s [-%s] %-10s %s -> %s (c:%d)", tn.ID, tn.Kind, tn.Profile, tn.LocalAddr, tn.RemoteAddr, tn.ActiveConns)
					lines = append(lines, st.Render(padRight(truncateAnsi(row, innerW), innerW)))
				}
			}
			for len(lines) < bh-5 {
				lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
			}
			if m.SFTPUI.ConfirmStopTunnel && m.SFTPUI.TunnelCursor >= 0 && m.SFTPUI.TunnelCursor < len(tunnels) {
				tn := tunnels[m.SFTPUI.TunnelCursor]
				lines = append(lines, lipgloss.NewStyle().Background(colRed).Foreground(colBg).Bold(true).
					Render(padRight(fmt.Sprintf(" Arrêter tunnel %s ? [O/Entrée] Oui  [N/Échap] Non", tn.ID), innerW)))
			} else {
				lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("n:Nouveau tunnel (-L/-R/-D)  d/x:Arrêter  Échap/t:Retour SFTP", innerW)))
			}
		}
	} else if m.SFTPUI.PassMode {
		lines = append(lines,
			surfBg.Foreground(colActive).Bold(true).Render(padRight("MOT DE PASSE / PASSPHRASE SSH", innerW)),
			surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
			lipgloss.NewStyle().Background(colCursorBg).Foreground(colText).Bold(true).
				Render(padRight(" Mot de passe: "+renderWithCursor(m.SFTPUI.Password, m.SFTPUI.FieldCursor, true), innerW)),
		)
		for len(lines) < bh-5 {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
		}
		lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("←/→:Curseur  ^V:Coller  Entrée:Connecter  Échap:Annuler", innerW)))
	} else if m.SFTPUI.Adding {
		formTitle := "NOUVEAU PROFIL SFTP / SSH"
		if m.SFTPUI.EditIdx >= 0 {
			formTitle = "MODIFIER PROFIL SFTP / SSH"
		}
		lines = append(lines,
			surfBg.Foreground(colActive).Bold(true).Render(padRight(formTitle, innerW)),
			surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
		)
		labels := []string{"Nom :", "Hôte / IP :", "Port :", "Utilisateur :", "Clé SSH :", "Mot de passe :"}
		for i, lbl := range labels {
			st := surfBg.Foreground(colText)
			val := m.SFTPUI.Fields[i]
			if i == m.SFTPUI.FieldIdx {
				st = lipgloss.NewStyle().Background(colCursorBg).Foreground(colActive).Bold(true)
				val = renderWithCursor(val, m.SFTPUI.FieldCursor, i == 5)
			} else if i == 5 && val != "" {
				val = strings.Repeat("*", len([]rune(val)))
			}
			lines = append(lines, st.Render(padRight(padRight(lbl, 16)+" "+val, innerW)))
		}
		for len(lines) < bh-5 {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
		}
		lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("←/→:Curseur  ^V:Coller  Tab/↑/↓:Champ  Entrée:Suiv/Sauv  Échap:Annuler", innerW)))
	} else {
		lines = append(lines,
			surfBg.Foreground(colActive).Bold(true).Render(padRight("CONNEXIONS SFTP / SSH", innerW)),
			surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
		)
		if len(m.SFTPUI.Profiles) == 0 {
			lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("(aucun profil — appuyez sur 'n' pour en ajouter un)", innerW)))
		} else {
			for i, prof := range m.SFTPUI.Profiles {
				if i >= bh-8 {
					break
				}
				st := surfBg.Foreground(colText)
				badge := "○"
				if m.SFTP != nil && m.SFTP.IsConnected(prof.Name) {
					badge = "●"
					st = surfBg.Foreground(colGreen).Bold(true)
				}
				if i == m.SFTPUI.Cursor {
					st = st.Background(colCursorBg).Foreground(colActive).Bold(true)
				}
				row := fmt.Sprintf("%s %-14s  %s@%s:%d  (%s)", badge, prof.Name, prof.User, prof.Host, prof.Port, prof.KeyPath)
				lines = append(lines, st.Render(padRight(row, innerW)))
			}
		}
		for len(lines) < bh-5 {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
		}
		if m.SFTPUI.ConfirmDelete && m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
			pName := m.SFTPUI.Profiles[m.SFTPUI.Cursor].Name
			lines = append(lines, lipgloss.NewStyle().Background(colRed).Foreground(colBg).Bold(true).
				Render(padRight(fmt.Sprintf(" Supprimer profil « %s » ? [O/Entrée] Oui  [N/Échap] Non", pName), innerW)))
		} else {
			bConn := lipgloss.NewStyle().Background(colGreen).Foreground(colBg).Bold(true).Render(" [Connecter ↵] ")
			bTun := lipgloss.NewStyle().Background(colBorder).Foreground(colAccent).Bold(true).Render(" [Tunnels t] ")
			bNew := lipgloss.NewStyle().Background(colBorder).Foreground(colActive).Bold(true).Render(" [Nouveau n] ")
			bEdit := lipgloss.NewStyle().Background(colBorder).Foreground(colYellow).Bold(true).Render(" [Éditer e] ")
			bDel := lipgloss.NewStyle().Background(colBorder).Foreground(colRed).Bold(true).Render(" [Suppr d] ")
			footer := bConn + gap2 + bTun + gap2 + bNew + gap2 + bEdit + gap2 + bDel
			if rem := innerW - lipgloss.Width(footer); rem > 0 {
				footer += surfBg.Render(strings.Repeat(" ", rem))
			}
			lines = append(lines, footer)
		}
	}

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func (m Model) overlayFileDiffModal(base string) string {
	bw, bh := m.Width-4, m.Height-2
	if bw < 30 {
		bw = m.Width
	}
	if bh < 12 {
		bh = m.Height
	}
	innerW := bw - 6
	listH := bh - 7
	if listH < 3 {
		listH = 3
	}
	surfBg := lipgloss.NewStyle().Background(colSurface)
	title := surfBg.Foreground(colActive).Bold(true).Render(padRight(fmt.Sprintf("DIFF FICHIERS — %s ↔ %s", m.FileDiff.LeftName, m.FileDiff.RightName), innerW))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	var lines []string
	lines = append(lines, title, sep)
	for r := 0; r < listH; r++ {
		idx := m.FileDiff.Scroll + r
		if idx >= len(m.FileDiff.Lines) {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
			continue
		}
		dl := m.FileDiff.Lines[idx]
		st := surfBg.Foreground(colText)
		sign := " "
		if dl.Op == fs.LineAdd {
			st = surfBg.Foreground(colGreen)
			sign = "+"
		} else if dl.Op == fs.LineDel {
			st = surfBg.Foreground(colRed)
			sign = "-"
		}
		lNo, rNo := "    ", "    "
		if dl.LeftNo > 0 {
			lNo = fmt.Sprintf("%4d", dl.LeftNo)
		}
		if dl.RightNo > 0 {
			rNo = fmt.Sprintf("%4d", dl.RightNo)
		}
		row := fmt.Sprintf("%s %s %s %s", lNo, rNo, sign, strings.ReplaceAll(dl.Text, "\t", "  "))
		lines = append(lines, st.Render(padRight(row, innerW)))
	}
	lines = append(lines, surfBg.Foreground(colMuted).Render(padRight("↑/↓ / PgUp/PgDn:Défiler  Échap/q:Fermer", innerW)))

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func (m Model) overlaySFTPHostKeyModal(base string) string {
	bw, bh := 72, 12
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	innerW := bw - 6
	surfBg := lipgloss.NewStyle().Background(colSurface)
	host, fp := "", ""
	if m.PendingHostKey != nil {
		host = m.PendingHostKey.Host
		fp = m.PendingHostKey.Fingerprint
	}
	lines := []string{
		surfBg.Foreground(colYellow).Bold(true).Render(padRight("VÉRIFICATION CLÉ D'HÔTE SSH (known_hosts)", innerW)),
		surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW)),
		surfBg.Foreground(colText).Render(padRight("Hôte inconnu : "+host, innerW)),
		surfBg.Foreground(colActive).Bold(true).Render(padRight("Empreinte SHA-256 : "+fp, innerW)),
		surfBg.Render(strings.Repeat(" ", innerW)),
		surfBg.Foreground(colGreen).Bold(true).Render(padRight("[O / Entrée] Accepter et enregistrer dans ~/.ssh/known_hosts", innerW)),
		surfBg.Foreground(colRed).Render(padRight("[N / Échap] Refuser la connexion", innerW)),
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colYellow).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

func (m Model) overlayHelpModal(base string) string {
	helpLines := []string{
		"Navigation :",
		"  ↑/↓, j/k           Déplacer le curseur",
		"  Entrée / DblClick  Ouvrir dossier / fichier",
		"  Backspace / ←      Dossier parent",
		"  Alt+← / Alt+→      Historique Précédent / Suivant",
		"  Tab                Changer de panneau (Split)",
		"  Shift+Tab / Alt+0  Focus barre latérale",
		"    └─ dans barre :  ↑/↓, Entrée, x (Déco SFTP), e (Édit SFTP), Suppr, Clic droit (Corbeille)",
		"  F10 / m            Focus barre d'outils (←/→/↑/↓, Entrée)",
		"  Ctrl+L             Aller au chemin (local, SFTP, archive)...",
		"  /                  Filtrer le dossier courant",
		"  Ctrl+F / F3        Recherche récursive (Tab: Nom / Contenu)",
		"",
		"Sélection & Drag-and-Drop :",
		"  Espace / Ctrl+A    Sélectionner / Tout sélectionner",
		"  Clic gauche        Sélectionner (Ctrl/Shift pour multi)",
		"  Glisser / Ctrl+Gl. Déplacer / Copier (dossiers, panneaux, barre, SFTP)",
		"  Glisser en-tête    Intervertir Panneau Gauche ↔ Panneau Droit",
		"  Glisser bordure    Redimensionner barre, split ou aperçu",
		"  Clic droit         Menu contextuel (dont Vider la corbeille sur Corbeille)",
		"",
		"Fichiers, Archives & Outils :",
		"  Ctrl+C / X / V     Copier / Couper / Coller (local, SFTP & archives)",
		"  Ctrl+Z             Annuler la dernière opération fichier (Undo)",
		"  Ctrl+Maj+C         Copier le chemin d'accès",
		"  F2                 Renommer (ou renommage en masse si multi-sélection)",
		"  F7 / Ctrl+N (F6)   Nouveau dossier / Nouveau fichier",
		"  Suppr / Shift+Suppr Corbeille Windows / Suppression définitive (confirmée)",
		"  Alt+Entrée         Propriétés (SHA-256, v:Vérif, z:Débloquer, c:chmod)",
		"  F4 / e             Éditeur de code IDE (local, SFTP & archives)",
		"  x                  Exécuter dans un nouveau terminal (.ps1/.py/.go...)",
		"  Ctrl+T / Ctrl+W    Nouvel onglet / Fermer l'onglet",
		"  d / v              Diff Split / Comparer deux fichiers ligne à ligne",
		"  Alt+G              Panneau Git interactif (stage, commit + secrets, pull/push)",
		"  Ctrl+Shift+S       Synchronisation différentielle Local ↔ SFTP",
		"  u / :              Analyseur d'espace disque / Commande PowerShell",
		"  Ctrl+J / Ctrl+`    Tiroir terminal persistant (Ctrl+R:Hist, Alt+S:SSH/PS)",
		"  Ctrl+Shift+P / F1  Palette de commandes (actions, thèmes, favoris, SFTP)",
		"  Alt+PgUp / PgDn    Feuilleter PDF ou Hex/Strings (Alt+H:Hex↔Strings)",
		"  Ctrl+G             Gestionnaire SFTP/SSH (t:Tunnels -L/-R/-D, x:Déco, e:Édit)",
		"  [ / ] , < / >      Redimensionner panneaux / barre latérale",
		"  s / b (Ctrl+B) / p / . / t  Split / Barre / Aperçu / Cachés / Thèmes",
		"  F9 / Échap (ou Shift+Glisser) Sélection texte libre pour copier partout",
		"",
		"Éditeur de code IDE (F4 / e) :",
		"  Ctrl+B / Alt+E     Afficher / Focus explorateur de fichiers IDE",
		"    └─ explorateur : Entrée/→:Ouvrir  ←:Parent  n:Fichier  F7:Dossier  F2:Renom  Suppr  g:Git Init",
		"  Ctrl+S             Sauvegarder (préserve LF/CRLF, alerte conflit SFTP)",
		"  Ctrl+C / Ctrl+X    Copier / Couper sélection (ou ligne entière si aucune sélection)",
		"  Ctrl+A / Shift+Fl. Tout sélectionner / Sélection plage (Double/Triple-clic)",
		"  Ctrl+←/→ / Ctrl+⌫  Sauter / Supprimer mot par mot (Ctrl+Shift+←/→:Sélect.)",
		"  Tab / Shift+Tab    Indenter / Désindenter le bloc sélectionné",
		"  Alt+↑ / Alt+↓      Déplacer la ligne ou le bloc haut/bas",
		"  Ctrl+G / Alt+D     Aller à la ligne[:col] / Diff avant sauvegarde",
		"  Alt+Shift+F        Formater le fichier (gofmt, JSON, espaces)",
		"  F2 / Ctrl+Shift+L  Modifier toutes les occurrences (multi-curseur)",
		"  Ctrl+O / Alt+O     Afficher / Focus panneau Symboles & Variables",
		"  Ctrl+Space         Autocomplétion (Tab/Entrée:Valider, ↑/↓:Choisir)",
		"  Ctrl+Z / Ctrl+Y    Annuler / Rétablir",
		"  Ctrl+F / Ctrl+H    Rechercher / Remplacer (Alt+C:Casse, Alt+R:Regex, ^L:Occur)",
		"  Ctrl+D / Alt+K     Dupliquer la ligne / Supprimer la ligne",
		"  Ctrl+K / Alt+:     Commenter / Décommenter la ligne",
		"  F8                 Choisir l'encodage (UTF-8, UTF-8 BOM, UTF-16, CP1252)",
		"  Alt+L / Alt+A      Fin de ligne LF↔CRLF / Sauvegarde (^S ou Focus)",
		"  Alt+Z / Alt+Shift+Z Wrap on/off / Limite de caractères (0=auto)",
		"  Alt+I / Alt+T      Caractères invisibles / Indentation (2/4/Tab)",
		"  Ctrl+] / Alt+M     Saut à la paire correspondante ()[]{}",
		"  Alt+J / Alt+Shift+S Occurrence suivante / Trier (Alt+U:Dédoublonner)",
		"  Ctrl+T / Ctrl+W    Nouvel onglet éditeur (max 7) / Fermer l'onglet",
		"  Alt+←/→ (Alt+PgUp/Dn) Changer d'onglet éditeur",
	}

	bw, bh := 106, 36
	if bw > m.Width-2 {
		bw = m.Width - 2
	}
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	if bh < 10 {
		bh = m.Height
	}
	innerW := bw - 6
	listH := bh - 7
	if listH < 3 {
		listH = 3
	}

	scroll := m.HelpScroll
	maxScroll := len(helpLines) - listH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}

	surfBg := lipgloss.NewStyle().Background(colSurface)
	title := surfBg.Foreground(colActive).Bold(true).Render(padRight("AIDE — RACCOURCIS CLAVIER & SOURIS", innerW))
	sep := surfBg.Foreground(colMuted).Render(strings.Repeat("─", innerW))

	var lines []string
	lines = append(lines, title, sep)
	for r := 0; r < listH; r++ {
		idx := scroll + r
		if idx >= len(helpLines) {
			lines = append(lines, surfBg.Render(strings.Repeat(" ", innerW)))
			continue
		}
		ln := helpLines[idx]
		st := surfBg.Foreground(colText)
		if strings.HasSuffix(ln, ":") && !strings.HasPrefix(ln, " ") {
			st = surfBg.Foreground(colYellow).Bold(true)
		}
		lines = append(lines, st.Render(padRight(ln, innerW)))
	}
	footerTxt := fmt.Sprintf("↑/↓ / Molette / PgUp/PgDn:Défiler (%d-%d/%d)  Échap/Entrée:Fermer",
		scroll+1, min(scroll+listH, len(helpLines)), len(helpLines))
	lines = append(lines, surfBg.Foreground(colMuted).Render(padRight(footerTxt, innerW)))

	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colActive).
		Background(colSurface).Foreground(colText).Padding(1, 2).Width(bw).Height(bh).
		Render(strings.Join(lines, "\n"))
	return placeOverlay((m.Width-bw)/2, (m.Height-bh)/2, box, base)
}

// toGrayscaleANSI converts 24-bit RGB SGR sequences in s to perceptual grayscale
// so background UI dims cleanly behind foreground modals and menus.
func toGrayscaleANSI(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			end := i + 2
			for end < len(s) && ((s[end] >= '0' && s[end] <= '9') || s[end] == ';') {
				end++
			}
			if end < len(s) && s[end] == 'm' {
				params := s[i+2 : end]
				out.WriteString("\x1b[")
				out.WriteString(grayscaleSGRParams(params))
				out.WriteByte('m')
				i = end + 1
				continue
			}
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

func grayscaleSGRParams(params string) string {
	if params == "" {
		return ""
	}
	parts := strings.Split(params, ";")
	out := make([]string, 0, len(parts))
	for i := 0; i < len(parts); i++ {
		if (parts[i] == "38" || parts[i] == "48") && i+4 < len(parts) && parts[i+1] == "2" {
			r := parseUint8(parts[i+2])
			g := parseUint8(parts[i+3])
			b := parseUint8(parts[i+4])
			lum := (299*r + 587*g + 114*b) / 1000
			if parts[i] == "38" {
				// Slightly dim foreground text in background
				lum = lum * 80 / 100
			}
			out = append(out, parts[i], "2", fmt.Sprintf("%d", lum), fmt.Sprintf("%d", lum), fmt.Sprintf("%d", lum))
			i += 4
			continue
		}
		out = append(out, parts[i])
	}
	return strings.Join(out, ";")
}

func parseUint8(s string) int {
	v := 0
	for _, ch := range s {
		if ch >= '0' && ch <= '9' {
			v = v*10 + int(ch-'0')
		}
	}
	if v > 255 {
		v = 255
	}
	return v
}
