package fs

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const archiveScheme = "archive://"

// IsArchivePath returns true if p is a virtual archive:// path.
func IsArchivePath(p string) bool {
	return strings.HasPrefix(p, archiveScheme)
}

// ParseArchivePath parses "archive://<localArchivePath>::/<innerPath>" into (archPath, "/innerPath", true).
func ParseArchivePath(p string) (string, string, bool) {
	if !IsArchivePath(p) {
		return "", "", false
	}
	rest := strings.TrimPrefix(p, archiveScheme)
	idx := strings.Index(rest, "::")
	if idx == -1 {
		return filepath.FromSlash(rest), "/", true
	}
	archRaw := rest[:idx]
	innerRaw := rest[idx+2:]
	inner := path.Clean("/" + strings.TrimPrefix(innerRaw, "/"))
	return filepath.FromSlash(archRaw), inner, true
}

// FormatArchivePath builds "archive://<localArchivePath>::/<innerPath>".
func FormatArchivePath(archPath, innerPath string) string {
	cleanArch := filepath.ToSlash(filepath.Clean(archPath))
	cleanInner := path.Clean("/" + strings.TrimPrefix(innerPath, "/"))
	return archiveScheme + cleanArch + "::" + cleanInner
}

// IsBrowsableArchive returns true if filePath has a supported browsable/editable archive extension.
func IsBrowsableArchive(filePath string) bool {
	lower := strings.ToLower(filePath)
	return strings.HasSuffix(lower, ".zip") ||
		strings.HasSuffix(lower, ".tar.gz") ||
		strings.HasSuffix(lower, ".tgz") ||
		strings.HasSuffix(lower, ".tar")
}

type archiveRawEntry struct {
	rel     string
	isDir   bool
	size    int64
	modTime time.Time
}

func normalizeArchiveRel(name string) string {
	s := strings.ReplaceAll(name, "\\", "/")
	s = strings.TrimPrefix(s, "./")
	s = strings.Trim(s, "/")
	return path.Clean("/" + s)
}

func listAllArchiveEntries(archPath string) ([]archiveRawEntry, error) {
	lower := strings.ToLower(archPath)
	var out []archiveRawEntry

	switch {
	case strings.HasSuffix(lower, ".zip"):
		r, err := zip.OpenReader(archPath)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		for _, f := range r.File {
			isDir := f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/")
			rel := normalizeArchiveRel(f.Name)
			if rel == "/" {
				continue
			}
			out = append(out, archiveRawEntry{
				rel:     rel,
				isDir:   isDir,
				size:    int64(f.UncompressedSize64),
				modTime: f.Modified,
			})
		}
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar"):
		f, err := os.Open(archPath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		var tr *tar.Reader
		if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
			gr, err := gzip.NewReader(f)
			if err != nil {
				return nil, err
			}
			defer gr.Close()
			tr = tar.NewReader(gr)
		} else {
			tr = tar.NewReader(f)
		}
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			isDir := hdr.Typeflag == tar.TypeDir || strings.HasSuffix(hdr.Name, "/")
			rel := normalizeArchiveRel(hdr.Name)
			if rel == "/" {
				continue
			}
			out = append(out, archiveRawEntry{
				rel:     rel,
				isDir:   isDir,
				size:    hdr.Size,
				modTime: hdr.ModTime,
			})
		}
	default:
		return nil, fmt.Errorf("format d'archive non supporté pour la navigation")
	}
	return out, nil
}

// ReadArchiveDir lists immediate children of innerDir inside archPath.
func ReadArchiveDir(archPath, innerDir string, showHidden bool, sortBy SortField, sortAsc bool) ([]Entry, error) {
	raw, err := listAllArchiveEntries(archPath)
	if err != nil {
		return nil, err
	}
	targetDir := path.Clean("/" + strings.TrimPrefix(innerDir, "/"))
	prefix := targetDir
	if prefix != "/" {
		prefix += "/"
	}

	children := make(map[string]Entry)
	for _, r := range raw {
		if !strings.HasPrefix(r.rel, prefix) {
			continue
		}
		rest := strings.TrimPrefix(r.rel, prefix)
		if rest == "" {
			continue
		}
		slashIdx := strings.IndexByte(rest, '/')
		var childName string
		var childIsDir bool
		var childSize int64
		var childMod time.Time
		if slashIdx == -1 {
			childName = rest
			childIsDir = r.isDir
			childSize = r.size
			childMod = r.modTime
		} else {
			childName = rest[:slashIdx]
			childIsDir = true
			childMod = r.modTime
		}
		if childName == "" || childName == "." || childName == ".." {
			continue
		}
		if !showHidden && strings.HasPrefix(childName, ".") {
			continue
		}
		childRel := prefix + childName
		ext := ""
		if !childIsDir {
			ext = strings.ToLower(path.Ext(childName))
		}
		existing, exists := children[childName]
		if !exists || (!existing.IsDir && childIsDir) {
			children[childName] = Entry{
				Name:    childName,
				Path:    FormatArchivePath(archPath, childRel),
				IsDir:   childIsDir,
				Size:    childSize,
				ModTime: childMod,
				Ext:     ext,
			}
		}
	}

	entries := make([]Entry, 0, len(children))
	for _, e := range children {
		entries = append(entries, e)
	}
	sortEntries(entries, sortBy, sortAsc)
	return entries, nil
}

// ReadArchiveFile reads up to maxBytes of a file inside archPath.
func ReadArchiveFile(archPath, innerPath string, maxBytes int64) ([]byte, error) {
	target := normalizeArchiveRel(innerPath)
	lower := strings.ToLower(archPath)

	switch {
	case strings.HasSuffix(lower, ".zip"):
		r, err := zip.OpenReader(archPath)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		for _, f := range r.File {
			if normalizeArchiveRel(f.Name) == target && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				if maxBytes > 0 {
					return io.ReadAll(io.LimitReader(rc, maxBytes))
				}
				return io.ReadAll(rc)
			}
		}
		return nil, os.ErrNotExist

	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar"):
		f, err := os.Open(archPath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		var tr *tar.Reader
		if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
			gr, err := gzip.NewReader(f)
			if err != nil {
				return nil, err
			}
			defer gr.Close()
			tr = tar.NewReader(gr)
		} else {
			tr = tar.NewReader(f)
		}
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if normalizeArchiveRel(hdr.Name) == target && hdr.Typeflag == tar.TypeReg {
				if maxBytes > 0 {
					return io.ReadAll(io.LimitReader(tr, maxBytes))
				}
				return io.ReadAll(tr)
			}
		}
		return nil, os.ErrNotExist
	}
	return nil, fmt.Errorf("format d'archive non supporté")
}

// ExtractArchiveEntry extracts a single file or directory from archPath into localDestDir.
func ExtractArchiveEntry(archPath, innerPath, localDestDir string) error {
	target := normalizeArchiveRel(innerPath)
	baseName := path.Base(target)
	if baseName == "/" || baseName == "." {
		baseName = "extracted"
	}
	lower := strings.ToLower(archPath)

	matchRel := func(entryRel string) (string, bool) {
		if entryRel == target {
			return baseName, true
		}
		if strings.HasPrefix(entryRel, target+"/") {
			sub := strings.TrimPrefix(entryRel, target+"/")
			return path.Join(baseName, sub), true
		}
		return "", false
	}

	switch {
	case strings.HasSuffix(lower, ".zip"):
		r, err := zip.OpenReader(archPath)
		if err != nil {
			return err
		}
		defer r.Close()
		for _, f := range r.File {
			rel := normalizeArchiveRel(f.Name)
			outRel, ok := matchRel(rel)
			if !ok {
				continue
			}
			dst, err := safeJoin(localDestDir, outRel)
			if err != nil {
				return err
			}
			if f.FileInfo().IsDir() {
				if err := os.MkdirAll(dst, 0o755); err != nil {
					return err
				}
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
			if err != nil {
				rc.Close()
				return err
			}
			_, copyErr := io.Copy(out, rc)
			rc.Close()
			out.Close()
			if copyErr != nil {
				return copyErr
			}
		}
		return nil

	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar"):
		f, err := os.Open(archPath)
		if err != nil {
			return err
		}
		defer f.Close()
		var tr *tar.Reader
		if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
			gr, err := gzip.NewReader(f)
			if err != nil {
				return err
			}
			defer gr.Close()
			tr = tar.NewReader(gr)
		} else {
			tr = tar.NewReader(f)
		}
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			rel := normalizeArchiveRel(hdr.Name)
			outRel, ok := matchRel(rel)
			if !ok {
				continue
			}
			dst, err := safeJoin(localDestDir, outRel)
			if err != nil {
				return err
			}
			if hdr.Typeflag == tar.TypeDir {
				if err := os.MkdirAll(dst, 0o755); err != nil {
					return err
				}
				continue
			}
			if hdr.Typeflag == tar.TypeReg {
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					return err
				}
				out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode))
				if err != nil {
					return err
				}
				_, copyErr := io.Copy(out, tr)
				out.Close()
				if copyErr != nil {
					return copyErr
				}
			}
		}
		return nil
	}
	return fmt.Errorf("format d'archive non supporté")
}

type archiveAddItem struct {
	rel     string // without leading slash, trailing slash if dir
	isDir   bool
	mode    os.FileMode
	modTime time.Time
	data    []byte
	srcPath string // if non-empty, read from disk
}

func rewriteArchive(archPath string, mapOld func(rel string, isDir bool) (newRel string, keep bool), additions []archiveAddItem) error {
	lower := strings.ToLower(archPath)
	dir := filepath.Dir(archPath)
	tmpFile, err := os.CreateTemp(dir, ".fileterm-arch-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		tmpFile.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	addSet := make(map[string]bool, len(additions))
	for _, a := range additions {
		addSet[strings.TrimSuffix(a.rel, "/")] = true
	}

	switch {
	case strings.HasSuffix(lower, ".zip"):
		r, err := zip.OpenReader(archPath)
		if err != nil {
			return err
		}
		zw := zip.NewWriter(tmpFile)
		for _, f := range r.File {
			isDir := f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/")
			rel := normalizeArchiveRel(f.Name)
			newRel, keep := mapOld(rel, isDir)
			if !keep {
				continue
			}
			trimmed := strings.TrimPrefix(newRel, "/")
			if addSet[strings.TrimSuffix(trimmed, "/")] {
				continue
			}
			if isDir && !strings.HasSuffix(trimmed, "/") {
				trimmed += "/"
			}
			if newRel == rel {
				hdr := f.FileHeader
				hdr.Name = trimmed
				w, err := zw.CreateRaw(&hdr)
				if err == nil {
					rc, err := f.OpenRaw()
					if err == nil {
						_, copyErr := io.Copy(w, rc)
						if copyErr != nil {
							zw.Close()
							r.Close()
							return copyErr
						}
						continue
					}
				}
			}
			hdr := f.FileHeader
			hdr.Name = trimmed
			w, err := zw.CreateHeader(&hdr)
			if err != nil {
				zw.Close()
				r.Close()
				return err
			}
			if !isDir {
				rc, err := f.Open()
				if err != nil {
					zw.Close()
					r.Close()
					return err
				}
				_, copyErr := io.Copy(w, rc)
				rc.Close()
				if copyErr != nil {
					zw.Close()
					r.Close()
					return copyErr
				}
			}
		}
		r.Close()

		for _, a := range additions {
			name := strings.TrimPrefix(a.rel, "/")
			if a.isDir && !strings.HasSuffix(name, "/") {
				name += "/"
			}
			hdr := &zip.FileHeader{
				Name:     name,
				Method:   zip.Deflate,
				Modified: a.modTime,
			}
			hdr.SetMode(a.mode)
			w, err := zw.CreateHeader(hdr)
			if err != nil {
				zw.Close()
				return err
			}
			if !a.isDir {
				if a.srcPath != "" {
					in, err := os.Open(a.srcPath)
					if err != nil {
						zw.Close()
						return err
					}
					_, copyErr := io.Copy(w, in)
					in.Close()
					if copyErr != nil {
						zw.Close()
						return copyErr
					}
				} else if len(a.data) > 0 {
					if _, err := w.Write(a.data); err != nil {
						zw.Close()
						return err
					}
				}
			}
		}
		if err := zw.Close(); err != nil {
			return err
		}

	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar"):
		useGzip := strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz")
		f, err := os.Open(archPath)
		if err != nil {
			return err
		}
		var tr *tar.Reader
		var gr *gzip.Reader
		if useGzip {
			gr, err = gzip.NewReader(f)
			if err != nil {
				f.Close()
				return err
			}
			tr = tar.NewReader(gr)
		} else {
			tr = tar.NewReader(f)
		}

		var gw *gzip.Writer
		var tw *tar.Writer
		if useGzip {
			gw = gzip.NewWriter(tmpFile)
			tw = tar.NewWriter(gw)
		} else {
			tw = tar.NewWriter(tmpFile)
		}

		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				tw.Close()
				if gw != nil {
					gw.Close()
				}
				if gr != nil {
					gr.Close()
				}
				f.Close()
				return err
			}
			isDir := hdr.Typeflag == tar.TypeDir || strings.HasSuffix(hdr.Name, "/")
			rel := normalizeArchiveRel(hdr.Name)
			newRel, keep := mapOld(rel, isDir)
			if !keep {
				continue
			}
			trimmed := strings.TrimPrefix(newRel, "/")
			if addSet[strings.TrimSuffix(trimmed, "/")] {
				continue
			}
			if isDir && !strings.HasSuffix(trimmed, "/") {
				trimmed += "/"
			}
			nh := *hdr
			nh.Name = trimmed
			if err := tw.WriteHeader(&nh); err != nil {
				tw.Close()
				if gw != nil {
					gw.Close()
				}
				if gr != nil {
					gr.Close()
				}
				f.Close()
				return err
			}
			if hdr.Typeflag == tar.TypeReg {
				if _, err := io.Copy(tw, tr); err != nil {
					tw.Close()
					if gw != nil {
						gw.Close()
					}
					if gr != nil {
						gr.Close()
					}
					f.Close()
					return err
				}
			}
		}
		if gr != nil {
			gr.Close()
		}
		f.Close()

		for _, a := range additions {
			name := strings.TrimPrefix(a.rel, "/")
			if a.isDir && !strings.HasSuffix(name, "/") {
				name += "/"
			}
			var size int64
			if !a.isDir {
				if a.srcPath != "" {
					if info, err := os.Stat(a.srcPath); err == nil {
						size = info.Size()
					}
				} else {
					size = int64(len(a.data))
				}
			}
			tf := byte(tar.TypeReg)
			if a.isDir {
				tf = tar.TypeDir
			}
			hdr := &tar.Header{
				Name:     name,
				Mode:     int64(a.mode.Perm()),
				Size:     size,
				ModTime:  a.modTime,
				Typeflag: tf,
			}
			if err := tw.WriteHeader(hdr); err != nil {
				tw.Close()
				if gw != nil {
					gw.Close()
				}
				return err
			}
			if !a.isDir {
				if a.srcPath != "" {
					in, err := os.Open(a.srcPath)
					if err != nil {
						tw.Close()
						if gw != nil {
							gw.Close()
						}
						return err
					}
					_, copyErr := io.Copy(tw, in)
					in.Close()
					if copyErr != nil {
						tw.Close()
						if gw != nil {
							gw.Close()
						}
						return copyErr
					}
				} else if len(a.data) > 0 {
					if _, err := io.Copy(tw, bytes.NewReader(a.data)); err != nil {
						tw.Close()
						if gw != nil {
							gw.Close()
						}
						return err
					}
				}
			}
		}
		if err := tw.Close(); err != nil {
			if gw != nil {
				gw.Close()
			}
			return err
		}
		if gw != nil {
			if err := gw.Close(); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("modification non supportée pour ce format d'archive")
	}

	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, archPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ArchiveDelete removes one or more inner paths (files or directories) from archPath.
func ArchiveDelete(archPath string, innerPaths []string) error {
	targets := make([]string, 0, len(innerPaths))
	for _, p := range innerPaths {
		t := normalizeArchiveRel(p)
		if t != "/" {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	return rewriteArchive(archPath, func(rel string, isDir bool) (string, bool) {
		for _, t := range targets {
			if rel == t || strings.HasPrefix(rel, t+"/") {
				return "", false
			}
		}
		return rel, true
	}, nil)
}

// ArchiveRename renames an inner file or directory inside archPath.
func ArchiveRename(archPath, innerPath, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" || strings.ContainsAny(newName, `/\`) {
		return fmt.Errorf("nom invalide")
	}
	oldRel := normalizeArchiveRel(innerPath)
	if oldRel == "/" {
		return fmt.Errorf("impossible de renommer la racine de l'archive")
	}
	newRelBase := path.Join(path.Dir(oldRel), newName)
	return rewriteArchive(archPath, func(rel string, isDir bool) (string, bool) {
		if rel == oldRel {
			return newRelBase, true
		}
		if strings.HasPrefix(rel, oldRel+"/") {
			return newRelBase + strings.TrimPrefix(rel, oldRel), true
		}
		return rel, true
	}, nil)
}

// ArchiveMkdir creates an empty directory entry inside archPath.
func ArchiveMkdir(archPath, parentInner, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("nom de dossier invalide")
	}
	parent := normalizeArchiveRel(parentInner)
	target := strings.TrimPrefix(path.Join(parent, name), "/")
	return rewriteArchive(archPath, func(rel string, isDir bool) (string, bool) {
		return rel, true
	}, []archiveAddItem{{
		rel:     target,
		isDir:   true,
		mode:    0o755,
		modTime: time.Now(),
	}})
}

// ArchiveWriteFile creates or replaces a file's contents inside archPath.
func ArchiveWriteFile(archPath, innerPath string, data []byte) error {
	target := strings.TrimPrefix(normalizeArchiveRel(innerPath), "/")
	if target == "" {
		return fmt.Errorf("chemin invalide")
	}
	return rewriteArchive(archPath, func(rel string, isDir bool) (string, bool) {
		return rel, true
	}, []archiveAddItem{{
		rel:     target,
		isDir:   false,
		mode:    0o644,
		modTime: time.Now(),
		data:    data,
	}})
}

// ArchiveAdd adds local files or directories into destInnerDir inside archPath.
func ArchiveAdd(archPath, destInnerDir string, localPaths []string) error {
	destInner := normalizeArchiveRel(destInnerDir)
	var items []archiveAddItem
	for _, src := range localPaths {
		srcClean := filepath.Clean(src)
		baseDir := filepath.Dir(srcClean)
		err := filepath.Walk(srcClean, func(p string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(baseDir, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			if relSlash == "." {
				return nil
			}
			innerTarget := strings.TrimPrefix(path.Join(destInner, relSlash), "/")
			items = append(items, archiveAddItem{
				rel:     innerTarget,
				isDir:   info.IsDir(),
				mode:    info.Mode(),
				modTime: info.ModTime(),
				srcPath: p,
			})
			return nil
		})
		if err != nil {
			return err
		}
	}
	if len(items) == 0 {
		return nil
	}
	return rewriteArchive(archPath, func(rel string, isDir bool) (string, bool) {
		return rel, true
	}, items)
}
