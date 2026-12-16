package fs

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// SyncKind classifies a file difference in a sync plan.
type SyncKind int

const (
	SyncAdd SyncKind = iota
	SyncUpdate
	SyncSame
)

func (k SyncKind) Symbol() string {
	switch k {
	case SyncAdd:
		return "+"
	case SyncUpdate:
		return "↑"
	default:
		return "="
	}
}

// SyncPlanItem describes one file action in a differential sync.
type SyncPlanItem struct {
	RelPath  string
	SrcPath  string
	DestDir  string
	Size     int64
	Kind     SyncKind
	Selected bool
}

func listSyncDir(dir string, sftpMgr *SFTPManager) (map[string]Entry, error) {
	m := make(map[string]Entry)
	var entries []Entry
	var err error
	if prof, rPath, ok := ParseSFTPPath(dir); ok {
		if sftpMgr == nil {
			return nil, fmt.Errorf("SFTP non initialisé")
		}
		entries, err = sftpMgr.ReadDir(prof, rPath, false, SortByName, true)
	} else {
		entries, err = ReadDir(dir, false, SortByName, true)
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsVirtual {
			continue
		}
		m[e.Name] = e
	}
	return m, nil
}

func joinSyncPath(dir, name string) string {
	if prof, rPath, ok := ParseSFTPPath(dir); ok {
		return FormatSFTPPath(prof, path.Join(rPath, name))
	}
	return filepath.Join(dir, name)
}

// ComputeSyncPlan compares srcDir against dstDir (local or SFTP) recursively (up to maxItems)
// and returns items to add or update in dstDir.
func ComputeSyncPlan(srcDir, dstDir string, sftpMgr *SFTPManager, maxDepth int) ([]SyncPlanItem, error) {
	if srcDir == dstDir {
		return nil, fmt.Errorf("source et destination identiques")
	}
	if IsArchivePath(srcDir) || IsArchivePath(dstDir) || srcDir == RecycleBinPath || dstDir == RecycleBinPath {
		return nil, fmt.Errorf("synchronisation non supportée sur ce type de dossier")
	}
	if IsSFTPPath(srcDir) && IsSFTPPath(dstDir) {
		return nil, fmt.Errorf("synchronisation SFTP↔SFTP directe non supportée")
	}
	if maxDepth <= 0 {
		maxDepth = 4
	}
	var items []SyncPlanItem
	var walk func(sDir, dDir, relPref string, depth int) error
	walk = func(sDir, dDir, relPref string, depth int) error {
		if len(items) >= 400 {
			return nil
		}
		srcMap, err := listSyncDir(sDir, sftpMgr)
		if err != nil {
			return err
		}
		dstMap, dstErr := listSyncDir(dDir, sftpMgr)
		if dstErr != nil {
			dstMap = make(map[string]Entry)
		}
		for name, se := range srcMap {
			if len(items) >= 400 {
				break
			}
			rel := name
			if relPref != "" {
				rel = relPref + "/" + name
			}
			de, exists := dstMap[name]
			if se.IsDir {
				if depth < maxDepth {
					subDst := joinSyncPath(dDir, name)
					if err := walk(se.Path, subDst, rel, depth+1); err != nil {
						return err
					}
				}
				continue
			}
			if !exists {
				items = append(items, SyncPlanItem{
					RelPath:  rel,
					SrcPath:  se.Path,
					DestDir:  dDir,
					Size:     se.Size,
					Kind:     SyncAdd,
					Selected: true,
				})
			} else if se.Size != de.Size || se.ModTime.After(de.ModTime.Add(2*time.Second)) {
				items = append(items, SyncPlanItem{
					RelPath:  rel,
					SrcPath:  se.Path,
					DestDir:  dDir,
					Size:     se.Size,
					Kind:     SyncUpdate,
					Selected: true,
				})
			}
		}
		return nil
	}
	if err := walk(srcDir, dstDir, "", 0); err != nil {
		return nil, err
	}
	return items, nil
}

// ExecuteSyncPlan performs all selected add/update operations.
func ExecuteSyncPlan(items []SyncPlanItem, sftpMgr *SFTPManager) (int, error) {
	var count int
	var lastErr error
	for _, it := range items {
		if !it.Selected || it.Kind == SyncSame {
			continue
		}
		var err error
		srcProf, srcRemote, srcIsSFTP := ParseSFTPPath(it.SrcPath)
		dstProf, dstRemote, dstIsSFTP := ParseSFTPPath(it.DestDir)
		switch {
		case !srcIsSFTP && dstIsSFTP:
			if err = ensureRemoteDir(sftpMgr, dstProf, dstRemote); err == nil {
				err = sftpMgr.Upload(it.SrcPath, dstProf, dstRemote)
			}
		case srcIsSFTP && !dstIsSFTP:
			if err = os.MkdirAll(it.DestDir, 0o755); err == nil {
				// Replace existing file on update
				target := filepath.Join(it.DestDir, path.Base(srcRemote))
				_ = os.Remove(target)
				err = sftpMgr.Download(srcProf, srcRemote, it.DestDir)
			}
		case !srcIsSFTP && !dstIsSFTP:
			if err = os.MkdirAll(it.DestDir, 0o755); err == nil {
				target := filepath.Join(it.DestDir, filepath.Base(it.SrcPath))
				_ = os.Remove(target)
				err = Copy(it.SrcPath, it.DestDir)
			}
		}
		if err != nil {
			lastErr = err
		} else {
			count++
		}
	}
	return count, lastErr
}

func ensureRemoteDir(m *SFTPManager, prof, remoteDir string) error {
	if m == nil {
		return fmt.Errorf("SFTP non initialisé")
	}
	cli, err := m.client(prof)
	if err != nil {
		return err
	}
	clean := path.Clean("/" + strings.TrimPrefix(remoteDir, "/"))
	return cli.MkdirAll(clean)
}
