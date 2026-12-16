package fs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFileOperations(t *testing.T) {
	tmp := t.TempDir()

	// Mkdir & CreateFile
	if err := Mkdir(tmp, "dirA"); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}
	if err := Mkdir(tmp, "dirB"); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}
	if err := CreateFile(filepath.Join(tmp, "dirA"), "hello.txt"); err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	srcFile := filepath.Join(tmp, "dirA", "hello.txt")
	if err := os.WriteFile(srcFile, []byte("hello world"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	// Copy
	if err := Copy(srcFile, filepath.Join(tmp, "dirB")); err != nil {
		t.Fatalf("Copy failed: %v", err)
	}
	copied := filepath.Join(tmp, "dirB", "hello.txt")
	data, err := os.ReadFile(copied)
	if err != nil || string(data) != "hello world" {
		t.Fatalf("Copied content mismatch: %v %q", err, string(data))
	}

	// Rename
	if err := Rename(copied, "renamed.txt"); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}
	renamed := filepath.Join(tmp, "dirB", "renamed.txt")
	if _, err := os.Stat(renamed); err != nil {
		t.Fatalf("Renamed file missing: %v", err)
	}

	// Move
	if err := Move(renamed, filepath.Join(tmp, "dirA")); err != nil {
		t.Fatalf("Move failed: %v", err)
	}
	moved := filepath.Join(tmp, "dirA", "renamed.txt")
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("Moved file missing: %v", err)
	}
	if _, err := os.Stat(renamed); !os.IsNotExist(err) {
		t.Fatalf("Old moved file still exists")
	}

	// ReadDir
	entries, err := ReadDir(filepath.Join(tmp, "dirA"), false, SortByName, true)
	if err != nil || len(entries) != 2 {
		t.Fatalf("ReadDir expected 2 entries, got %d (err=%v)", len(entries), err)
	}

	// Delete
	if err := Delete(moved); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := os.Stat(moved); !os.IsNotExist(err) {
		t.Fatalf("Deleted file still exists")
	}

	// Compress ZIP & TAR.GZ
	zipOut := filepath.Join(tmp, "out.zip")
	if err := Compress([]string{filepath.Join(tmp, "dirA")}, zipOut, FormatZip); err != nil {
		t.Fatalf("Compress ZIP failed: %v", err)
	}
	if info, err := os.Stat(zipOut); err != nil || info.Size() == 0 {
		t.Fatalf("ZIP output invalid: %v", err)
	}

	tgzOut := filepath.Join(tmp, "out.tar.gz")
	if err := Compress([]string{filepath.Join(tmp, "dirA")}, tgzOut, FormatTarGz); err != nil {
		t.Fatalf("Compress TAR.GZ failed: %v", err)
	}
	if info, err := os.Stat(tgzOut); err != nil || info.Size() == 0 {
		t.Fatalf("TAR.GZ output invalid: %v", err)
	}

	// GetProperties
	props, err := GetProperties(zipOut)
	if err != nil {
		t.Fatalf("GetProperties failed: %v", err)
	}
	if props.Name != "out.zip" || props.SHA256 == "" {
		t.Fatalf("Unexpected properties: %+v", props)
	}

	// SearchFiles (filename & content)
	res, err := SearchFiles(context.Background(), tmp, "hello", false, false, 50)
	if err != nil || len(res) == 0 {
		t.Fatalf("SearchFiles filename expected match, got %d (err=%v)", len(res), err)
	}
	contentRes, err := SearchFiles(context.Background(), tmp, "world", false, true, 50)
	if err != nil || len(contentRes) == 0 || contentRes[0].MatchLine != 1 {
		t.Fatalf("SearchFiles content expected match on line 1, got %+v (err=%v)", contentRes, err)
	}

	// ReadTextFile & WriteTextFile (CRLF preservation)
	batPath := filepath.Join(tmp, "test.bat")
	if err := os.WriteFile(batPath, []byte("@echo off\r\necho hi\r\n"), 0o644); err != nil {
		t.Fatalf("WriteFile bat failed: %v", err)
	}
	txt, hadCRLF, err := ReadTextFile(batPath, 1024*1024)
	if err != nil || !hadCRLF || txt != "@echo off\necho hi\n" {
		t.Fatalf("ReadTextFile unexpected: err=%v crlf=%v txt=%q", err, hadCRLF, txt)
	}
	if err := WriteTextFile(batPath, "@echo off\necho ok\n", hadCRLF); err != nil {
		t.Fatalf("WriteTextFile failed: %v", err)
	}
	raw, _ := os.ReadFile(batPath)
	if string(raw) != "@echo off\r\necho ok\r\n" {
		t.Fatalf("expected CRLF preserved, got %q", string(raw))
	}

	// BuildRunCommand
	psPath := filepath.Join(tmp, "hello.ps1")
	_ = os.WriteFile(psPath, []byte("Write-Output 'hi'"), 0o644)
	cmd, err := BuildRunCommand(psPath)
	if err != nil || cmd == nil || cmd.Dir != tmp {
		t.Fatalf("BuildRunCommand failed: cmd=%v err=%v", cmd, err)
	}

	// ListArchive & ExtractArchive
	arcList, err := ListArchive(zipOut, 50)
	if err != nil || len(arcList) == 0 {
		t.Fatalf("ListArchive failed: %v", err)
	}
	extDir := filepath.Join(tmp, "extracted")
	if err := ExtractArchive(zipOut, extDir); err != nil {
		t.Fatalf("ExtractArchive ZIP failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(extDir, "dirA", "hello.txt")); err != nil {
		t.Fatalf("expected extracted file hello.txt, err=%v", err)
	}

	// ScanDiskUsage
	duItems, duTotal, err := ScanDiskUsage(context.Background(), tmp)
	if err != nil || duTotal == 0 || len(duItems) == 0 {
		t.Fatalf("ScanDiskUsage failed: total=%d len=%d err=%v", duTotal, len(duItems), err)
	}

	// CompareEntries (Diff)
	lDiff, rDiff := CompareEntries(
		[]Entry{{Name: "a.txt", Size: 10}, {Name: "onlyL.txt", Size: 5}},
		[]Entry{{Name: "a.txt", Size: 20}, {Name: "onlyR.txt", Size: 5}},
	)
	if lDiff["onlyL.txt"] != DiffOnly || rDiff["onlyR.txt"] != DiffOnly || lDiff["a.txt"] == DiffSame {
		t.Fatalf("unexpected diff results: L=%v R=%v", lDiff, rDiff)
	}

	// ParseSFTPPath
	prof, rPath, ok := ParseSFTPPath("sftp://suziy/home/Sira")
	if !ok || prof != "suziy" || rPath != "/home/Sira" {
		t.Fatalf("unexpected ParseSFTPPath: ok=%v prof=%q rPath=%q", ok, prof, rPath)
	}

	// ComputeLineDiff
	d1 := filepath.Join(tmp, "d1.txt")
	d2 := filepath.Join(tmp, "d2.txt")
	_ = os.WriteFile(d1, []byte("a\nb\nc"), 0o644)
	_ = os.WriteFile(d2, []byte("a\nx\nc"), 0o644)
	diffLines, err := ComputeLineDiff(d1, d2)
	if err != nil || len(diffLines) < 3 {
		t.Fatalf("ComputeLineDiff failed: %v %+v", err, diffLines)
	}
}
