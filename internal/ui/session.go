package ui

import (
	"encoding/json"
	"fileterm/internal/fs"
	"os"
	"path/filepath"
)

// SessionState stores persistent workspace layout and open tabs.
type SessionState struct {
	TabPaths        [2][]string `json:"tab_paths"`
	ActiveTabs      [2]int      `json:"active_tabs"`
	ActivePane      int         `json:"active_pane"`
	Split           bool        `json:"split"`
	ShowSidebar     bool        `json:"show_sidebar"`
	ShowPreview     bool        `json:"show_preview"`
	SidebarWidth    int         `json:"sidebar_width"`
	SplitRatio      float64     `json:"split_ratio"`
	PreviewWidth    int         `json:"preview_width"`
	TermHistory     []string    `json:"term_history,omitempty"`
	AutoSaveOnFocus bool        `json:"editor_auto_save_on_focus,omitempty"`
}

func sessionFilePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fileterm", "session.json"), nil
}

func loadSession() *SessionState {
	p, err := sessionFilePath()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var st SessionState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil
	}
	return &st
}

func (m *Model) saveSession() {
	p, err := sessionFilePath()
	if err != nil {
		return
	}
	st := SessionState{
		ActiveTabs:      m.ActiveTabs,
		ActivePane:      m.ActivePane,
		Split:           m.Split,
		ShowSidebar:     m.ShowSidebar,
		ShowPreview:     m.ShowPreview,
		SidebarWidth:    m.SidebarWidth,
		SplitRatio:      m.SplitRatio,
		PreviewWidth:    m.PreviewWidth,
		AutoSaveOnFocus: m.AutoSaveOnFocus,
	}
	for g := 0; g < 2; g++ {
		for _, pane := range m.TabGroups[g] {
			if pane != nil && pane.Path != "" {
				st.TabPaths[g] = append(st.TabPaths[g], pane.Path)
			}
		}
	}
	if len(m.Term.History) > 0 {
		h := m.Term.History
		if len(h) > 200 {
			h = h[len(h)-200:]
		}
		st.TermHistory = append([]string(nil), h...)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, data, 0o600)
}

func isRestorablePath(p string) bool {
	if p == "" || fs.IsSFTPPath(p) {
		return false
	}
	if p == fs.RecycleBinPath {
		return true
	}
	if archPath, _, ok := fs.ParseArchivePath(p); ok {
		_, err := os.Stat(archPath)
		return err == nil
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
