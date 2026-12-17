//go:build !windows

package fs

import (
	"io"
	"net"
	"os"
	"strings"
)

func isHiddenFile(name, _ string) bool {
	return strings.HasPrefix(name, ".")
}

// GetDrives returns root filesystem on non-Windows platforms.
func GetDrives() []string {
	return []string{"/"}
}

// ReadRecycleBin is unsupported on non-Windows platforms.
func ReadRecycleBin() ([]Entry, error) {
	return nil, nil
}

// EmptyRecycleBin is unsupported on non-Windows platforms.
func EmptyRecycleBin() error {
	return nil
}

// RestoreRecycleBinItem is unsupported on non-Windows platforms.
func RestoreRecycleBinItem(string) error {
	return nil
}

// MoveToRecycleBin removes the path on non-Windows platforms.
func MoveToRecycleBin(targetPath string) error {
	return os.RemoveAll(targetPath)
}

// dialSSHAgent connects to the SSH agent via SSH_AUTH_SOCK.
func dialSSHAgent() (io.ReadWriteCloser, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, os.ErrNotExist
	}
	return net.Dial("unix", sock)
}

// RenderPDFPage is only implemented on Windows via Windows.Data.Pdf.
func RenderPDFPage(pdfPath, outPNG string) (int, error) {
	return 0, os.ErrInvalid
}

// RenderPDFPageIndex is only implemented on Windows via Windows.Data.Pdf.
func RenderPDFPageIndex(pdfPath string, pageIdx int, outPNG string) (int, error) {
	return 0, os.ErrInvalid
}

// RenderRTLTextPNG is only implemented on Windows via System.Drawing.
func RenderRTLTextPNG(lines []string, outPNG string, widthPx, heightPx int, bgHex, fgHex string) error {
	return os.ErrInvalid
}

// HasZoneIdentifier is Windows-only.
func HasZoneIdentifier(string) bool {
	return false
}

// UnblockZoneIdentifier is Windows-only.
func UnblockZoneIdentifier(string) error {
	return nil
}

// GetForegroundWindowHandle is Windows-only; returns 0 on Unix.
func GetForegroundWindowHandle() uintptr {
	return 0
}
