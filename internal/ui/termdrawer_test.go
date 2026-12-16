package ui

import (
	"fileterm/internal/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTermDrawerKeysAndHistory(t *testing.T) {
	m := NewModel(t.TempDir())
	m.Term.Open = true
	m.Term.Focused = true
	m.Term.Height = 10

	// Type "echo ok"
	m.handleTermDrawerKey(tea.KeyPressMsg{Text: "echo"})
	m.handleTermDrawerKey(tea.KeyPressMsg{Code: tea.KeySpace})
	m.handleTermDrawerKey(tea.KeyPressMsg{Text: "ok"})
	if m.Term.Input != "echo ok" {
		t.Fatalf("expected Input 'echo ok', got %q", m.Term.Input)
	}

	// Press Enter -> records history and PS> line
	m.handleTermDrawerKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	defer m.closeTermProcess()
	if len(m.Term.History) != 1 || m.Term.History[0] != "echo ok" {
		t.Fatalf("expected History ['echo ok'], got %+v", m.Term.History)
	}
	if len(m.Term.Lines) == 0 || !strings.Contains(strings.Join(m.Term.Lines, "\n"), "PS> echo ok") {
		t.Fatalf("expected PS> echo ok in Lines, got %+v", m.Term.Lines)
	}

	// Up recalls history
	m.handleTermDrawerKey(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.Term.Input != "echo ok" {
		t.Fatalf("expected Up to recall 'echo ok', got %q", m.Term.Input)
	}

	// Clear command
	m.Term.Input = "clear"
	m.handleTermDrawerKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.Term.Lines) != 0 {
		t.Fatalf("expected Lines cleared after 'clear', got %d", len(m.Term.Lines))
	}

	// Esc unfocuses drawer
	m.handleTermDrawerKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.Term.Focused {
		t.Fatal("expected Esc to unfocus TermDrawer")
	}
}

func TestPropertiesHashVerifyAndModalsRender(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "sample.bin")
	if err := os.WriteFile(f, []byte("fileterm-hash-test"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewModel(tmp)
	pr, err := fs.GetProperties(f)
	if err != nil || pr.SHA256 == "" || pr.SHA512 == "" {
		t.Fatalf("expected SHA256 & SHA512, got %+v err=%v", pr, err)
	}
	m.Props = pr
	m.Modal = ModalProperties

	// Open VerifyHash modal via 'v'
	m.handleModalKey(tea.KeyPressMsg{Text: "v"})
	if m.Modal != ModalVerifyHash {
		t.Fatalf("expected ModalVerifyHash, got %v", m.Modal)
	}

	// Submit matching SHA-256
	m.Input.SetValue(pr.SHA256)
	m.handleModalKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.Modal != ModalProperties || !strings.HasPrefix(m.HashVerifyResult, "ok:") {
		t.Fatalf("expected valid hash verification, got modal=%v res=%q", m.Modal, m.HashVerifyResult)
	}

	// Submit wrong hash
	m.openModal(ModalVerifyHash, "Vérifier hash", "deadbeef", []string{f})
	m.handleModalKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.HasPrefix(m.HashVerifyResult, "bad:") {
		t.Fatalf("expected bad hash verification, got %q", m.HashVerifyResult)
	}

	// Render Sync modal
	m.openSyncModal()
	if m.Modal != ModalSync {
		t.Fatalf("expected ModalSync, got %v", m.Modal)
	}
	if v := m.View(); v.Content == "" {
		t.Fatal("expected non-empty View with ModalSync")
	}
}
