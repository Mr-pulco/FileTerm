package fs

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CalcTotalSize computes total byte size across local paths for progress tracking.
func CalcTotalSize(paths []string) int64 {
	var total int64
	for _, p := range paths {
		if IsSFTPPath(p) {
			continue
		}
		_ = filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, infoErr := d.Info(); infoErr == nil {
				total += info.Size()
			}
			return nil
		})
	}
	return total
}

type progressReader struct {
	ctx     context.Context
	r       io.Reader
	onBytes func(int64)
}

func (pr *progressReader) Read(p []byte) (int, error) {
	if pr.ctx != nil && pr.ctx.Err() != nil {
		return 0, pr.ctx.Err()
	}
	n, err := pr.r.Read(p)
	if n > 0 && pr.onBytes != nil {
		pr.onBytes(int64(n))
	}
	return n, err
}

// CopyWithProgress copies a local file or directory into destDir, reporting byte deltas.
func CopyWithProgress(ctx context.Context, srcPath, destDir string, onBytes func(int64)) error {
	srcClean := filepath.Clean(srcPath)
	destClean := filepath.Clean(destDir)
	target := UniqueDestPath(destClean, filepath.Base(srcClean))

	info, err := os.Lstat(srcClean)
	if err != nil {
		return err
	}
	if info.IsDir() {
		rel, err := filepath.Rel(srcClean, destClean)
		if err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && rel != "")) {
			return fmt.Errorf("impossible de copier un dossier dans lui-même")
		}
		return copyDirProgress(ctx, srcClean, target, onBytes)
	}
	return copyFileProgress(ctx, srcClean, target, info.Mode(), onBytes)
}

func copyFileProgress(ctx context.Context, src, dst string, mode os.FileMode, onBytes func(int64)) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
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

	pr := &progressReader{ctx: ctx, r: in, onBytes: onBytes}
	if _, err := io.Copy(out, pr); err != nil {
		return err
	}
	return out.Sync()
}

func copyDirProgress(ctx context.Context, src, dst string, onBytes func(int64)) error {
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
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		s := filepath.Join(src, entry.Name())
		d := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDirProgress(ctx, s, d, onBytes); err != nil {
				return err
			}
		} else {
			eInfo, err := entry.Info()
			if err != nil {
				return err
			}
			if err := copyFileProgress(ctx, s, d, eInfo.Mode(), onBytes); err != nil {
				return err
			}
		}
	}
	return nil
}

// MoveWithProgress moves a local file or directory, reporting progress on cross-volume copies.
func MoveWithProgress(ctx context.Context, srcPath, destDir string, onBytes func(int64)) error {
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
		if onBytes != nil && !info.IsDir() {
			onBytes(info.Size())
		}
		return nil
	}
	if info.IsDir() {
		if err := copyDirProgress(ctx, srcClean, target, onBytes); err != nil {
			return err
		}
	} else {
		if err := copyFileProgress(ctx, srcClean, target, info.Mode(), onBytes); err != nil {
			return err
		}
	}
	return os.RemoveAll(srcClean)
}
