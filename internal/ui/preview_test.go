package ui

import (
	"archive/zip"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRichPreviewsAndUndo(t *testing.T) {
	// JSON preview
	jLines, ok := formatJSONPreview([]byte(`{"a":1,"b":"hello"}`))
	if !ok || len(jLines) < 3 {
		t.Fatalf("expected formatted JSON lines, got ok=%v len=%d", ok, len(jLines))
	}

	// CSV preview
	cLines, ok := formatCSVPreview([]byte("Nom,Port\nSuziy,22\nLocal,8080\n"), ',')
	if !ok || len(cLines) != 4 || !strings.Contains(cLines[1], "┼") {
		t.Fatalf("expected aligned CSV table with separator, got ok=%v lines=%v", ok, cLines)
	}

	// Image half-block ANSI preview
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "sample.png")
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 100, B: 50, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	iLines, ok := formatImagePreview(imgPath, 10, 6)
	if !ok || len(iLines) < 2 {
		t.Fatalf("expected quadrant ANSI image preview, got ok=%v lines=%v", ok, iLines)
	}

	sixel, sw, sh, err := encodeImageSixel(imgPath, 100, 100)
	if err != nil || sw != 4 || sh != 4 || !strings.HasPrefix(sixel, "\x1bP0;1;0q") || !strings.HasSuffix(sixel, "\x1b\\") {
		t.Fatalf("expected valid Sixel output, got err=%v sw=%d sh=%d len=%d", err, sw, sh, len(sixel))
	}

	// Markdown / PowerShell with $ and @ must not hang
	mdLines := formatCodePreview([]string{"# Titre", "Dans `$PROFILE` ou @user <tag attr='1'>"}, ".md", 60)
	if len(mdLines) != 2 {
		t.Fatalf("expected 2 highlighted md lines, got %d", len(mdLines))
	}
	htmlLines := formatCodePreview([]string{"<div class=\"box\" @click=\"go\">ok</div>"}, ".html", 60)
	if len(htmlLines) != 1 {
		t.Fatalf("expected 1 highlighted html line, got %d", len(htmlLines))
	}

	// Undo rename test
	origFile := filepath.Join(tmp, "orig.txt")
	if err := os.WriteFile(origFile, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	renamedFile := filepath.Join(tmp, "renamed.txt")
	if err := os.Rename(origFile, renamedFile); err != nil {
		t.Fatal(err)
	}
	m := NewModel(tmp)
	m.pushUndo(UndoEntry{
		Kind:  UndoRename,
		Label: "Renommer",
		Pairs: []UndoPair{{OldPath: origFile, NewPath: renamedFile}},
	})
	m.undoLastFileOp()
	if _, err := os.Stat(origFile); err != nil {
		t.Fatalf("expected orig.txt to be restored by Undo, got err=%v", err)
	}
}

func TestEditorOutlineAndAutocomplete(t *testing.T) {
	src := "package main\nvar port = 8080\nfunc Connect(host string, timeout int) {\n\tpo\n}\n"
	ce := NewCodeEditor(src, ".go", 60, 15)
	syms := extractEditorSymbols(ce.Lines, ".go")
	if len(syms) < 2 {
		t.Fatalf("expected at least 2 symbols (var + func), got %+v", syms)
	}
	if syms[1].Name != "Connect" || !strings.Contains(syms[1].Detail, "host string") {
		t.Fatalf("expected Connect with params, got %+v", syms[1])
	}

	ce.Row = 3
	ce.Col = 3 // right after "\tpo"
	pref, items := computeCompletions(ce, syms, false)
	if pref != "po" || len(items) == 0 || items[0].Label != "port" {
		t.Fatalf("expected completion 'port' for prefix %q, got %+v", pref, items)
	}

	ps := NewCodeEditor("Get-ChildItem -item", ".ps1", 60, 15)
	ps.Row = 0
	ps.Col = len([]rune("Get-ChildItem -item"))
	psPref, psItems := computeCompletions(ps, nil, false)
	if psPref != "-item" || len(psItems) == 0 || psItems[0].Label != "-ItemType" {
		t.Fatalf("expected -ItemType flag completion for %q, got %+v", psPref, psItems)
	}

	goEd := NewCodeEditor("fmt.Pr", ".go", 60, 15)
	goEd.Row = 0
	goEd.Col = len([]rune("fmt.Pr"))
	goPref, goItems := computeCompletions(goEd, nil, false)
	if goPref != "fmt.Pr" || len(goItems) == 0 || goItems[0].Label != "fmt.Println" {
		t.Fatalf("expected fmt.Println completion for %q, got %+v", goPref, goItems)
	}

	jsEd := NewCodeEditor("console.l", ".js", 60, 15)
	jsEd.Row = 0
	jsEd.Col = len([]rune("console.l"))
	jsPref, jsItems := computeCompletions(jsEd, nil, false)
	if jsPref != "console.l" || len(jsItems) == 0 || jsItems[0].Label != "console.log" {
		t.Fatalf("expected console.log completion for %q, got %+v", jsPref, jsItems)
	}

	// PDF preview test
	pdfPath := filepath.Join(t.TempDir(), "doc.pdf")
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Pages /Count 2 >>\nendobj\n2 0 obj\n<< /Title (Rapport Test) >>\nendobj\n3 0 obj\n<< /Length 34 >>\nstream\nBT\n(Bonjour PDF FileTerm) Tj\nET\nendstream\nendobj\n")
	if err := os.WriteFile(pdfPath, pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	pdfLines, _, ok := formatPDFPreview(pdfPath, 24, 12)
	if !ok || len(pdfLines) < 3 || !strings.Contains(strings.Join(pdfLines, "\n"), "Bonjour PDF FileTerm") {
		t.Fatalf("expected PDF preview with extracted text, got ok=%v lines=%v", ok, pdfLines)
	}

	// DOCX preview test
	docxPath := filepath.Join(t.TempDir(), "sample.docx")
	df, err := os.Create(docxPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(df)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Attestation FileTerm</w:t></w:r></w:p></w:body></w:document>`))
	zw.Close()
	df.Close()
	docxLines, ok := formatDocxPreview(docxPath)
	if !ok || !strings.Contains(strings.Join(docxLines, "\n"), "Attestation FileTerm") {
		t.Fatalf("expected DOCX preview with extracted text, got ok=%v lines=%v", ok, docxLines)
	}

	// Arabic + Cyrillic UTF-16LE .doc extraction test
	docPath := filepath.Join(t.TempDir(), "multi.doc")
	sampleMulti := "مرحبا بكم\nПривет мир\n"
	var u16Bytes []byte
	for _, r := range sampleMulti {
		u16Bytes = append(u16Bytes, byte(r&0xff), byte(r>>8))
	}
	if err := os.WriteFile(docPath, u16Bytes, 0o644); err != nil {
		t.Fatal(err)
	}
	docLines, ok := formatDocPreview(docPath)
	joined := strings.Join(docLines, "\n")
	if !ok || !strings.Contains(joined, "مرحبا") || !strings.Contains(joined, "Привет") {
		t.Fatalf("expected Arabic and Cyrillic in .doc preview, got ok=%v lines=%v", ok, docLines)
	}

	// Arabic + Farsi shaping & BiDi RTL test
	farsi := shapeBiDiLine("ساعت 15 تا 18 پخش کتاب")
	if !strings.Contains(farsi, "15") || !strings.Contains(farsi, "18") {
		t.Fatalf("expected numbers preserved LTR in Farsi BiDi line, got %q", farsi)
	}
	if strings.Contains(farsi, "ساعت") {
		t.Fatalf("expected Farsi letters to be shaped and reversed for LTR terminal, got %q", farsi)
	}

	// XLSX aligned table preview test
	xlsxPath := filepath.Join(t.TempDir(), "book.xlsx")
	xf, err := os.Create(xlsxPath)
	if err != nil {
		t.Fatal(err)
	}
	xzw := zip.NewWriter(xf)
	sw, _ := xzw.Create("xl/sharedStrings.xml")
	_, _ = sw.Write([]byte(`<?xml version="1.0"?><sst><si><t>Serveur</t></si><si><t>Port</t></si><si><t>Suziy</t></si></sst>`))
	shw, _ := xzw.Create("xl/worksheets/sheet1.xml")
	_, _ = shw.Write([]byte(`<?xml version="1.0"?><worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row><row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2"><v>22</v></c></row></sheetData></worksheet>`))
	xzw.Close()
	xf.Close()
	xlLines, ok := formatXLSXPreview(xlsxPath)
	xlJoined := strings.Join(xlLines, "\n")
	if !ok || !strings.Contains(xlJoined, "Serveur") || !strings.Contains(xlJoined, "Suziy") || !strings.Contains(xlJoined, "22") {
		t.Fatalf("expected XLSX table preview, got ok=%v lines=%v", ok, xlLines)
	}

	// Command Palette test
	m := NewModel(t.TempDir())
	m.openCmdPalette()
	if m.Modal != ModalCmdPalette || len(m.Palette.All) < 15 {
		t.Fatalf("expected Command Palette open with items, got modal=%v len=%d", m.Modal, len(m.Palette.All))
	}
	m.Palette.Query = "Tokyo Night"
	m.filterPalette()
	if len(m.Palette.Filtered) == 0 || !strings.Contains(m.Palette.Filtered[0].Label, "Tokyo Night") {
		t.Fatalf("expected Tokyo Night in filtered palette, got %+v", m.Palette.Filtered)
	}

	// Accent-agnostic palette & folder filter test
	m.Palette.Query = "apercu"
	m.filterPalette()
	if len(m.Palette.Filtered) == 0 {
		t.Fatalf("expected 'apercu' to match 'Aperçu' in Command Palette")
	}
	pDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(pDir, "Récapitulatif_Été.pdf"), []byte("x"), 0o644)
	p := NewPane(pDir)
	p.FilterText = "recapitulatif"
	p.ApplyFilter()
	if len(p.Filtered) != 1 {
		t.Fatalf("expected accent-agnostic pane filter to match Récapitulatif_Été.pdf, got %d", len(p.Filtered))
	}
}
