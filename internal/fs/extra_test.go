package fs

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

func TestComputeDirDiffAndLineDiff(t *testing.T) {
	left := t.TempDir()
	right := t.TempDir()

	_ = os.WriteFile(filepath.Join(left, "same.txt"), []byte("identical"), 0o644)
	_ = os.WriteFile(filepath.Join(right, "same.txt"), []byte("identical"), 0o644)
	_ = os.WriteFile(filepath.Join(left, "only_left.txt"), []byte("L"), 0o644)
	_ = os.WriteFile(filepath.Join(right, "only_right.txt"), []byte("R"), 0o644)
	_ = os.WriteFile(filepath.Join(left, "mod.txt"), []byte("v1"), 0o644)
	_ = os.WriteFile(filepath.Join(right, "mod.txt"), []byte("v2_longer"), 0o644)

	leftEntries, _ := ReadDir(left, true, SortByName, true)
	rightEntries, _ := ReadDir(right, true, SortByName, true)
	ld, rd := CompareEntries(leftEntries, rightEntries)
	if ld["same.txt"] != DiffSame || rd["same.txt"] != DiffSame {
		t.Fatalf("expected same.txt DiffSame, got %v / %v", ld["same.txt"], rd["same.txt"])
	}
	if ld["only_left.txt"] != DiffOnly || rd["only_right.txt"] != DiffOnly {
		t.Fatalf("expected only_left/only_right DiffOnly, got %v / %v", ld["only_left.txt"], rd["only_right.txt"])
	}
	if ld["mod.txt"] != DiffNewer && ld["mod.txt"] != DiffOlder && ld["mod.txt"] != DiffDiff {
		t.Fatalf("expected mod.txt diff status, got %v / %v", ld["mod.txt"], rd["mod.txt"])
	}

	f1 := filepath.Join(left, "a.txt")
	f2 := filepath.Join(right, "b.txt")
	_ = os.WriteFile(f1, []byte("line1\nline2\nline3\n"), 0o644)
	_ = os.WriteFile(f2, []byte("line1\nline2_mod\nline3\nline4\n"), 0o644)
	lineDiff, err := ComputeLineDiff(f1, f2)
	if err != nil {
		t.Fatalf("ComputeLineDiff: %v", err)
	}
	var hasAdd, hasDel bool
	for _, it := range lineDiff {
		if it.Op == LineAdd {
			hasAdd = true
		}
		if it.Op == LineDel {
			hasDel = true
		}
	}
	if !hasAdd || !hasDel {
		t.Fatalf("expected both DiffLineAdd and DiffLineDel in %+v", lineDiff)
	}
}

func TestSearchFilesAndFoldAccents(t *testing.T) {
	if got := FoldAccents("Téléchargement_Été_Œuvre"); got != "telechargement_ete_oeuvre" {
		t.Fatalf("unexpected FoldAccents: %q", got)
	}

	root := t.TempDir()
	sub := filepath.Join(root, "Répertoire")
	_ = os.MkdirAll(sub, 0o755)
	_ = os.WriteFile(filepath.Join(sub, "Récapitulatif_2026.txt"), []byte("Résumé opérationnel sécurisé\n"), 0o644)

	resName, err := SearchFiles(context.Background(), root, "recapitulatif", false, false, 50)
	if err != nil || len(resName) != 1 {
		t.Fatalf("expected 1 filename match for 'recapitulatif', got len=%d err=%v", len(resName), err)
	}

	resContent, err := SearchFiles(context.Background(), root, "securise", false, true, 50)
	if err != nil || len(resContent) != 1 || resContent[0].MatchLine != 1 {
		t.Fatalf("expected 1 content match for 'securise', got %+v err=%v", resContent, err)
	}
}

func TestSFTPHelpersAndLoopback(t *testing.T) {
	if !IsSFTPPath("sftp://suziy/var/www") {
		t.Fatal("expected IsSFTPPath true")
	}
	prof, rPath, ok := ParseSFTPPath("sftp://suziy/var/www")
	if !ok || prof != "suziy" || rPath != "/var/www" {
		t.Fatalf("unexpected ParseSFTPPath: %q %q %v", prof, rPath, ok)
	}
	if got := FormatSFTPPath("suziy", "var/www"); got != "sftp://suziy/var/www" {
		t.Fatalf("unexpected FormatSFTPPath: %q", got)
	}

	// In-memory io.Pipe SFTP server <-> SFTPManager (works without TCP sockets)
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	srv, err := sftp.NewServer(struct {
		io.Reader
		io.WriteCloser
	}{c2sR, s2cW})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = srv.Serve()
		srv.Close()
	}()

	sftpCli, err := sftp.NewClientPipe(s2cR, c2sW)
	if err != nil {
		t.Fatal(err)
	}
	defer sftpCli.Close()

	mgr := NewSFTPManager()
	sp := SFTPProfile{Name: "pipe_test", Host: "localhost", Port: 22, User: "tester"}
	mgr.mu.Lock()
	mgr.conns[sp.Name] = &sftpConn{sftpClient: sftpCli, profile: sp}
	mgr.mu.Unlock()

	if !mgr.IsConnected(sp.Name) {
		t.Fatal("expected IsConnected true")
	}

	remoteWork := filepath.ToSlash(t.TempDir())
	if err := mgr.Mkdir(sp.Name, remoteWork, "sub"); err != nil {
		t.Fatalf("SFTP Mkdir failed: %v", err)
	}
	if err := mgr.CreateFile(sp.Name, remoteWork+"/sub", "empty.txt"); err != nil {
		t.Fatalf("SFTP CreateFile failed: %v", err)
	}
	remoteFile := remoteWork + "/sub/hello.txt"
	if err := mgr.WriteTextFile(sp.Name, remoteFile, "bonjour\nsftp", false); err != nil {
		t.Fatalf("SFTP WriteTextFile failed: %v", err)
	}
	txt, _, err := mgr.ReadTextFile(sp.Name, remoteFile, 4096)
	if err != nil || txt != "bonjour\nsftp" {
		t.Fatalf("SFTP ReadTextFile got=%q err=%v", txt, err)
	}
	if err := mgr.Chmod(sp.Name, remoteFile, 0o644); err != nil {
		t.Fatalf("SFTP Chmod failed: %v", err)
	}
	if props, err := mgr.GetProperties(sp.Name, remoteFile); err != nil || props.Name != "hello.txt" {
		t.Fatalf("SFTP GetProperties failed: %+v err=%v", props, err)
	}
	if err := mgr.Rename(sp.Name, remoteFile, "renamed.txt"); err != nil {
		t.Fatalf("SFTP Rename failed: %v", err)
	}
	entries, err := mgr.ReadDir(sp.Name, remoteWork+"/sub", true, SortByName, true)
	if err != nil || len(entries) != 2 || entries[0].Name != "empty.txt" || entries[1].Name != "renamed.txt" {
		t.Fatalf("SFTP ReadDir unexpected: %+v err=%v", entries, err)
	}
	if err := mgr.Delete(sp.Name, remoteWork+"/sub"); err != nil {
		t.Fatalf("SFTP Delete failed: %v", err)
	}
}

func TestSyncPlanAndEXIF(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "new.txt"), []byte("hello"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "same.txt"), []byte("same"), 0o644)
	_ = os.WriteFile(filepath.Join(dst, "same.txt"), []byte("same"), 0o644)
	now := time.Now()
	_ = os.Chtimes(filepath.Join(src, "same.txt"), now, now)
	_ = os.Chtimes(filepath.Join(dst, "same.txt"), now, now)

	plan, err := ComputeSyncPlan(src, dst, nil, 2)
	if err != nil || len(plan) != 1 || plan[0].RelPath != "new.txt" || plan[0].Kind != SyncAdd {
		t.Fatalf("unexpected sync plan: %+v err=%v", plan, err)
	}
	cnt, err := ExecuteSyncPlan(plan, nil)
	if err != nil || cnt != 1 {
		t.Fatalf("ExecuteSyncPlan cnt=%d err=%v", cnt, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "new.txt")); err != nil {
		t.Fatalf("expected new.txt synced to dst: %v", err)
	}

	// Minimal JPEG with EXIF Make = "Canon"
	jpgPath := filepath.Join(src, "photo.jpg")
	var tiff []byte
	tiff = append(tiff, 'I', 'I', 0x2A, 0x00)
	tiff = binary.LittleEndian.AppendUint32(tiff, 8) // IFD0 offset
	tiff = binary.LittleEndian.AppendUint16(tiff, 1) // 1 entry
	// Tag 0x010F Make, Type 2 ASCII, Count 6, Offset 26
	tiff = binary.LittleEndian.AppendUint16(tiff, 0x010F)
	tiff = binary.LittleEndian.AppendUint16(tiff, 2)
	tiff = binary.LittleEndian.AppendUint32(tiff, 6)
	tiff = binary.LittleEndian.AppendUint32(tiff, 26)
	tiff = binary.LittleEndian.AppendUint32(tiff, 0) // next IFD
	tiff = append(tiff, []byte("Canon\x00")...)

	app1Payload := append([]byte("Exif\x00\x00"), tiff...)
	var jpg []byte
	jpg = append(jpg, 0xFF, 0xD8, 0xFF, 0xE1)
	jpg = binary.BigEndian.AppendUint16(jpg, uint16(len(app1Payload)+2))
	jpg = append(jpg, app1Payload...)
	jpg = append(jpg, 0xFF, 0xD9)
	_ = os.WriteFile(jpgPath, jpg, 0o644)

	ex, err := ExtractEXIF(jpgPath)
	if err != nil || ex.Make != "Canon" {
		t.Fatalf("expected EXIF Make=Canon, got %+v err=%v", ex, err)
	}
}

func TestInitGitAndGetGitStatus(t *testing.T) {
	dir := t.TempDir()
	if err := InitGit(dir); err != nil {
		t.Fatalf("InitGit failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "uiy"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	branch, statuses := GetGitStatus(dir)
	if branch == "" {
		t.Fatalf("expected non-empty branch after InitGit, got empty")
	}
	if statuses["uiy"] != "?" {
		t.Fatalf("expected untracked status '?' for uiy, got %q", statuses["uiy"])
	}
}

func TestTextEncodingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	sample := "café € résumé\nligne 2"
	for _, enc := range AllTextEncodings {
		p := filepath.Join(dir, string(enc)+".txt")
		if err := WriteTextFileWithEncoding(p, sample, true, enc); err != nil {
			t.Fatalf("write %s failed: %v", enc, err)
		}
		got, crlf, det, err := ReadTextFileWithEncoding(p, 1024*1024)
		if err != nil {
			t.Fatalf("read %s failed: %v", enc, err)
		}
		if !crlf || det != enc || got != sample {
			t.Fatalf("encoding %s mismatch: crlf=%v det=%s got=%q", enc, crlf, det, got)
		}
	}
}
