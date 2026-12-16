package fs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func findGitRoot(dir string) string {
	cur := filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// GetGitStatus returns the active Git branch and a map of immediate child names
// in dir to their short git status ("M", "A", "?", "D", "R").
func GetGitStatus(dir string) (string, map[string]string) {
	if dir == "" || dir == RecycleBinPath || IsSFTPPath(dir) || IsArchivePath(dir) {
		return "", nil
	}
	repoRoot := findGitRoot(dir)
	if repoRoot == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", dir, "status", "--porcelain=v1", "-b")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", nil
	}

	statuses := make(map[string]string)
	var branch string
	cleanDir := filepath.Clean(dir)

	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	for _, ln := range lines {
		if strings.HasPrefix(ln, "## ") {
			branch = parseGitBranchLine(ln)
			continue
		}
		if len(ln) < 4 {
			continue
		}
		xy := ln[:2]
		rel := strings.TrimSpace(ln[3:])
		if idx := strings.Index(rel, " -> "); idx != -1 {
			rel = rel[idx+4:]
		}
		rel = strings.Trim(rel, `"`)
		full := filepath.Join(repoRoot, filepath.FromSlash(rel))

		relToDir, err := filepath.Rel(cleanDir, full)
		if err != nil || strings.HasPrefix(relToDir, "..") {
			continue
		}
		topChild := strings.Split(relToDir, string(filepath.Separator))[0]
		code := "?"
		switch {
		case xy == "??":
			code = "?"
		case strings.Contains(xy, "D"):
			code = "D"
		case strings.Contains(xy, "A"):
			code = "A"
		case strings.Contains(xy, "R"):
			code = "R"
		default:
			code = "M"
		}
		// Keep highest priority if multiple files inside a folder
		if prev, exists := statuses[topChild]; !exists || prev == "?" {
			statuses[topChild] = code
		}
	}
	return branch, statuses
}

// InitGit initializes a new Git repository in dir.
func InitGit(dir string) error {
	if dir == "" || dir == RecycleBinPath || IsSFTPPath(dir) || IsArchivePath(dir) {
		return fmt.Errorf("impossible d'initialiser Git ici")
	}
	cmd := exec.Command("git", "-C", dir, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// GitFileEntry represents a file in `git status --porcelain=v1`.
type GitFileEntry struct {
	RelPath  string
	XY       string
	Staged   bool
	Unstaged bool
}

// GetGitDetailedStatus returns repoRoot, branch, and all changed/untracked files.
func GetGitDetailedStatus(dir string) (string, string, []GitFileEntry, error) {
	if dir == "" || dir == RecycleBinPath || IsSFTPPath(dir) || IsArchivePath(dir) {
		return "", "", nil, fmt.Errorf("Git non disponible ici")
	}
	repoRoot := findGitRoot(dir)
	if repoRoot == "" {
		return "", "", nil, fmt.Errorf("aucun dépôt Git trouvé")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", repoRoot, "status", "--porcelain=v1", "-b")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", "", nil, err
	}
	var branch string
	var files []GitFileEntry
	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	for _, ln := range lines {
		if strings.HasPrefix(ln, "## ") {
			branch = parseGitBranchLine(ln)
			continue
		}
		if len(ln) < 4 {
			continue
		}
		xy := ln[:2]
		rel := strings.TrimSpace(ln[3:])
		if idx := strings.Index(rel, " -> "); idx != -1 {
			rel = rel[idx+4:]
		}
		rel = strings.Trim(rel, `"`)
		staged := xy[0] != ' ' && xy[0] != '?'
		unstaged := xy[1] != ' ' || xy == "??"
		files = append(files, GitFileEntry{
			RelPath:  rel,
			XY:       xy,
			Staged:   staged,
			Unstaged: unstaged,
		})
	}
	return repoRoot, branch, files, nil
}

func parseGitBranchLine(ln string) string {
	b := strings.TrimPrefix(ln, "## ")
	if idx := strings.Index(b, "..."); idx != -1 {
		b = b[:idx]
	}
	b = strings.TrimPrefix(b, "No commits yet on ")
	b = strings.TrimPrefix(b, "Initial commit on ")
	return strings.TrimSpace(b)
}

func runGitCmd(repoRoot string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repoRoot}, args...)...)
	out, err := cmd.CombinedOutput()
	txt := strings.TrimSpace(string(out))
	if err != nil {
		if txt != "" {
			return txt, fmt.Errorf("%s", txt)
		}
		return "", err
	}
	return txt, nil
}

// GitStage stages a single path.
func GitStage(repoRoot, relPath string) error {
	_, err := runGitCmd(repoRoot, "add", "--", relPath)
	return err
}

// GitUnstage unstages a single path.
func GitUnstage(repoRoot, relPath string) error {
	_, err := runGitCmd(repoRoot, "reset", "HEAD", "--", relPath)
	return err
}

// GitStageAll stages all changes.
func GitStageAll(repoRoot string) error {
	_, err := runGitCmd(repoRoot, "add", "-A")
	return err
}

// GitUnstageAll unstages all changes.
func GitUnstageAll(repoRoot string) error {
	_, err := runGitCmd(repoRoot, "reset", "HEAD")
	return err
}

// GitCommit commits staged changes with msg.
func GitCommit(repoRoot, msg string) (string, error) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return "", fmt.Errorf("message de commit vide")
	}
	return runGitCmd(repoRoot, "commit", "-m", msg)
}

// GitPull pulls from remote.
func GitPull(repoRoot string) (string, error) {
	return runGitCmd(repoRoot, "pull")
}

// GitPush pushes to remote.
func GitPush(repoRoot string) (string, error) {
	return runGitCmd(repoRoot, "push")
}

// GitCheckout switches to or creates a branch.
func GitCheckout(repoRoot, branch string, create bool) (string, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return "", fmt.Errorf("nom de branche vide")
	}
	if create {
		return runGitCmd(repoRoot, "checkout", "-b", branch)
	}
	return runGitCmd(repoRoot, "checkout", branch)
}

// GitFileDiff returns a unified diff for relPath as LineDiffItems.
func GitFileDiff(repoRoot, relPath string, staged bool) ([]LineDiffItem, error) {
	args := []string{"diff"}
	if staged {
		args = append(args, "--staged")
	}
	args = append(args, "--", relPath)
	out, err := runGitCmd(repoRoot, args...)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return []LineDiffItem{{Op: LineSame, Text: "(aucune différence)"}}, nil
	}
	var items []LineDiffItem
	for _, ln := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		op := LineSame
		if strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++") {
			op = LineAdd
		} else if strings.HasPrefix(ln, "-") && !strings.HasPrefix(ln, "---") {
			op = LineDel
		}
		items = append(items, LineDiffItem{Op: op, Text: ln})
	}
	return items, nil
}
