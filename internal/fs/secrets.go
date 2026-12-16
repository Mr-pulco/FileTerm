package fs

import (
	"regexp"
	"strings"
)

// SecretHit describes a detected secret pattern without exposing the secret value.
type SecretHit struct {
	Rule string
	Line int
}

var secretRules = []struct {
	Name string
	Re   *regexp.Regexp
}{
	{"Clé privée PEM", regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)},
	{"Clé AWS Access Key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"Token GitHub", regexp.MustCompile(`\b(ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)},
	{"Clé API (sk-...)", regexp.MustCompile(`\bsk-[A-Za-z0-9]{20,}\b`)},
	{"Mot de passe/Token littéral", regexp.MustCompile(`(?i)\b(password|passwd|secret|api_key|apikey|auth_token)\s*[:=]\s*["'][^"'\s]{6,}["']`)},
}

// ScanSecrets scans text content for common hardcoded secret patterns.
func ScanSecrets(content string) []SecretHit {
	var hits []SecretHit
	lines := strings.Split(content, "\n")
	for i, ln := range lines {
		for _, rule := range secretRules {
			if rule.Re.MatchString(ln) {
				hits = append(hits, SecretHit{Rule: rule.Name, Line: i + 1})
				break
			}
		}
		if len(hits) >= 10 {
			break
		}
	}
	return hits
}

// ScanFileSecrets reads up to 512 KiB of path and scans for hardcoded secret patterns.
func ScanFileSecrets(path string) []SecretHit {
	txt, isBin, err := ReadTextFile(path, 512*1024)
	if err != nil || isBin {
		return nil
	}
	return ScanSecrets(txt)
}
