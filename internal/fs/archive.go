package fs

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ArchiveFormat identifies the target compression format.
type ArchiveFormat string

const (
	FormatZip   ArchiveFormat = "zip"
	FormatTar   ArchiveFormat = "tar"
	FormatTarGz ArchiveFormat = "tar.gz"
	Format7z    ArchiveFormat = "7z"
)

// DefaultArchiveName derives a non-colliding archive filename in destDir.
func DefaultArchiveName(paths []string, destDir string, format ArchiveFormat) string {
	base := "archive"
	if len(paths) == 1 {
		b := filepath.Base(paths[0])
		ext := filepath.Ext(b)
		if ext != "" && !isDirPath(paths[0]) {
			b = strings.TrimSuffix(b, ext)
		}
		if b != "" {
			base = b
		}
	} else if len(paths) > 1 {
		parent := filepath.Base(filepath.Dir(paths[0]))
		if parent != "" && parent != "." && parent != string(filepath.Separator) {
			base = parent
		}
	}
	ext := "." + string(format)
	candidate := UniqueDestPath(destDir, base+ext)
	return filepath.Base(candidate)
}

func isDirPath(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// Compress compresses one or more paths into destArchivePath using the given format.
func Compress(paths []string, destArchivePath string, format ArchiveFormat) error {
	if len(paths) == 0 {
		return fmt.Errorf("aucun élément à compresser")
	}
	switch format {
	case FormatZip:
		return compressZip(paths, destArchivePath)
	case FormatTar:
		return compressTar(paths, destArchivePath, false)
	case FormatTarGz:
		return compressTar(paths, destArchivePath, true)
	case Format7z:
		return compress7z(paths, destArchivePath)
	default:
		return fmt.Errorf("format non supporté: %s", format)
	}
}

func compressZip(paths []string, destPath string) error {
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()

	zw := zip.NewWriter(out)
	defer zw.Close()

	for _, src := range paths {
		srcClean := filepath.Clean(src)
		baseDir := filepath.Dir(srcClean)
		err := filepath.Walk(srcClean, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(baseDir, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if info.IsDir() {
				if rel != "." {
					_, err := zw.Create(rel + "/")
					return err
				}
				return nil
			}
			hdr, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			hdr.Name = rel
			hdr.Method = zip.Deflate
			w, err := zw.CreateHeader(hdr)
			if err != nil {
				return err
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(w, f)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func compressTar(paths []string, destPath string, useGzip bool) error {
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()

	var tw *tar.Writer
	if useGzip {
		gw := gzip.NewWriter(out)
		defer gw.Close()
		tw = tar.NewWriter(gw)
	} else {
		tw = tar.NewWriter(out)
	}
	defer tw.Close()

	for _, src := range paths {
		srcClean := filepath.Clean(src)
		baseDir := filepath.Dir(srcClean)
		err := filepath.Walk(srcClean, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(baseDir, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			hdr, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			hdr.Name = rel
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(tw, f)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func compress7z(paths []string, destPath string) error {
	sevenZip, err := exec.LookPath("7z")
	if err != nil {
		// Check standard Windows install path
		stdPath := `C:\Program Files\7-Zip\7z.exe`
		if _, statErr := os.Stat(stdPath); statErr == nil {
			sevenZip = stdPath
		} else {
			return fmt.Errorf("7z introuvable (installez 7-Zip ou utilisez ZIP/TAR)")
		}
	}
	args := append([]string{"a", "-t7z", destPath}, paths...)
	cmd := exec.Command(sevenZip, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("7z erreur: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// IsArchiveExt returns true if the extension is a supported archive format.
func IsArchiveExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".zip", ".tar", ".tgz", ".gz", ".7z":
		return true
	default:
		return false
	}
}

// ListArchive returns a preview list of entries inside an archive without extracting it.
func ListArchive(archivePath string, maxItems int) ([]string, error) {
	if maxItems <= 0 {
		maxItems = 100
	}
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		r, err := zip.OpenReader(archivePath)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var out []string
		for i, f := range r.File {
			if i >= maxItems {
				out = append(out, fmt.Sprintf("… (+%d autres)", len(r.File)-maxItems))
				break
			}
			out = append(out, fmt.Sprintf("%s (%s)", f.Name, FormatSize(int64(f.UncompressedSize64))))
		}
		return out, nil

	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar"):
		f, err := os.Open(archivePath)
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
		var out []string
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return out, err
			}
			out = append(out, fmt.Sprintf("%s (%s)", hdr.Name, FormatSize(hdr.Size)))
			if len(out) >= maxItems {
				out = append(out, "…")
				break
			}
		}
		return out, nil

	default:
		return nil, fmt.Errorf("aperçu non supporté pour ce format")
	}
}

// ExtractArchive extracts .zip, .tar, .tar.gz/.tgz, or .7z into destDir.
func ExtractArchive(archivePath, destDir string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return extractZip(archivePath, destDir)
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return extractTar(archivePath, destDir, true)
	case strings.HasSuffix(lower, ".tar"):
		return extractTar(archivePath, destDir, false)
	case strings.HasSuffix(lower, ".7z"):
		sevenZip, err := exec.LookPath("7z")
		if err != nil {
			stdPath := `C:\Program Files\7-Zip\7z.exe`
			if _, statErr := os.Stat(stdPath); statErr == nil {
				sevenZip = stdPath
			} else {
				return fmt.Errorf("7z introuvable")
			}
		}
		cmd := exec.Command(sevenZip, "x", "-y", "-o"+destDir, archivePath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("7z erreur: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	default:
		return fmt.Errorf("format d'archive non supporté")
	}
}

func safeJoin(destDir, rel string) (string, error) {
	cleanDest := filepath.Clean(destDir)
	target := filepath.Join(cleanDest, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, cleanDest+string(filepath.Separator)) && target != cleanDest {
		return "", fmt.Errorf("chemin d'archive non sécurisé: %s", rel)
	}
	return target, nil
}

func extractZip(archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		target, err := safeJoin(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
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
}

func extractTar(archivePath, destDir string, useGzip bool) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	var tr *tar.Reader
	if useGzip {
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
		target, err := safeJoin(destDir, hdr.Name)
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if hdr.Typeflag == tar.TypeReg {
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode))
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
