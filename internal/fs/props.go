package fs

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ItemProperties holds detailed metadata for the Properties modal.
type ItemProperties struct {
	Name          string
	Path          string
	ParentDir     string
	TypeLabel     string
	IsDir         bool
	IsSymlink     bool
	SymlinkTarget string
	Size          int64
	FileCount     int
	DirCount      int
	ModTime       time.Time
	Mode          os.FileMode
	Attributes    string
	SHA256        string
	SHA512        string
	EXIF          string
	HasZoneID     bool
}

// GetProperties collects detailed metadata for a file or directory.
func GetProperties(targetPath string) (*ItemProperties, error) {
	clean := filepath.Clean(targetPath)
	linfo, err := os.Lstat(clean)
	if err != nil {
		return nil, err
	}

	props := &ItemProperties{
		Name:      linfo.Name(),
		Path:      clean,
		ParentDir: filepath.Dir(clean),
		IsDir:     linfo.IsDir(),
		IsSymlink: linfo.Mode()&os.ModeSymlink != 0,
		Size:      linfo.Size(),
		ModTime:   linfo.ModTime(),
		Mode:      linfo.Mode(),
	}

	if props.IsSymlink {
		if tgt, err := os.Readlink(clean); err == nil {
			props.SymlinkTarget = tgt
		}
		if sinfo, err := os.Stat(clean); err == nil && sinfo.IsDir() {
			props.IsDir = true
		}
	}

	if props.IsDir {
		props.TypeLabel = "Dossier de fichiers"
		var totalSize int64
		var files, dirs int
		_ = filepath.WalkDir(clean, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || p == clean {
				return nil
			}
			if d.IsDir() {
				dirs++
			} else {
				files++
				if info, err := d.Info(); err == nil {
					totalSize += info.Size()
				}
			}
			return nil
		})
		props.Size = totalSize
		props.FileCount = files
		props.DirCount = dirs
	} else {
		ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(clean), "."))
		if ext != "" {
			props.TypeLabel = fmt.Sprintf("Fichier %s", ext)
		} else {
			props.TypeLabel = "Fichier"
		}
		// Compute SHA-256 and SHA-512 for files up to 64 MiB
		if linfo.Size() <= 64*1024*1024 {
			if s256, s512, err := fileHashes(clean); err == nil {
				props.SHA256 = s256
				props.SHA512 = s512
			}
		}
		if HasZoneIdentifier(clean) {
			props.HasZoneID = true
		}
		if IsEXIFExt(filepath.Ext(clean)) {
			if ex, err := ExtractEXIF(clean); err == nil {
				props.EXIF = ex.Summary()
			}
		}
	}

	var attrs []string
	if isHiddenFile(linfo.Name(), clean) {
		attrs = append(attrs, "Caché")
	}
	if linfo.Mode().Perm()&0o200 == 0 {
		attrs = append(attrs, "Lecture seule")
	}
	if props.IsSymlink {
		attrs = append(attrs, "Lien symbolique")
	}
	if props.HasZoneID {
		attrs = append(attrs, "Bloqué (Zone.Identifier)")
	}
	if len(attrs) == 0 {
		props.Attributes = "Standard"
	} else {
		props.Attributes = strings.Join(attrs, ", ")
	}

	return props, nil
}

func fileHashes(path string) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	var h256 hash.Hash = sha256.New()
	var h512 hash.Hash = sha512.New()
	if _, err := io.Copy(io.MultiWriter(h256, h512), f); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(h256.Sum(nil)), hex.EncodeToString(h512.Sum(nil)), nil
}

// OpenWithApp describes an application entry in the "Ouvrir avec" submenu.
type OpenWithApp struct {
	Label   string
	Command string
}

// GetOpenWithApps returns common applications available on the system.
func GetOpenWithApps() []OpenWithApp {
	if runtime.GOOS == "windows" {
		candidates := []OpenWithApp{
			{Label: "Bloc-notes", Command: "notepad.exe"},
			{Label: "VS Code", Command: "code"},
			{Label: "PowerShell", Command: "pwsh"},
			{Label: "Explorateur Windows", Command: "explorer.exe"},
		}
		var out []OpenWithApp
		for _, c := range candidates {
			if _, err := exec.LookPath(c.Command); err == nil {
				out = append(out, c)
			}
		}
		return out
	}
	candidates := []OpenWithApp{
		{Label: "VS Code", Command: "code"},
		{Label: "Nano", Command: "nano"},
		{Label: "Vim", Command: "vim"},
	}
	var out []OpenWithApp
	for _, c := range candidates {
		if _, err := exec.LookPath(c.Command); err == nil {
			out = append(out, c)
		}
	}
	return out
}

// OpenWith launches targetPath with the specified command/executable.
func OpenWith(command, targetPath string) error {
	command = strings.TrimSpace(command)
	if command == "" {
		return fmt.Errorf("commande vide")
	}
	parts := strings.Fields(command)
	exe := parts[0]
	args := append(parts[1:], targetPath)
	return exec.Command(exe, args...).Start()
}

// OpenWithSystemDialog opens the native OS "Open With" dialog (Windows).
func OpenWithSystemDialog(targetPath string) error {
	if runtime.GOOS == "windows" {
		return exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", targetPath).Start()
	}
	return OpenDefault(targetPath)
}

// ChmodLocal updates file permissions on a local path.
func ChmodLocal(targetPath string, mode os.FileMode) error {
	return os.Chmod(filepath.Clean(targetPath), mode)
}
