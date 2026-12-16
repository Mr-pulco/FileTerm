package fs

import (
	"fmt"
	"strings"
)

// DiffKind describes the comparison status between two directory panes.
type DiffKind int

const (
	DiffNone DiffKind = iota
	DiffSame
	DiffOnly
	DiffNewer
	DiffOlder
	DiffDiff
)

// CompareEntries compares entries by name between left and right panes.
// Returns maps keyed by Entry.Name for left and right.
func CompareEntries(left, right []Entry) (map[string]DiffKind, map[string]DiffKind) {
	leftMap := make(map[string]Entry, len(left))
	rightMap := make(map[string]Entry, len(right))
	for _, e := range left {
		leftMap[e.Name] = e
	}
	for _, e := range right {
		rightMap[e.Name] = e
	}

	leftRes := make(map[string]DiffKind, len(left))
	rightRes := make(map[string]DiffKind, len(right))

	for name, le := range leftMap {
		re, ok := rightMap[name]
		if !ok {
			leftRes[name] = DiffOnly
			continue
		}
		if le.IsDir && re.IsDir {
			leftRes[name] = DiffSame
			rightRes[name] = DiffSame
			continue
		}
		if le.IsDir != re.IsDir || le.Size != re.Size {
			if le.ModTime.After(re.ModTime) {
				leftRes[name] = DiffNewer
				rightRes[name] = DiffOlder
			} else if re.ModTime.After(le.ModTime) {
				leftRes[name] = DiffOlder
				rightRes[name] = DiffNewer
			} else {
				leftRes[name] = DiffDiff
				rightRes[name] = DiffDiff
			}
			continue
		}
		leftRes[name] = DiffSame
		rightRes[name] = DiffSame
	}
	for name := range rightMap {
		if _, ok := leftMap[name]; !ok {
			rightRes[name] = DiffOnly
		}
	}
	return leftRes, rightRes
}

// LineDiffOp identifies a line-level diff operation.
type LineDiffOp int

const (
	LineSame LineDiffOp = iota
	LineDel
	LineAdd
)

// LineDiffItem represents one line in a file-to-file diff view.
type LineDiffItem struct {
	Op      LineDiffOp
	LeftNo  int
	RightNo int
	Text    string
}

// ComputeLineDiff computes a line-by-line LCS diff between two text files.
func ComputeLineDiff(leftPath, rightPath string) ([]LineDiffItem, error) {
	lTxt, _, err := ReadTextFile(leftPath, 1024*1024)
	if err != nil {
		return nil, fmt.Errorf("gauche: %w", err)
	}
	rTxt, _, err := ReadTextFile(rightPath, 1024*1024)
	if err != nil {
		return nil, fmt.Errorf("droite: %w", err)
	}
	return ComputeLineDiffText(lTxt, rTxt), nil
}

// ComputeLineDiffText computes a line-by-line LCS diff between two strings.
func ComputeLineDiffText(lTxt, rTxt string) []LineDiffItem {
	a := strings.Split(strings.ReplaceAll(lTxt, "\r\n", "\n"), "\n")
	b := strings.Split(strings.ReplaceAll(rTxt, "\r\n", "\n"), "\n")

	// Cap LCS matrix size for very large files
	if len(a) > 2000 {
		a = a[:2000]
	}
	if len(b) > 2000 {
		b = b[:2000]
	}

	m, n := len(a), len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var out []LineDiffItem
	i, j := 0, 0
	for i < m && j < n {
		if a[i] == b[j] {
			out = append(out, LineDiffItem{Op: LineSame, LeftNo: i + 1, RightNo: j + 1, Text: a[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			out = append(out, LineDiffItem{Op: LineDel, LeftNo: i + 1, Text: a[i]})
			i++
		} else {
			out = append(out, LineDiffItem{Op: LineAdd, RightNo: j + 1, Text: b[j]})
			j++
		}
	}
	for i < m {
		out = append(out, LineDiffItem{Op: LineDel, LeftNo: i + 1, Text: a[i]})
		i++
	}
	for j < n {
		out = append(out, LineDiffItem{Op: LineAdd, RightNo: j + 1, Text: b[j]})
		j++
	}
	return out
}
