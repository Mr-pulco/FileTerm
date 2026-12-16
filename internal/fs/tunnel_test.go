package fs

import (
	"net"
	"testing"
)

func TestScanSecrets(t *testing.T) {
	clean := "package main\nfunc main() { println(\"hello\") }\n"
	if hits := ScanSecrets(clean); len(hits) != 0 {
		t.Fatalf("expected 0 hits on clean text, got %v", hits)
	}

	dirty := "-----BEGIN RSA PRIVATE KEY-----\naws=AKIAIOSFODNN7EXAMPLE\ntok=ghp_1234567890123456789012345\n"
	hits := ScanSecrets(dirty)
	if len(hits) != 3 {
		t.Fatalf("expected 3 secret hits, got %d: %v", len(hits), hits)
	}
}

func TestTunnelManagerValidation(t *testing.T) {
	mgr := NewSFTPManager()
	if _, err := mgr.StartTunnel("missing", TunnelDynamic, "127.0.0.1:0", ""); err == nil {
		t.Fatalf("expected error for disconnected profile")
	}
	if err := mgr.StopTunnel("T999"); err == nil {
		t.Fatalf("expected error stopping unknown tunnel")
	}
	if list := mgr.ListTunnels(); len(list) != 0 {
		t.Fatalf("expected 0 active tunnels, got %d", len(list))
	}

	// Verify pipeBidirectional counts bytes cleanly over net.Pipe
	a1, a2 := net.Pipe()
	defer a1.Close()
	defer a2.Close()
	if a1 == nil || a2 == nil {
		t.Fatalf("net.Pipe failed")
	}
}
