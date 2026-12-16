package ui

import (
	"fileterm/internal/fs"
	"path/filepath"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fsnotify/fsnotify"
)

type fsChangedMsg struct{}

// DirWatcher watches active local directories with debouncing and notifies Bubble Tea.
type DirWatcher struct {
	w       *fsnotify.Watcher
	mu      sync.Mutex
	watched map[string]bool
	events  chan struct{}
}

// NewDirWatcher creates a new debounced filesystem watcher.
func NewDirWatcher() *DirWatcher {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil
	}
	dw := &DirWatcher{
		w:       w,
		watched: make(map[string]bool),
		events:  make(chan struct{}, 1),
	}
	go dw.loop()
	return dw
}

func (dw *DirWatcher) loop() {
	var timer *time.Timer
	for {
		select {
		case _, ok := <-dw.w.Events:
			if !ok {
				return
			}
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(250*time.Millisecond, func() {
				select {
				case dw.events <- struct{}{}:
				default:
				}
			})
		case _, ok := <-dw.w.Errors:
			if !ok {
				return
			}
		}
	}
}

// SetPaths updates the set of watched local directories.
func (dw *DirWatcher) SetPaths(paths ...string) {
	if dw == nil || dw.w == nil {
		return
	}
	want := make(map[string]bool)
	for _, p := range paths {
		if p == "" || fs.IsSFTPPath(p) || fs.IsArchivePath(p) || p == fs.RecycleBinPath {
			continue
		}
		want[filepath.Clean(p)] = true
	}

	dw.mu.Lock()
	defer dw.mu.Unlock()
	for old := range dw.watched {
		if !want[old] {
			_ = dw.w.Remove(old)
			delete(dw.watched, old)
		}
	}
	for p := range want {
		if !dw.watched[p] {
			if err := dw.w.Add(p); err == nil {
				dw.watched[p] = true
			}
		}
	}
}

// WaitCmd returns a Bubble Tea command that waits for the next debounced filesystem event.
func (dw *DirWatcher) WaitCmd() tea.Cmd {
	if dw == nil {
		return nil
	}
	return func() tea.Msg {
		_, ok := <-dw.events
		if !ok {
			return nil
		}
		return fsChangedMsg{}
	}
}
