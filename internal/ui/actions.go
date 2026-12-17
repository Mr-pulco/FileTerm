package ui

import (
	"context"
	"fileterm/internal/fs"
	"fmt"
	"os"
	"os/exec"
	stdpath "path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

type searchResultMsg struct {
	Seq     int
	Results []fs.SearchResult
	Elapsed time.Duration
	Err     error
}

type runFinishedMsg struct {
	Name string
	Err  error
}

type diskUsageMsg struct {
	Seq   int
	Items []fs.DiskUsageItem
	Total int64
	Err   error
}

type shellOutputMsg struct {
	Lines []string
	Err   string
}

type psCmdCacheMsg struct {
	Cmds []string
}

type editorTabExpandMsg struct {
	Prefix  string
	Matches []string
}

type psTabExpandMsg struct {
	Input   string
	Matches []string
}

type sftpConnectMsg struct {
	Profile fs.SFTPProfile
	Err     error
}

type sftpDirMsg struct {
	PaneIdx int
	Path    string
	Entries []fs.Entry
	Err     error
}

type transferTickMsg struct {
	Done int64
}

type gitStatusMsg struct {
	PaneIdx int
	Path    string
	Branch  string
	Status  map[string]string
}

func (m *Model) fetchGitStatusCmd(paneIdx int) tea.Cmd {
	if paneIdx < 0 || paneIdx > 1 || m.Panes[paneIdx] == nil {
		return nil
	}
	dir := m.Panes[paneIdx].Path
	if dir == "" || dir == fs.RecycleBinPath || fs.IsSFTPPath(dir) || fs.IsArchivePath(dir) {
		return nil
	}
	return func() tea.Msg {
		branch, status := fs.GetGitStatus(dir)
		return gitStatusMsg{PaneIdx: paneIdx, Path: dir, Branch: branch, Status: status}
	}
}

func (m *Model) fetchAllGitStatusCmd() tea.Cmd {
	c0 := m.fetchGitStatusCmd(0)
	if !m.Split {
		return c0
	}
	c1 := m.fetchGitStatusCmd(1)
	if c0 == nil {
		return c1
	}
	if c1 == nil {
		return c0
	}
	return tea.Batch(c0, c1)
}

type transferDoneMsg struct {
	Label     string
	Count     int
	Err       error
	ClearClip bool
	Undo      *UndoEntry
}

func (m *Model) pushUndo(entry UndoEntry) {
	m.UndoStack = append(m.UndoStack, entry)
	if len(m.UndoStack) > 50 {
		m.UndoStack = m.UndoStack[len(m.UndoStack)-50:]
	}
}

func (m *Model) undoLastFileOp() tea.Cmd {
	if len(m.UndoStack) == 0 {
		m.setStatus("Rien à annuler", true)
		return nil
	}
	entry := m.UndoStack[len(m.UndoStack)-1]
	m.UndoStack = m.UndoStack[:len(m.UndoStack)-1]

	var lastErr error
	var okCount int
	switch entry.Kind {
	case UndoRename:
		for i := len(entry.Pairs) - 1; i >= 0; i-- {
			pair := entry.Pairs[i]
			var err error
			if prof, rNew, ok := fs.ParseSFTPPath(pair.NewPath); ok {
				err = m.SFTP.Rename(prof, rNew, stdpath.Base(pair.OldPath))
			} else if archPath, innerNew, ok := fs.ParseArchivePath(pair.NewPath); ok {
				err = fs.ArchiveRename(archPath, innerNew, stdpath.Base(pair.OldPath))
			} else {
				err = fs.Rename(pair.NewPath, filepath.Base(pair.OldPath))
			}
			if err != nil {
				lastErr = err
			} else {
				okCount++
			}
		}
	case UndoMove:
		for i := len(entry.Pairs) - 1; i >= 0; i-- {
			pair := entry.Pairs[i]
			srcDir := filepath.Dir(pair.OldPath)
			err := fs.Move(pair.NewPath, srcDir)
			if err == nil && filepath.Base(pair.NewPath) != filepath.Base(pair.OldPath) {
				movedPath := filepath.Join(srcDir, filepath.Base(pair.NewPath))
				_ = fs.Rename(movedPath, filepath.Base(pair.OldPath))
			}
			if err != nil {
				lastErr = err
			} else {
				okCount++
			}
		}
	case UndoCopy, UndoCreate:
		for _, p := range entry.Paths {
			if err := fs.Delete(p); err != nil {
				lastErr = err
			} else {
				okCount++
			}
		}
	case UndoTrash:
		for _, p := range entry.Paths {
			if err := fs.RestoreRecycleBinItem(p); err != nil {
				lastErr = err
			} else {
				okCount++
			}
		}
	}
	m.refreshAll()
	if lastErr != nil {
		m.setStatus(fmt.Sprintf("Annulation partielle (%s): %v", entry.Label, lastErr), true)
	} else {
		m.setStatus(fmt.Sprintf("Annulé: %s (%d)", entry.Label, okCount), false)
	}
	return nil
}

func (m *Model) openContextMenu(x, y, paneIdx int, onRow bool) {
	p := m.Panes[paneIdx]
	hasSel := onRow && len(p.TargetPaths()) > 0
	hasClip := m.Clipboard.Op != ClipNone && len(m.Clipboard.Paths) > 0
	cur := p.CurrentEntry()
	isFile := onRow && cur != nil && !cur.IsDir
	isDir := onRow && cur != nil && cur.IsDir

	// Special context menu for Recycle Bin view or Corbeille item on Desktop
	if p.Path == fs.RecycleBinPath || (onRow && cur != nil && cur.Path == fs.RecycleBinPath) {
		var items []ContextMenuItem
		if p.Path == fs.RecycleBinPath {
			items = []ContextMenuItem{
				{Label: "Restaurer l'élément", Action: "restore_rb", Disabled: !onRow},
				{Label: "Vider la corbeille", Action: "empty_rb", Danger: true},
				{Label: "Ouvrir dans l'Explorateur", Action: "open_rb_explorer"},
				{Label: "Actualiser", Shortcut: "F5", Action: "refresh"},
			}
		} else {
			items = []ContextMenuItem{
				{Label: "Ouvrir", Shortcut: "Entrée", Action: "open"},
				{Label: "Vider la corbeille", Action: "empty_rb", Danger: true},
				{Label: "Ouvrir dans l'Explorateur", Action: "open_rb_explorer"},
			}
		}
		m.CtxMenu = ContextMenu{
			Open:         true,
			X:            x,
			Y:            y,
			PaneIdx:      paneIdx,
			Items:        items,
			Hover:        -1,
			SubOpen:      false,
			SubParentIdx: -1,
			SubHover:     -1,
		}
		return
	}

	// Build "Ouvrir avec" submenu
	var openWithSubs []ContextMenuItem
	openWithSubs = append(openWithSubs, ContextMenuItem{
		Label:  "Choisir une autre app...",
		Action: "open_with_sys",
	})
	for _, app := range fs.GetOpenWithApps() {
		openWithSubs = append(openWithSubs, ContextMenuItem{
			Label:  app.Label,
			Action: "open_with",
			Arg:    app.Command,
		})
	}
	openWithSubs = append(openWithSubs, ContextMenuItem{
		Label:  "Commande personnalisée...",
		Action: "open_with_custom",
	})

	// Build "Compresser vers" submenu
	compressSubs := []ContextMenuItem{
		{Label: "Fichier ZIP", Action: "compress", Arg: string(fs.FormatZip)},
		{Label: "Fichier 7z", Action: "compress", Arg: string(fs.Format7z)},
		{Label: "Fichier TAR", Action: "compress", Arg: string(fs.FormatTar)},
		{Label: "Fichier TAR.GZ", Action: "compress", Arg: string(fs.FormatTarGz)},
		{Label: "Options supplémentaires...", Action: "compress_custom"},
	}

	favItem := ContextMenuItem{Label: "Ajouter aux Favoris", Action: "add_favorite", Disabled: !isDir}
	if isDir && m.isFavorite(cur.Path) {
		favItem = ContextMenuItem{Label: "Retirer des Favoris", Action: "remove_favorite", Arg: cur.Path, Danger: true}
	}

	isArchive := isFile && fs.IsArchiveExt(cur.Ext)
	items := []ContextMenuItem{
		{Label: "Ouvrir", Shortcut: "Entrée", Action: "open", Disabled: !onRow},
		{Label: "Exécuter dans le terminal", Shortcut: "x", Action: "run", Disabled: !(isFile && fs.IsRunnableExt(cur.Ext))},
		{Label: "Éditer dans FileTerm", Shortcut: "F4", Action: "edit", Disabled: !isFile},
		{Label: "Ouvrir avec", Shortcut: "›", Action: "submenu", Disabled: !isFile, SubItems: openWithSubs},
		{Label: "Extraire ici", Action: "extract_here", Disabled: !isArchive},
		{Label: "Extraire vers dossier", Action: "extract_dir", Disabled: !isArchive},
		{Label: "Copier", Shortcut: "Ctrl+C", Action: "copy", Disabled: !hasSel},
		{Label: "Couper", Shortcut: "Ctrl+X", Action: "cut", Disabled: !hasSel},
		{Label: "Coller", Shortcut: "Ctrl+V", Action: "paste", Disabled: !hasClip},
		{Label: "Copier le chemin", Shortcut: "Ctrl+Maj+C", Action: "copy_path", Disabled: !hasSel},
		{Label: "Compresser vers", Shortcut: "›", Action: "submenu", Disabled: !hasSel, SubItems: compressSubs},
		{Label: "Renommer", Shortcut: "F2", Action: "rename", Disabled: !onRow},
		{Label: "Nouveau dossier", Shortcut: "F7", Action: "mkdir"},
		{Label: "Nouveau fichier", Shortcut: "Ctrl+N", Action: "newfile"},
		{Label: "Analyser l'espace", Shortcut: "u", Action: "diskusage"},
		{Label: "Initialiser dépôt Git", Action: "git_init", Disabled: p.GitBranch != "" || fs.IsSFTPPath(p.Path)},
		favItem,
		{Label: "Permissions (chmod)", Action: "chmod", Disabled: !onRow},
		{Label: "Propriétés", Shortcut: "Alt+Entrée", Action: "properties", Disabled: !onRow},
		{Label: "Corbeille / Suppr", Shortcut: "Suppr", Action: "delete", Disabled: !hasSel, Danger: true},
	}

	m.CtxMenu = ContextMenu{
		Open:         true,
		X:            x,
		Y:            y,
		PaneIdx:      paneIdx,
		Items:        items,
		Hover:        -1,
		SubOpen:      false,
		SubParentIdx: -1,
		SubHover:     -1,
	}
}

func (m *Model) openSidebarFavContextMenu(x, y int, favPath string) {
	items := []ContextMenuItem{
		{Label: "Ouvrir", Action: "cd_fav", Arg: favPath},
		{Label: "Retirer des Favoris", Action: "remove_favorite", Arg: favPath, Danger: true},
	}
	m.CtxMenu = ContextMenu{
		Open:         true,
		X:            x,
		Y:            y,
		PaneIdx:      m.ActivePane,
		Items:        items,
		Hover:        -1,
		SubOpen:      false,
		SubParentIdx: -1,
		SubHover:     -1,
	}
}

func (m *Model) openSidebarSFTPContextMenu(x, y int, profName string) {
	items := []ContextMenuItem{
		{Label: "Connecter", Action: "sftp_connect_side", Arg: profName},
		{Label: "Modifier", Action: "sftp_edit_side", Arg: profName},
		{Label: "Déconnecter", Action: "sftp_disc_side", Arg: profName},
		{Label: "Supprimer", Action: "sftp_del_side", Arg: profName, Danger: true},
	}
	m.CtxMenu = ContextMenu{
		Open:         true,
		X:            x,
		Y:            y,
		PaneIdx:      m.ActivePane,
		Items:        items,
		Hover:        -1,
		SubOpen:      false,
		SubParentIdx: -1,
		SubHover:     -1,
	}
}

func (m *Model) execAction(action string, paneIdx int) tea.Cmd {
	return m.execActionArg(action, "", paneIdx)
}

func (m *Model) execActionArg(action, arg string, paneIdx int) tea.Cmd {
	p := m.Panes[paneIdx]
	switch action {
	case "back":
		p.GoBack()
		m.syncWatcher()
		return m.fetchGitStatusCmd(paneIdx)
	case "forward":
		p.GoForward()
		m.syncWatcher()
		return m.fetchGitStatusCmd(paneIdx)
	case "up":
		p.GoUp()
		m.syncWatcher()
		return m.fetchGitStatusCmd(paneIdx)
	case "refresh":
		if m.SFTP != nil {
			m.SFTP.InvalidateAll()
		}
		m.refreshAll()
		m.setStatus("Actualisé", false)
		return m.fetchAllGitStatusCmd()
	case "toggle_split":
		m.Split = !m.Split
		if !m.Split {
			m.ActivePane = 0
		}
		m.refreshAll()
		if m.Split {
			return m.fetchGitStatusCmd(1)
		}
	case "toggle_diff":
		m.DiffMode = !m.DiffMode
		if m.DiffMode && !m.Split {
			m.Split = true
		}
		m.refreshAll()
		if m.DiffMode {
			m.setStatus("Mode Diff activé", false)
		} else {
			m.setStatus("Mode Diff désactivé", false)
		}
	case "toggle_sidebar":
		m.ShowSidebar = !m.ShowSidebar
	case "toggle_preview":
		m.ShowPreview = !m.ShowPreview
	case "toggle_text_select":
		m.TextSelectMode = !m.TextSelectMode
		if m.TextSelectMode {
			m.setStatus("Mode Sélection Texte activé (F9 pour réactiver la souris)", false)
		} else {
			m.setStatus("Mode Souris UI réactivé", false)
		}
	case "toggle_term":
		return m.toggleTermDrawer()
	case "palette":
		m.openCmdPalette()
	case "git_panel":
		m.openGitModal()
	case "sync_panes":
		return m.openSyncModal()
	case "toggle_hidden":
		p.ShowHidden = !p.ShowHidden
		p.Refresh()
		if m.Split {
			m.inactivePane().ShowHidden = p.ShowHidden
			m.inactivePane().Refresh()
		}
	case "open":
		if cur := p.CurrentEntry(); cur != nil {
			if cur.IsDir {
				return m.navigatePane(paneIdx, cur.Path)
			} else if fs.IsBrowsableArchive(cur.Path) {
				p.Navigate(fs.FormatArchivePath(cur.Path, "/"))
			} else if fs.IsArchivePath(cur.Path) {
				return m.execAction("edit", paneIdx)
			} else if err := fs.OpenDefault(cur.Path); err != nil {
				m.setStatus("Erreur ouverture: "+err.Error(), true)
			} else {
				m.setStatus("Ouvert: "+cur.Name, false)
			}
		}
	case "open_with":
		if cur := p.CurrentEntry(); cur != nil {
			if err := fs.OpenWith(arg, cur.Path); err != nil {
				m.setStatus("Erreur Ouvrir avec: "+err.Error(), true)
			} else {
				m.setStatus("Ouvert avec "+arg, false)
			}
		}
	case "open_with_sys":
		if cur := p.CurrentEntry(); cur != nil {
			if err := fs.OpenWithSystemDialog(cur.Path); err != nil {
				m.setStatus("Erreur dialogue: "+err.Error(), true)
			}
		}
	case "open_with_custom":
		if cur := p.CurrentEntry(); cur != nil {
			m.openModal(ModalOpenWithCustom, "Ouvrir avec (commande)", "", []string{cur.Path})
		}
	case "copy":
		paths := p.TargetPaths()
		if len(paths) > 0 {
			m.Clipboard = Clipboard{Op: ClipCopy, Paths: paths}
			m.setStatus(fmt.Sprintf("%d élément(s) copié(s)", len(paths)), false)
		}
	case "cut":
		paths := p.TargetPaths()
		if len(paths) > 0 {
			m.Clipboard = Clipboard{Op: ClipCut, Paths: paths}
			m.setStatus(fmt.Sprintf("%d élément(s) coupé(s)", len(paths)), false)
		}
	case "paste":
		return m.pasteClipboard(p)
	case "copy_path":
		paths := p.TargetPaths()
		if len(paths) > 0 {
			joined := strings.Join(paths, "\n")
			if err := clipboard.WriteAll(joined); err != nil {
				m.setStatus("Erreur presse-papiers: "+err.Error(), true)
			} else {
				m.setStatus("Chemin copié dans le presse-papiers", false)
			}
		}
	case "compress":
		paths := p.TargetPaths()
		if len(paths) > 0 {
			format := fs.ArchiveFormat(arg)
			name := fs.DefaultArchiveName(paths, p.Path, format)
			dest := filepath.Join(p.Path, name)
			if err := fs.Compress(paths, dest, format); err != nil {
				m.setStatus("Erreur compression: "+err.Error(), true)
			} else {
				m.refreshAll()
				m.setStatus("Archive créée: "+name, false)
			}
		}
	case "compress_custom":
		paths := p.TargetPaths()
		if len(paths) > 0 {
			defName := fs.DefaultArchiveName(paths, p.Path, fs.FormatZip)
			m.openModal(ModalCompressCustom, "Compresser vers (.zip, .tar, .tar.gz, .7z)", defName, paths)
		}
	case "add_favorite":
		if cur := p.CurrentEntry(); cur != nil && cur.IsDir {
			if !m.isFavorite(cur.Path) {
				m.Favorites = append(m.Favorites, cur.Path)
				saveFavorites(m.Favorites)
				m.buildSidebar()
				m.setStatus("Ajouté aux Favoris: "+cur.Name, false)
			}
		}
	case "remove_favorite":
		target := arg
		if target == "" {
			if cur := p.CurrentEntry(); cur != nil {
				target = cur.Path
			}
		}
		if target != "" {
			clean := filepath.Clean(target)
			filtered := make([]string, 0, len(m.Favorites))
			removed := false
			for _, f := range m.Favorites {
				if filepath.Clean(f) == clean {
					removed = true
					continue
				}
				filtered = append(filtered, f)
			}
			if removed {
				m.Favorites = filtered
				saveFavorites(m.Favorites)
				m.buildSidebar()
				m.setStatus("Retiré des Favoris: "+filepath.Base(clean), false)
			}
		}
	case "cd_fav":
		if arg != "" {
			return m.navigatePane(paneIdx, arg)
		}
	case "sftp_connect_side":
		for _, prof := range fs.LoadSFTPProfiles() {
			if prof.Name == arg {
				return m.connectSFTPProfile(prof, "")
			}
		}
	case "sftp_edit_side":
		m.openSFTPModal()
		for i, prof := range m.SFTPUI.Profiles {
			if prof.Name == arg {
				m.SFTPUI.Cursor = i
				m.openSFTPEditForm(i)
				break
			}
		}
	case "sftp_disc_side":
		if m.SFTP != nil && arg != "" {
			m.SFTP.Disconnect(arg)
			m.returnTabsFromSFTP(arg)
			m.refreshAll()
			m.setStatus("Déconnecté SFTP: "+arg, false)
		}
	case "sftp_del_side":
		profs := fs.LoadSFTPProfiles()
		var kept []fs.SFTPProfile
		for _, prof := range profs {
			if prof.Name != arg {
				kept = append(kept, prof)
			}
		}
		if m.SFTP != nil {
			m.SFTP.Disconnect(arg)
		}
		m.returnTabsFromSFTP(arg)
		_ = fs.SaveSFTPProfiles(kept)
		m.buildSidebar()
		m.refreshAll()
		m.setStatus("Profil SFTP supprimé: "+arg, false)
	case "properties":
		if cur := p.CurrentEntry(); cur != nil {
			var props *fs.ItemProperties
			var err error
			if prof, rPath, ok := fs.ParseSFTPPath(cur.Path); ok {
				props, err = m.SFTP.GetProperties(prof, rPath)
			} else {
				props, err = fs.GetProperties(cur.Path)
			}
			if err != nil {
				m.setStatus("Erreur propriétés: "+err.Error(), true)
			} else {
				m.CtxMenu.Open = false
				m.Props = props
				m.HashVerifyResult = ""
				m.Modal = ModalProperties
			}
		}
	case "chmod":
		if cur := p.CurrentEntry(); cur != nil && !cur.IsVirtual {
			modeVal := "0644"
			if prof, rPath, ok := fs.ParseSFTPPath(cur.Path); ok {
				if pr, err := m.SFTP.GetProperties(prof, rPath); err == nil {
					modeVal = fmt.Sprintf("%04o", pr.Mode.Perm())
				}
			} else if info, err := os.Lstat(cur.Path); err == nil {
				modeVal = fmt.Sprintf("%04o", info.Mode().Perm())
			}
			m.openModal(ModalChmod, "Permissions (chmod octal, ex: 755)", modeVal, []string{cur.Path})
		}
	case "rename":
		paths := p.TargetPaths()
		if len(paths) > 1 {
			m.BulkRename = BulkRenameState{
				Paths: paths,
			}
			m.Modal = ModalBulkRename
		} else if cur := p.CurrentEntry(); cur != nil {
			m.openModal(ModalRename, "Renommer", cur.Name, []string{cur.Path})
		}
	case "mkdir":
		m.openModal(ModalMkdir, "Nouveau dossier", "", nil)
	case "newfile":
		m.openModal(ModalNewFile, "Nouveau fichier", "", nil)
	case "exp_newfile":
		m.startExplorerInput("newfile")
	case "exp_newdir":
		m.startExplorerInput("newdir")
	case "exp_rename":
		m.startExplorerInput("rename")
	case "exp_delete":
		m.confirmDeleteExplorerEntry()
	case "exp_git_init":
		return m.initGitFromExplorer()
	case "delete", "delete_perm":
		paths := p.TargetPaths()
		if len(paths) > 0 {
			perm := action == "delete_perm"
			verb := "Mettre à la corbeille"
			if perm || fs.IsSFTPPath(paths[0]) {
				verb = "Supprimer définitivement"
			}
			hint := fmt.Sprintf("%s « %s » ?", verb, filepath.Base(paths[0]))
			if len(paths) > 1 {
				hint = fmt.Sprintf("%s %d éléments ?", verb, len(paths))
			}
			m.Modal = ModalDeleteConfirm
			m.ModalTitle = "Confirmation"
			if perm {
				m.ModalTitle = "Suppression définitive"
			}
			m.ModalHint = hint
			m.ModalPaths = paths
		}
	case "help":
		m.CtxMenu.Open = false
		m.HelpScroll = 0
		m.Modal = ModalHelp
	case "extract_here":
		if cur := p.CurrentEntry(); cur != nil && !cur.IsDir {
			if err := fs.ExtractArchive(cur.Path, p.Path); err != nil {
				m.setStatus("Erreur extraction: "+err.Error(), true)
			} else {
				m.refreshAll()
				m.setStatus("Extrait dans "+filepath.Base(p.Path), false)
			}
		}
	case "extract_dir":
		if cur := p.CurrentEntry(); cur != nil && !cur.IsDir {
			stem := strings.TrimSuffix(cur.Name, filepath.Ext(cur.Name))
			stem = strings.TrimSuffix(stem, ".tar")
			dest := filepath.Join(p.Path, stem)
			if err := fs.ExtractArchive(cur.Path, dest); err != nil {
				m.setStatus("Erreur extraction: "+err.Error(), true)
			} else {
				m.refreshAll()
				m.setStatus("Extrait vers "+stem, false)
			}
		}
	case "diskusage":
		m.CtxMenu.Open = false
		return m.openDiskUsageModal(p.Path)
	case "sftp":
		m.CtxMenu.Open = false
		m.openSFTPModal()
	case "shell":
		m.CtxMenu.Open = false
		return m.openShellModal()
	case "git_init":
		m.CtxMenu.Open = false
		if err := fs.InitGit(p.Path); err != nil {
			m.setStatus("Erreur Git init: "+err.Error(), true)
		} else {
			m.refreshAll()
			m.setStatus("Dépôt Git initialisé dans "+filepath.Base(p.Path), false)
			return m.fetchAllGitStatusCmd()
		}
	case "theme":
		m.CtxMenu.Open = false
		m.openThemeModal()
	case "search":
		m.CtxMenu.Open = false
		m.openSearchModal()
	case "edit":
		m.CtxMenu.Open = false
		if cur := p.CurrentEntry(); cur != nil {
			m.openEditor(cur.Path)
		}
	case "run":
		m.CtxMenu.Open = false
		if cur := p.CurrentEntry(); cur != nil {
			if err := fs.LaunchInNewTerminal(cur.Path); err != nil {
				m.setStatus("Exécution: "+err.Error(), true)
			} else {
				m.setStatus("Lancé dans un nouveau terminal: "+cur.Name, false)
			}
		}
	case "restore_rb":
		if cur := p.CurrentEntry(); cur != nil && p.Path == fs.RecycleBinPath {
			if err := fs.RestoreRecycleBinItem(cur.Path); err != nil {
				m.setStatus("Erreur restauration: "+err.Error(), true)
			} else {
				m.refreshAll()
				m.setStatus("Restauré: "+cur.Name, false)
			}
		}
	case "empty_rb":
		if m.Modal == ModalEditor {
			m.Editor.ExplorerFocus = true
			m.Editor.ExplorerInputMode = "confirm_empty_rb"
		} else {
			m.Modal = ModalDeleteConfirm
			m.ModalTitle = "Vider la corbeille"
			m.ModalHint = "Supprimer définitivement tout le contenu de la corbeille ?"
			m.ModalPaths = []string{fs.RecycleBinPath}
		}
	case "open_rb_explorer":
		_ = fs.OpenDefault(fs.RecycleBinPath)
	}
	return nil
}

func (m *Model) navigatePane(paneIdx int, target string) tea.Cmd {
	p := m.Panes[paneIdx]
	if prof, rPath, ok := fs.ParseSFTPPath(target); ok && m.SFTP != nil && !m.SFTP.HasCachedDir(prof, rPath) {
		m.setStatus("Chargement SFTP: "+rPath+"...", false)
		sortBy, sortAsc, showHidden := p.SortBy, p.SortAsc, p.ShowHidden
		return func() tea.Msg {
			entries, err := m.SFTP.ReadDir(prof, rPath, showHidden, sortBy, sortAsc)
			return sftpDirMsg{PaneIdx: paneIdx, Path: target, Entries: entries, Err: err}
		}
	}
	p.Navigate(target)
	m.syncWatcher()
	return m.fetchGitStatusCmd(paneIdx)
}

func (m *Model) pasteClipboard(destPane *Pane) tea.Cmd {
	if m.Clipboard.Op == ClipNone || len(m.Clipboard.Paths) == 0 {
		m.setStatus("Presse-papiers vide", true)
		return nil
	}
	isCopy := m.Clipboard.Op == ClipCopy
	clearClip := m.Clipboard.Op == ClipCut
	label := "Copie"
	if !isCopy {
		label = "Déplacement"
	}
	return m.startTransferOp(label, m.Clipboard.Paths, destPane.Path, isCopy, clearClip)
}

var activeTransferDone atomic.Int64
var activeTransferCh chan transferDoneMsg

func pollTransferCmd(ch chan transferDoneMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case msg := <-ch:
			return msg
		case <-time.After(80 * time.Millisecond):
			return transferTickMsg{Done: activeTransferDone.Load()}
		}
	}
}

func (m *Model) startTransferOp(label string, paths []string, destDir string, isCopy, clearClip bool) tea.Cmd {
	if len(paths) == 0 {
		return nil
	}
	if m.Progress.Active {
		m.TransferQueue = append(m.TransferQueue, QueuedTransfer{
			Label:     label,
			Paths:     append([]string(nil), paths...),
			DestDir:   destDir,
			IsCopy:    isCopy,
			ClearClip: clearClip,
		})
		m.setStatus(fmt.Sprintf("Ajouté à la file d'attente (%d en attente)", len(m.TransferQueue)), false)
		return nil
	}
	total := fs.CalcTotalSize(paths)
	if total <= 0 {
		total = 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	activeTransferDone.Store(0)
	ch := make(chan transferDoneMsg, 1)
	activeTransferCh = ch
	m.Progress = ProgressState{
		Active:    true,
		Label:     label,
		Done:      0,
		Total:     total,
		StartTime: time.Now(),
		Cancel:    cancel,
	}

	sftpMgr := m.SFTP
	pathsCopy := append([]string(nil), paths...)
	go func() {
		destProf, destRemote, destIsSFTP := fs.ParseSFTPPath(destDir)
		destArch, destInner, destIsArch := fs.ParseArchivePath(destDir)
		var okCount int
		var lastErr error
		onBytes := func(n int64) {
			activeTransferDone.Add(n)
		}
		if destIsArch {
			var localSrcs []string
			for _, src := range pathsCopy {
				if !fs.IsSFTPPath(src) && !fs.IsArchivePath(src) {
					localSrcs = append(localSrcs, src)
				} else {
					lastErr = fmt.Errorf("ajout dans archive uniquement depuis fichiers locaux")
				}
			}
			if len(localSrcs) > 0 {
				if err := fs.ArchiveAdd(destArch, destInner, localSrcs); err != nil {
					lastErr = err
				} else {
					okCount = len(localSrcs)
					if !isCopy {
						for _, s := range localSrcs {
							_ = fs.Delete(s)
						}
					}
				}
			}
			ch <- transferDoneMsg{Label: label, Count: okCount, Err: lastErr, ClearClip: clearClip}
			return
		}

		var undoPairs []UndoPair
		var undoPaths []string
		archDeletes := make(map[string][]string)
		for _, src := range pathsCopy {
			if ctx.Err() != nil {
				lastErr = ctx.Err()
				break
			}
			var err error
			srcProf, srcRemote, srcIsSFTP := fs.ParseSFTPPath(src)
			srcArch, srcInner, srcIsArch := fs.ParseArchivePath(src)
			switch {
			case srcIsArch && !destIsSFTP && !destIsArch:
				err = fs.ExtractArchiveEntry(srcArch, srcInner, destDir)
				if err == nil && !isCopy {
					archDeletes[srcArch] = append(archDeletes[srcArch], srcInner)
				}
			case srcIsSFTP && !destIsSFTP:
				err = sftpMgr.Download(srcProf, srcRemote, destDir)
			case !srcIsSFTP && !srcIsArch && destIsSFTP:
				err = sftpMgr.Upload(src, destProf, destRemote)
			case !srcIsSFTP && !srcIsArch && !destIsSFTP:
				target := fs.UniqueDestPath(destDir, filepath.Base(src))
				if isCopy {
					err = fs.CopyWithProgress(ctx, src, destDir, onBytes)
					if err == nil {
						undoPaths = append(undoPaths, target)
					}
				} else {
					err = fs.MoveWithProgress(ctx, src, destDir, onBytes)
					if err == nil {
						undoPairs = append(undoPairs, UndoPair{OldPath: src, NewPath: target})
					}
				}
			default:
				err = fmt.Errorf("transfert direct non supporté")
			}
			if err != nil {
				lastErr = err
			} else {
				okCount++
			}
		}
		for aPath, inners := range archDeletes {
			if err := fs.ArchiveDelete(aPath, inners); err != nil {
				lastErr = err
			}
		}
		var undoRec *UndoEntry
		if len(undoPairs) > 0 {
			undoRec = &UndoEntry{Kind: UndoMove, Label: label, Pairs: undoPairs}
		} else if len(undoPaths) > 0 {
			undoRec = &UndoEntry{Kind: UndoCopy, Label: label, Paths: undoPaths}
		}
		ch <- transferDoneMsg{Label: label, Count: okCount, Err: lastErr, ClearClip: clearClip, Undo: undoRec}
	}()

	return pollTransferCmd(ch)
}

func (m *Model) openModal(kind ModalKind, title, initial string, paths []string) {
	m.Modal = kind
	m.ModalTitle = title
	m.ModalPaths = paths
	m.Input.Prompt = "> "
	m.Input.CharLimit = 512
	m.Input.SetWidth(46)
	m.Input.SetValue(initial)
	m.Input.CursorEnd()
	m.Input.Focus()
}

func (m *Model) openThemeModal() {
	presets := BuiltinThemes()
	pIdx := 0
	for i, pt := range presets {
		if pt.Name == m.ActiveTheme.Name {
			pIdx = i
			break
		}
	}
	m.ThemeEd = ThemeEditorState{
		Column:    0,
		PresetIdx: pIdx,
		SlotIdx:   0,
		Saved:     m.ActiveTheme,
	}
	m.Modal = ModalTheme
}

func (m *Model) handleThemeModalKey(msg tea.KeyPressMsg) tea.Cmd {
	presets := BuiltinThemes()
	slots := ThemeSlots()

	if m.ThemeEd.EditingHex {
		switch msg.String() {
		case "esc":
			m.ThemeEd.EditingHex = false
			m.Input.Blur()
			return nil
		case "enter":
			val := m.Input.Value()
			if err := slots[m.ThemeEd.SlotIdx].Set(&m.ActiveTheme, val); err != nil {
				m.setStatus(err.Error(), true)
			} else {
				m.ActiveTheme.Name = "Personnalisé"
				ApplyTheme(m.ActiveTheme)
				m.ThemeEd.EditingHex = false
				m.Input.Blur()
			}
			return nil
		}
		var cmd tea.Cmd
		m.Input, cmd = m.Input.Update(msg)
		return cmd
	}

	switch msg.String() {
	case "esc":
		m.ActiveTheme = m.ThemeEd.Saved
		ApplyTheme(m.ActiveTheme)
		m.Modal = ModalNone
	case "tab", "left", "right":
		if m.ThemeEd.Column == 0 {
			m.ThemeEd.Column = 1
		} else {
			m.ThemeEd.Column = 0
		}
	case "up", "k":
		if m.ThemeEd.Column == 0 {
			if m.ThemeEd.PresetIdx > 0 {
				m.ThemeEd.PresetIdx--
				m.ActiveTheme = presets[m.ThemeEd.PresetIdx]
				ApplyTheme(m.ActiveTheme)
			}
		} else {
			if m.ThemeEd.SlotIdx > 0 {
				m.ThemeEd.SlotIdx--
			}
		}
	case "down", "j":
		if m.ThemeEd.Column == 0 {
			if m.ThemeEd.PresetIdx < len(presets)-1 {
				m.ThemeEd.PresetIdx++
				m.ActiveTheme = presets[m.ThemeEd.PresetIdx]
				ApplyTheme(m.ActiveTheme)
			}
		} else {
			if m.ThemeEd.SlotIdx < len(slots)-1 {
				m.ThemeEd.SlotIdx++
			}
		}
	case "enter":
		if m.ThemeEd.Column == 0 {
			m.ActiveTheme = presets[m.ThemeEd.PresetIdx]
			ApplyTheme(m.ActiveTheme)
		} else {
			curHex := slots[m.ThemeEd.SlotIdx].Get(&m.ActiveTheme)
			m.Input.Prompt = ""
			m.Input.CharLimit = 7
			m.Input.SetWidth(8)
			m.Input.SetValue(curHex)
			m.Input.CursorEnd()
			m.Input.Focus()
			m.ThemeEd.EditingHex = true
		}
	case "s", "ctrl+s":
		if err := SaveTheme(m.ActiveTheme); err != nil {
			m.setStatus("Erreur sauvegarde thème: "+err.Error(), true)
		} else {
			m.setStatus("Thème sauvegardé: "+m.ActiveTheme.Name, false)
		}
		m.Modal = ModalNone
	case "r":
		m.ActiveTheme = presets[m.ThemeEd.PresetIdx]
		ApplyTheme(m.ActiveTheme)
		m.setStatus("Thème réinitialisé", false)
	}
	return nil
}

func (m *Model) openSearchModal() {
	if m.Search.Cancel != nil {
		m.Search.Cancel()
	}
	m.Search = SearchState{
		Seq: m.Search.Seq + 1,
	}
	m.Input.Prompt = "⌕ "
	m.Input.CharLimit = 256
	m.Input.SetWidth(50)
	m.Input.SetValue("")
	m.Input.Focus()
	m.Modal = ModalSearch
}

func (m *Model) triggerSearch() tea.Cmd {
	if m.Search.Cancel != nil {
		m.Search.Cancel()
		m.Search.Cancel = nil
	}
	q := strings.TrimSpace(m.Input.Value())
	m.Search.Seq++
	seq := m.Search.Seq
	if q == "" {
		m.Search.Results = nil
		m.Search.Cursor = 0
		m.Search.Scroll = 0
		m.Search.Searching = false
		m.Search.Elapsed = 0
		return nil
	}

	root := m.activePane().Path
	showHidden := m.activePane().ShowHidden
	contentMode := m.Search.ContentMode
	ctx, cancel := context.WithCancel(context.Background())
	m.Search.Cancel = cancel
	m.Search.Searching = true

	return func() tea.Msg {
		start := time.Now()
		res, err := fs.SearchFiles(ctx, root, q, showHidden, contentMode, 200)
		return searchResultMsg{
			Seq:     seq,
			Results: res,
			Elapsed: time.Since(start),
			Err:     err,
		}
	}
}

func (m *Model) jumpToSearchResult() {
	if m.Search.Cursor < 0 || m.Search.Cursor >= len(m.Search.Results) {
		return
	}
	res := m.Search.Results[m.Search.Cursor]
	if m.Search.Cancel != nil {
		m.Search.Cancel()
		m.Search.Cancel = nil
	}
	m.Modal = ModalNone
	m.Input.Blur()

	p := m.activePane()
	if res.Entry.IsDir {
		p.Navigate(res.Entry.Path)
		m.setStatus("Ouvert: "+res.Entry.Name, false)
		return
	}
	parent := filepath.Dir(res.Entry.Path)
	p.Navigate(parent)
	for i, e := range p.Filtered {
		if filepath.Clean(e.Path) == filepath.Clean(res.Entry.Path) {
			p.Cursor = i
			p.EnsureVisible()
			break
		}
	}
	m.setStatus("Trouvé: "+res.RelPath, false)
}

func (m *Model) searchListHeight() int {
	bh := 26
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	h := bh - 9
	if h < 3 {
		h = 3
	}
	return h
}

func (m *Model) clampSearchCursor() {
	n := len(m.Search.Results)
	if n == 0 {
		m.Search.Cursor = 0
		m.Search.Scroll = 0
		return
	}
	if m.Search.Cursor < 0 {
		m.Search.Cursor = 0
	}
	if m.Search.Cursor >= n {
		m.Search.Cursor = n - 1
	}
	h := m.searchListHeight()
	if m.Search.Cursor < m.Search.Scroll {
		m.Search.Scroll = m.Search.Cursor
	}
	if m.Search.Cursor >= m.Search.Scroll+h {
		m.Search.Scroll = m.Search.Cursor - h + 1
	}
}

func (m *Model) handleSearchModalKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if m.Search.Cancel != nil {
			m.Search.Cancel()
			m.Search.Cancel = nil
		}
		m.Modal = ModalNone
		m.Input.Blur()
		return nil
	case "tab":
		m.Search.ContentMode = !m.Search.ContentMode
		return m.triggerSearch()
	case "up":
		m.Search.Cursor--
		m.clampSearchCursor()
		return nil
	case "down":
		m.Search.Cursor++
		m.clampSearchCursor()
		return nil
	case "pgup":
		m.Search.Cursor -= m.searchListHeight()
		m.clampSearchCursor()
		return nil
	case "pgdown":
		m.Search.Cursor += m.searchListHeight()
		m.clampSearchCursor()
		return nil
	case "enter":
		m.jumpToSearchResult()
		return nil
	}

	prev := m.Input.Value()
	var cmd tea.Cmd
	m.Input, cmd = m.Input.Update(msg)
	if m.Input.Value() != prev {
		return tea.Batch(cmd, m.triggerSearch())
	}
	return cmd
}

func (m *Model) editorDimensions() (bw, bh, innerW, areaH int) {
	bw = m.Width - 4
	bh = m.Height - 2
	if bw < 30 {
		bw = m.Width
	}
	if bh < 12 {
		bh = m.Height
	}
	innerW = bw - 6
	tabH := 0
	if len(m.Editor.Tabs) > 0 {
		tabH = 2
	}
	areaH = bh - 7 - tabH // 2 border + 2 padding + header + [gap + tabs] + sep + footer
	if areaH < 4 {
		areaH = 4
	}
	return
}

func (m *Model) editorExplorerWidth() int {
	_, _, innerW, _ := m.editorDimensions()
	if !m.Editor.ExplorerOpen || innerW < 72 {
		return 0
	}
	return 26
}

func (m *Model) editorCodeWidth() int {
	_, _, innerW, _ := m.editorDimensions()
	w := innerW
	if ew := m.editorExplorerWidth(); ew > 0 {
		w -= ew + 1
	}
	if m.Editor.OutlineOpen && innerW >= 50 {
		ow := 34
		if innerW < 80 {
			ow = innerW / 3
		}
		w -= ow + 1
	}
	if w < 10 {
		w = 10
	}
	return w
}

func (m *Model) loadEditorExplorer(dir string) {
	if dir == "" {
		return
	}
	var entries []fs.Entry
	var parentPath string
	var err error
	if prof, rDir, ok := fs.ParseSFTPPath(dir); ok && m.SFTP != nil {
		entries, err = m.SFTP.ReadDir(prof, rDir, true, fs.SortByName, true)
		if rDir != "/" && rDir != "" {
			clean := strings.TrimSuffix(rDir, "/")
			idx := strings.LastIndex(clean, "/")
			pDir := "/"
			if idx > 0 {
				pDir = clean[:idx]
			}
			parentPath = fs.FormatSFTPPath(prof, pDir)
		}
	} else if archPath, innerPath, ok := fs.ParseArchivePath(dir); ok {
		entries, err = fs.ReadArchiveDir(archPath, innerPath, true, fs.SortByName, true)
		if innerPath != "" {
			clean := strings.TrimSuffix(innerPath, "/")
			idx := strings.LastIndex(clean, "/")
			pInner := ""
			if idx > 0 {
				pInner = clean[:idx]
			}
			parentPath = fs.FormatArchivePath(archPath, pInner)
		}
	} else {
		entries, err = fs.ReadDir(dir, true, fs.SortByName, true)
		p := filepath.Dir(dir)
		if p != dir {
			parentPath = p
		}
	}
	if err != nil {
		m.setStatus("Explorateur: "+err.Error(), true)
		return
	}
	if parentPath != "" && (len(entries) == 0 || entries[0].Name != "..") {
		entries = append([]fs.Entry{{Name: "..", Path: parentPath, IsDir: true}}, entries...)
	}
	m.Editor.ExplorerDir = dir
	m.Editor.ExplorerEntries = entries
	m.Editor.ExplorerCursor = 0
	m.Editor.ExplorerScroll = 0
	if !fs.IsSFTPPath(dir) && !fs.IsArchivePath(dir) {
		branch, _ := fs.GetGitStatus(dir)
		m.Editor.ExplorerIsGit = branch != ""
	} else {
		m.Editor.ExplorerIsGit = true
	}
}

func (m *Model) toggleEditorExplorer() {
	m.Editor.ExplorerOpen = !m.Editor.ExplorerOpen
	if !m.Editor.ExplorerOpen {
		m.Editor.ExplorerFocus = false
	} else {
		if m.Editor.ExplorerDir == "" {
			if prof, rPath, ok := fs.ParseSFTPPath(m.Editor.Path); ok {
				idx := strings.LastIndex(rPath, "/")
				rDir := "/"
				if idx > 0 {
					rDir = rPath[:idx]
				}
				m.Editor.ExplorerDir = fs.FormatSFTPPath(prof, rDir)
			} else {
				m.Editor.ExplorerDir = filepath.Dir(m.Editor.Path)
			}
		}
		m.loadEditorExplorer(m.Editor.ExplorerDir)
		m.Editor.ExplorerFocus = true
		m.Editor.OutlineFocus = false
	}
	_, _, _, areaH := m.editorDimensions()
	m.Editor.Code.SetSize(m.editorCodeWidth(), areaH)
}

func (m *Model) openExplorerEntry(idx int) {
	if idx < 0 || idx >= len(m.Editor.ExplorerEntries) {
		return
	}
	ent := m.Editor.ExplorerEntries[idx]
	m.Editor.ExplorerCursor = idx
	if ent.IsDir || ent.Name == ".." {
		m.loadEditorExplorer(ent.Path)
		return
	}
	if m.Editor.Dirty {
		m.setStatus("Sauvegardez (^S) ou fermez avant d'ouvrir "+ent.Name, true)
		return
	}
	m.openEditor(ent.Path)
	m.Editor.ExplorerFocus = false
}

func (m *Model) startExplorerInput(mode string) {
	if !m.Editor.ExplorerOpen {
		m.toggleEditorExplorer()
	}
	m.Editor.ExplorerFocus = true
	m.Editor.ExplorerInputMode = mode
	if mode == "rename" {
		if m.Editor.ExplorerCursor >= 0 && m.Editor.ExplorerCursor < len(m.Editor.ExplorerEntries) {
			ent := m.Editor.ExplorerEntries[m.Editor.ExplorerCursor]
			if ent.Name == ".." {
				m.Editor.ExplorerInputMode = ""
				return
			}
			m.Editor.ExplorerInput = ent.Name
		} else {
			m.Editor.ExplorerInputMode = ""
			return
		}
	} else {
		m.Editor.ExplorerInput = ""
	}
	m.Editor.ExplorerInputCursor = len([]rune(m.Editor.ExplorerInput))
}

func (m *Model) commitExplorerInput() {
	mode := m.Editor.ExplorerInputMode
	name := strings.TrimSpace(m.Editor.ExplorerInput)
	m.Editor.ExplorerInputMode = ""
	m.Editor.ExplorerInput = ""
	m.Editor.ExplorerInputCursor = 0
	if name == "" {
		return
	}
	dir := m.Editor.ExplorerDir
	var err error
	var newPath string

	switch mode {
	case "newfile":
		if prof, rDir, ok := fs.ParseSFTPPath(dir); ok && m.SFTP != nil {
			err = m.SFTP.CreateFile(prof, rDir, name)
			newPath = fs.FormatSFTPPath(prof, strings.TrimSuffix(rDir, "/")+"/"+name)
		} else {
			err = fs.CreateFile(dir, name)
			newPath = filepath.Join(dir, name)
		}
		if err == nil {
			m.loadEditorExplorer(dir)
			m.refreshAll()
			if !m.Editor.Dirty {
				m.openEditor(newPath)
				m.Editor.ExplorerFocus = false
			}
			m.setStatus("Fichier créé: "+name, false)
		}
	case "newdir":
		if prof, rDir, ok := fs.ParseSFTPPath(dir); ok && m.SFTP != nil {
			err = m.SFTP.Mkdir(prof, rDir, name)
		} else {
			err = fs.Mkdir(dir, name)
		}
		if err == nil {
			m.loadEditorExplorer(dir)
			m.refreshAll()
			m.setStatus("Dossier créé: "+name, false)
		}
	case "rename":
		if m.Editor.ExplorerCursor >= 0 && m.Editor.ExplorerCursor < len(m.Editor.ExplorerEntries) {
			ent := m.Editor.ExplorerEntries[m.Editor.ExplorerCursor]
			if ent.Name != ".." && name != ent.Name {
				if prof, rPath, ok := fs.ParseSFTPPath(ent.Path); ok && m.SFTP != nil {
					err = m.SFTP.Rename(prof, rPath, name)
				} else {
					err = fs.Rename(ent.Path, name)
				}
				if err == nil {
					m.loadEditorExplorer(dir)
					m.refreshAll()
					m.setStatus("Renommé: "+name, false)
				}
			}
		}
	}
	if err != nil {
		m.setStatus("Explorateur: "+err.Error(), true)
	}
}

func (m *Model) emptyRecycleBinAndRefresh() {
	if err := fs.EmptyRecycleBin(); err != nil {
		m.setStatus("Erreur vidage corbeille: "+err.Error(), true)
		return
	}
	for g := 0; g < 2; g++ {
		for _, pane := range m.TabGroups[g] {
			if pane != nil && pane.Path == fs.RecycleBinPath {
				pane.Refresh()
			}
		}
	}
	m.Preview = PreviewState{}
	m.refreshAll()
	if m.Editor.ExplorerOpen {
		m.loadEditorExplorer(m.Editor.ExplorerDir)
	}
	m.rebuildLayout()
	m.setStatus("Corbeille vidée", false)
}

func (m *Model) confirmDeleteExplorerEntry() {
	if m.Editor.ExplorerCursor < 0 || m.Editor.ExplorerCursor >= len(m.Editor.ExplorerEntries) {
		return
	}
	ent := m.Editor.ExplorerEntries[m.Editor.ExplorerCursor]
	if ent.Name == ".." {
		return
	}
	m.Editor.ExplorerFocus = true
	m.Editor.ExplorerInputMode = "confirm_del"
}

func (m *Model) deleteExplorerEntry() {
	if m.Editor.ExplorerCursor < 0 || m.Editor.ExplorerCursor >= len(m.Editor.ExplorerEntries) {
		return
	}
	ent := m.Editor.ExplorerEntries[m.Editor.ExplorerCursor]
	if ent.Name == ".." {
		return
	}
	var err error
	if prof, rPath, ok := fs.ParseSFTPPath(ent.Path); ok && m.SFTP != nil {
		err = m.SFTP.Delete(prof, rPath)
	} else {
		err = fs.MoveToRecycleBin(ent.Path)
	}
	if err != nil {
		m.setStatus("Erreur suppression: "+err.Error(), true)
		return
	}
	m.loadEditorExplorer(m.Editor.ExplorerDir)
	m.refreshAll()
	m.setStatus("Supprimé: "+ent.Name, false)
}

func (m *Model) initGitFromExplorer() tea.Cmd {
	dir := m.Editor.ExplorerDir
	if dir == "" || fs.IsSFTPPath(dir) || fs.IsArchivePath(dir) {
		m.setStatus("Git Init disponible uniquement sur un dossier local", true)
		return nil
	}
	if err := fs.InitGit(dir); err != nil {
		m.setStatus("Git Init: "+err.Error(), true)
		return nil
	}
	m.loadEditorExplorer(dir)
	m.refreshAll()
	m.setStatus("Dépôt Git initialisé dans "+filepath.Base(dir), false)
	return m.fetchAllGitStatusCmd()
}

func (m *Model) openExplorerContextMenu(x, y, rowIdx int) {
	hasTarget := false
	isRB := false
	if rowIdx >= 0 && rowIdx < len(m.Editor.ExplorerEntries) {
		m.Editor.ExplorerCursor = rowIdx
		ent := m.Editor.ExplorerEntries[rowIdx]
		isRB = ent.Path == fs.RecycleBinPath
		hasTarget = ent.Name != ".." && !isRB
	}
	m.Editor.ExplorerFocus = true
	var items []ContextMenuItem
	if isRB {
		items = []ContextMenuItem{
			{Label: "Vider la corbeille", Action: "empty_rb", Danger: true},
			{Label: "Ouvrir dans l'Explorateur", Action: "open_rb_explorer"},
		}
	} else {
		items = []ContextMenuItem{
			{Label: "Nouveau fichier", Shortcut: "n", Action: "exp_newfile"},
			{Label: "Nouveau dossier", Shortcut: "F7", Action: "exp_newdir"},
			{Label: "Renommer", Shortcut: "F2", Action: "exp_rename", Disabled: !hasTarget},
			{Label: "Supprimer", Shortcut: "Suppr", Action: "exp_delete", Disabled: !hasTarget, Danger: true},
		}
		if !m.Editor.ExplorerIsGit && !fs.IsSFTPPath(m.Editor.ExplorerDir) && !fs.IsArchivePath(m.Editor.ExplorerDir) {
			items = append(items, ContextMenuItem{Label: "Initialiser Git", Shortcut: "g", Action: "exp_git_init"})
		}
	}
	m.CtxMenu = ContextMenu{
		Open:         true,
		X:            x,
		Y:            y,
		Items:        items,
		Hover:        0,
		SubParentIdx: -1,
		SubHover:     -1,
	}
}

func (m *Model) refreshEditorSymbols() {
	m.Editor.Symbols = extractEditorSymbols(m.Editor.Code.Lines, m.Editor.Code.Ext)
	if m.Editor.OutlineCursor >= len(m.Editor.Symbols) {
		m.Editor.OutlineCursor = len(m.Editor.Symbols) - 1
	}
	if m.Editor.OutlineCursor < 0 {
		m.Editor.OutlineCursor = 0
	}
}

func (m *Model) toggleEditorOutline() {
	m.Editor.OutlineOpen = !m.Editor.OutlineOpen
	if !m.Editor.OutlineOpen {
		m.Editor.OutlineFocus = false
	} else {
		m.refreshEditorSymbols()
	}
	_, _, _, areaH := m.editorDimensions()
	m.Editor.Code.SetSize(m.editorCodeWidth(), areaH)
}

func (m *Model) editorTabExpandCmd() tea.Cmd {
	ext := strings.ToLower(m.Editor.Code.Ext)
	if ext != ".ps1" && ext != ".psm1" && ext != ".psd1" {
		return nil
	}
	e := m.Editor.Code
	if e.Row < 0 || e.Row >= len(e.Lines) {
		return nil
	}
	col := e.Col
	if col > len(e.Lines[e.Row]) {
		col = len(e.Lines[e.Row])
	}
	linePrefix := string(e.Lines[e.Row][:col])
	wordPref := wordPrefixAtCursor(e)
	if !strings.HasPrefix(wordPref, "-") && len([]rune(wordPref)) < 2 {
		return nil
	}
	dir := m.activePane().Path
	if fs.IsSFTPPath(dir) || fs.IsArchivePath(dir) || dir == fs.RecycleBinPath {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home
		}
	}
	return func() tea.Msg {
		escaped := strings.ReplaceAll(linePrefix, "'", "''")
		ps := fmt.Sprintf("(TabExpansion2 -inputScript '%s' -cursorColumn %d).CompletionMatches | Select-Object -First 8 -ExpandProperty CompletionText", escaped, len([]rune(linePrefix)))
		cmd := exec.Command("pwsh", "-NoProfile", "-Command", ps)
		if _, err := exec.LookPath("pwsh"); err != nil {
			cmd = exec.Command("powershell", "-NoProfile", "-Command", ps)
		}
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			return nil
		}
		lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(string(out)), "\r\n", "\n"), "\n")
		var matches []string
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if l != "" {
				matches = append(matches, l)
			}
		}
		if len(matches) == 0 {
			return nil
		}
		return editorTabExpandMsg{Prefix: wordPref, Matches: matches}
	}
}

func (m *Model) updateEditorCompletions(manual bool) tea.Cmd {
	if len(m.Editor.Symbols) == 0 {
		m.refreshEditorSymbols()
	}
	prefix, items := computeCompletions(m.Editor.Code, m.Editor.Symbols, manual)
	if len(items) == 0 {
		m.Editor.CompOpen = false
		m.Editor.CompItems = nil
		m.Editor.CompIdx = 0
		m.Editor.CompPrefix = ""
	} else {
		m.Editor.CompOpen = true
		m.Editor.CompItems = items
		m.Editor.CompIdx = 0
		m.Editor.CompPrefix = prefix
	}
	return m.editorTabExpandCmd()
}

func (m *Model) acceptEditorCompletion() {
	if !m.Editor.CompOpen || m.Editor.CompIdx < 0 || m.Editor.CompIdx >= len(m.Editor.CompItems) {
		m.Editor.CompOpen = false
		return
	}
	item := m.Editor.CompItems[m.Editor.CompIdx]
	prefLen := len([]rune(m.Editor.CompPrefix))
	m.Editor.Code.pushUndo()
	for i := 0; i < prefLen; i++ {
		if m.Editor.Code.Col > 0 {
			line := m.Editor.Code.Lines[m.Editor.Code.Row]
			m.Editor.Code.Lines[m.Editor.Code.Row] = append(line[:m.Editor.Code.Col-1], line[m.Editor.Code.Col:]...)
			m.Editor.Code.Col--
		}
	}
	for _, r := range item.Label {
		m.Editor.Code.insertRawRune(r)
	}
	m.Editor.Code.ensureVisible()
	m.Editor.CompOpen = false
	m.Editor.CompItems = nil
	m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
	m.refreshEditorSymbols()
}

func (m *Model) jumpToOutlineSymbol(idx int) {
	if idx < 0 || idx >= len(m.Editor.Symbols) {
		return
	}
	sym := m.Editor.Symbols[idx]
	m.Editor.OutlineCursor = idx
	if sym.Line >= 0 && sym.Line < len(m.Editor.Code.Lines) {
		m.Editor.Code.Row = sym.Line
		m.Editor.Code.Col = 0
		m.Editor.Code.ensureVisible()
	}
}

func (m *Model) updateEditorDirty() {
	m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original ||
		m.Editor.Encoding != m.Editor.OriginalEncoding ||
		m.Editor.UseCRLF != m.Editor.OriginalCRLF
}

func (m *Model) syncEditorToTab() {
	if m.Editor.ActiveTab < 0 || m.Editor.ActiveTab >= len(m.Editor.Tabs) {
		return
	}
	m.Editor.Tabs[m.Editor.ActiveTab] = EditorTab{
		Path:                 m.Editor.Path,
		FileName:             m.Editor.FileName,
		Original:             m.Editor.Original,
		Dirty:                m.Editor.Dirty,
		UseCRLF:              m.Editor.UseCRLF,
		OriginalCRLF:         m.Editor.OriginalCRLF,
		Encoding:             m.Editor.Encoding,
		OriginalEncoding:     m.Editor.OriginalEncoding,
		RemoteSize:           m.Editor.RemoteSize,
		RemoteModTime:        m.Editor.RemoteModTime,
		ForceRemoteOverwrite: m.Editor.ForceRemoteOverwrite,
		Code:                 m.Editor.Code,
		Symbols:              m.Editor.Symbols,
	}
}

func (m *Model) loadEditorTab(idx int) {
	if idx < 0 || idx >= len(m.Editor.Tabs) {
		return
	}
	t := m.Editor.Tabs[idx]
	m.Editor.ActiveTab = idx
	m.Editor.Path = t.Path
	m.Editor.FileName = t.FileName
	m.Editor.Original = t.Original
	m.Editor.Dirty = t.Dirty
	m.Editor.UseCRLF = t.UseCRLF
	m.Editor.OriginalCRLF = t.OriginalCRLF
	m.Editor.Encoding = t.Encoding
	m.Editor.OriginalEncoding = t.OriginalEncoding
	m.Editor.RemoteSize = t.RemoteSize
	m.Editor.RemoteModTime = t.RemoteModTime
	m.Editor.ForceRemoteOverwrite = t.ForceRemoteOverwrite
	m.Editor.Code = t.Code
	m.Editor.Symbols = t.Symbols
	m.Editor.ConfirmClose = false
	m.Editor.EncodingMenuOpen = false
	m.Editor.DiffOpen = false
	m.Editor.CompOpen = false
	_, _, _, areaH := m.editorDimensions()
	m.Editor.Code.SetSize(m.editorCodeWidth(), areaH)
}

func (m *Model) switchEditorTab(idx int) {
	if idx < 0 || idx >= len(m.Editor.Tabs) || idx == m.Editor.ActiveTab {
		return
	}
	m.autoSaveEditorIfNeeded()
	m.syncEditorToTab()
	m.loadEditorTab(idx)
}

func (m *Model) closeEditorTab(idx int) {
	if idx < 0 || idx >= len(m.Editor.Tabs) {
		return
	}
	if idx != m.Editor.ActiveTab {
		m.switchEditorTab(idx)
	}
	m.autoSaveEditorIfNeeded()
	if m.Editor.Dirty {
		m.Editor.ConfirmClose = true
		return
	}
	if len(m.Editor.Tabs) <= 1 {
		m.Modal = ModalNone
		return
	}
	m.Editor.Tabs = append(m.Editor.Tabs[:idx], m.Editor.Tabs[idx+1:]...)
	if idx >= len(m.Editor.Tabs) {
		idx = len(m.Editor.Tabs) - 1
	}
	m.loadEditorTab(idx)
}

const maxEditorTabs = 7

func (m *Model) newEditorTab() {
	if m.Modal != ModalEditor {
		return
	}
	if len(m.Editor.Tabs) >= maxEditorTabs {
		m.setStatus(fmt.Sprintf("Limite de %d onglets ouverts atteinte (fermez un onglet avec Ctrl+W)", maxEditorTabs), true)
		return
	}
	m.autoSaveEditorIfNeeded()
	m.syncEditorToTab()
	_, _, innerW, areaH := m.editorDimensions()
	ce := NewCodeEditor("", "", innerW, areaH)
	ce.WordWrap = m.Editor.Code.WordWrap
	ce.WrapCol = m.Editor.Code.WrapCol
	ce.ShowWhitespace = m.Editor.Code.ShowWhitespace
	ce.IndentSize = m.Editor.Code.IndentSize
	ce.IndentTabs = m.Editor.Code.IndentTabs
	tab := EditorTab{
		Path:             "",
		FileName:         "Sans titre",
		Encoding:         fs.EncUTF8,
		OriginalEncoding: fs.EncUTF8,
		Code:             ce,
	}
	m.Editor.Tabs = append(m.Editor.Tabs, tab)
	m.loadEditorTab(len(m.Editor.Tabs) - 1)
	m.setStatus("Nouvel onglet créé (Ctrl+S pour enregistrer)", false)
}

func (m *Model) openEditor(path string) {
	if m.Modal == ModalEditor {
		cleanTarget := filepath.Clean(path)
		for i, t := range m.Editor.Tabs {
			if t.Path != "" && filepath.Clean(t.Path) == cleanTarget {
				m.switchEditorTab(i)
				return
			}
		}
		if len(m.Editor.Tabs) >= maxEditorTabs {
			m.setStatus(fmt.Sprintf("Limite de %d onglets ouverts atteinte (fermez un onglet avec Ctrl+W)", maxEditorTabs), true)
			return
		}
		m.autoSaveEditorIfNeeded()
		m.syncEditorToTab()
	}

	var content string
	var hadCRLF bool
	enc := fs.EncUTF8
	var err error
	var rSize int64
	var rMod time.Time
	if prof, rPath, ok := fs.ParseSFTPPath(path); ok && m.SFTP != nil {
		content, hadCRLF, enc, err = m.SFTP.ReadTextFileWithEncoding(prof, rPath, 4*1024*1024)
		if err == nil {
			if sz, mt, serr := m.SFTP.StatRemote(prof, rPath); serr == nil {
				rSize = sz
				rMod = mt
			}
		}
	} else if archPath, innerPath, ok := fs.ParseArchivePath(path); ok {
		var raw []byte
		raw, err = fs.ReadArchiveFile(archPath, innerPath, 4*1024*1024)
		if err == nil {
			content, hadCRLF, enc, err = fs.DecodeTextBytes(raw)
		}
	} else {
		content, hadCRLF, enc, err = fs.ReadTextFileWithEncoding(path, 4*1024*1024)
	}
	if err != nil {
		m.setStatus("Éditeur: "+err.Error(), true)
		return
	}
	_, _, innerW, areaH := m.editorDimensions()
	ce := NewCodeEditor(content, filepath.Ext(path), innerW, areaH)

	keepExplorer := m.Modal == ModalEditor && m.Editor.ExplorerOpen
	var keepExpDir string
	var keepExpEntries []fs.Entry
	var keepExpCur, keepExpScroll int
	var keepExpIsGit bool
	var keepTabs []EditorTab
	keepOutline := false
	if m.Modal == ModalEditor {
		keepTabs = m.Editor.Tabs
		keepOutline = m.Editor.OutlineOpen
	}
	if keepExplorer {
		keepExpDir = m.Editor.ExplorerDir
		keepExpEntries = m.Editor.ExplorerEntries
		keepExpCur = m.Editor.ExplorerCursor
		keepExpScroll = m.Editor.ExplorerScroll
		keepExpIsGit = m.Editor.ExplorerIsGit
		ce.WordWrap = m.Editor.Code.WordWrap
		ce.ShowWhitespace = m.Editor.Code.ShowWhitespace
		ce.IndentSize = m.Editor.Code.IndentSize
		ce.IndentTabs = m.Editor.Code.IndentTabs
	}

	newTab := EditorTab{
		Path:             path,
		FileName:         filepath.Base(path),
		Original:         content,
		Dirty:            false,
		UseCRLF:          hadCRLF,
		OriginalCRLF:     hadCRLF,
		Encoding:         enc,
		OriginalEncoding: enc,
		RemoteSize:       rSize,
		RemoteModTime:    rMod,
		Code:             ce,
	}
	keepTabs = append(keepTabs, newTab)
	activeIdx := len(keepTabs) - 1

	m.Editor = EditorState{
		Path:             path,
		FileName:         filepath.Base(path),
		Original:         content,
		Dirty:            false,
		UseCRLF:          hadCRLF,
		OriginalCRLF:     hadCRLF,
		Encoding:         enc,
		OriginalEncoding: enc,
		RemoteSize:       rSize,
		RemoteModTime:    rMod,
		Code:             ce,
		Tabs:             keepTabs,
		ActiveTab:        activeIdx,
		ExplorerOpen:     keepExplorer,
		ExplorerDir:      keepExpDir,
		ExplorerEntries:  keepExpEntries,
		ExplorerCursor:   keepExpCur,
		ExplorerScroll:   keepExpScroll,
		ExplorerIsGit:    keepExpIsGit,
		OutlineOpen:      keepOutline,
	}
	_, _, _, areaH2 := m.editorDimensions()
	m.Editor.Code.SetSize(m.editorCodeWidth(), areaH2)
	m.refreshEditorSymbols()
	m.syncEditorToTab()
	m.Modal = ModalEditor
}

func (m *Model) saveEditor() bool {
	if m.Editor.Path == "" {
		m.Editor.SaveAsOpen = true
		m.Editor.SaveAsInput = ""
		return false
	}
	val := m.Editor.Code.Value()
	var err error
	if prof, rPath, ok := fs.ParseSFTPPath(m.Editor.Path); ok && m.SFTP != nil {
		if !m.Editor.ForceRemoteOverwrite && !m.Editor.RemoteModTime.IsZero() {
			if sz, mt, serr := m.SFTP.StatRemote(prof, rPath); serr == nil {
				if sz != m.Editor.RemoteSize || !mt.Equal(m.Editor.RemoteModTime) {
					m.Editor.ForceRemoteOverwrite = true
					m.setStatus("⚠ Fichier distant modifié ! Ctrl+S à nouveau pour écraser", true)
					return false
				}
			}
		}
		err = m.SFTP.WriteTextFileWithEncoding(prof, rPath, val, m.Editor.UseCRLF, m.Editor.Encoding)
		if err == nil {
			m.Editor.ForceRemoteOverwrite = false
			if sz, mt, serr := m.SFTP.StatRemote(prof, rPath); serr == nil {
				m.Editor.RemoteSize = sz
				m.Editor.RemoteModTime = mt
			}
		}
	} else if archPath, innerPath, ok := fs.ParseArchivePath(m.Editor.Path); ok {
		err = fs.ArchiveWriteFile(archPath, innerPath, fs.EncodeTextBytes(val, m.Editor.UseCRLF, m.Editor.Encoding))
	} else {
		err = fs.WriteTextFileWithEncoding(m.Editor.Path, val, m.Editor.UseCRLF, m.Editor.Encoding)
	}
	if err != nil {
		m.setStatus("Erreur sauvegarde: "+err.Error(), true)
		return false
	}
	m.Editor.Original = val
	m.Editor.OriginalEncoding = m.Editor.Encoding
	m.Editor.OriginalCRLF = m.Editor.UseCRLF
	m.Editor.Dirty = false
	m.syncEditorToTab()
	m.refreshAll()
	m.setStatus("Enregistré: "+m.Editor.FileName, false)
	return true
}

func (m *Model) autoSaveEditorIfNeeded() {
	if m.AutoSaveOnFocus && m.Modal == ModalEditor && m.Editor.Dirty && m.Editor.Path != "" {
		m.saveEditor()
	}
}

func (m *Model) toggleEditorAutoSave() {
	m.AutoSaveOnFocus = !m.AutoSaveOnFocus
	m.saveSession()
	if m.AutoSaveOnFocus {
		m.setStatus("Sauvegarde: Au changement de focus", false)
	} else {
		m.setStatus("Sauvegarde: Manuelle (Ctrl+S)", false)
	}
}

func (m *Model) toggleEditorEOL() {
	m.Editor.UseCRLF = !m.Editor.UseCRLF
	m.updateEditorDirty()
	eol := "LF"
	if m.Editor.UseCRLF {
		eol = "CRLF"
	}
	m.setStatus("Fin de ligne: "+eol, false)
}

func (m *Model) openWrapLimitInput() {
	m.Editor.WrapLimitOpen = true
	if m.Editor.Code.WrapCol > 0 {
		m.Editor.WrapLimitInput = fmt.Sprintf("%d", m.Editor.Code.WrapCol)
	} else {
		m.Editor.WrapLimitInput = ""
	}
}
func (m *Model) toggleWordWrap() {
	m.Editor.Code.WordWrap = !m.Editor.Code.WordWrap
	m.Editor.Code.ensureVisible()
	if m.Editor.Code.WordWrap {
		if m.Editor.Code.WrapCol > 0 {
			m.setStatus(fmt.Sprintf("Wrap activé (%d car.)", m.Editor.Code.WrapCol), false)
		} else {
			m.setStatus("Wrap activé (auto)", false)
		}
	} else {
		m.setStatus("Retour à la ligne automatique désactivé", false)
	}
}

func (m *Model) toggleWhitespace() {
	m.Editor.Code.ShowWhitespace = !m.Editor.Code.ShowWhitespace
	if m.Editor.Code.ShowWhitespace {
		m.setStatus("Caractères invisibles affichés", false)
	} else {
		m.setStatus("Caractères invisibles masqués", false)
	}
}

func (m *Model) cycleEditorIndent() {
	if !m.Editor.Code.IndentTabs && m.Editor.Code.IndentSize != 4 {
		m.Editor.Code.IndentSize = 4
	} else if !m.Editor.Code.IndentTabs && m.Editor.Code.IndentSize == 4 {
		m.Editor.Code.IndentTabs = true
	} else {
		m.Editor.Code.IndentTabs = false
		m.Editor.Code.IndentSize = 2
	}
	m.setStatus("Indentation: "+m.Editor.Code.IndentLabel(), false)
}

func (m *Model) toggleEditorEncodingMenu() {
	m.Editor.EncodingMenuOpen = !m.Editor.EncodingMenuOpen
	if m.Editor.EncodingMenuOpen {
		m.Editor.EncodingCursor = 0
		for i, enc := range fs.AllTextEncodings {
			if enc == m.Editor.Encoding {
				m.Editor.EncodingCursor = i
				break
			}
		}
	}
}

func (m *Model) applyEditorEncoding(enc fs.TextEncoding) {
	m.Editor.Encoding = enc
	m.Editor.EncodingMenuOpen = false
	m.updateEditorDirty()
	m.setStatus("Encodage: "+enc.Label(), false)
}

func (m *Model) handleEditorModalKey(msg tea.KeyPressMsg) tea.Cmd {
	m.Editor.Dragging = false
	if m.Editor.EncodingMenuOpen {
		switch msg.String() {
		case "esc", "f8":
			m.Editor.EncodingMenuOpen = false
		case "up", "k":
			if m.Editor.EncodingCursor > 0 {
				m.Editor.EncodingCursor--
			}
		case "down", "j":
			if m.Editor.EncodingCursor < len(fs.AllTextEncodings)-1 {
				m.Editor.EncodingCursor++
			}
		case "enter":
			if m.Editor.EncodingCursor >= 0 && m.Editor.EncodingCursor < len(fs.AllTextEncodings) {
				m.applyEditorEncoding(fs.AllTextEncodings[m.Editor.EncodingCursor])
			}
		case "1", "2", "3", "4", "5":
			idx := int(msg.String()[0] - '1')
			if idx >= 0 && idx < len(fs.AllTextEncodings) {
				m.applyEditorEncoding(fs.AllTextEncodings[idx])
			}
		}
		return nil
	}
	if m.Editor.ConfirmClose {
		switch msg.String() {
		case "o", "y", "enter":
			if m.saveEditor() {
				m.Editor.ConfirmClose = false
				m.closeEditorTab(m.Editor.ActiveTab)
			}
		case "t":
			m.SFTPUI.TunnelMode = true
			m.SFTPUI.TunnelAdding = false
			m.SFTPUI.TunnelCursor = 0
		case "n":
			m.Editor.ConfirmClose = false
			m.Editor.Dirty = false
			m.closeEditorTab(m.Editor.ActiveTab)
		case "esc":
			m.Editor.ConfirmClose = false
		}
		return nil
	}

	if m.Editor.DiffOpen {
		_, _, _, areaH := m.editorDimensions()
		maxScroll := len(m.Editor.DiffLines) - areaH
		if maxScroll < 0 {
			maxScroll = 0
		}
		switch msg.String() {
		case "esc", "alt+d":
			m.Editor.DiffOpen = false
		case "up", "k":
			if m.Editor.DiffScroll > 0 {
				m.Editor.DiffScroll--
			}
		case "down", "j":
			if m.Editor.DiffScroll < maxScroll {
				m.Editor.DiffScroll++
			}
		case "pgup":
			m.Editor.DiffScroll -= areaH
			if m.Editor.DiffScroll < 0 {
				m.Editor.DiffScroll = 0
			}
		case "pgdown":
			m.Editor.DiffScroll += areaH
			if m.Editor.DiffScroll > maxScroll {
				m.Editor.DiffScroll = maxScroll
			}
		case "ctrl+s":
			if m.saveEditor() {
				m.Editor.DiffLines = fs.ComputeLineDiffText(m.Editor.Original, m.Editor.Code.Value())
				m.Editor.DiffScroll = 0
			}
		}
		return nil
	}

	if m.Editor.WrapLimitOpen {
		switch msg.String() {
		case "esc":
			m.Editor.WrapLimitOpen = false
		case "enter":
			lim := 0
			fmt.Sscanf(strings.TrimSpace(m.Editor.WrapLimitInput), "%d", &lim)
			if lim < 0 {
				lim = 0
			}
			m.Editor.Code.WrapCol = lim
			m.Editor.Code.WordWrap = true
			m.Editor.Code.ensureVisible()
			m.Editor.WrapLimitOpen = false
			if lim > 0 {
				m.setStatus(fmt.Sprintf("Limite wrap: %d caractères", lim), false)
			} else {
				m.setStatus("Limite wrap: auto (largeur fenêtre)", false)
			}
		case "backspace":
			rs := []rune(m.Editor.WrapLimitInput)
			if len(rs) > 0 {
				m.Editor.WrapLimitInput = string(rs[:len(rs)-1])
			}
		default:
			if msg.Text != "" && msg.Text[0] >= '0' && msg.Text[0] <= '9' {
				m.Editor.WrapLimitInput += msg.Text
			}
		}
		return nil
	}

	if m.Editor.SaveAsOpen {
		switch msg.String() {
		case "esc":
			m.Editor.SaveAsOpen = false
		case "enter":
			name := strings.TrimSpace(m.Editor.SaveAsInput)
			m.Editor.SaveAsOpen = false
			if name == "" {
				return nil
			}
			target := name
			if !filepath.IsAbs(name) && !fs.IsSFTPPath(name) && !fs.IsArchivePath(name) {
				baseDir := m.Editor.ExplorerDir
				if baseDir == "" {
					baseDir = m.activePane().Path
				}
				if fs.IsSFTPPath(baseDir) {
					if prof, rDir, ok := fs.ParseSFTPPath(baseDir); ok {
						target = fs.FormatSFTPPath(prof, stdpath.Join(rDir, name))
					}
				} else {
					target = filepath.Join(baseDir, name)
				}
			}
			m.Editor.Path = target
			m.Editor.FileName = filepath.Base(target)
			m.Editor.Code.Ext = strings.ToLower(filepath.Ext(target))
			if m.saveEditor() {
				m.refreshEditorSymbols()
				if m.Editor.ExplorerOpen && m.Editor.ExplorerDir != "" {
					m.loadEditorExplorer(m.Editor.ExplorerDir)
				}
			}
		case "backspace":
			rs := []rune(m.Editor.SaveAsInput)
			if len(rs) > 0 {
				m.Editor.SaveAsInput = string(rs[:len(rs)-1])
			}
		default:
			if msg.Text != "" {
				m.Editor.SaveAsInput += msg.Text
			}
		}
		return nil
	}

	if m.Editor.GoToLineOpen {
		switch msg.String() {
		case "esc":
			m.Editor.GoToLineOpen = false
		case "enter":
			parts := strings.SplitN(strings.TrimSpace(m.Editor.GoToLineInput), ":", 2)
			lineNum, colNum := 1, 1
			if len(parts) >= 1 && parts[0] != "" {
				fmt.Sscanf(parts[0], "%d", &lineNum)
			}
			if len(parts) == 2 && parts[1] != "" {
				fmt.Sscanf(parts[1], "%d", &colNum)
			}
			m.Editor.Code.GoToLine(lineNum, colNum)
			m.Editor.GoToLineOpen = false
		case "backspace":
			rs := []rune(m.Editor.GoToLineInput)
			if len(rs) > 0 {
				m.Editor.GoToLineInput = string(rs[:len(rs)-1])
			}
		default:
			if msg.Text != "" {
				for _, r := range msg.Text {
					if (r >= '0' && r <= '9') || r == ':' {
						m.Editor.GoToLineInput += string(r)
					}
				}
			}
		}
		return nil
	}

	if m.Editor.SearchOpen {
		switch msg.String() {
		case "esc":
			m.Editor.SearchOpen = false
			m.Editor.Code.PassiveQuery = ""
			return nil
		case "tab":
			if m.Editor.ReplaceMode {
				m.Editor.FocusReplace = !m.Editor.FocusReplace
			}
			return nil
		case "alt+c":
			m.Editor.FindMatchCase = !m.Editor.FindMatchCase
			return nil
		case "alt+r":
			m.Editor.FindRegex = !m.Editor.FindRegex
			return nil
		case "enter":
			if m.Editor.FocusReplace && m.Editor.ReplaceMode {
				if _, err := m.Editor.Code.ReplaceCurrentOpts(m.Editor.FindQuery, m.Editor.ReplaceText, m.Editor.FindMatchCase, m.Editor.FindRegex); err != nil {
					m.setStatus("Regex invalide: "+err.Error(), true)
				}
				m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
			} else {
				ok, err := m.Editor.Code.FindNextOpts(m.Editor.FindQuery, m.Editor.FindMatchCase, m.Editor.FindRegex)
				if err != nil {
					m.setStatus("Regex invalide: "+err.Error(), true)
				} else if !ok {
					m.setStatus("Aucune occurrence trouvée", true)
				}
			}
			return nil
		case "ctrl+r":
			if m.Editor.ReplaceMode {
				if _, err := m.Editor.Code.ReplaceCurrentOpts(m.Editor.FindQuery, m.Editor.ReplaceText, m.Editor.FindMatchCase, m.Editor.FindRegex); err != nil {
					m.setStatus("Regex invalide: "+err.Error(), true)
				}
				m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
			}
			return nil
		case "ctrl+a":
			if m.Editor.ReplaceMode {
				n, err := m.Editor.Code.ReplaceAllOpts(m.Editor.FindQuery, m.Editor.ReplaceText, m.Editor.FindMatchCase, m.Editor.FindRegex)
				if err != nil {
					m.setStatus("Regex invalide: "+err.Error(), true)
				} else {
					m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
					m.setStatus(fmt.Sprintf("%d remplacement(s)", n), false)
				}
			}
			return nil
		case "ctrl+l", "ctrl+shift+l", "ctrl+L", "f2":
			if cnt := m.Editor.Code.StartMultiOccurrencesFor(m.Editor.FindQuery, false); cnt > 0 {
				m.Editor.SearchOpen = false
				m.Editor.Code.PassiveQuery = ""
				m.setStatus(fmt.Sprintf("%d occurrence(s) sélectionnée(s)", cnt), false)
			} else {
				m.setStatus("Aucune occurrence trouvée", true)
			}
			return nil
		case "ctrl+v":
			if txt, err := clipboard.ReadAll(); err == nil && txt != "" {
				single := strings.ReplaceAll(strings.ReplaceAll(txt, "\r\n", " "), "\n", " ")
				if m.Editor.FocusReplace {
					m.Editor.ReplaceText += single
				} else {
					m.Editor.FindQuery += single
				}
			}
			m.Editor.Code.PassiveQuery = m.Editor.FindQuery
			return nil
		case "backspace", "ctrl+h":
			if m.Editor.FocusReplace {
				rs := []rune(m.Editor.ReplaceText)
				if len(rs) > 0 {
					m.Editor.ReplaceText = string(rs[:len(rs)-1])
				}
			} else {
				rs := []rune(m.Editor.FindQuery)
				if len(rs) > 0 {
					m.Editor.FindQuery = string(rs[:len(rs)-1])
				}
			}
			m.Editor.Code.PassiveQuery = m.Editor.FindQuery
			return nil
		default:
			if msg.Text != "" {
				for _, r := range msg.Text {
					if r < 0x20 || r == 0x7f {
						continue
					}
					if m.Editor.FocusReplace {
						m.Editor.ReplaceText += string(r)
					} else {
						m.Editor.FindQuery += string(r)
					}
				}
			} else if msg.Code == tea.KeySpace {
				if m.Editor.FocusReplace {
					m.Editor.ReplaceText += " "
				} else {
					m.Editor.FindQuery += " "
				}
			}
			m.Editor.Code.PassiveQuery = m.Editor.FindQuery
			return nil
		}
	}

	// Explorer inline input mode (newfile / newdir / rename / confirm_del / confirm_empty_rb)
	if m.Editor.ExplorerOpen && m.Editor.ExplorerInputMode != "" {
		if m.Editor.ExplorerInputMode == "confirm_empty_rb" {
			switch msg.String() {
			case "o", "y", "enter":
				m.Editor.ExplorerInputMode = ""
				m.emptyRecycleBinAndRefresh()
			case "n", "esc":
				m.Editor.ExplorerInputMode = ""
			}
			return nil
		}
		if m.Editor.ExplorerInputMode == "confirm_del" {
			switch msg.String() {
			case "o", "y", "enter":
				m.Editor.ExplorerInputMode = ""
				m.deleteExplorerEntry()
			case "n", "esc":
				m.Editor.ExplorerInputMode = ""
			}
			return nil
		}
		switch msg.String() {
		case "esc":
			m.Editor.ExplorerInputMode = ""
			m.Editor.ExplorerInput = ""
		case "enter":
			m.commitExplorerInput()
		case "left":
			if m.Editor.ExplorerInputCursor > 0 {
				m.Editor.ExplorerInputCursor--
			}
		case "right":
			if m.Editor.ExplorerInputCursor < len([]rune(m.Editor.ExplorerInput)) {
				m.Editor.ExplorerInputCursor++
			}
		case "home":
			m.Editor.ExplorerInputCursor = 0
		case "end":
			m.Editor.ExplorerInputCursor = len([]rune(m.Editor.ExplorerInput))
		case "ctrl+v":
			if txt, err := clipboard.ReadAll(); err == nil && txt != "" {
				m.Editor.ExplorerInput = insertAtCursor(m.Editor.ExplorerInput, &m.Editor.ExplorerInputCursor, txt)
			}
		case "backspace", "ctrl+h":
			m.Editor.ExplorerInput = backspaceAtCursor(m.Editor.ExplorerInput, &m.Editor.ExplorerInputCursor)
		case "delete":
			m.Editor.ExplorerInput = deleteAtCursor(m.Editor.ExplorerInput, &m.Editor.ExplorerInputCursor)
		default:
			if msg.Text != "" {
				m.Editor.ExplorerInput = insertAtCursor(m.Editor.ExplorerInput, &m.Editor.ExplorerInputCursor, msg.Text)
			} else if msg.Code == tea.KeySpace {
				m.Editor.ExplorerInput = insertAtCursor(m.Editor.ExplorerInput, &m.Editor.ExplorerInputCursor, " ")
			}
		}
		return nil
	}

	// Explorer panel keyboard navigation when focused
	if m.Editor.ExplorerOpen && m.Editor.ExplorerFocus {
		_, _, _, areaH := m.editorDimensions()
		maxRows := areaH - 2
		if maxRows < 1 {
			maxRows = 1
		}
		switch msg.String() {
		case "esc", "alt+e", "tab":
			m.Editor.ExplorerFocus = false
		case "ctrl+b":
			m.toggleEditorExplorer()
		case "n", "ctrl+n":
			m.startExplorerInput("newfile")
		case "d", "f7":
			m.startExplorerInput("newdir")
		case "r", "f2":
			m.startExplorerInput("rename")
		case "delete":
			m.confirmDeleteExplorerEntry()
		case "g":
			if !m.Editor.ExplorerIsGit {
				return m.initGitFromExplorer()
			}
		case "up", "k":
			if m.Editor.ExplorerCursor > 0 {
				m.Editor.ExplorerCursor--
				if m.Editor.ExplorerCursor < m.Editor.ExplorerScroll {
					m.Editor.ExplorerScroll = m.Editor.ExplorerCursor
				}
			}
		case "down", "j":
			if m.Editor.ExplorerCursor < len(m.Editor.ExplorerEntries)-1 {
				m.Editor.ExplorerCursor++
				if m.Editor.ExplorerCursor >= m.Editor.ExplorerScroll+maxRows {
					m.Editor.ExplorerScroll = m.Editor.ExplorerCursor - maxRows + 1
				}
			}
		case "enter", "right", "l":
			m.openExplorerEntry(m.Editor.ExplorerCursor)
		case "backspace", "left", "h":
			if len(m.Editor.ExplorerEntries) > 0 && m.Editor.ExplorerEntries[0].Name == ".." {
				m.openExplorerEntry(0)
			}
		}
		return nil
	}

	// Outline panel keyboard navigation when focused
	if m.Editor.OutlineOpen && m.Editor.OutlineFocus {
		switch msg.String() {
		case "esc", "alt+o", "tab":
			m.Editor.OutlineFocus = false
		case "ctrl+b":
			m.toggleEditorExplorer()
			return nil
		case "alt+e":
			if !m.Editor.ExplorerOpen {
				m.toggleEditorExplorer()
			} else {
				m.Editor.ExplorerFocus = !m.Editor.ExplorerFocus
			}
			return nil
		case "ctrl+o":
			m.toggleEditorOutline()
		case "up", "k":
			if m.Editor.OutlineCursor > 0 {
				m.Editor.OutlineCursor--
			}
		case "down", "j":
			if m.Editor.OutlineCursor < len(m.Editor.Symbols)-1 {
				m.Editor.OutlineCursor++
			}
		case "enter":
			m.jumpToOutlineSymbol(m.Editor.OutlineCursor)
			m.Editor.OutlineFocus = false
		}
		return nil
	}

	if msg.Code == tea.KeyBackspace {
		m.Editor.Code.Backspace()
		m.updateEditorDirty()
		m.refreshEditorSymbols()
		if m.Editor.CompOpen {
			m.updateEditorCompletions(false)
		}
		return nil
	}

	// Autocomplete popup navigation when open
	if m.Editor.CompOpen {
		switch msg.String() {
		case "esc":
			m.Editor.CompOpen = false
			return nil
		case "down":
			if len(m.Editor.CompItems) > 0 {
				m.Editor.CompIdx = (m.Editor.CompIdx + 1) % len(m.Editor.CompItems)
			}
			return nil
		case "up":
			if len(m.Editor.CompItems) > 0 {
				m.Editor.CompIdx = (m.Editor.CompIdx - 1 + len(m.Editor.CompItems)) % len(m.Editor.CompItems)
			}
			return nil
		case "tab", "enter":
			m.acceptEditorCompletion()
			return nil
		}
	}

	switch msg.String() {
	case "ctrl+a":
		m.Editor.CompOpen = false
		m.Editor.Code.SelectAll()
		m.setStatus("Tout le texte sélectionné", false)
		return nil
	case "ctrl+c":
		if m.Editor.Code.HasSelection() {
			if err := clipboard.WriteAll(m.Editor.Code.SelectedText()); err != nil {
				m.setStatus("Erreur copie: "+err.Error(), true)
			} else {
				m.setStatus("Sélection copiée", false)
			}
			return nil
		}
		if !m.Editor.Code.MultiActive && m.Editor.Code.Row >= 0 && m.Editor.Code.Row < len(m.Editor.Code.Lines) {
			lineTxt := string(m.Editor.Code.Lines[m.Editor.Code.Row]) + "\n"
			if err := clipboard.WriteAll(lineTxt); err != nil {
				m.setStatus("Erreur copie: "+err.Error(), true)
			} else {
				m.setStatus("Ligne copiée", false)
			}
			return nil
		}
	case "ctrl+x":
		if m.Editor.Code.HasSelection() {
			if err := clipboard.WriteAll(m.Editor.Code.SelectedText()); err != nil {
				m.setStatus("Erreur copie: "+err.Error(), true)
			} else {
				m.Editor.Code.DeleteSelection()
				m.updateEditorDirty()
				m.refreshEditorSymbols()
				m.setStatus("Sélection coupée", false)
			}
			return nil
		}
		if !m.Editor.Code.MultiActive && m.Editor.Code.Row >= 0 && m.Editor.Code.Row < len(m.Editor.Code.Lines) {
			lineTxt := string(m.Editor.Code.Lines[m.Editor.Code.Row]) + "\n"
			if err := clipboard.WriteAll(lineTxt); err != nil {
				m.setStatus("Erreur coupe: "+err.Error(), true)
			} else {
				m.Editor.Code.DeleteLine()
				m.updateEditorDirty()
				m.refreshEditorSymbols()
				m.setStatus("Ligne coupée", false)
			}
			return nil
		}
	case "ctrl+v":
		if txt, err := clipboard.ReadAll(); err == nil && txt != "" {
			m.Editor.CompOpen = false
			m.Editor.Code.Paste(txt)
			m.updateEditorDirty()
			m.refreshEditorSymbols()
		}
		return nil
	case "alt+j":
		m.Editor.CompOpen = false
		if cnt := m.Editor.Code.AddNextOccurrence(); cnt > 0 {
			m.setStatus(fmt.Sprintf("%d curseur(s) actif(s)", cnt), false)
		} else {
			m.setStatus("Aucun mot sous le curseur", true)
		}
		return nil
	case "ctrl+]", "alt+m":
		if !m.Editor.Code.JumpToMatchingBracket() {
			m.setStatus("Aucune paire correspondante", true)
		}
		return nil
	case "alt+a":
		m.toggleEditorAutoSave()
		return nil
	case "alt+l":
		m.toggleEditorEOL()
		return nil
	case "alt+z":
		m.toggleWordWrap()
		return nil
	case "alt+shift+z", "alt+Z":
		m.openWrapLimitInput()
		return nil
	case "alt+i":
		m.toggleWhitespace()
		return nil
	case "alt+t":
		m.cycleEditorIndent()
		return nil
	case "alt+shift+s":
		if cnt := m.Editor.Code.SortLines(false); cnt > 0 {
			m.updateEditorDirty()
			m.refreshEditorSymbols()
			m.setStatus(fmt.Sprintf("%d ligne(s) triée(s)", cnt), false)
		}
		return nil
	case "alt+u":
		if cnt := m.Editor.Code.SortLines(true); cnt > 0 {
			m.updateEditorDirty()
			m.refreshEditorSymbols()
			m.setStatus(fmt.Sprintf("%d ligne(s) triée(s) et dédoublonnée(s)", cnt), false)
		}
		return nil
	case "ctrl+t":
		m.newEditorTab()
		return nil
	case "ctrl+w":
		m.closeEditorTab(m.Editor.ActiveTab)
		return nil
	case "ctrl+tab", "alt+right", "alt+pgdn":
		if len(m.Editor.Tabs) > 1 {
			m.switchEditorTab((m.Editor.ActiveTab + 1) % len(m.Editor.Tabs))
		}
		return nil
	case "ctrl+shift+tab", "alt+left", "alt+pgup":
		if len(m.Editor.Tabs) > 1 {
			m.switchEditorTab((m.Editor.ActiveTab - 1 + len(m.Editor.Tabs)) % len(m.Editor.Tabs))
		}
		return nil
	case "ctrl+shift+l", "ctrl+L", "f2":
		m.Editor.CompOpen = false
		if cnt := m.Editor.Code.StartMultiOccurrences(); cnt > 0 {
			m.setStatus(fmt.Sprintf("%d occurrence(s) sélectionnée(s)", cnt), false)
		} else {
			m.setStatus("Aucun mot sous le curseur", true)
		}
		return nil
	case "ctrl+b":
		m.autoSaveEditorIfNeeded()
		m.toggleEditorExplorer()
		return nil
	case "alt+e":
		m.autoSaveEditorIfNeeded()
		if !m.Editor.ExplorerOpen {
			m.toggleEditorExplorer()
		} else {
			m.Editor.ExplorerFocus = !m.Editor.ExplorerFocus
		}
		return nil
	case "ctrl+o":
		m.autoSaveEditorIfNeeded()
		m.toggleEditorOutline()
		return nil
	case "alt+o":
		m.autoSaveEditorIfNeeded()
		if !m.Editor.OutlineOpen {
			m.toggleEditorOutline()
		}
		if m.Editor.OutlineOpen {
			m.Editor.OutlineFocus = !m.Editor.OutlineFocus
		}
		return nil
	case "ctrl+space":
		return m.updateEditorCompletions(true)
	case "ctrl+s":
		m.saveEditor()
		return nil
	case "f8":
		m.toggleEditorEncodingMenu()
		return nil
	case "ctrl+z":
		m.Editor.Code.Undo()
		m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
		m.refreshEditorSymbols()
		return nil
	case "ctrl+y":
		m.Editor.Code.Redo()
		m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
		m.refreshEditorSymbols()
		return nil
	case "alt+shift+f":
		m.Editor.CompOpen = false
		if lbl, err := m.Editor.Code.FormatBuffer(); err != nil {
			m.setStatus("Formatage: "+err.Error(), true)
		} else {
			m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
			m.refreshEditorSymbols()
			m.setStatus(lbl, false)
		}
		return nil
	case "alt+up":
		m.Editor.Code.MoveLines(false)
		m.Editor.CompOpen = false
	case "alt+down":
		m.Editor.Code.MoveLines(true)
		m.Editor.CompOpen = false
	case "ctrl+backspace":
		m.Editor.Code.DeleteWordBackward()
	case "ctrl+left":
		m.Editor.Code.MoveWordLeft()
		m.Editor.CompOpen = false
	case "ctrl+right":
		m.Editor.Code.MoveWordRight()
		m.Editor.CompOpen = false
	case "ctrl+shift+left":
		m.Editor.Code.SelectMoveWordLeft()
		m.Editor.CompOpen = false
	case "ctrl+shift+right":
		m.Editor.Code.SelectMoveWordRight()
		m.Editor.CompOpen = false
	case "ctrl+g":
		m.Editor.CompOpen = false
		m.Editor.SearchOpen = false
		m.Editor.Code.PassiveQuery = ""
		m.Editor.GoToLineOpen = true
		m.Editor.GoToLineInput = ""
		return nil
	case "alt+d":
		m.Editor.CompOpen = false
		m.Editor.DiffOpen = !m.Editor.DiffOpen
		if m.Editor.DiffOpen {
			m.Editor.DiffLines = fs.ComputeLineDiffText(m.Editor.Original, m.Editor.Code.Value())
			m.Editor.DiffScroll = 0
		}
		return nil
	case "ctrl+f":
		m.Editor.CompOpen = false
		m.Editor.SearchOpen = true
		m.Editor.ReplaceMode = false
		m.Editor.FocusReplace = false
		m.Editor.Code.PassiveQuery = m.Editor.FindQuery
		return nil
	case "ctrl+h":
		m.Editor.CompOpen = false
		m.Editor.SearchOpen = true
		m.Editor.ReplaceMode = true
		m.Editor.FocusReplace = false
		m.Editor.Code.PassiveQuery = m.Editor.FindQuery
		return nil
	case "esc":
		if m.Editor.Code.HasSelection() {
			m.Editor.Code.ClearSelection()
			return nil
		}
		if m.Editor.Code.MultiActive {
			m.Editor.Code.ClearMultiOccurrences()
			return nil
		}
		m.autoSaveEditorIfNeeded()
		if m.Editor.Dirty {
			m.Editor.ConfirmClose = true
			return nil
		}
		m.Modal = ModalNone
		return nil
	case "ctrl+d":
		m.Editor.Code.AllSelected = false
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.DuplicateLine()
	case "alt+k":
		m.Editor.Code.AllSelected = false
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.DeleteLine()
	case "ctrl+k", "ctrl+/", "ctrl+_", "ctrl+:", "alt+/", "alt+:":
		m.Editor.Code.AllSelected = false
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.ToggleComment()
	case "shift+tab":
		m.Editor.Code.IndentLines(true)
	case "tab":
		if m.Editor.Code.MultiActive {
			m.Editor.Code.ClearMultiOccurrences()
			return nil
		}
		if m.Editor.Code.HasSelection() {
			m.Editor.Code.IndentLines(false)
		} else {
			m.Editor.Code.InsertString("  ")
		}
	case "shift+left":
		m.Editor.Code.SelectMoveLeft()
		m.Editor.CompOpen = false
	case "shift+right":
		m.Editor.Code.SelectMoveRight()
		m.Editor.CompOpen = false
	case "shift+up":
		m.Editor.Code.SelectMoveUp(1)
		m.Editor.CompOpen = false
	case "shift+down":
		m.Editor.Code.SelectMoveDown(1)
		m.Editor.CompOpen = false
	case "shift+home":
		m.Editor.Code.SelectMoveHome()
		m.Editor.CompOpen = false
	case "shift+end":
		m.Editor.Code.SelectMoveEnd()
		m.Editor.CompOpen = false
	case "enter":
		if m.Editor.Code.MultiActive {
			m.Editor.Code.ClearMultiOccurrences()
			return nil
		}
		m.Editor.Code.InsertNewline()
		m.Editor.CompOpen = false
	case "backspace":
		m.Editor.Code.Backspace()
	case "delete":
		m.Editor.Code.Delete()
	case "left":
		if m.Editor.Code.MultiActive {
			m.Editor.Code.MultiMoveLeft()
			return nil
		}
		m.Editor.Code.MoveLeft()
		m.Editor.CompOpen = false
	case "right":
		if m.Editor.Code.MultiActive {
			m.Editor.Code.MultiMoveRight()
			return nil
		}
		m.Editor.Code.MoveRight()
		m.Editor.CompOpen = false
	case "up":
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.MoveUp(1)
		m.Editor.CompOpen = false
	case "down":
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.MoveDown(1)
		m.Editor.CompOpen = false
	case "home":
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.MoveHome()
		m.Editor.CompOpen = false
	case "end":
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.MoveEnd()
		m.Editor.CompOpen = false
	case "pgup":
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.MoveUp(m.Editor.Code.Height)
		m.Editor.CompOpen = false
	case "pgdown":
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.MoveDown(m.Editor.Code.Height)
		m.Editor.CompOpen = false
	case "ctrl+home":
		m.Editor.Code.AllSelected = false
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.Row = 0
		m.Editor.Code.Col = 0
		m.Editor.Code.ensureVisible()
		m.Editor.CompOpen = false
	case "ctrl+end":
		m.Editor.Code.AllSelected = false
		m.Editor.Code.ClearMultiOccurrences()
		m.Editor.Code.Row = len(m.Editor.Code.Lines) - 1
		m.Editor.Code.MoveEnd()
		m.Editor.CompOpen = false
	default:
		typedIdent := false
		if msg.Text != "" {
			for _, r := range msg.Text {
				if r == '\b' || r == '\x7f' {
					m.Editor.Code.Backspace()
				} else {
					m.Editor.Code.InsertRune(r)
					if isIdentChar(r) {
						typedIdent = true
					} else {
						m.Editor.CompOpen = false
					}
				}
			}
		} else if msg.Code == tea.KeySpace {
			m.Editor.Code.InsertRune(' ')
			m.Editor.CompOpen = false
		}
		if typedIdent && !m.Editor.Code.MultiActive {
			m.refreshEditorSymbols()
			m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
			return m.updateEditorCompletions(false)
		}
	}

	m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
	m.refreshEditorSymbols()
	return nil
}

func (m *Model) openDiskUsageModal(root string) tea.Cmd {
	if fs.IsSFTPPath(root) || root == fs.RecycleBinPath {
		m.setStatus("Analyseur disponible uniquement sur les dossiers locaux", true)
		return nil
	}
	if m.DiskUsage.Cancel != nil {
		m.DiskUsage.Cancel()
	}
	m.DiskUsage.Seq++
	seq := m.DiskUsage.Seq
	ctx, cancel := context.WithCancel(context.Background())
	m.DiskUsage = DiskUsageState{
		Root:     root,
		Scanning: true,
		Cancel:   cancel,
		Seq:      seq,
	}
	m.Modal = ModalDiskUsage
	return func() tea.Msg {
		items, total, err := fs.ScanDiskUsage(ctx, root)
		return diskUsageMsg{Seq: seq, Items: items, Total: total, Err: err}
	}
}

func (m *Model) handleDiskUsageKey(msg tea.KeyPressMsg) tea.Cmd {
	bh := 24
	if bh > m.Height-2 {
		bh = m.Height - 2
	}
	listH := bh - 7
	if listH < 3 {
		listH = 3
	}
	switch msg.String() {
	case "esc", "q":
		if m.DiskUsage.Cancel != nil {
			m.DiskUsage.Cancel()
			m.DiskUsage.Cancel = nil
		}
		m.Modal = ModalNone
	case "up", "k":
		if m.DiskUsage.Cursor > 0 {
			m.DiskUsage.Cursor--
			if m.DiskUsage.Cursor < m.DiskUsage.Scroll {
				m.DiskUsage.Scroll = m.DiskUsage.Cursor
			}
		}
	case "down", "j":
		if m.DiskUsage.Cursor < len(m.DiskUsage.Items)-1 {
			m.DiskUsage.Cursor++
			if m.DiskUsage.Cursor >= m.DiskUsage.Scroll+listH {
				m.DiskUsage.Scroll = m.DiskUsage.Cursor - listH + 1
			}
		}
	case "backspace", "left":
		parent := filepath.Dir(m.DiskUsage.Root)
		if parent != m.DiskUsage.Root {
			return m.openDiskUsageModal(parent)
		}
	case "enter":
		if m.DiskUsage.Cursor >= 0 && m.DiskUsage.Cursor < len(m.DiskUsage.Items) {
			it := m.DiskUsage.Items[m.DiskUsage.Cursor]
			if it.IsDir {
				return m.openDiskUsageModal(it.Path)
			}
		}
	}
	return nil
}

var defaultPSCmds = []string{
	"Get-ChildItem", "Get-Content", "Get-Command", "Get-Process", "Get-Service",
	"Get-Location", "Set-Location", "Get-Item", "New-Item", "Remove-Item",
	"Copy-Item", "Move-Item", "Rename-Item", "Select-String", "Where-Object",
	"ForEach-Object", "Sort-Object", "Select-Object", "Format-Table", "Format-List",
	"Test-Path", "Test-Connection", "Invoke-WebRequest", "Invoke-RestMethod",
	"Clear-Host", "Write-Output", "git", "go", "python", "node", "npm", "pwsh",
	"ls", "dir", "cat", "rm", "cp", "mv", "mkdir", "pwd", "echo", "curl", "ssh",
}

func (m *Model) openShellModal() tea.Cmd {
	m.Shell = ShellState{
		HistIdx: len(m.ShellHistory),
	}
	m.Input.Prompt = ": "
	m.Input.CharLimit = 512
	m.Input.SetWidth(60)
	m.Input.SetValue("")
	m.Input.Focus()
	m.Modal = ModalShellCmd
	if len(m.ShellCmdCache) == 0 {
		m.ShellCmdCache = append([]string(nil), defaultPSCmds...)
		return func() tea.Msg {
			cmd := exec.Command("pwsh", "-NoProfile", "-Command", "Get-Command -CommandType Cmdlet,Function,Alias | Select-Object -ExpandProperty Name | Sort-Object -Unique")
			if _, err := exec.LookPath("pwsh"); err != nil {
				cmd = exec.Command("powershell", "-NoProfile", "-Command", "Get-Command -CommandType Cmdlet,Function,Alias | Select-Object -ExpandProperty Name | Sort-Object -Unique")
			}
			out, err := cmd.Output()
			if err != nil {
				return nil
			}
			lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
			seen := make(map[string]bool)
			var cmds []string
			for _, d := range defaultPSCmds {
				seen[strings.ToLower(d)] = true
				cmds = append(cmds, d)
			}
			for _, l := range lines {
				l = strings.TrimSpace(l)
				if l != "" && !seen[strings.ToLower(l)] {
					seen[strings.ToLower(l)] = true
					cmds = append(cmds, l)
				}
			}
			return psCmdCacheMsg{Cmds: cmds}
		}
	}
	return nil
}

var psCommonFlags = []string{
	"-ItemType", "-Path", "-LiteralPath", "-Name", "-Value", "-Destination",
	"-Force", "-Recurse", "-Filter", "-Include", "-Exclude", "-Depth",
	"-ErrorAction", "-PassThru", "-Confirm", "-WhatIf", "-Encoding",
	"-Raw", "-Tail", "-Wait", "-Newest", "-First", "-Last", "-Property",
	"-Pattern", "-CaseSensitive", "-Quiet", "-FullName", "-Directory", "-File",
	"-Hidden", "-Container", "-NoNewline", "-Append", "-ExecutionPolicy",
}

var psParamValues = map[string][]string{
	"-itemtype":        {"Directory", "File", "SymbolicLink", "Junction", "HardLink"},
	"-erroraction":     {"SilentlyContinue", "Stop", "Continue", "Ignore", "Inquire"},
	"-encoding":        {"utf8", "utf8NoBOM", "ascii", "unicode", "default"},
	"-executionpolicy": {"Bypass", "RemoteSigned", "AllSigned", "Restricted", "Unrestricted"},
}

func (m *Model) updateShellSuggestions() {
	val := m.Input.Value()
	m.Shell.Suggestions = nil
	m.Shell.SuggIdx = 0
	if strings.TrimSpace(val) == "" {
		return
	}
	lastSpace := strings.LastIndexByte(val, ' ')
	if lastSpace == -1 {
		// Complete command/alias name
		q := strings.ToLower(val)
		var prefixMatches, subMatches []string
		for _, c := range m.ShellCmdCache {
			cl := strings.ToLower(c)
			if strings.HasPrefix(cl, q) {
				prefixMatches = append(prefixMatches, c)
			} else if len(subMatches) < 6 && strings.Contains(cl, q) {
				subMatches = append(subMatches, c)
			}
			if len(prefixMatches) >= 8 {
				break
			}
		}
		m.Shell.Suggestions = append(prefixMatches, subMatches...)
		if len(m.Shell.Suggestions) > 8 {
			m.Shell.Suggestions = m.Shell.Suggestions[:8]
		}
		return
	}

	tok := val[lastSpace+1:]
	q := strings.ToLower(tok)

	// 1. Flag/parameter completion (-ItemType, -Force, etc.)
	if strings.HasPrefix(tok, "-") {
		for _, fl := range psCommonFlags {
			if strings.HasPrefix(strings.ToLower(fl), q) {
				m.Shell.Suggestions = append(m.Shell.Suggestions, fl)
				if len(m.Shell.Suggestions) >= 8 {
					break
				}
			}
		}
		return
	}

	// 2. Parameter value completion (e.g. -ItemType Directory)
	fields := strings.Fields(val[:lastSpace])
	if len(fields) > 0 {
		prevTok := strings.ToLower(fields[len(fields)-1])
		if vals, ok := psParamValues[prevTok]; ok {
			for _, v := range vals {
				if q == "" || strings.HasPrefix(strings.ToLower(v), q) {
					m.Shell.Suggestions = append(m.Shell.Suggestions, v)
				}
			}
			if len(m.Shell.Suggestions) > 0 {
				return
			}
		}
	}

	// 3. Complete local file/folder path for argument token
	dir := m.activePane().Path
	if fs.IsSFTPPath(dir) || dir == fs.RecycleBinPath {
		return
	}
	subDir := ""
	basePrefix := tok
	if idx := strings.LastIndexAny(tok, `/\`); idx != -1 {
		subDir = tok[:idx+1]
		basePrefix = tok[idx+1:]
	}
	searchDir := dir
	if subDir != "" {
		searchDir = filepath.Join(dir, subDir)
	}
	des, err := os.ReadDir(searchDir)
	if err != nil {
		return
	}
	bq := fs.FoldAccents(basePrefix)
	for _, de := range des {
		name := de.Name()
		if bq == "" || strings.HasPrefix(fs.FoldAccents(name), bq) {
			cand := subDir + name
			if de.IsDir() {
				cand += string(filepath.Separator)
			}
			m.Shell.Suggestions = append(m.Shell.Suggestions, cand)
			if len(m.Shell.Suggestions) >= 8 {
				break
			}
		}
	}
}

func (m *Model) tabExpand2Cmd(input string) tea.Cmd {
	dir := m.activePane().Path
	if fs.IsSFTPPath(dir) || dir == fs.RecycleBinPath {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home
		}
	}
	return func() tea.Msg {
		escaped := strings.ReplaceAll(input, "'", "''")
		ps := fmt.Sprintf("(TabExpansion2 -inputScript '%s' -cursorColumn %d).CompletionMatches | Select-Object -First 8 -ExpandProperty CompletionText", escaped, len([]rune(input)))
		cmd := exec.Command("pwsh", "-NoProfile", "-Command", ps)
		if _, err := exec.LookPath("pwsh"); err != nil {
			cmd = exec.Command("powershell", "-NoProfile", "-Command", ps)
		}
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			return nil
		}
		lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(string(out)), "\r\n", "\n"), "\n")
		var matches []string
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if l != "" {
				matches = append(matches, l)
			}
		}
		if len(matches) == 0 {
			return nil
		}
		return psTabExpandMsg{Input: input, Matches: matches}
	}
}

func (m *Model) applyShellCompletion(delta int) {
	if len(m.Shell.Suggestions) == 0 {
		m.updateShellSuggestions()
	}
	if len(m.Shell.Suggestions) == 0 {
		return
	}
	n := len(m.Shell.Suggestions)
	sugg := m.Shell.Suggestions[m.Shell.SuggIdx%n]
	m.Shell.SuggIdx = (m.Shell.SuggIdx + delta + n) % n

	val := m.Input.Value()
	if lastSpace := strings.LastIndexByte(val, ' '); lastSpace == -1 {
		m.Input.SetValue(sugg)
	} else {
		if strings.Contains(sugg, " ") && !strings.HasPrefix(sugg, `"`) {
			sugg = `"` + sugg + `"`
		}
		m.Input.SetValue(val[:lastSpace+1] + sugg)
	}
	m.Input.CursorEnd()
}

func (m *Model) handleShellModalKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.Modal = ModalNone
		m.Input.Blur()
		return nil
	case "tab":
		if len(m.Shell.Suggestions) == 0 && strings.Contains(m.Input.Value(), " ") {
			return m.tabExpand2Cmd(m.Input.Value())
		}
		m.applyShellCompletion(1)
		return nil
	case "shift+tab":
		m.applyShellCompletion(-1)
		return nil
	case "ctrl+up":
		if len(m.ShellHistory) > 0 && m.Shell.HistIdx > 0 {
			m.Shell.HistIdx--
			m.Input.SetValue(m.ShellHistory[m.Shell.HistIdx])
			m.Input.CursorEnd()
			m.updateShellSuggestions()
		}
		return nil
	case "ctrl+down":
		if m.Shell.HistIdx < len(m.ShellHistory)-1 {
			m.Shell.HistIdx++
			m.Input.SetValue(m.ShellHistory[m.Shell.HistIdx])
			m.Input.CursorEnd()
			m.updateShellSuggestions()
		} else {
			m.Shell.HistIdx = len(m.ShellHistory)
			m.Input.SetValue("")
			m.updateShellSuggestions()
		}
		return nil
	case "up":
		if m.Shell.Scroll > 0 {
			m.Shell.Scroll--
		}
		return nil
	case "down":
		if m.Shell.Scroll < len(m.Shell.Output)-1 {
			m.Shell.Scroll++
		}
		return nil
	case "enter":
		cmdText := strings.TrimSpace(m.Input.Value())
		if cmdText == "" {
			return nil
		}
		m.ShellHistory = append(m.ShellHistory, cmdText)
		m.Shell.HistIdx = len(m.ShellHistory)
		m.Input.SetValue("")
		m.Shell.Suggestions = nil
		m.Shell.Running = true
		m.Shell.HasRun = true
		m.Shell.Output = nil
		m.Shell.Err = ""
		m.Shell.Scroll = 0
		dir := m.activePane().Path
		if fs.IsSFTPPath(dir) || dir == fs.RecycleBinPath {
			if home, err := os.UserHomeDir(); err == nil {
				dir = home
			}
		}
		return func() tea.Msg {
			psScript := "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8; if ($PSStyle) { $PSStyle.OutputRendering = 'PlainText' }; " + cmdText
			cmd := exec.Command("pwsh", "-NoProfile", "-Command", psScript)
			if _, err := exec.LookPath("pwsh"); err != nil {
				cmd = exec.Command("powershell", "-NoProfile", "-Command", psScript)
			}
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			clean := ansiEscapeRe.ReplaceAllString(string(out), "")
			clean = strings.ReplaceAll(clean, "\r\n", "\n")
			clean = strings.ReplaceAll(clean, "\t", "  ")
			lines := strings.Split(strings.TrimRight(clean, "\n"), "\n")
			errStr := ""
			if err != nil {
				errStr = err.Error()
			}
			return shellOutputMsg{Lines: lines, Err: errStr}
		}
	}
	prev := m.Input.Value()
	var cmd tea.Cmd
	m.Input, cmd = m.Input.Update(msg)
	if m.Input.Value() != prev {
		m.updateShellSuggestions()
	}
	return cmd
}

func (m *Model) returnTabsFromSFTP(profName string) {
	fallback := "."
	if home, err := os.UserHomeDir(); err == nil {
		fallback = home
	} else if wd, err := os.Getwd(); err == nil {
		fallback = wd
	}
	for g := 0; g < 2; g++ {
		for _, tp := range m.TabGroups[g] {
			if prof, _, ok := fs.ParseSFTPPath(tp.Path); ok && prof == profName {
				localTarget := fallback
				for i := len(tp.History) - 1; i >= 0; i-- {
					if !fs.IsSFTPPath(tp.History[i]) {
						localTarget = tp.History[i]
						break
					}
				}
				tp.Navigate(localTarget)
			}
		}
	}
}

func (m *Model) openSFTPModal() {
	m.SFTPUI = SFTPUIState{
		Profiles: fs.LoadSFTPProfiles(),
		EditIdx:  -1,
	}
	m.Modal = ModalSFTP
}

func (m *Model) openSFTPEditForm(idx int) {
	if idx < 0 || idx >= len(m.SFTPUI.Profiles) {
		return
	}
	p := m.SFTPUI.Profiles[idx]
	portStr := "22"
	if p.Port > 0 {
		portStr = fmt.Sprintf("%d", p.Port)
	}
	m.SFTPUI.Adding = true
	m.SFTPUI.EditIdx = idx
	m.SFTPUI.FieldIdx = 0
	inMemPass := ""
	if m.SFTPPasswords != nil {
		inMemPass = m.SFTPPasswords[p.Name]
	}
	m.SFTPUI.Fields = [6]string{p.Name, p.Host, portStr, p.User, p.KeyPath, inMemPass}
	m.SFTPUI.FieldCursor = len([]rune(m.SFTPUI.Fields[0]))
}

func insertAtCursor(s string, cur *int, ins string) string {
	rs := []rune(s)
	c := *cur
	if c < 0 || c > len(rs) {
		c = len(rs)
	}
	var clean []rune
	for _, r := range ins {
		if r >= 0x20 && r != 0x7f {
			clean = append(clean, r)
		}
	}
	if len(clean) == 0 {
		return s
	}
	out := make([]rune, 0, len(rs)+len(clean))
	out = append(out, rs[:c]...)
	out = append(out, clean...)
	out = append(out, rs[c:]...)
	*cur = c + len(clean)
	return string(out)
}

func backspaceAtCursor(s string, cur *int) string {
	rs := []rune(s)
	c := *cur
	if c < 0 || c > len(rs) {
		c = len(rs)
	}
	if c == 0 {
		return s
	}
	out := make([]rune, 0, len(rs)-1)
	out = append(out, rs[:c-1]...)
	out = append(out, rs[c:]...)
	*cur = c - 1
	return string(out)
}

func deleteAtCursor(s string, cur *int) string {
	rs := []rune(s)
	c := *cur
	if c < 0 || c >= len(rs) {
		return s
	}
	out := make([]rune, 0, len(rs)-1)
	out = append(out, rs[:c]...)
	out = append(out, rs[c+1:]...)
	return string(out)
}

func (m *Model) connectedSFTPProfiles() []string {
	var out []string
	for _, p := range m.SFTPUI.Profiles {
		if m.SFTP != nil && m.SFTP.IsConnected(p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}

func (m *Model) handlePasteMsg(msg tea.PasteMsg) tea.Cmd {
	txt := msg.Content
	single := strings.ReplaceAll(strings.ReplaceAll(txt, "\r\n", " "), "\n", " ")
	switch m.Modal {
	case ModalEditor:
		if m.Editor.ConfirmClose {
			return nil
		}
		if m.Editor.ExplorerOpen && m.Editor.ExplorerInputMode != "" {
			m.Editor.ExplorerInput = insertAtCursor(m.Editor.ExplorerInput, &m.Editor.ExplorerInputCursor, single)
			return nil
		}
		if m.Editor.WrapLimitOpen {
			for _, r := range single {
				if r >= '0' && r <= '9' {
					m.Editor.WrapLimitInput += string(r)
				}
			}
			return nil
		}
		if m.Editor.SaveAsOpen {
			m.Editor.SaveAsInput += single
			return nil
		}
		if m.Editor.GoToLineOpen {
			for _, r := range single {
				if (r >= '0' && r <= '9') || r == ':' {
					m.Editor.GoToLineInput += string(r)
				}
			}
			return nil
		}
		if m.Editor.SearchOpen {
			if m.Editor.FocusReplace {
				m.Editor.ReplaceText += single
			} else {
				m.Editor.FindQuery += single
				m.Editor.Code.PassiveQuery = m.Editor.FindQuery
			}
			return nil
		}
		m.Editor.CompOpen = false
		m.Editor.Code.Paste(txt)
		m.Editor.Dirty = m.Editor.Code.Value() != m.Editor.Original
		m.refreshEditorSymbols()
		m.rebuildLayout()
		return nil

	case ModalSFTP:
		if m.SFTPUI.TunnelMode && m.SFTPUI.TunnelAdding && m.SFTPUI.TunnelFieldIdx >= 2 {
			fi := m.SFTPUI.TunnelFieldIdx - 2
			m.SFTPUI.TunnelFields[fi] = insertAtCursor(m.SFTPUI.TunnelFields[fi], &m.SFTPUI.FieldCursor, single)
		} else if m.SFTPUI.PassMode {
			m.SFTPUI.Password = insertAtCursor(m.SFTPUI.Password, &m.SFTPUI.FieldCursor, single)
		} else if m.SFTPUI.Adding {
			m.SFTPUI.Fields[m.SFTPUI.FieldIdx] = insertAtCursor(m.SFTPUI.Fields[m.SFTPUI.FieldIdx], &m.SFTPUI.FieldCursor, single)
		}
		return nil

	case ModalGit:
		if m.GitUI.InputMode != "" {
			m.GitUI.Input += single
		}
		return nil

	case ModalCmdPalette:
		m.Palette.Query += single
		m.filterPalette()
		return nil

	case ModalBulkRename:
		switch m.BulkRename.FieldIdx {
		case 0:
			m.BulkRename.Find += single
		case 1:
			m.BulkRename.Replace += single
		case 2:
			m.BulkRename.Prefix += single
		case 3:
			m.BulkRename.Suffix += single
		}
		return nil

	case ModalFilter, ModalSearch, ModalShellCmd, ModalGoToPath, ModalRename, ModalMkdir, ModalNewFile, ModalCompressCustom, ModalOpenWithCustom, ModalChmod, ModalTheme:
		prev := m.Input.Value()
		var cmd tea.Cmd
		m.Input, cmd = m.Input.Update(msg)
		if m.Modal == ModalFilter {
			m.activePane().FilterText = m.Input.Value()
			m.activePane().ApplyFilter()
		} else if m.Modal == ModalSearch && m.Input.Value() != prev {
			return tea.Batch(cmd, m.triggerSearch())
		} else if m.Modal == ModalShellCmd && m.Input.Value() != prev {
			m.updateShellSuggestions()
		}
		return cmd
	}

	if m.Modal == ModalNone && m.Term.Open && m.Term.Focused {
		m.Term.Input += single
		m.rebuildLayout()
	}
	return nil
}

func (m *Model) connectSFTPProfile(prof fs.SFTPProfile, pass string) tea.Cmd {
	if pass == "" && m.SFTPPasswords != nil {
		pass = m.SFTPPasswords[prof.Name]
	}
	m.SFTPUI.Connecting = true
	m.SFTPUI.ConnectErr = ""
	m.SFTPUI.ConnectProf = prof
	m.Modal = ModalSFTPStatus
	m.setStatus("Connexion SFTP à "+prof.Name+"...", false)
	return func() tea.Msg {
		err := m.SFTP.Connect(prof, pass)
		return sftpConnectMsg{Profile: prof, Err: err}
	}
}

func (m *Model) handleSFTPModalKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.SFTPUI.TunnelMode {
		tunnels := m.SFTP.ListTunnels()
		if m.SFTPUI.TunnelAdding {
			kinds := []fs.TunnelKind{fs.TunnelLocal, fs.TunnelRemote, fs.TunnelDynamic}
			connProfs := m.connectedSFTPProfiles()
			maxF := 3
			if kinds[m.SFTPUI.TunnelKindIdx] == fs.TunnelDynamic {
				maxF = 2
			}
			syncTunnelCursor := func() {
				if m.SFTPUI.TunnelFieldIdx >= 2 {
					m.SFTPUI.FieldCursor = len([]rune(m.SFTPUI.TunnelFields[m.SFTPUI.TunnelFieldIdx-2]))
				}
			}
			switch msg.String() {
			case "esc":
				m.SFTPUI.TunnelAdding = false
			case "tab", "down":
				m.SFTPUI.TunnelFieldIdx = (m.SFTPUI.TunnelFieldIdx + 1) % (maxF + 1)
				syncTunnelCursor()
			case "up":
				m.SFTPUI.TunnelFieldIdx = (m.SFTPUI.TunnelFieldIdx + maxF) % (maxF + 1)
				syncTunnelCursor()
			case "home":
				if m.SFTPUI.TunnelFieldIdx >= 2 {
					m.SFTPUI.FieldCursor = 0
				}
			case "end":
				syncTunnelCursor()
			case "left", "right", " ":
				if m.SFTPUI.TunnelFieldIdx == 0 {
					if len(connProfs) > 1 {
						idx := 0
						for i, p := range connProfs {
							if p == m.SFTPUI.TunnelProfile {
								idx = i
								break
							}
						}
						if msg.String() == "left" {
							idx = (idx + len(connProfs) - 1) % len(connProfs)
						} else {
							idx = (idx + 1) % len(connProfs)
						}
						m.SFTPUI.TunnelProfile = connProfs[idx]
					}
				} else if m.SFTPUI.TunnelFieldIdx == 1 {
					if msg.String() == "left" {
						m.SFTPUI.TunnelKindIdx = (m.SFTPUI.TunnelKindIdx + 2) % 3
					} else {
						m.SFTPUI.TunnelKindIdx = (m.SFTPUI.TunnelKindIdx + 1) % 3
					}
					if kinds[m.SFTPUI.TunnelKindIdx] == fs.TunnelDynamic {
						if m.SFTPUI.TunnelFields[0] == "" || m.SFTPUI.TunnelFields[0] == "127.0.0.1:8080" {
							m.SFTPUI.TunnelFields[0] = "127.0.0.1:1080"
						}
					} else if m.SFTPUI.TunnelFields[0] == "127.0.0.1:1080" {
						m.SFTPUI.TunnelFields[0] = "127.0.0.1:8080"
					}
				} else if msg.String() != " " {
					fi := m.SFTPUI.TunnelFieldIdx - 2
					if msg.String() == "left" && m.SFTPUI.FieldCursor > 0 {
						m.SFTPUI.FieldCursor--
					} else if msg.String() == "right" && m.SFTPUI.FieldCursor < len([]rune(m.SFTPUI.TunnelFields[fi])) {
						m.SFTPUI.FieldCursor++
					}
				}
			case "enter":
				if m.SFTPUI.TunnelFieldIdx < maxF {
					m.SFTPUI.TunnelFieldIdx++
					syncTunnelCursor()
					return nil
				}
				profName := m.SFTPUI.TunnelProfile
				if profName == "" && len(connProfs) > 0 {
					profName = connProfs[0]
				}
				if profName == "" {
					m.setStatus("Connectez d'abord un profil SFTP/SSH", true)
					return nil
				}
				lAddr := strings.TrimSpace(m.SFTPUI.TunnelFields[0])
				rAddr := strings.TrimSpace(m.SFTPUI.TunnelFields[1])
				info, err := m.SFTP.StartTunnel(profName, kinds[m.SFTPUI.TunnelKindIdx], lAddr, rAddr)
				if err != nil {
					m.setStatus("Erreur tunnel: "+err.Error(), true)
				} else {
					m.SFTPUI.TunnelAdding = false
					m.setStatus(fmt.Sprintf("Tunnel %s [-%s] démarré (%s)", info.ID, info.Kind, info.LocalAddr), false)
				}
			case "ctrl+v":
				if m.SFTPUI.TunnelFieldIdx >= 2 {
					if txt, err := clipboard.ReadAll(); err == nil && txt != "" {
						fi := m.SFTPUI.TunnelFieldIdx - 2
						m.SFTPUI.TunnelFields[fi] = insertAtCursor(m.SFTPUI.TunnelFields[fi], &m.SFTPUI.FieldCursor, txt)
					}
				}
			case "backspace":
				if m.SFTPUI.TunnelFieldIdx >= 2 {
					fi := m.SFTPUI.TunnelFieldIdx - 2
					m.SFTPUI.TunnelFields[fi] = backspaceAtCursor(m.SFTPUI.TunnelFields[fi], &m.SFTPUI.FieldCursor)
				}
			case "delete":
				if m.SFTPUI.TunnelFieldIdx >= 2 {
					fi := m.SFTPUI.TunnelFieldIdx - 2
					m.SFTPUI.TunnelFields[fi] = deleteAtCursor(m.SFTPUI.TunnelFields[fi], &m.SFTPUI.FieldCursor)
				}
			default:
				if m.SFTPUI.TunnelFieldIdx >= 2 && msg.Text != "" {
					fi := m.SFTPUI.TunnelFieldIdx - 2
					m.SFTPUI.TunnelFields[fi] = insertAtCursor(m.SFTPUI.TunnelFields[fi], &m.SFTPUI.FieldCursor, msg.Text)
				}
			}
			return nil
		}

		if m.SFTPUI.ConfirmStopTunnel {
			switch msg.String() {
			case "o", "y", "enter":
				m.SFTPUI.ConfirmStopTunnel = false
				if m.SFTPUI.TunnelCursor >= 0 && m.SFTPUI.TunnelCursor < len(tunnels) {
					id := tunnels[m.SFTPUI.TunnelCursor].ID
					_ = m.SFTP.StopTunnel(id)
					if m.SFTPUI.TunnelCursor > 0 && m.SFTPUI.TunnelCursor >= len(tunnels)-1 {
						m.SFTPUI.TunnelCursor--
					}
					m.setStatus("Tunnel arrêté: "+id, false)
				}
			case "n", "esc":
				m.SFTPUI.ConfirmStopTunnel = false
			}
			return nil
		}

		switch msg.String() {
		case "esc", "t":
			m.SFTPUI.TunnelMode = false
		case "up", "k":
			if m.SFTPUI.TunnelCursor > 0 {
				m.SFTPUI.TunnelCursor--
			}
		case "down", "j":
			if m.SFTPUI.TunnelCursor < len(tunnels)-1 {
				m.SFTPUI.TunnelCursor++
			}
		case "n":
			m.SFTPUI.TunnelAdding = true
			m.SFTPUI.TunnelKindIdx = 0
			m.SFTPUI.TunnelFieldIdx = 1
			m.SFTPUI.TunnelFields = [2]string{"127.0.0.1:8080", "127.0.0.1:80"}
			m.SFTPUI.TunnelProfile = ""
			if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) && m.SFTP.IsConnected(m.SFTPUI.Profiles[m.SFTPUI.Cursor].Name) {
				m.SFTPUI.TunnelProfile = m.SFTPUI.Profiles[m.SFTPUI.Cursor].Name
			} else if cp := m.connectedSFTPProfiles(); len(cp) > 0 {
				m.SFTPUI.TunnelProfile = cp[0]
			}
		case "d", "delete", "x":
			if m.SFTPUI.TunnelCursor >= 0 && m.SFTPUI.TunnelCursor < len(tunnels) {
				m.SFTPUI.ConfirmStopTunnel = true
			}
		}
		return nil
	}

	if m.SFTPUI.PassMode {
		switch msg.String() {
		case "esc":
			m.SFTPUI.PassMode = false
			m.SFTPUI.Password = ""
			m.SFTPUI.FieldCursor = 0
		case "enter":
			pass := m.SFTPUI.Password
			m.SFTPUI.PassMode = false
			m.SFTPUI.Password = ""
			m.SFTPUI.FieldCursor = 0
			if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
				return m.connectSFTPProfile(m.SFTPUI.Profiles[m.SFTPUI.Cursor], pass)
			}
		case "left":
			if m.SFTPUI.FieldCursor > 0 {
				m.SFTPUI.FieldCursor--
			}
		case "right":
			if m.SFTPUI.FieldCursor < len([]rune(m.SFTPUI.Password)) {
				m.SFTPUI.FieldCursor++
			}
		case "home":
			m.SFTPUI.FieldCursor = 0
		case "end":
			m.SFTPUI.FieldCursor = len([]rune(m.SFTPUI.Password))
		case "ctrl+v":
			if txt, err := clipboard.ReadAll(); err == nil && txt != "" {
				m.SFTPUI.Password = insertAtCursor(m.SFTPUI.Password, &m.SFTPUI.FieldCursor, txt)
			}
		case "backspace":
			m.SFTPUI.Password = backspaceAtCursor(m.SFTPUI.Password, &m.SFTPUI.FieldCursor)
		case "delete":
			m.SFTPUI.Password = deleteAtCursor(m.SFTPUI.Password, &m.SFTPUI.FieldCursor)
		default:
			if msg.Text != "" {
				m.SFTPUI.Password = insertAtCursor(m.SFTPUI.Password, &m.SFTPUI.FieldCursor, msg.Text)
			}
		}
		return nil
	}

	if m.SFTPUI.Adding {
		switch msg.String() {
		case "esc":
			m.SFTPUI.Adding = false
		case "tab", "down":
			m.SFTPUI.FieldIdx = (m.SFTPUI.FieldIdx + 1) % 6
			m.SFTPUI.FieldCursor = len([]rune(m.SFTPUI.Fields[m.SFTPUI.FieldIdx]))
		case "up":
			m.SFTPUI.FieldIdx = (m.SFTPUI.FieldIdx + 5) % 6
			m.SFTPUI.FieldCursor = len([]rune(m.SFTPUI.Fields[m.SFTPUI.FieldIdx]))
		case "left":
			if m.SFTPUI.FieldCursor > 0 {
				m.SFTPUI.FieldCursor--
			}
		case "right":
			if m.SFTPUI.FieldCursor < len([]rune(m.SFTPUI.Fields[m.SFTPUI.FieldIdx])) {
				m.SFTPUI.FieldCursor++
			}
		case "home":
			m.SFTPUI.FieldCursor = 0
		case "end":
			m.SFTPUI.FieldCursor = len([]rune(m.SFTPUI.Fields[m.SFTPUI.FieldIdx]))
		case "ctrl+v":
			if txt, err := clipboard.ReadAll(); err == nil && txt != "" {
				m.SFTPUI.Fields[m.SFTPUI.FieldIdx] = insertAtCursor(m.SFTPUI.Fields[m.SFTPUI.FieldIdx], &m.SFTPUI.FieldCursor, txt)
			}
		case "enter":
			if m.SFTPUI.FieldIdx < 5 {
				m.SFTPUI.FieldIdx++
				m.SFTPUI.FieldCursor = len([]rune(m.SFTPUI.Fields[m.SFTPUI.FieldIdx]))
				return nil
			}
			port, _ := strconv.Atoi(strings.TrimSpace(m.SFTPUI.Fields[2]))
			if port <= 0 {
				port = 22
			}
			keyPath := strings.TrimSpace(m.SFTPUI.Fields[4])
			pass := m.SFTPUI.Fields[5]
			prof := fs.SFTPProfile{
				Name:        strings.TrimSpace(m.SFTPUI.Fields[0]),
				Host:        strings.TrimSpace(m.SFTPUI.Fields[1]),
				Port:        port,
				User:        strings.TrimSpace(m.SFTPUI.Fields[3]),
				KeyPath:     keyPath,
				AskPassword: pass != "" || keyPath == "",
				StartDir:    "/",
			}
			if prof.Name == "" {
				prof.Name = prof.Host
			}
			if prof.Host == "" || prof.User == "" {
				m.setStatus("Hôte et utilisateur requis", true)
				return nil
			}
			if m.SFTPPasswords == nil {
				m.SFTPPasswords = make(map[string]string)
			}
			if pass != "" {
				m.SFTPPasswords[prof.Name] = pass
			} else {
				delete(m.SFTPPasswords, prof.Name)
			}
			m.SFTPUI.Fields[5] = ""
			if m.SFTPUI.EditIdx >= 0 && m.SFTPUI.EditIdx < len(m.SFTPUI.Profiles) {
				oldName := m.SFTPUI.Profiles[m.SFTPUI.EditIdx].Name
				m.SFTP.Disconnect(oldName)
				m.SFTPUI.Profiles[m.SFTPUI.EditIdx] = prof
				m.SFTPUI.Cursor = m.SFTPUI.EditIdx
				m.setStatus("Profil SFTP mis à jour: "+prof.Name, false)
			} else {
				m.SFTPUI.Profiles = append(m.SFTPUI.Profiles, prof)
				m.SFTPUI.Cursor = len(m.SFTPUI.Profiles) - 1
				m.setStatus("Profil SFTP ajouté: "+prof.Name, false)
			}
			_ = fs.SaveSFTPProfiles(m.SFTPUI.Profiles)
			m.buildSidebar()
			m.SFTPUI.Adding = false
			m.SFTPUI.EditIdx = -1
		case "backspace":
			m.SFTPUI.Fields[m.SFTPUI.FieldIdx] = backspaceAtCursor(m.SFTPUI.Fields[m.SFTPUI.FieldIdx], &m.SFTPUI.FieldCursor)
		case "delete":
			m.SFTPUI.Fields[m.SFTPUI.FieldIdx] = deleteAtCursor(m.SFTPUI.Fields[m.SFTPUI.FieldIdx], &m.SFTPUI.FieldCursor)
		default:
			if msg.Text != "" {
				m.SFTPUI.Fields[m.SFTPUI.FieldIdx] = insertAtCursor(m.SFTPUI.Fields[m.SFTPUI.FieldIdx], &m.SFTPUI.FieldCursor, msg.Text)
			} else if msg.Code == tea.KeySpace {
				m.SFTPUI.Fields[m.SFTPUI.FieldIdx] = insertAtCursor(m.SFTPUI.Fields[m.SFTPUI.FieldIdx], &m.SFTPUI.FieldCursor, " ")
			}
		}
		return nil
	}

	if m.SFTPUI.ConfirmDelete {
		switch msg.String() {
		case "o", "y", "enter":
			m.SFTPUI.ConfirmDelete = false
			if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
				idx := m.SFTPUI.Cursor
				name := m.SFTPUI.Profiles[idx].Name
				m.SFTP.Disconnect(name)
				m.SFTPUI.Profiles = append(m.SFTPUI.Profiles[:idx], m.SFTPUI.Profiles[idx+1:]...)
				_ = fs.SaveSFTPProfiles(m.SFTPUI.Profiles)
				m.buildSidebar()
				if m.SFTPUI.Cursor >= len(m.SFTPUI.Profiles) && m.SFTPUI.Cursor > 0 {
					m.SFTPUI.Cursor--
				}
				m.setStatus("Profil supprimé: "+name, false)
			}
		case "n", "esc":
			m.SFTPUI.ConfirmDelete = false
		}
		return nil
	}

	switch msg.String() {
	case "esc":
		m.Modal = ModalNone
	case "up", "k":
		if m.SFTPUI.Cursor > 0 {
			m.SFTPUI.Cursor--
		}
	case "down", "j":
		if m.SFTPUI.Cursor < len(m.SFTPUI.Profiles)-1 {
			m.SFTPUI.Cursor++
		}
	case "t":
		m.SFTPUI.TunnelMode = true
		m.SFTPUI.TunnelAdding = false
		m.SFTPUI.TunnelCursor = 0
	case "n":
		m.SFTPUI.Adding = true
		m.SFTPUI.EditIdx = -1
		m.SFTPUI.FieldIdx = 0
		m.SFTPUI.Fields = [6]string{"", "", "22", "", "~/.ssh/id_ed25519", ""}
	case "e":
		m.openSFTPEditForm(m.SFTPUI.Cursor)
	case "x":
		if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
			name := m.SFTPUI.Profiles[m.SFTPUI.Cursor].Name
			if m.SFTP != nil && m.SFTP.IsConnected(name) {
				m.SFTP.Disconnect(name)
				m.returnTabsFromSFTP(name)
				m.refreshAll()
				m.setStatus("Déconnecté SFTP: "+name, false)
			}
		}
	case "d", "delete":
		if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
			m.SFTPUI.ConfirmDelete = true
		}
	case "p":
		if len(m.SFTPUI.Profiles) > 0 {
			m.SFTPUI.PassMode = true
			m.SFTPUI.Password = ""
		}
	case "enter":
		if m.SFTPUI.Cursor >= 0 && m.SFTPUI.Cursor < len(m.SFTPUI.Profiles) {
			return m.connectSFTPProfile(m.SFTPUI.Profiles[m.SFTPUI.Cursor], "")
		}
	}
	return nil
}

func computeBulkNewName(oldName string, idx int, br BulkRenameState) string {
	ext := filepath.Ext(oldName)
	stem := strings.TrimSuffix(oldName, ext)
	if br.Find != "" {
		stem = strings.ReplaceAll(stem, br.Find, br.Replace)
	}
	res := br.Prefix + stem + br.Suffix + ext
	res = strings.ReplaceAll(res, "{n}", fmt.Sprintf("%d", idx+1))
	res = strings.ReplaceAll(res, "{nn}", fmt.Sprintf("%02d", idx+1))
	res = strings.ReplaceAll(res, "{nnn}", fmt.Sprintf("%03d", idx+1))
	return res
}

func (m *Model) handleBulkRenameKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.Modal = ModalNone
		return nil
	case "tab", "down":
		m.BulkRename.FieldIdx = (m.BulkRename.FieldIdx + 1) % 4
		return nil
	case "up":
		m.BulkRename.FieldIdx = (m.BulkRename.FieldIdx + 3) % 4
		return nil
	case "enter":
		var okCount int
		var lastErr error
		var undoPairs []UndoPair
		for i, oldPath := range m.BulkRename.Paths {
			newName := computeBulkNewName(filepath.Base(oldPath), i, m.BulkRename)
			if newName != "" && newName != filepath.Base(oldPath) {
				if err := fs.Rename(oldPath, newName); err != nil {
					lastErr = err
				} else {
					okCount++
					undoPairs = append(undoPairs, UndoPair{
						OldPath: oldPath,
						NewPath: filepath.Join(filepath.Dir(oldPath), newName),
					})
				}
			}
		}
		if len(undoPairs) > 0 {
			m.pushUndo(UndoEntry{Kind: UndoRename, Label: "Renommage en masse", Pairs: undoPairs})
		}
		m.Modal = ModalNone
		m.activePane().ClearSelection()
		m.refreshAll()
		if lastErr != nil {
			m.setStatus("Erreur renommage: "+lastErr.Error(), true)
		} else {
			m.setStatus(fmt.Sprintf("%d élément(s) renommé(s)", okCount), false)
		}
		return nil
	case "backspace":
		getSet := func(s string) string {
			rs := []rune(s)
			if len(rs) > 0 {
				return string(rs[:len(rs)-1])
			}
			return s
		}
		switch m.BulkRename.FieldIdx {
		case 0:
			m.BulkRename.Find = getSet(m.BulkRename.Find)
		case 1:
			m.BulkRename.Replace = getSet(m.BulkRename.Replace)
		case 2:
			m.BulkRename.Prefix = getSet(m.BulkRename.Prefix)
		case 3:
			m.BulkRename.Suffix = getSet(m.BulkRename.Suffix)
		}
		return nil
	default:
		var add string
		if msg.Text != "" {
			for _, r := range msg.Text {
				if r >= 0x20 && r != 0x7f {
					add += string(r)
				}
			}
		} else if msg.Code == tea.KeySpace {
			add = " "
		}
		if add != "" {
			switch m.BulkRename.FieldIdx {
			case 0:
				m.BulkRename.Find += add
			case 1:
				m.BulkRename.Replace += add
			case 2:
				m.BulkRename.Prefix += add
			case 3:
				m.BulkRename.Suffix += add
			}
		}
	}
	return nil
}

func (m *Model) openFileDiff() {
	if !m.Split {
		m.setStatus("Activez le mode Split pour comparer deux fichiers", true)
		return
	}
	cur := m.activePane().CurrentEntry()
	if cur == nil || cur.IsDir {
		m.setStatus("Sélectionnez un fichier à comparer", true)
		return
	}
	otherPane := m.inactivePane()
	var otherPath string
	for _, e := range otherPane.Filtered {
		if !e.IsDir && e.Name == cur.Name {
			otherPath = e.Path
			break
		}
	}
	if otherPath == "" {
		if oc := otherPane.CurrentEntry(); oc != nil && !oc.IsDir {
			otherPath = oc.Path
		}
	}
	if otherPath == "" {
		m.setStatus("Aucun fichier correspondant dans l'autre panneau", true)
		return
	}
	leftP, rightP := cur.Path, otherPath
	if m.ActivePane == 1 {
		leftP, rightP = otherPath, cur.Path
	}
	lines, err := fs.ComputeLineDiff(leftP, rightP)
	if err != nil {
		m.setStatus("Erreur Diff: "+err.Error(), true)
		return
	}
	m.FileDiff = FileDiffState{
		LeftName:  filepath.Base(leftP),
		RightName: filepath.Base(rightP),
		Lines:     lines,
		Scroll:    0,
	}
	m.Modal = ModalFileDiff
}

func (m *Model) handleFileDiffKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		m.Modal = ModalNone
	case "up", "k":
		if m.FileDiff.Scroll > 0 {
			m.FileDiff.Scroll--
		}
	case "down", "j":
		if m.FileDiff.Scroll < len(m.FileDiff.Lines)-1 {
			m.FileDiff.Scroll++
		}
	case "pgup":
		m.FileDiff.Scroll -= 15
		if m.FileDiff.Scroll < 0 {
			m.FileDiff.Scroll = 0
		}
	case "pgdown":
		m.FileDiff.Scroll += 15
	}
	return nil
}

func (m *Model) handleSFTPHostKeyKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "n":
		m.PendingHostKey = nil
		m.Modal = ModalSFTP
		m.setStatus("Connexion SFTP annulée (clé non approuvée)", true)
	case "o", "y", "enter":
		unk := m.PendingHostKey
		m.PendingHostKey = nil
		if unk != nil {
			if err := fs.TrustHostKey(unk.KeyLine); err != nil {
				m.Modal = ModalNone
				m.setStatus("Erreur known_hosts: "+err.Error(), true)
				return nil
			}
			m.Modal = ModalSFTP
			return m.connectSFTPProfile(unk.Profile, unk.Password)
		}
		m.Modal = ModalNone
	}
	return nil
}

func (m *Model) handleModalKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.Modal == ModalFileDiff {
		return m.handleFileDiffKey(msg)
	}
	if m.Modal == ModalSFTPHostKey {
		return m.handleSFTPHostKeyKey(msg)
	}
	if m.Modal == ModalDiskUsage {
		return m.handleDiskUsageKey(msg)
	}
	if m.Modal == ModalShellCmd {
		return m.handleShellModalKey(msg)
	}
	if m.Modal == ModalCmdPalette {
		return m.handleCmdPaletteKey(msg)
	}
	if m.Modal == ModalGit {
		return m.handleGitModalKey(msg)
	}
	if m.Modal == ModalSync {
		return m.handleSyncModalKey(msg)
	}
	if m.Modal == ModalSFTPStatus {
		switch msg.String() {
		case "esc":
			m.Modal = ModalNone
		case "enter":
			if !m.SFTPUI.Connecting {
				m.Modal = ModalNone
			}
		case "r":
			if !m.SFTPUI.Connecting && m.SFTPUI.ConnectErr != "" {
				return m.connectSFTPProfile(m.SFTPUI.ConnectProf, "")
			}
		}
		return nil
	}
	if m.Modal == ModalSFTP {
		return m.handleSFTPModalKey(msg)
	}
	if m.Modal == ModalBulkRename {
		return m.handleBulkRenameKey(msg)
	}
	if m.Modal == ModalEditor {
		return m.handleEditorModalKey(msg)
	}
	if m.Modal == ModalSearch {
		return m.handleSearchModalKey(msg)
	}
	if m.Modal == ModalTheme {
		return m.handleThemeModalKey(msg)
	}
	if m.Modal == ModalHelp {
		switch msg.String() {
		case "esc", "enter", "q", "?":
			m.Modal = ModalNone
		case "up", "k":
			if m.HelpScroll > 0 {
				m.HelpScroll--
			}
		case "down", "j":
			m.HelpScroll++
		case "pgup":
			m.HelpScroll -= 10
			if m.HelpScroll < 0 {
				m.HelpScroll = 0
			}
		case "pgdown":
			m.HelpScroll += 10
		case "home":
			m.HelpScroll = 0
		}
		return nil
	}
	if m.Modal == ModalProperties {
		switch msg.String() {
		case "esc", "enter", "q", "?":
			m.Modal = ModalNone
		case "c":
			if m.Props != nil {
				modeVal := fmt.Sprintf("%04o", m.Props.Mode.Perm())
				m.openModal(ModalChmod, "Permissions (chmod octal, ex: 755)", modeVal, []string{m.Props.Path})
			}
		case "v":
			if m.Props != nil && (m.Props.SHA256 != "" || m.Props.SHA512 != "") {
				m.openModal(ModalVerifyHash, "Vérifier hash (coller SHA-256 ou SHA-512)", "", []string{m.Props.Path})
			}
		case "z":
			if m.Props != nil && m.Props.HasZoneID {
				if err := fs.UnblockZoneIdentifier(m.Props.Path); err != nil {
					m.setStatus("Erreur déblocage: "+err.Error(), true)
				} else {
					if pr, err := fs.GetProperties(m.Props.Path); err == nil {
						m.Props = pr
					}
					m.setStatus("Fichier débloqué (Zone.Identifier supprimé)", false)
				}
			}
		}
		return nil
	}

	if m.Modal == ModalDeleteConfirm {
		switch msg.String() {
		case "esc", "n":
			m.Modal = ModalNone
		case "enter", "y", "o":
			if len(m.ModalPaths) == 1 && m.ModalPaths[0] == fs.RecycleBinPath {
				m.Modal = ModalNone
				m.emptyRecycleBinAndRefresh()
				return nil
			}
			perm := m.ModalTitle == "Suppression définitive"
			var okCount int
			var lastErr error
			archDeletes := make(map[string][]string)
			var trashed []string
			for _, p := range m.ModalPaths {
				var err error
				if prof, rPath, ok := fs.ParseSFTPPath(p); ok {
					err = m.SFTP.Delete(prof, rPath)
				} else if archPath, innerPath, ok := fs.ParseArchivePath(p); ok {
					archDeletes[archPath] = append(archDeletes[archPath], innerPath)
					continue
				} else if perm {
					err = fs.Delete(p)
				} else {
					err = fs.MoveToRecycleBin(p)
					if err == nil {
						trashed = append(trashed, p)
					}
				}
				if err != nil {
					lastErr = err
				} else {
					okCount++
				}
			}
			if len(trashed) > 0 {
				m.pushUndo(UndoEntry{Kind: UndoTrash, Label: "Corbeille", Paths: trashed})
			}
			for aPath, inners := range archDeletes {
				if err := fs.ArchiveDelete(aPath, inners); err != nil {
					lastErr = err
				} else {
					okCount += len(inners)
				}
			}
			m.Modal = ModalNone
			m.activePane().ClearSelection()
			m.refreshAll()
			if lastErr != nil {
				m.setStatus("Erreur suppression: "+lastErr.Error(), true)
			} else if perm {
				m.setStatus(fmt.Sprintf("%d élément(s) supprimé(s)", okCount), false)
			} else {
				m.setStatus(fmt.Sprintf("%d élément(s) envoyé(s) à la corbeille", okCount), false)
			}
		}
		return nil
	}

	switch msg.String() {
	case "esc":
		m.Modal = ModalNone
		m.Input.Blur()
		return nil

	case "enter":
		val := strings.TrimSpace(m.Input.Value())
		p := m.activePane()
		switch m.Modal {
		case ModalRename:
			if len(m.ModalPaths) > 0 {
				oldPath := m.ModalPaths[0]
				var err error
				var newFull string
				if prof, rPath, ok := fs.ParseSFTPPath(oldPath); ok {
					err = m.SFTP.Rename(prof, rPath, val)
					newFull = fs.FormatSFTPPath(prof, stdpath.Join(stdpath.Dir(rPath), val))
				} else if archPath, innerPath, ok := fs.ParseArchivePath(oldPath); ok {
					err = fs.ArchiveRename(archPath, innerPath, val)
					newFull = fs.FormatArchivePath(archPath, stdpath.Join(stdpath.Dir(innerPath), val))
				} else {
					err = fs.Rename(oldPath, val)
					newFull = filepath.Join(filepath.Dir(oldPath), val)
				}
				if err != nil {
					m.setStatus("Erreur renommage: "+err.Error(), true)
				} else {
					m.pushUndo(UndoEntry{
						Kind:  UndoRename,
						Label: "Renommer",
						Pairs: []UndoPair{{OldPath: oldPath, NewPath: newFull}},
					})
					m.setStatus("Renommé en "+val, false)
					m.refreshAll()
				}
			}
		case ModalChmod:
			if len(m.ModalPaths) > 0 && val != "" {
				parsed, err := strconv.ParseUint(val, 8, 32)
				if err != nil || parsed > 0o7777 {
					m.setStatus("Mode octal invalide (ex: 755 ou 0644)", true)
				} else {
					mode := os.FileMode(parsed)
					if prof, rPath, ok := fs.ParseSFTPPath(m.ModalPaths[0]); ok {
						err = m.SFTP.Chmod(prof, rPath, mode)
					} else {
						err = fs.ChmodLocal(m.ModalPaths[0], mode)
					}
					if err != nil {
						m.setStatus("Erreur chmod: "+err.Error(), true)
					} else {
						m.setStatus(fmt.Sprintf("Permissions modifiées (%04o)", mode), false)
						m.refreshAll()
					}
				}
			}
		case ModalVerifyHash:
			if m.Props != nil && val != "" {
				exp := strings.ToLower(strings.TrimSpace(val))
				switch {
				case m.Props.SHA256 != "" && exp == strings.ToLower(m.Props.SHA256):
					m.HashVerifyResult = "ok:✓ Hash SHA-256 valide !"
				case m.Props.SHA512 != "" && exp == strings.ToLower(m.Props.SHA512):
					m.HashVerifyResult = "ok:✓ Hash SHA-512 valide !"
				default:
					m.HashVerifyResult = "bad:✕ Hash différent (ne correspond ni à SHA-256 ni à SHA-512)"
				}
				m.Modal = ModalProperties
				m.Input.Blur()
				return nil
			}
		case ModalMkdir:
			var err error
			if prof, rPath, ok := fs.ParseSFTPPath(p.Path); ok {
				err = m.SFTP.Mkdir(prof, rPath, val)
			} else if archPath, innerDir, ok := fs.ParseArchivePath(p.Path); ok {
				err = fs.ArchiveMkdir(archPath, innerDir, val)
			} else {
				err = fs.Mkdir(p.Path, val)
				if err == nil {
					m.pushUndo(UndoEntry{Kind: UndoCreate, Label: "Nouveau dossier", Paths: []string{filepath.Join(p.Path, val)}})
				}
			}
			if err != nil {
				m.setStatus("Erreur dossier: "+err.Error(), true)
			} else {
				m.setStatus("Dossier créé: "+val, false)
				m.refreshAll()
			}
		case ModalNewFile:
			var err error
			if prof, rPath, ok := fs.ParseSFTPPath(p.Path); ok {
				err = m.SFTP.CreateFile(prof, rPath, val)
			} else if archPath, innerDir, ok := fs.ParseArchivePath(p.Path); ok {
				err = fs.ArchiveWriteFile(archPath, stdpath.Join(innerDir, val), nil)
			} else {
				err = fs.CreateFile(p.Path, val)
				if err == nil {
					m.pushUndo(UndoEntry{Kind: UndoCreate, Label: "Nouveau fichier", Paths: []string{filepath.Join(p.Path, val)}})
				}
			}
			if err != nil {
				m.setStatus("Erreur fichier: "+err.Error(), true)
			} else {
				m.setStatus("Fichier créé: "+val, false)
				m.refreshAll()
			}
		case ModalGoToPath:
			if fs.IsSFTPPath(val) || fs.IsArchivePath(val) {
				return m.navigatePane(m.ActivePane, val)
			}
			info, err := os.Stat(val)
			if err != nil || !info.IsDir() {
				m.setStatus("Chemin invalide: "+val, true)
			} else {
				return m.navigatePane(m.ActivePane, val)
			}
		case ModalFilter:
			p.FilterText = val
			p.ApplyFilter()
		case ModalCompressCustom:
			if val != "" && len(m.ModalPaths) > 0 {
				format := detectArchiveFormat(val)
				if !strings.Contains(val, ".") {
					val += ".zip"
					format = fs.FormatZip
				}
				dest := filepath.Join(p.Path, val)
				if err := fs.Compress(m.ModalPaths, dest, format); err != nil {
					m.setStatus("Erreur compression: "+err.Error(), true)
				} else {
					m.refreshAll()
					m.setStatus("Archive créée: "+val, false)
				}
			}
		case ModalOpenWithCustom:
			if val != "" && len(m.ModalPaths) > 0 {
				if err := fs.OpenWith(val, m.ModalPaths[0]); err != nil {
					m.setStatus("Erreur Ouvrir avec: "+err.Error(), true)
				} else {
					m.setStatus("Ouvert avec "+val, false)
				}
			}
		}
		m.Modal = ModalNone
		m.Input.Blur()
		return nil
	}

	var cmd tea.Cmd
	m.Input, cmd = m.Input.Update(msg)
	if m.Modal == ModalFilter {
		m.activePane().FilterText = m.Input.Value()
		m.activePane().ApplyFilter()
	}
	return cmd
}

func detectArchiveFormat(filename string) fs.ArchiveFormat {
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return fs.FormatTarGz
	case strings.HasSuffix(lower, ".tar"):
		return fs.FormatTar
	case strings.HasSuffix(lower, ".7z"):
		return fs.Format7z
	default:
		return fs.FormatZip
	}
}
