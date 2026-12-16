package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// RecycleBinPath is the virtual path representing the Windows Recycle Bin.
const RecycleBinPath = "shell:RecycleBinFolder"

// SortField defines how directory entries are sorted.
type SortField int

const (
	SortByName SortField = iota
	SortBySize
	SortByModTime
	SortByExt
)

func (s SortField) String() string {
	switch s {
	case SortByName:
		return "Nom"
	case SortBySize:
		return "Taille"
	case SortByModTime:
		return "Date"
	case SortByExt:
		return "Type"
	default:
		return "Nom"
	}
}

// Entry represents a single file or directory in a listing.
type Entry struct {
	Name      string
	Path      string
	IsDir     bool
	IsSymlink bool
	IsHidden  bool
	IsVirtual bool
	Size      int64
	ModTime   time.Time
	Mode      os.FileMode
	Ext       string
}

// ReadDir reads a directory and returns sorted entries.
// Directories are always grouped before files.
func ReadDir(dirPath string, showHidden bool, sortBy SortField, sortAsc bool) ([]Entry, error) {
	if dirPath == RecycleBinPath {
		return ReadRecycleBin()
	}

	dirEntries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		fullPath := filepath.Join(dirPath, name)
		hidden := isHiddenFile(name, fullPath)
		if !showHidden && hidden {
			continue
		}

		info, infoErr := de.Info()
		var size int64
		var modTime time.Time
		var mode os.FileMode
		isDir := de.IsDir()
		isSymlink := de.Type()&os.ModeSymlink != 0

		if infoErr == nil {
			size = info.Size()
			modTime = info.ModTime()
			mode = info.Mode()
			if isSymlink {
				if targetInfo, statErr := os.Stat(fullPath); statErr == nil && targetInfo.IsDir() {
					isDir = true
				}
			}
		}

		ext := ""
		if !isDir {
			ext = strings.ToLower(filepath.Ext(name))
		}

		entries = append(entries, Entry{
			Name:      name,
			Path:      fullPath,
			IsDir:     isDir,
			IsSymlink: isSymlink,
			IsHidden:  hidden,
			Size:      size,
			ModTime:   modTime,
			Mode:      mode,
			Ext:       ext,
		})
	}

	sortEntries(entries, sortBy, sortAsc)

	// Inject virtual Recycle Bin on Windows Desktop
	if runtime.GOOS == "windows" {
		if home, err := os.UserHomeDir(); err == nil {
			desktop := filepath.Clean(filepath.Join(home, "Desktop"))
			if filepath.Clean(dirPath) == desktop {
				rb := Entry{
					Name:      "Corbeille",
					Path:      RecycleBinPath,
					IsDir:     true,
					IsVirtual: true,
				}
				entries = append([]Entry{rb}, entries...)
			}
		}
	}

	return entries, nil
}

func sortEntries(entries []Entry, sortBy SortField, sortAsc bool) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		var less bool
		switch sortBy {
		case SortBySize:
			if entries[i].Size != entries[j].Size {
				less = entries[i].Size < entries[j].Size
			} else {
				less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
			}
		case SortByModTime:
			if !entries[i].ModTime.Equal(entries[j].ModTime) {
				less = entries[i].ModTime.Before(entries[j].ModTime)
			} else {
				less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
			}
		case SortByExt:
			if entries[i].Ext != entries[j].Ext {
				less = entries[i].Ext < entries[j].Ext
			} else {
				less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
			}
		default:
			less = strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
		}
		if !sortAsc {
			return !less
		}
		return less
	})
}

// FormatSize formats byte counts into human-readable strings.
func FormatSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// Icon returns a strictly 1-cell-wide Unicode icon for the entry so columns always align.
func (e Entry) Icon() string {
	if e.Path == RecycleBinPath {
		return "♲"
	}
	if e.IsDir {
		if e.IsSymlink {
			return "↪"
		}
		return "▸"
	}
	if e.IsSymlink {
		return "↪"
	}
	switch e.Ext {
	case ".go", ".py", ".js", ".ts", ".rs", ".c", ".cpp", ".h", ".java", ".cs", ".ps1", ".sh":
		return "◆"
	case ".json", ".yaml", ".yml", ".toml", ".xml", ".ini", ".conf", ".env":
		return "❖"
	case ".md", ".txt", ".log", ".pdf", ".doc", ".docx":
		return "≡"
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico", ".raw", ".cr2", ".cr3":
		return "◈"
	case ".mp3", ".wav", ".flac", ".ogg", ".aac":
		return "♪"
	case ".mp4", ".mkv", ".avi", ".mov", ".webm":
		return "▶"
	case ".zip", ".tar", ".gz", ".7z", ".rar", ".xz":
		return "▣"
	case ".exe", ".msi", ".bat", ".cmd":
		return "✦"
	default:
		return "•"
	}
}
