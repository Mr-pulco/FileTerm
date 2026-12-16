package fs

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// FoldAccents lowercases s and strips diacritical marks (e.g. "Téléchargement" -> "telechargement").
func FoldAccents(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		switch r {
		case 'œ':
			b.WriteString("oe")
		case 'æ':
			b.WriteString("ae")
		case 'ß':
			b.WriteString("ss")
		case 'ø':
			b.WriteByte('o')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SearchResult represents a single match from SearchFiles.
type SearchResult struct {
	Entry     Entry
	RelPath   string
	Score     int
	MatchLine int
	Snippet   string
}

// SearchFiles performs a fast concurrent recursive search under root.
// Supports both filename (exact/prefix/substring/fuzzy) and file-content search.
func SearchFiles(ctx context.Context, root, query string, includeHidden, searchContent bool, maxResults int) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if maxResults <= 0 {
		maxResults = 200
	}
	if root == RecycleBinPath {
		return nil, nil
	}

	qLower := FoldAccents(query)
	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}

	dirCh := make(chan string, 1024)
	var pendingDirs sync.WaitGroup
	var mu sync.Mutex
	results := make([]SearchResult, 0, 64)
	var matchCount atomic.Int32
	// Allow collecting slightly more than maxResults before sorting so high-score matches aren't missed
	collectLimit := int32(maxResults * 4)

	enqueueDir := func(d string) {
		if ctx.Err() != nil || matchCount.Load() >= collectLimit {
			return
		}
		pendingDirs.Add(1)
		select {
		case dirCh <- d:
		default:
			// Queue full: process inline in a goroutine to avoid deadlock
			go func() {
				dirCh <- d
			}()
		}
	}

	enqueueDir(filepath.Clean(root))

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for dir := range dirCh {
				func() {
					defer pendingDirs.Done()
					if ctx.Err() != nil || matchCount.Load() >= collectLimit {
						return
					}
					des, err := os.ReadDir(dir)
					if err != nil {
						return
					}
					for _, de := range des {
						if ctx.Err() != nil || matchCount.Load() >= collectLimit {
							return
						}
						name := de.Name()
						fullPath := filepath.Join(dir, name)
						hidden := isHiddenFile(name, fullPath)
						if !includeHidden && hidden {
							continue
						}
						// Skip heavy VCS/dependency trees unless hidden files are explicitly shown
						if !includeHidden && de.IsDir() && (name == ".git" || name == "node_modules" || name == "$Recycle.Bin") {
							continue
						}

						isDir := de.IsDir()
						rel, relErr := filepath.Rel(root, fullPath)
						if relErr != nil {
							rel = name
						}

						if isDir {
							enqueueDir(fullPath)
						}

						if !searchContent {
							score := scoreMatch(name, rel, qLower)
							if score > 0 {
								info, infoErr := de.Info()
								var size int64
								var modTime = infoModTime(info, infoErr)
								if infoErr == nil {
									size = info.Size()
								}
								ext := ""
								if !isDir {
									ext = strings.ToLower(filepath.Ext(name))
								}
								res := SearchResult{
									Entry: Entry{
										Name:     name,
										Path:     fullPath,
										IsDir:    isDir,
										IsHidden: hidden,
										Size:     size,
										ModTime:  modTime,
										Ext:      ext,
									},
									RelPath: rel,
									Score:   score,
								}
								mu.Lock()
								results = append(results, res)
								mu.Unlock()
								matchCount.Add(1)
							}
						} else if !isDir {
							if lineNum, snippet, ok := searchFileContent(ctx, fullPath, qLower); ok {
								info, infoErr := de.Info()
								var size int64
								if infoErr == nil {
									size = info.Size()
								}
								res := SearchResult{
									Entry: Entry{
										Name:     name,
										Path:     fullPath,
										IsDir:    false,
										IsHidden: hidden,
										Size:     size,
										ModTime:  infoModTime(info, infoErr),
										Ext:      strings.ToLower(filepath.Ext(name)),
									},
									RelPath:   rel,
									Score:     500,
									MatchLine: lineNum,
									Snippet:   snippet,
								}
								mu.Lock()
								results = append(results, res)
								mu.Unlock()
								matchCount.Add(1)
							}
						}
					}
				}()
			}
		}()
	}

	pendingDirs.Wait()
	close(dirCh)
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		if len(results[i].RelPath) != len(results[j].RelPath) {
			return len(results[i].RelPath) < len(results[j].RelPath)
		}
		return strings.ToLower(results[i].RelPath) < strings.ToLower(results[j].RelPath)
	})

	if len(results) > maxResults {
		results = results[:maxResults]
	}
	return results, ctx.Err()
}

func infoModTime(info os.FileInfo, err error) time.Time {
	if err == nil && info != nil {
		return info.ModTime()
	}
	return time.Time{}
}

func scoreMatch(name, rel, qLower string) int {
	nLower := FoldAccents(name)
	if nLower == qLower {
		return 1000
	}
	if strings.HasPrefix(nLower, qLower) {
		return 850
	}
	if idx := strings.Index(nLower, qLower); idx >= 0 {
		return 700 - idx
	}
	rLower := FoldAccents(rel)
	if idx := strings.Index(rLower, qLower); idx >= 0 {
		return 500 - idx/4
	}
	// Fuzzy subsequence match on filename
	qi := 0
	gaps := 0
	lastMatch := -1
	for i := 0; i < len(nLower) && qi < len(qLower); i++ {
		if nLower[i] == qLower[qi] {
			if lastMatch >= 0 {
				gaps += i - lastMatch - 1
			}
			lastMatch = i
			qi++
		}
	}
	if qi == len(qLower) {
		score := 300 - gaps*5
		if score < 50 {
			score = 50
		}
		return score
	}
	return 0
}

func searchFileContent(ctx context.Context, path, qLower string) (int, string, bool) {
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 || info.Size() > 2*1024*1024 {
		return 0, "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, "", false
	}
	defer f.Close()

	// Quick binary check on first 512 bytes
	head := make([]byte, 512)
	n, err := f.Read(head)
	if n > 0 && (bytes.IndexByte(head[:n], 0) != -1 || !utf8.Valid(head[:n])) {
		return 0, "", false
	}
	if _, err := f.Seek(0, 0); err != nil {
		return 0, "", false
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		if lineNum%256 == 0 && ctx.Err() != nil {
			return 0, "", false
		}
		line := scanner.Text()
		if strings.Contains(FoldAccents(line), qLower) {
			trimmed := strings.TrimSpace(line)
			if len(trimmed) > 80 {
				trimmed = trimmed[:80] + "…"
			}
			return lineNum, trimmed, true
		}
	}
	return 0, "", false
}
