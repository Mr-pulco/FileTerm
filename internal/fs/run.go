package fs

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
)

// IsRunnableExt returns true if the extension has a known terminal runner.
func IsRunnableExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".ps1", ".py", ".go", ".js", ".mjs", ".ts", ".bat", ".cmd", ".sh", ".exe", ".rb", ".pl":
		return true
	default:
		return false
	}
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func encodePowerShellBase64(script string) string {
	u16 := utf16.Encode([]rune(script))
	buf := make([]byte, len(u16)*2)
	for i, v := range u16 {
		buf[i*2] = byte(v)
		buf[i*2+1] = byte(v >> 8)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func wtDefaultProfileGUID() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(localAppData, "Packages", "Microsoft.WindowsTerminal_8wekyb3d8bbwe", "LocalState", "settings.json"),
		filepath.Join(localAppData, "Packages", "Microsoft.WindowsTerminalPreview_8wekyb3d8bbwe", "LocalState", "settings.json"),
		filepath.Join(localAppData, "Microsoft", "Windows Terminal", "settings.json"),
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var doc struct {
			DefaultProfile string `json:"defaultProfile"`
		}
		if err := json.Unmarshal(raw, &doc); err == nil && doc.DefaultProfile != "" {
			return doc.DefaultProfile
		}
	}
	return ""
}

// BuildRunCommand constructs an *exec.Cmd that opens a new terminal window
// to run targetPath and keeps it open until Enter is pressed.
func BuildRunCommand(targetPath string) (*exec.Cmd, error) {
	info, err := os.Stat(targetPath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("impossible d'exécuter un dossier")
	}

	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		absPath = targetPath
	}
	ext := strings.ToLower(filepath.Ext(absPath))
	dir := filepath.Dir(absPath)

	if runtime.GOOS == "windows" {
		shell := "pwsh"
		if _, err := exec.LookPath("pwsh"); err != nil {
			shell = "powershell"
		}

		var invoke string
		switch ext {
		case ".ps1":
			invoke = "& " + psQuote(absPath)
		case ".py":
			py := "python"
			if _, err := exec.LookPath("python"); err != nil {
				if _, err2 := exec.LookPath("py"); err2 == nil {
					py = "py"
				}
			}
			invoke = "& " + py + " " + psQuote(absPath)
		case ".go":
			invoke = "& go run " + psQuote(absPath)
		case ".js", ".mjs":
			invoke = "& node " + psQuote(absPath)
		case ".ts":
			invoke = "& npx tsx " + psQuote(absPath)
		case ".bat", ".cmd":
			invoke = "& cmd /c " + psQuote(absPath)
		case ".sh":
			invoke = "& bash " + psQuote(absPath)
		case ".rb":
			invoke = "& ruby " + psQuote(absPath)
		case ".pl":
			invoke = "& perl " + psQuote(absPath)
		case ".exe":
			invoke = "& " + psQuote(absPath)
		default:
			return nil, fmt.Errorf("extension non exécutable directement: %s", ext)
		}

		script := fmt.Sprintf(
			"$LASTEXITCODE = 0; Write-Host '▶ %s' -ForegroundColor Cyan; %s; Write-Host ''; Write-Host (\"[Terminé - Code: $LASTEXITCODE] Appuyez sur Entrée pour fermer...\") -ForegroundColor DarkGray; [void](Read-Host)",
			strings.ReplaceAll(filepath.Base(absPath), "'", "''"),
			invoke,
		)
		encoded := encodePowerShellBase64(script)

		var cmd *exec.Cmd
		if _, err := exec.LookPath("wt.exe"); err == nil {
			args := []string{"-w", "new"}
			if prof := wtDefaultProfileGUID(); prof != "" {
				args = append(args, "-p", prof)
			}
			args = append(args, "-d", dir, shell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encoded)
			cmd = exec.Command("wt.exe", args...)
		} else {
			cmd = exec.Command("cmd", "/c", "start", filepath.Base(absPath), shell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encoded)
		}
		cmd.Dir = dir
		return cmd, nil
	}

	// Unix/macOS
	var runner string
	switch ext {
	case ".py":
		runner = "python3"
	case ".go":
		runner = "go run"
	case ".js", ".mjs":
		runner = "node"
	case ".sh", "":
		runner = "bash"
	case ".ps1":
		runner = "pwsh -File"
	default:
		return nil, fmt.Errorf("extension non supportée: %s", ext)
	}
	shCmd := fmt.Sprintf("%s %q; echo ''; read -p 'Appuyez sur Entrée pour fermer...' _", runner, absPath)
	for _, term := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xterm"} {
		if _, err := exec.LookPath(term); err == nil {
			flag := "-e"
			if term == "gnome-terminal" {
				flag = "--"
			}
			cmd := exec.Command(term, flag, "bash", "-c", shCmd)
			cmd.Dir = dir
			return cmd, nil
		}
	}
	cmd := exec.Command("bash", "-c", shCmd)
	cmd.Dir = dir
	return cmd, nil
}

// LaunchInNewTerminal starts targetPath in a detached new terminal window.
func LaunchInNewTerminal(targetPath string) error {
	cmd, err := BuildRunCommand(targetPath)
	if err != nil {
		return err
	}
	return cmd.Start()
}
