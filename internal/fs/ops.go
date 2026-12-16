package fs

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// QuickLink represents a sidebar shortcut.
type QuickLink struct {
	Label string
	Icon  string
	Path  string
}

// GetQuickLinks returns standard user directories that exist on disk.
func GetQuickLinks() []QuickLink {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	candidates := []QuickLink{
		{Label: "Accueil", Icon: "⌂", Path: home},
		{Label: "Bureau", Icon: "▤", Path: filepath.Join(home, "Desktop")},
		{Label: "Téléchargements", Icon: "↓", Path: filepath.Join(home, "Downloads")},
		{Label: "Documents", Icon: "≡", Path: filepath.Join(home, "Documents")},
		{Label: "Images", Icon: "◈", Path: filepath.Join(home, "Pictures")},
		{Label: "Musique", Icon: "♪", Path: filepath.Join(home, "Music")},
		{Label: "Vidéos", Icon: "▶", Path: filepath.Join(home, "Videos")},
	}
	var links []QuickLink
	for _, c := range candidates {
		if info, err := os.Stat(c.Path); err == nil && info.IsDir() {
			links = append(links, c)
		}
	}
	if runtime.GOOS == "windows" {
		links = append(links, QuickLink{Label: "Corbeille", Icon: "♲", Path: RecycleBinPath})
	}
	return links
}

// UniqueDestPath returns a non-colliding destination path in destDir for baseName.
func UniqueDestPath(destDir, baseName string) string {
	target := filepath.Join(destDir, baseName)
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(destDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return target
}

// Copy copies a file or directory recursively into destDir.
func Copy(srcPath, destDir string) error {
	srcClean := filepath.Clean(srcPath)
	destClean := filepath.Clean(destDir)
	base := filepath.Base(srcClean)
	target := UniqueDestPath(destClean, base)

	info, err := os.Lstat(srcClean)
	if err != nil {
		return err
	}
	if info.IsDir() {
		// Prevent copying a directory into itself.
		rel, err := filepath.Rel(srcClean, destClean)
		if err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && rel != "")) {
			return fmt.Errorf("impossible de copier un dossier dans lui-même")
		}
		return copyDir(srcClean, target)
	}
	return copyFile(srcClean, target, info.Mode())
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, info.Mode()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		s := filepath.Join(src, entry.Name())
		d := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDir(s, d); err != nil {
				return err
			}
		} else {
			eInfo, err := entry.Info()
			if err != nil {
				return err
			}
			if err := copyFile(s, d, eInfo.Mode()); err != nil {
				return err
			}
		}
	}
	return nil
}

// Move moves a file or directory into destDir.
// Falls back to copy+remove when moving across volumes.
func Move(srcPath, destDir string) error {
	srcClean := filepath.Clean(srcPath)
	destClean := filepath.Clean(destDir)
	if filepath.Dir(srcClean) == destClean {
		return nil
	}
	info, err := os.Lstat(srcClean)
	if err != nil {
		return err
	}
	if info.IsDir() {
		rel, err := filepath.Rel(srcClean, destClean)
		if err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && rel != "")) {
			return fmt.Errorf("impossible de déplacer un dossier dans lui-même")
		}
	}

	target := UniqueDestPath(destClean, filepath.Base(srcClean))
	if err := os.Rename(srcClean, target); err == nil {
		return nil
	}
	// Cross-device fallback
	if info.IsDir() {
		if err := copyDir(srcClean, target); err != nil {
			return err
		}
	} else {
		if err := copyFile(srcClean, target, info.Mode()); err != nil {
			return err
		}
	}
	return os.RemoveAll(srcClean)
}

// Delete removes a file or directory recursively.
func Delete(path string) error {
	return os.RemoveAll(path)
}

// Rename renames a file or directory within its parent directory.
func Rename(oldPath, newName string) error {
	if newName == "" || strings.ContainsAny(newName, `/\`) {
		return fmt.Errorf("nom invalide")
	}
	newPath := filepath.Join(filepath.Dir(oldPath), newName)
	if oldPath == newPath {
		return nil
	}
	if _, err := os.Lstat(newPath); err == nil {
		return fmt.Errorf("« %s » existe déjà", newName)
	}
	return os.Rename(oldPath, newPath)
}

// Mkdir creates a new directory inside parentDir.
func Mkdir(parentDir, name string) error {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("nom de dossier invalide")
	}
	return os.Mkdir(filepath.Join(parentDir, name), 0o755)
}

// CreateFile creates an empty file inside parentDir.
func CreateFile(parentDir, name string) error {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("nom de fichier invalide")
	}
	target := filepath.Join(parentDir, name)
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("« %s » existe déjà", name)
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// OpenDefault opens a file or folder with the OS default handler.
func OpenDefault(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}

// ReadPreview reads up to maxBytes of a file for the preview pane.
// Returns (lines, isBinary, err).
func ReadPreview(path string, maxBytes int) ([]string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return nil, false, err
	}
	data := buf[:n]
	if bytes.IndexByte(data, 0) != -1 || !utf8.Valid(data) {
		return nil, true, nil
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	return strings.Split(text, "\n"), false, nil
}

// ReadTextFile reads a text file up to maxBytes for editing.
// Returns (normalized LF content, hadCRLF, err).
func ReadTextFile(path string, maxBytes int64) (string, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false, err
	}
	if info.IsDir() {
		return "", false, fmt.Errorf("impossible d'éditer un dossier")
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return "", false, fmt.Errorf("fichier trop volumineux (%s > %s)", FormatSize(info.Size()), FormatSize(maxBytes))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	if bytes.IndexByte(data, 0) != -1 || !utf8.Valid(data) {
		return "", false, fmt.Errorf("fichier binaire non éditable en texte")
	}
	raw := string(data)
	hadCRLF := strings.Contains(raw, "\r\n")
	if hadCRLF {
		raw = strings.ReplaceAll(raw, "\r\n", "\n")
	}
	return raw, hadCRLF, nil
}

// WriteTextFile writes content back to path, restoring CRLF line endings if useCRLF is true.
func WriteTextFile(path, content string, useCRLF bool) error {
	// Strip any stray NUL bytes so saved files are always valid text
	out := strings.ReplaceAll(content, "\x00", "")
	if useCRLF {
		out = strings.ReplaceAll(out, "\r\n", "\n")
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode()
	}
	return os.WriteFile(path, []byte(out), mode)
}
