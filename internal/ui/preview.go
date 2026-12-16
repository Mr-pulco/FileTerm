package ui

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fileterm/internal/fs"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

func formatJSONPreview(raw []byte) ([]string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, false
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, trimmed, "", "  "); err != nil {
		return nil, false
	}
	lines := strings.Split(buf.String(), "\n")
	out := make([]string, 0, len(lines))
	for i, ln := range lines {
		if i >= 120 {
			out = append(out, "…")
			break
		}
		out = append(out, highlightPreviewLine(ln, ".json"))
	}
	return out, true
}

func highlightPreviewLine(ln, ext string) string {
	ln = strings.ReplaceAll(ln, "\t", "  ")
	rs := []rune(ln)
	toks := tokenizeLine(rs, ext)
	var sb strings.Builder
	for i, r := range rs {
		k := tokNormal
		if i < len(toks) {
			k = toks[i]
		}
		sb.WriteString(renderEditorRune(r, k, colBg, false))
	}
	return sb.String()
}

func isCodePreviewExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".go", ".js", ".ts", ".jsx", ".tsx", ".mjs", ".cjs",
		".ps1", ".psm1", ".psd1", ".py", ".html", ".htm", ".css", ".scss",
		".xml", ".svg", ".sh", ".bash", ".zsh", ".bat", ".cmd",
		".yaml", ".yml", ".toml", ".ini", ".conf", ".sql", ".md",
		".rs", ".c", ".cpp", ".h", ".hpp", ".java", ".php", ".rb", ".json":
		return true
	default:
		return false
	}
}

func formatCodePreview(lines []string, ext string, maxW int) []string {
	out := make([]string, 0, len(lines))
	for i, ln := range lines {
		if i >= 120 {
			out = append(out, "…")
			break
		}
		clean := strings.ReplaceAll(ln, "\t", "  ")
		rs := []rune(clean)
		if maxW > 0 && len(rs) > maxW {
			clean = string(rs[:maxW])
		}
		out = append(out, highlightPreviewLine(clean, ext))
	}
	return out
}

func formatCSVPreview(raw []byte, comma rune) ([]string, bool) {
	r := csv.NewReader(bytes.NewReader(raw))
	r.Comma = comma
	r.LazyQuotes = true
	r.FieldsPerRecord = -1

	var rows [][]string
	maxCols := 0
	for len(rows) < 40 {
		rec, err := r.Read()
		if err != nil {
			break
		}
		rows = append(rows, rec)
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
	}
	if len(rows) == 0 || maxCols <= 1 {
		return nil, false
	}
	return formatAlignedTable(rows)
}

func formatAlignedTable(rows [][]string) ([]string, bool) {
	maxCols := 0
	for _, rec := range rows {
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
	}
	if len(rows) == 0 || maxCols == 0 {
		return nil, false
	}

	colW := make([]int, maxCols)
	for _, rec := range rows {
		for c, val := range rec {
			w := len([]rune(strings.TrimSpace(val)))
			if w > colW[c] {
				colW[c] = w
			}
			if colW[c] > 20 {
				colW[c] = 20
			}
		}
	}

	var out []string
	for ri, rec := range rows {
		var sb strings.Builder
		for c := 0; c < maxCols; c++ {
			if c > 0 {
				sb.WriteString(" │ ")
			}
			val := ""
			if c < len(rec) {
				val = strings.TrimSpace(rec[c])
			}
			sb.WriteString(padRight(val, colW[c]))
		}
		out = append(out, sb.String())
		if ri == 0 && len(rows) > 1 {
			var sep strings.Builder
			for c := 0; c < maxCols; c++ {
				if c > 0 {
					sep.WriteString("─┼─")
				}
				sep.WriteString(strings.Repeat("─", colW[c]))
			}
			out = append(out, sep.String())
		}
	}
	return out, true
}

func xlsxColIndex(cellRef string) int {
	col := 0
	for _, r := range cellRef {
		if r >= 'A' && r <= 'Z' {
			col = col*26 + int(r-'A'+1)
		} else if r >= 'a' && r <= 'z' {
			col = col*26 + int(r-'a'+1)
		} else {
			break
		}
	}
	if col > 0 {
		return col - 1
	}
	return 0
}

func formatXLSXPreview(filePath string) ([]string, bool) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, false
	}
	defer zr.Close()

	var sharedFile, sheetFile *zip.File
	for _, f := range zr.File {
		switch f.Name {
		case "xl/sharedStrings.xml":
			sharedFile = f
		case "xl/worksheets/sheet1.xml":
			if sheetFile == nil {
				sheetFile = f
			}
		default:
			if sheetFile == nil && strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
				sheetFile = f
			}
		}
	}
	if sheetFile == nil {
		return nil, false
	}

	var shared []string
	if sharedFile != nil {
		if rc, err := sharedFile.Open(); err == nil {
			dec := xml.NewDecoder(io.LimitReader(rc, 4*1024*1024))
			var inSI, inT bool
			var cur strings.Builder
			for {
				tok, err := dec.Token()
				if err != nil {
					break
				}
				switch t := tok.(type) {
				case xml.StartElement:
					if t.Name.Local == "si" {
						inSI = true
						cur.Reset()
					} else if t.Name.Local == "t" && inSI {
						inT = true
					}
				case xml.EndElement:
					if t.Name.Local == "t" {
						inT = false
					} else if t.Name.Local == "si" {
						shared = append(shared, cur.String())
						inSI = false
					}
				case xml.CharData:
					if inT && inSI {
						cur.Write(t)
					}
				}
			}
			rc.Close()
		}
	}

	rc, err := sheetFile.Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, 4*1024*1024))
	var rows [][]string
	var curRow []string
	var curCellType, curCellRef string
	var inVal, inInlineT bool
	var valBuf strings.Builder

	for len(rows) < 40 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				curRow = nil
			case "c":
				curCellType = ""
				curCellRef = ""
				for _, a := range t.Attr {
					if a.Name.Local == "t" {
						curCellType = a.Value
					} else if a.Name.Local == "r" {
						curCellRef = a.Value
					}
				}
				valBuf.Reset()
			case "v":
				inVal = true
				valBuf.Reset()
			case "t":
				if curCellType == "inlineStr" {
					inInlineT = true
					valBuf.Reset()
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inVal = false
			case "t":
				inInlineT = false
			case "c":
				colIdx := len(curRow)
				if curCellRef != "" {
					colIdx = xlsxColIndex(curCellRef)
				}
				if colIdx < 24 {
					for len(curRow) <= colIdx {
						curRow = append(curRow, "")
					}
					v := strings.TrimSpace(valBuf.String())
					if curCellType == "s" {
						if si, err := strconv.Atoi(v); err == nil && si >= 0 && si < len(shared) {
							v = shared[si]
						}
					}
					curRow[colIdx] = v
				}
			case "row":
				if len(curRow) > 0 {
					rows = append(rows, curRow)
				}
			}
		case xml.CharData:
			if inVal || inInlineT {
				valBuf.Write(t)
			}
		}
	}

	tbl, ok := formatAlignedTable(rows)
	if !ok {
		return []string{"Classeur Excel (.xlsx)", strings.Repeat("─", 24), "[Feuille vide]"}, true
	}
	return append([]string{"Classeur Excel (.xlsx)", strings.Repeat("─", 24)}, tbl...), true
}

func isImageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".gif":
		return true
	default:
		return false
	}
}

var quadChars = [16]rune{
	' ', '▘', '▝', '▀',
	'▖', '▌', '▞', '▛',
	'▗', '▚', '▐', '▜',
	'▄', '▙', '▟', '█',
}

func formatImagePreview(filePath string, maxCols, maxRows int) ([]string, bool) {
	if maxCols < 4 {
		maxCols = 40
	}
	if maxRows < 4 {
		maxRows = 20
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	img, format, err := image.Decode(f)
	if err != nil {
		return nil, false
	}
	b := img.Bounds()
	srcW := b.Dx()
	srcH := b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, false
	}

	// Each terminal cell represents 2x2 sub-pixels via Unicode quadrant blocks.
	// Terminal cells are ~1:2 (width:height), so 2x2 sub-pixels match 1:2 visual aspect ratio
	// when horizontal cell count vs vertical cell count accounts for 2:1 cell height.
	maxPixW := maxCols * 2
	maxPixH := (maxRows - 1) * 2
	if maxPixH < 2 {
		maxPixH = 2
	}

	// Scale preserving visual aspect ratio (in terminal, 1 col = 2 subpix wide, 1 row = 2 subpix tall,
	// and a cell is ~2x taller than wide, so pixel aspect in subpix is ~2:1 -> visualW = pixW, visualH = pixH*2)
	targetW := maxPixW
	targetH := (srcH * targetW) / (srcW * 2)
	if targetH > maxPixH {
		targetH = maxPixH
		targetW = (srcW * targetH * 2) / srcH
	}
	if targetW < 2 {
		targetW = 2
	}
	if targetH < 2 {
		targetH = 2
	}
	if targetW%2 != 0 {
		targetW++
	}
	if targetH%2 != 0 {
		targetH++
	}

	// Box-filter (area-averaged) downsampling into targetW x targetH
	type rgb struct{ r, g, b uint8 }
	down := make([]rgb, targetW*targetH)
	for ty := 0; ty < targetH; ty++ {
		sy0 := b.Min.Y + (ty*srcH)/targetH
		sy1 := b.Min.Y + ((ty+1)*srcH)/targetH
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > b.Max.Y {
			sy1 = b.Max.Y
		}
		for tx := 0; tx < targetW; tx++ {
			sx0 := b.Min.X + (tx*srcW)/targetW
			sx1 := b.Min.X + ((tx+1)*srcW)/targetW
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > b.Max.X {
				sx1 = b.Max.X
			}
			// Stride if source region is very large to stay fast (<5ms)
			stepY := (sy1 - sy0) / 4
			if stepY < 1 {
				stepY = 1
			}
			stepX := (sx1 - sx0) / 4
			if stepX < 1 {
				stepX = 1
			}
			var sr, sg, sb, cnt uint64
			for sy := sy0; sy < sy1; sy += stepY {
				for sx := sx0; sx < sx1; sx += stepX {
					r, g, bl, a := img.At(sx, sy).RGBA()
					if a == 0 {
						sr += 24
						sg += 24
						sb += 32
					} else {
						sr += uint64(r >> 8)
						sg += uint64(g >> 8)
						sb += uint64(bl >> 8)
					}
					cnt++
				}
			}
			if cnt == 0 {
				cnt = 1
			}
			down[ty*targetW+tx] = rgb{uint8(sr / cnt), uint8(sg / cnt), uint8(sb / cnt)}
		}
	}

	lum := func(c rgb) int {
		return int(c.r)*299 + int(c.g)*587 + int(c.b)*114
	}
	distSq := func(a, b rgb) int {
		dr := int(a.r) - int(b.r)
		dg := int(a.g) - int(b.g)
		db := int(a.b) - int(b.b)
		return dr*dr + dg*dg + db*db
	}

	out := []string{
		fmt.Sprintf("Image %s : %dx%d", strings.ToUpper(format), srcW, srcH),
	}
	for y := 0; y < targetH; y += 2 {
		var sb strings.Builder
		for x := 0; x < targetW; x += 2 {
			p := [4]rgb{
				down[y*targetW+x],
				down[y*targetW+x+1],
				down[(y+1)*targetW+x],
				down[(y+1)*targetW+x+1],
			}
			// Pick darkest & brightest as initial 2-cluster seeds
			minL, maxL := lum(p[0]), lum(p[0])
			cDark, cLight := p[0], p[0]
			for k := 1; k < 4; k++ {
				l := lum(p[k])
				if l < minL {
					minL = l
					cDark = p[k]
				}
				if l > maxL {
					maxL = l
					cLight = p[k]
				}
			}
			var mask int
			var fr, fg, fb, fc int
			var br, bg, bb, bc int
			for k := 0; k < 4; k++ {
				if distSq(p[k], cLight) <= distSq(p[k], cDark) {
					mask |= 1 << k
					fr += int(p[k].r)
					fg += int(p[k].g)
					fb += int(p[k].b)
					fc++
				} else {
					br += int(p[k].r)
					bg += int(p[k].g)
					bb += int(p[k].b)
					bc++
				}
			}
			if fc == 0 {
				fc = 1
			}
			if bc == 0 {
				bc = 1
				br, bg, bb = fr/fc, fg/fc, fb/fc
			}
			fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm%c",
				fr/fc, fg/fc, fb/fc, br/bc, bg/bc, bb/bc, quadChars[mask])
		}
		sb.WriteString("\x1b[0m")
		out = append(out, sb.String())
	}
	return out, true
}

var (
	rePDFPagesCount = regexp.MustCompile(`/Type\s*/Pages\b[^>]*?/Count\s+(\d+)`)
	rePDFPageObj    = regexp.MustCompile(`/Type\s*/Page\b[^s]`)
	rePDFTitle      = regexp.MustCompile(`/Title\s*\(([^)]{1,200})\)`)
	rePDFAuthor     = regexp.MustCompile(`/Author\s*\(([^)]{1,200})\)`)
)

func decodePDFString(b []byte) string {
	var out []byte
	for i := 0; i < len(b); i++ {
		if b[i] == '\\' && i+1 < len(b) {
			i++
			switch b[i] {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case '(', ')', '\\':
				out = append(out, b[i])
			default:
				if b[i] >= '0' && b[i] <= '7' {
					val := int(b[i] - '0')
					for k := 0; k < 2 && i+1 < len(b) && b[i+1] >= '0' && b[i+1] <= '7'; k++ {
						i++
						val = val*8 + int(b[i]-'0')
					}
					out = append(out, byte(val))
				} else {
					out = append(out, b[i])
				}
			}
			continue
		}
		out = append(out, b[i])
	}
	if len(out) >= 2 && out[0] == 0xFE && out[1] == 0xFF {
		u16 := make([]uint16, 0, (len(out)-2)/2)
		for i := 2; i+1 < len(out); i += 2 {
			u16 = append(u16, uint16(out[i])<<8|uint16(out[i+1]))
		}
		return string(utf16.Decode(u16))
	}
	return string(out)
}

func extractPDFStreamText(stream []byte) string {
	var sb strings.Builder
	inBT := false
	i := 0
	n := len(stream)
	for i < n {
		if !inBT {
			idx := bytes.Index(stream[i:], []byte("BT"))
			if idx == -1 {
				break
			}
			inBT = true
			i += idx + 2
			continue
		}
		if i+2 <= n && stream[i] == 'E' && stream[i+1] == 'T' && (i == 0 || stream[i-1] <= ' ') && (i+2 == n || stream[i+2] <= ' ') {
			inBT = false
			sb.WriteByte('\n')
			i += 2
			continue
		}
		if stream[i] == '(' {
			i++
			start := i
			depth := 1
			for i < n && depth > 0 {
				if stream[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if stream[i] == '(' {
					depth++
				} else if stream[i] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
				i++
			}
			if i > start {
				sb.WriteString(decodePDFString(stream[start:i]))
			}
			if i < n && stream[i] == ')' {
				i++
			}
			continue
		}
		if i+2 <= n && (bytes.Equal(stream[i:i+2], []byte("Td")) || bytes.Equal(stream[i:i+2], []byte("TD")) || bytes.Equal(stream[i:i+2], []byte("T*"))) {
			if i == 0 || stream[i-1] <= ' ' {
				sb.WriteByte('\n')
			}
			i += 2
			continue
		}
		i++
	}
	return sb.String()
}

func sanitizePreviewLine(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r == '\t' {
			sb.WriteString("  ")
		} else if (r >= 0x20 && r != 0x7f && r != utf8.RuneError && (unicode.IsPrint(r) || unicode.IsMark(r))) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func isReadableTextLine(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	var total, good int
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError || unicode.IsMark(r) {
			continue
		}
		total++
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) || unicode.IsPunct(r) || strings.ContainsRune("€$%+=-", r) {
			good++
		}
	}
	return total >= 2 && good*100 >= total*75
}

func formatPDFPreview(filePath string, maxCols, maxRows int) ([]string, bool, bool) {
	return formatPDFPagePreview(filePath, 0, maxCols, maxRows)
}

func formatPDFPagePreview(filePath string, pageIdx, maxCols, maxRows int) ([]string, bool, bool) {
	// 1. Try native Windows.Data.Pdf page visual rendering -> 2x2 quadrant ANSI
	tmpFile, err := os.CreateTemp("", "fileterm-pdf-*.png")
	if err == nil {
		tmpPNG := tmpFile.Name()
		tmpFile.Close()
		defer os.Remove(tmpPNG)
		if pages, rerr := fs.RenderPDFPageIndex(filePath, pageIdx, tmpPNG); rerr == nil {
			if imgLines, ok := formatImagePreview(tmpPNG, maxCols, maxRows); ok {
				if pages > 0 && len(imgLines) > 0 {
					imgLines[0] = fmt.Sprintf("PDF · p.%d/%d  [Alt+PgUp/Dn]", pageIdx+1, pages)
				}
				return imgLines, true, true
			}
		}
	}

	// 2. Pure-Go fallback: metadata + sanitized non-image text streams
	lines, ok := formatPDFTextFallback(filePath)
	return lines, false, ok
}

func formatPDFTextFallback(filePath string) ([]string, bool) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, 8*1024*1024))
	if err != nil || !bytes.HasPrefix(raw, []byte("%PDF-")) {
		return nil, false
	}

	ver := "PDF"
	if nl := bytes.IndexAny(raw, "\r\n"); nl > 5 && nl < 16 {
		ver = "PDF " + string(raw[5:nl])
	}

	pages := 0
	if m := rePDFPagesCount.FindSubmatch(raw); m != nil {
		fmt.Sscanf(string(m[1]), "%d", &pages)
	}
	if pages == 0 {
		pages = len(rePDFPageObj.FindAllIndex(raw, -1))
	}

	header := ver
	if pages > 0 {
		header += fmt.Sprintf(" · %d page(s)", pages)
	}
	out := []string{header}
	if m := rePDFTitle.FindSubmatch(raw); m != nil {
		if t := strings.TrimSpace(sanitizePreviewLine(decodePDFString(m[1]))); t != "" {
			out = append(out, "Titre : "+t)
		}
	}
	if m := rePDFAuthor.FindSubmatch(raw); m != nil {
		if a := strings.TrimSpace(sanitizePreviewLine(decodePDFString(m[1]))); a != "" {
			out = append(out, "Auteur : "+a)
		}
	}
	out = append(out, strings.Repeat("─", 24))

	var textLines []string
	pos := 0
	for len(textLines) < 80 {
		stIdx := bytes.Index(raw[pos:], []byte("stream"))
		if stIdx == -1 {
			break
		}
		absSt := pos + stIdx
		dictStart := absSt - 300
		if dictStart < 0 {
			dictStart = 0
		}
		dict := raw[dictStart:absSt]
		isBinaryObj := bytes.Contains(dict, []byte("/Subtype /Image")) ||
			bytes.Contains(dict, []byte("/Subtype/Image")) ||
			bytes.Contains(dict, []byte("/DCTDecode")) ||
			bytes.Contains(dict, []byte("/JPXDecode")) ||
			bytes.Contains(dict, []byte("/JBIG2Decode")) ||
			bytes.Contains(dict, []byte("/CCITTFaxDecode")) ||
			bytes.Contains(dict, []byte("/ASCII85Decode")) ||
			bytes.Contains(dict, []byte("/LZWDecode")) ||
			bytes.Contains(dict, []byte("/RunLengthDecode"))

		sStart := absSt + 6
		if sStart < len(raw) && raw[sStart] == '\r' {
			sStart++
		}
		if sStart < len(raw) && raw[sStart] == '\n' {
			sStart++
		}
		endIdx := bytes.Index(raw[sStart:], []byte("endstream"))
		if endIdx == -1 {
			break
		}
		sData := bytes.TrimRight(raw[sStart:sStart+endIdx], "\r\n")
		pos = sStart + endIdx + 9

		if isBinaryObj {
			continue
		}

		var decoded []byte
		if zr, zerr := zlib.NewReader(bytes.NewReader(sData)); zerr == nil {
			decoded, _ = io.ReadAll(io.LimitReader(zr, 512*1024))
			zr.Close()
		} else if bytes.Contains(sData, []byte("BT")) {
			decoded = sData
		}
		if len(decoded) > 0 && bytes.Contains(decoded, []byte("BT")) {
			txt := extractPDFStreamText(decoded)
			for _, ln := range strings.Split(txt, "\n") {
				ln = strings.TrimSpace(sanitizePreviewLine(ln))
				if isReadableTextLine(ln) {
					textLines = append(textLines, ln)
					if len(textLines) >= 80 {
						break
					}
				}
			}
		}
	}

	if len(textLines) == 0 {
		out = append(out, "[Aperçu texte indisponible (PDF scanné ou encodé)]")
	} else {
		out = append(out, textLines...)
	}
	return out, true
}

func formatDocxPreview(filePath string) ([]string, bool) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, false
	}
	defer zr.Close()

	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return nil, false
	}
	rc, err := docFile.Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()

	raw, err := io.ReadAll(io.LimitReader(rc, 4*1024*1024))
	if err != nil {
		return nil, false
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	var paragraphs []string
	var cur bytes.Buffer
	inText := false
	inTableCell := false

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t", "instrText":
				if t.Name.Local == "t" {
					inText = true
				}
			case "tab":
				cur.WriteString("  ")
			case "br":
				line := strings.TrimSpace(sanitizePreviewLine(cur.String()))
				if line != "" {
					paragraphs = append(paragraphs, line)
				}
				cur.Reset()
			case "tc":
				if inTableCell && cur.Len() > 0 {
					cur.WriteString(" | ")
				}
				inTableCell = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				line := strings.TrimSpace(sanitizePreviewLine(cur.String()))
				if line != "" {
					paragraphs = append(paragraphs, line)
				}
				cur.Reset()
				if len(paragraphs) >= 100 {
					goto done
				}
			case "tr":
				inTableCell = false
			}
		case xml.CharData:
			if inText {
				cur.Write(t)
			}
		}
	}
done:
	if cur.Len() > 0 && len(paragraphs) < 100 {
		if line := strings.TrimSpace(sanitizePreviewLine(cur.String())); line != "" {
			paragraphs = append(paragraphs, line)
		}
	}

	out := []string{
		"Document Word (.docx)",
		strings.Repeat("─", 24),
	}
	if len(paragraphs) == 0 {
		out = append(out, "[Document vide]")
	} else {
		out = append(out, paragraphs...)
	}
	return out, true
}

func formatDocPreview(filePath string) ([]string, bool) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, 2*1024*1024))
	if err != nil || len(raw) == 0 {
		return nil, false
	}

	// Some .doc files are actually .docx ZIPs
	if bytes.HasPrefix(raw, []byte("PK\x03\x04")) {
		return formatDocxPreview(filePath)
	}

	out := []string{
		"Document Word (.doc)",
		strings.Repeat("─", 24),
	}

	// Extract readable ASCII/UTF-8 and UTF-16LE text runs
	var lines []string
	var cur []rune
	flush := func() {
		if len(cur) >= 4 {
			s := strings.TrimSpace(sanitizePreviewLine(string(cur)))
			if isReadableTextLine(s) && !strings.Contains(s, "Microsoft") && !strings.Contains(s, "Normal.dot") {
				lines = append(lines, s)
			}
		}
		cur = cur[:0]
	}

	// Scan UTF-16LE text runs (supports Latin, Arabic, Cyrillic, Greek, Hebrew, CJK, etc.)
	for i := 0; i+1 < len(raw) && len(lines) < 80; i += 2 {
		u := uint16(raw[i]) | uint16(raw[i+1])<<8
		r := rune(u)
		if r == '\r' || r == '\n' {
			flush()
			continue
		}
		if r >= 0x20 && r != 0x7f && (u < 0xD800 || u > 0xF8FF) &&
			(unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || unicode.IsPunct(r) || unicode.IsMark(r)) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()

	if len(lines) == 0 {
		out = append(out, "[Aperçu texte indisponible pour ce .doc binaire]")
	} else {
		out = append(out, lines...)
	}
	return out, true
}


// formatHexPreview renders an aligned hex + ASCII dump (16 bytes per row) starting at offset.
func formatHexPreview(filePath string, offset int64, maxBytes int) ([]string, int64, bool) {
	if maxBytes <= 0 {
		maxBytes = 512
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, 0, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, false
	}
	total := info.Size()
	if offset < 0 {
		offset = 0
	}
	if offset >= total && total > 0 {
		offset = ((total - 1) / int64(maxBytes)) * int64(maxBytes)
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, total, false
	}
	buf := make([]byte, maxBytes)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]

	out := []string{
		fmt.Sprintf("HEX · 0x%08x / %s  [Alt+H:Strings  Alt+PgUp/Dn]", offset, fs.FormatSize(total)),
	}
	if len(buf) == 0 {
		out = append(out, "(fichier vide)")
		return out, total, true
	}
	for i := 0; i < len(buf); i += 16 {
		end := i + 16
		if end > len(buf) {
			end = len(buf)
		}
		chunk := buf[i:end]
		var hexPart strings.Builder
		var ascPart strings.Builder
		for j := 0; j < 16; j++ {
			if j == 8 {
				hexPart.WriteByte(' ')
			}
			if j < len(chunk) {
				b := chunk[j]
				fmt.Fprintf(&hexPart, "%02x ", b)
				if b >= 0x20 && b <= 0x7e {
					ascPart.WriteByte(b)
				} else {
					ascPart.WriteByte('.')
				}
			} else {
				hexPart.WriteString("   ")
			}
		}
		out = append(out, fmt.Sprintf("%08x  %s |%s|", offset+int64(i), hexPart.String(), ascPart.String()))
	}
	return out, total, true
}


// formatStringsPreview extracts printable ASCII strings (>= 4 chars) from a binary file chunk.
func formatStringsPreview(filePath string, offset int64, maxBytes int) ([]string, int64, bool) {
	if maxBytes <= 0 {
		maxBytes = 4096
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, 0, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, false
	}
	total := info.Size()
	if offset < 0 {
		offset = 0
	}
	if offset >= total && total > 0 {
		offset = ((total - 1) / int64(maxBytes)) * int64(maxBytes)
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, total, false
	}
	buf := make([]byte, maxBytes)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]

	out := []string{
		fmt.Sprintf("STRINGS · 0x%08x / %s  [Alt+H:Hex  Alt+PgUp/Dn]", offset, fs.FormatSize(total)),
	}
	var cur []byte
	startOff := offset
	flush := func() {
		if len(cur) >= 4 {
			s := string(cur)
			if len(s) > 72 {
				s = s[:72] + "…"
			}
			out = append(out, fmt.Sprintf("%08x  %s", startOff, s))
		}
		cur = cur[:0]
	}
	for i, b := range buf {
		if b >= 0x20 && b <= 0x7e {
			if len(cur) == 0 {
				startOff = offset + int64(i)
			}
			cur = append(cur, b)
		} else {
			flush()
		}
	}
	flush()
	if len(out) == 1 {
		out = append(out, "(aucune chaîne ASCII >= 4 dans ce bloc)")
	}
	return out, total, true
}
