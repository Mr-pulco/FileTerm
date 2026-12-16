package fs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveVFSZipAndTarGz(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "sub", "nested.txt"), []byte("nested"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		format ArchiveFormat
	}{
		{"test.zip", FormatZip},
		{"test.tar.gz", FormatTarGz},
	} {
		t.Run(tc.name, func(t *testing.T) {
			archPath := filepath.Join(tmp, tc.name)
			if err := Compress([]string{srcDir}, archPath, tc.format); err != nil {
				t.Fatalf("Compress: %v", err)
			}

			// List root
			entries, err := ReadArchiveDir(archPath, "/", true, SortByName, true)
			if err != nil {
				t.Fatalf("ReadArchiveDir root: %v", err)
			}
			if len(entries) != 1 || entries[0].Name != "src" || !entries[0].IsDir {
				t.Fatalf("unexpected root entries: %+v", entries)
			}

			// Write new file
			if err := ArchiveWriteFile(archPath, "/src/added.txt", []byte("added content")); err != nil {
				t.Fatalf("ArchiveWriteFile: %v", err)
			}
			got, err := ReadArchiveFile(archPath, "/src/added.txt", 1024)
			if err != nil || string(got) != "added content" {
				t.Fatalf("ReadArchiveFile got=%q err=%v", string(got), err)
			}

			// Mkdir
			if err := ArchiveMkdir(archPath, "/src", "newdir"); err != nil {
				t.Fatalf("ArchiveMkdir: %v", err)
			}

			// Rename
			if err := ArchiveRename(archPath, "/src/added.txt", "renamed.txt"); err != nil {
				t.Fatalf("ArchiveRename: %v", err)
			}
			if _, err := ReadArchiveFile(archPath, "/src/renamed.txt", 1024); err != nil {
				t.Fatalf("expected renamed.txt to exist: %v", err)
			}

			// Extract single entry
			extractDir := filepath.Join(tmp, "out_"+tc.name)
			if err := os.MkdirAll(extractDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := ExtractArchiveEntry(archPath, "/src/renamed.txt", extractDir); err != nil {
				t.Fatalf("ExtractArchiveEntry: %v", err)
			}
			extData, err := os.ReadFile(filepath.Join(extractDir, "renamed.txt"))
			if err != nil || string(extData) != "added content" {
				t.Fatalf("extracted mismatch: %q err=%v", string(extData), err)
			}

			// Delete
			if err := ArchiveDelete(archPath, []string{"/src/renamed.txt"}); err != nil {
				t.Fatalf("ArchiveDelete: %v", err)
			}
			if _, err := ReadArchiveFile(archPath, "/src/renamed.txt", 1024); err == nil {
				t.Fatalf("expected renamed.txt to be deleted")
			}
		})
	}
}
