package fs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRenderPDFPage(t *testing.T) {
	tmp := t.TempDir()
	pdfPath := filepath.Join(tmp, "test.pdf")
	pngPath := filepath.Join(tmp, "out.png")

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	off1 := buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	off2 := buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	off3 := buf.Len()
	buf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>\nendobj\n")
	xrefOff := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 4\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n", off1, off2, off3)
	fmt.Fprintf(&buf, "trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOff)

	if err := os.WriteFile(pdfPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	pages, err := RenderPDFPage(pdfPath, pngPath)
	if err != nil {
		t.Fatalf("RenderPDFPage failed: %v", err)
	}
	if pages != 1 {
		t.Fatalf("expected 1 page, got %d", pages)
	}
	info, err := os.Stat(pngPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty PNG, err=%v", err)
	}
}

func TestRenderRTLTextPNG(t *testing.T) {
	pngPath := filepath.Join(t.TempDir(), "rtl.png")
	err := RenderRTLTextPNG([]string{"قَالَ النَّبِيُّ ص", "ساعت 15 تا 18"}, pngPath, 320, 120, "#1a1b26", "#c0caf5")
	if err != nil {
		t.Fatalf("RenderRTLTextPNG failed: %v", err)
	}
	info, err := os.Stat(pngPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty RTL PNG, err=%v", err)
	}
}
