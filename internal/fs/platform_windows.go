//go:build windows

package fs

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func isHiddenFile(name, fullPath string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	ptr, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}

var (
	procGetLogicalDrives    = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives")
	procGetForegroundWindow = syscall.NewLazyDLL("user32.dll").NewProc("GetForegroundWindow")
)

// GetForegroundWindowHandle returns the HWND of the currently focused OS window.
func GetForegroundWindowHandle() uintptr {
	hwnd, _, _ := procGetForegroundWindow.Call()
	return hwnd
}

// GetDrives returns available logical drives on Windows (e.g. "C:\") via GetLogicalDrives.
func GetDrives() []string {
	mask, _, _ := procGetLogicalDrives.Call()
	var drives []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) != 0 {
			drives = append(drives, filepath.Clean(string(rune('A'+i))+`:\`))
		}
	}
	return drives
}

type psRecycleItem struct {
	Name    string `json:"Name"`
	Path    string `json:"Path"`
	Size    int64  `json:"Size"`
	IsDir   bool   `json:"IsDir"`
	ModDate string `json:"ModDate"`
}

// ReadRecycleBin lists items currently in the Windows Recycle Bin.
func ReadRecycleBin() ([]Entry, error) {
	ps := `$sh = New-Object -ComObject Shell.Application; $rb = $sh.NameSpace(10); $items = @($rb.Items() | ForEach-Object { [PSCustomObject]@{ Name = $_.Name; Path = $_.Path; Size = [int64]$_.Size; IsDir = $_.IsFolder; ModDate = $_.ModifyDate.ToString("o") } }); $items | ConvertTo-Json -Compress`
	cmd := exec.Command("powershell", "-Sta", "-NoProfile", "-NonInteractive", "-Command", ps)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var raw []psRecycleItem
	if strings.HasPrefix(trimmed, "{") {
		var single psRecycleItem
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, err
		}
		raw = []psRecycleItem{single}
	} else {
		if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
			return nil, err
		}
	}

	entries := make([]Entry, 0, len(raw))
	for _, r := range raw {
		mt, _ := time.Parse(time.RFC3339, r.ModDate)
		ext := ""
		if !r.IsDir {
			ext = strings.ToLower(filepath.Ext(r.Name))
		}
		entries = append(entries, Entry{
			Name:      r.Name,
			Path:      r.Path,
			IsDir:     r.IsDir,
			Size:      r.Size,
			ModTime:   mt,
			Ext:       ext,
			IsVirtual: true,
		})
	}
	return entries, nil
}

// EmptyRecycleBin empties the Windows Recycle Bin synchronously without confirmation UI.
func EmptyRecycleBin() error {
	// SHERB_NOCONFIRMATION (0x1) | SHERB_NOPROGRESSUI (0x2) | SHERB_NOSOUND (0x4)
	r1, _, err := procSHEmptyRecycleBinW.Call(0, 0, 0x00000001|0x00000002|0x00000004)
	// S_OK (0) or E_UNEXPECTED (0x8000FFFF when Recycle Bin is already empty)
	if r1 == 0 || uint32(r1) == 0x8000FFFF {
		return nil
	}
	return fmt.Errorf("SHEmptyRecycleBinW: 0x%x (%v)", uint32(r1), err)
}

// RestoreRecycleBinItem invokes the Shell "Restore" verb on a recycled item.
func RestoreRecycleBinItem(itemPath string) error {
	ps := `$sh = New-Object -ComObject Shell.Application; $rb = $sh.NameSpace(10); $target = $rb.Items() | Where-Object { $_.Path -eq '` + strings.ReplaceAll(itemPath, "'", "''") + `' } | Select-Object -First 1; if ($target) { $target.InvokeVerb("undelete") }`
	cmd := exec.Command("powershell", "-Sta", "-NoProfile", "-NonInteractive", "-Command", ps)
	return cmd.Run()
}

var (
	modShell32             = syscall.NewLazyDLL("shell32.dll")
	procSHFileOperation    = modShell32.NewProc("SHFileOperationW")
	procSHEmptyRecycleBinW = modShell32.NewProc("SHEmptyRecycleBinW")
)

type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// MoveToRecycleBin sends a file or folder to the Windows Recycle Bin.
func MoveToRecycleBin(targetPath string) error {
	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		absPath = filepath.Clean(targetPath)
	}
	// pFrom must be double-null terminated
	u16, err := syscall.UTF16FromString(absPath)
	if err != nil {
		return err
	}
	u16 = append(u16, 0)

	const (
		foDelete          = 0x0003
		fofSilent         = 0x0004
		fofNoConfirmation = 0x0010
		fofAllowUndo      = 0x0040
		fofNoErrorUI      = 0x0400
	)
	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &u16[0],
		fFlags: fofSilent | fofNoConfirmation | fofAllowUndo | fofNoErrorUI,
	}
	ret, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 {
		return fmt.Errorf("SHFileOperationW code %d", ret)
	}
	return nil
}

// dialSSHAgent connects to the Windows OpenSSH agent pipe or SSH_AUTH_SOCK if set.
func dialSSHAgent() (io.ReadWriteCloser, error) {
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if strings.HasPrefix(sock, `\\.\pipe\`) {
			return os.OpenFile(sock, os.O_RDWR, 0)
		}
		if c, err := net.Dial("unix", sock); err == nil {
			return c, nil
		}
	}
	return os.OpenFile(`\\.\pipe\openssh-ssh-agent`, os.O_RDWR, 0)
}

// RenderPDFPage renders page 1 of pdfPath to outPNG using Windows.Data.Pdf and returns the page count.
func RenderPDFPage(pdfPath, outPNG string) (int, error) {
	return RenderPDFPageIndex(pdfPath, 0, outPNG)
}

// RenderPDFPageIndex renders 0-indexed pageIdx of pdfPath to outPNG using Windows.Data.Pdf and returns the page count.
func RenderPDFPageIndex(pdfPath string, pageIdx int, outPNG string) (int, error) {
	if pageIdx < 0 {
		pageIdx = 0
	}
	absPDF, err := filepath.Abs(pdfPath)
	if err != nil {
		absPDF = pdfPath
	}
	escPDF := strings.ReplaceAll(absPDF, "'", "''")
	escOut := strings.ReplaceAll(outPNG, "'", "''")
	ps := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`+"`1"+`' })[0]
Function Await($WinRtTask, $ResultType) {
    $asTask = $asTaskGeneric.MakeGenericMethod($ResultType)
    $netTask = $asTask.Invoke($null, @($WinRtTask))
    $netTask.Wait(-1) | Out-Null
    $netTask.Result
}
$asTaskAction = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' })[0]
Function AwaitAction($WinRtTask) {
    $netTask = $asTaskAction.Invoke($null, @($WinRtTask))
    $netTask.Wait(-1) | Out-Null
}
[Windows.Data.Pdf.PdfDocument, Windows.Data.Pdf, ContentType=WindowsRuntime] | Out-Null
[Windows.Storage.Streams.InMemoryRandomAccessStream, Windows.Storage.Streams, ContentType=WindowsRuntime] | Out-Null
$fsIn = [System.IO.File]::OpenRead('%s')
try {
    $ras = [System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream($fsIn)
    $pdf = Await ([Windows.Data.Pdf.PdfDocument]::LoadFromStreamAsync($ras)) ([Windows.Data.Pdf.PdfDocument])
    $count = [int]$pdf.PageCount
    $idx = %d
    if ($count -gt 0) {
        if ($idx -ge $count) { $idx = $count - 1 }
        $page = $pdf.GetPage([uint32]$idx)
        $mem = New-Object Windows.Storage.Streams.InMemoryRandomAccessStream
        AwaitAction ($page.RenderToStreamAsync($mem))
        $mem.Seek(0)
        $netStream = [System.IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($mem)
        $fsOut = [System.IO.File]::Create('%s')
        $netStream.CopyTo($fsOut)
        $fsOut.Close()
        $netStream.Close()
        $mem.Dispose()
        $page.Dispose()
        $page = $null
    }
    $pdf = $null
    $ras = $null
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
    Write-Output $count
} finally {
    $fsIn.Close()
}
`, escPDF, pageIdx, escOut)

	cmd := exec.Command("powershell", "-Sta", "-NoProfile", "-NonInteractive", "-Command", ps)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	var pages int
	fmt.Sscanf(strings.TrimSpace(string(out)), "%d", &pages)
	return pages, nil
}

// RenderRTLTextPNG renders UTF-8 text lines (Arabic/Farsi/mixed) with native Windows GDI+ cursive shaping.
func RenderRTLTextPNG(lines []string, outPNG string, widthPx, heightPx int, bgHex, fgHex string) error {
	tmpTxt, err := os.CreateTemp("", "fileterm-rtl-*.txt")
	if err != nil {
		return err
	}
	txtPath := tmpTxt.Name()
	_, _ = tmpTxt.WriteString(strings.Join(lines, "\n"))
	tmpTxt.Close()
	defer os.Remove(txtPath)

	if widthPx < 200 {
		widthPx = 360
	}
	if heightPx < 100 {
		heightPx = 400
	}
	if bgHex == "" {
		bgHex = "#1a1b26"
	}
	if fgHex == "" {
		fgHex = "#c0caf5"
	}

	escTxt := strings.ReplaceAll(txtPath, "'", "''")
	escOut := strings.ReplaceAll(outPNG, "'", "''")
	ps := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
$bmp = New-Object System.Drawing.Bitmap(%d, %d)
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAliasGridFit
$bg = [System.Drawing.ColorTranslator]::FromHtml('%s')
$fg = [System.Drawing.ColorTranslator]::FromHtml('%s')
$g.Clear($bg)
$brush = New-Object System.Drawing.SolidBrush($fg)
$font = New-Object System.Drawing.Font('Segoe UI', 11)
$sfRTL = New-Object System.Drawing.StringFormat([System.Drawing.StringFormatFlags]::DirectionRightToLeft)
$sfLTR = New-Object System.Drawing.StringFormat
$lines = [System.IO.File]::ReadAllLines('%s', [System.Text.Encoding]::UTF8)
$y = 4.0
$maxW = [float](%d - 8)
foreach ($ln in $lines) {
    if ($y -ge (%d - 16)) { break }
    if ($ln -eq '') { $y += 10; continue }
    $isRtl = $ln -match '[\u0600-\u06FF\u0750-\u077F\u08A0-\u08FF\u0590-\u05FF]'
    $sf = if ($isRtl) { $sfRTL } else { $sfLTR }
    $rect = New-Object System.Drawing.RectangleF(4.0, $y, $maxW, [float](%d - $y))
    $sz = $g.MeasureString($ln, $font, [int]$maxW, $sf)
    $g.DrawString($ln, $font, $brush, $rect, $sf)
    $y += $sz.Height + 2
}
$bmp.Save('%s', [System.Drawing.Imaging.ImageFormat]::Png)
$font.Dispose(); $brush.Dispose(); $sfRTL.Dispose(); $sfLTR.Dispose(); $g.Dispose(); $bmp.Dispose()
`, widthPx, heightPx, bgHex, fgHex, escTxt, widthPx, heightPx, heightPx, escOut)

	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// HasZoneIdentifier returns true if the NTFS Zone.Identifier ADS exists on targetPath.
func HasZoneIdentifier(targetPath string) bool {
	if targetPath == "" || IsSFTPPath(targetPath) || IsArchivePath(targetPath) {
		return false
	}
	_, err := os.Stat(filepath.Clean(targetPath) + ":Zone.Identifier")
	return err == nil
}

// UnblockZoneIdentifier removes the NTFS Zone.Identifier ADS from targetPath.
func UnblockZoneIdentifier(targetPath string) error {
	if targetPath == "" || IsSFTPPath(targetPath) || IsArchivePath(targetPath) {
		return fmt.Errorf("déblocage non supporté ici")
	}
	ads := filepath.Clean(targetPath) + ":Zone.Identifier"
	if err := os.Remove(ads); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
