package ui

import (
	"strings"
	"unicode"
)

type arabicForm struct {
	isolated rune
	final    rune
	initial  rune // 0 if right-joining only (non-connecting to next)
	medial   rune // 0 if right-joining only
}

// Arabic & Farsi contextual presentation forms.
var arabicForms = map[rune]arabicForm{
	0x0621: {0xFE80, 0xFE80, 0, 0},           // ء HAMZA
	0x0622: {0xFE81, 0xFE82, 0, 0},           // آ ALEF WITH MADDA
	0x0623: {0xFE83, 0xFE84, 0, 0},           // أ ALEF WITH HAMZA ABOVE
	0x0624: {0xFE85, 0xFE86, 0, 0},           // ؤ WAW WITH HAMZA
	0x0625: {0xFE87, 0xFE88, 0, 0},           // إ ALEF WITH HAMZA BELOW
	0x0626: {0xFE89, 0xFE8A, 0xFE8B, 0xFE8C}, // ئ YEH WITH HAMZA
	0x0627: {0xFE8D, 0xFE8E, 0, 0},           // ا ALEF
	0x0628: {0xFE8F, 0xFE90, 0xFE91, 0xFE92}, // ب BEH
	0x0629: {0xFE93, 0xFE94, 0, 0},           // ة TEH MARBUTA
	0x062A: {0xFE95, 0xFE96, 0xFE97, 0xFE98}, // ت TEH
	0x062B: {0xFE99, 0xFE9A, 0xFE9B, 0xFE9C}, // ث THEH
	0x062C: {0xFE9D, 0xFE9E, 0xFE9F, 0xFEA0}, // ج JEEM
	0x062D: {0xFEA1, 0xFEA2, 0xFEA3, 0xFEA4}, // ح HAH
	0x062E: {0xFEA5, 0xFEA6, 0xFEA7, 0xFEA8}, // خ KHAH
	0x062F: {0xFEA9, 0xFEAA, 0, 0},           // د DAL
	0x0630: {0xFEAB, 0xFEAC, 0, 0},           // ذ THAL
	0x0631: {0xFEAD, 0xFEAE, 0, 0},           // ر REH
	0x0632: {0xFEAF, 0xFEB0, 0, 0},           // ز ZAIN
	0x0633: {0xFEB1, 0xFEB2, 0xFEB3, 0xFEB4}, // س SEEN
	0x0634: {0xFEB5, 0xFEB6, 0xFEB7, 0xFEB8}, // ش SHEEN
	0x0635: {0xFEB9, 0xFEBA, 0xFEBB, 0xFEBC}, // ص SAD
	0x0636: {0xFEBD, 0xFEBE, 0xFEBF, 0xFEC0}, // ض DAD
	0x0637: {0xFEC1, 0xFEC2, 0xFEC3, 0xFEC4}, // ط TAH
	0x0638: {0xFEC5, 0xFEC6, 0xFEC7, 0xFEC8}, // ظ ZAH
	0x0639: {0xFEC9, 0xFECA, 0xFECB, 0xFECC}, // ع AIN
	0x063A: {0xFECD, 0xFECE, 0xFECF, 0xFED0}, // غ GHAIN
	0x0640: {0x0640, 0x0640, 0x0640, 0x0640}, // ـ TATWEEL
	0x0641: {0xFED1, 0xFED2, 0xFED3, 0xFED4}, // ف FEH
	0x0642: {0xFED5, 0xFED6, 0xFED7, 0xFED8}, // ق QAF
	0x0643: {0xFED9, 0xFEDA, 0xFEDB, 0xFEDC}, // ك KAF (Arabic)
	0x0644: {0xFEDD, 0xFEDE, 0xFEDF, 0xFEE0}, // ل LAM
	0x0645: {0xFEE1, 0xFEE2, 0xFEE3, 0xFEE4}, // م MEEM
	0x0646: {0xFEE5, 0xFEE6, 0xFEE7, 0xFEE8}, // ن NOON
	0x0647: {0xFEE9, 0xFEEA, 0xFEEB, 0xFEEC}, // ه HEH
	0x0648: {0xFEED, 0xFEEE, 0, 0},           // و WAW
	0x0649: {0xFEEF, 0xFEF0, 0, 0},           // ى ALEF MAKSURA
	0x064A: {0xFEF1, 0xFEF2, 0xFEF3, 0xFEF4}, // ي YEH (Arabic)

	// Farsi / Persian letters
	0x067E: {0xFB56, 0xFB57, 0xFB58, 0xFB59}, // پ PEH
	0x0686: {0xFB7A, 0xFB7B, 0xFB7C, 0xFB7D}, // چ TCHEH
	0x0698: {0xFB8A, 0xFB8B, 0, 0},           // ژ JEH
	0x06A9: {0xFB8E, 0xFB8F, 0xFB90, 0xFB91}, // ک KEHEH (Farsi)
	0x06AF: {0xFB92, 0xFB93, 0xFB94, 0xFB95}, // گ GAF
	0x06CC: {0xFBFC, 0xFBFD, 0xFBFE, 0xFBFF}, // ی FARSI YEH
	0x06C0: {0xFBA4, 0xFBA5, 0, 0},           // ۀ HEH WITH YEH ABOVE
}

var lamAlefLigatures = map[rune][2]rune{
	0x0622: {0xFEF5, 0xFEF6}, // لآ
	0x0623: {0xFEF7, 0xFEF8}, // لأ
	0x0625: {0xFEF9, 0xFEFA}, // لإ
	0x0627: {0xFEFB, 0xFEFC}, // لا
}

func isRTLLetter(r rune) bool {
	return (r >= 0x0600 && r <= 0x06FF) ||
		(r >= 0x0750 && r <= 0x077F) ||
		(r >= 0x08A0 && r <= 0x08FF) ||
		(r >= 0xFB50 && r <= 0xFDFF) ||
		(r >= 0xFE70 && r <= 0xFEFF) ||
		(r >= 0x0590 && r <= 0x05FF)
}

func hasRTL(s string) bool {
	for _, r := range s {
		if isRTLLetter(r) {
			return true
		}
	}
	return false
}

func isTransparentMark(r rune) bool {
	return unicode.IsMark(r)
}

func canJoinNext(r rune) bool {
	f, ok := arabicForms[r]
	return ok && f.initial != 0
}

func canJoinPrev(r rune) bool {
	_, ok := arabicForms[r]
	return ok
}

// shapeArabicFarsi replaces logical Arabic/Farsi letters with contextual presentation forms.
func shapeArabicFarsi(rs []rune) []rune {
	n := len(rs)
	out := make([]rune, 0, n)

	prevBase := func(idx int) rune {
		for j := idx - 1; j >= 0; j-- {
			if rs[j] == 0x200C { // ZWNJ breaks joining
				return 0
			}
			if isTransparentMark(rs[j]) {
				continue
			}
			return rs[j]
		}
		return 0
	}

	nextBase := func(idx int) rune {
		for j := idx + 1; j < n; j++ {
			if rs[j] == 0x200C {
				return 0
			}
			if isTransparentMark(rs[j]) {
				continue
			}
			return rs[j]
		}
		return 0
	}

	for i := 0; i < n; i++ {
		r := rs[i]
		if r == 0x200C || r == 0x200D {
			continue
		}
		// Check LAM + ALEF ligatures
		if r == 0x0644 {
			nextIdx := -1
			for j := i + 1; j < n; j++ {
				if isTransparentMark(rs[j]) {
					continue
				}
				nextIdx = j
				break
			}
			if nextIdx != -1 {
				if lig, ok := lamAlefLigatures[rs[nextIdx]]; ok {
					pb := prevBase(i)
					if canJoinNext(pb) {
						out = append(out, lig[1])
					} else {
						out = append(out, lig[0])
					}
					// Keep any marks between LAM and ALEF
					for k := i + 1; k < nextIdx; k++ {
						if isTransparentMark(rs[k]) {
							out = append(out, rs[k])
						}
					}
					i = nextIdx
					continue
				}
			}
		}

		f, ok := arabicForms[r]
		if !ok {
			out = append(out, r)
			continue
		}
		joinPrev := canJoinNext(prevBase(i))
		joinNext := f.initial != 0 && canJoinPrev(nextBase(i))
		switch {
		case joinPrev && joinNext && f.medial != 0:
			out = append(out, f.medial)
		case joinPrev:
			out = append(out, f.final)
		case joinNext && f.initial != 0:
			out = append(out, f.initial)
		default:
			out = append(out, f.isolated)
		}
	}
	return out
}

func mirrorBracket(r rune) rune {
	switch r {
	case '(':
		return ')'
	case ')':
		return '('
	case '[':
		return ']'
	case ']':
		return '['
	case '«':
		return '»'
	case '»':
		return '«'
	default:
		return r
	}
}

func isLTRRunChar(r rune) bool {
	if (r >= '0' && r <= '9') || (r >= 0x0660 && r <= 0x0669) || (r >= 0x06F0 && r <= 0x06F9) {
		return true
	}
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}

// shapeBiDiLine shapes Arabic/Farsi glyphs and reorders RTL runs for LTR terminal display.
func shapeBiDiLine(s string) string {
	if !hasRTL(s) {
		return s
	}
	shaped := shapeArabicFarsi([]rune(s))

	// Group into directional runs: LTR runs (numbers, Latin words) vs RTL/neutral runs
	type run struct {
		isLTR bool
		runes []rune
	}
	var runs []run
	for i := 0; i < len(shaped); {
		if isLTRRunChar(shaped[i]) {
			start := i
			i++
			for i < len(shaped) {
				if isLTRRunChar(shaped[i]) {
					i++
					continue
				}
				// Keep '.' or ',' or '-' inside numbers/Latin phrases
				if (shaped[i] == '.' || shaped[i] == ',' || shaped[i] == '/' || shaped[i] == '-') &&
					i+1 < len(shaped) && isLTRRunChar(shaped[i+1]) {
					i++
					continue
				}
				// Keep single space between two LTR words
				if shaped[i] == ' ' && i+1 < len(shaped) && isLTRRunChar(shaped[i+1]) {
					i++
					continue
				}
				break
			}
			runs = append(runs, run{isLTR: true, runes: shaped[start:i]})
		} else {
			start := i
			i++
			for i < len(shaped) && !isLTRRunChar(shaped[i]) {
				i++
			}
			runs = append(runs, run{isLTR: false, runes: shaped[start:i]})
		}
	}

	// Reverse order of runs for RTL display, and reverse clusters inside each RTL run
	var out strings.Builder
	for ri := len(runs) - 1; ri >= 0; ri-- {
		rn := runs[ri]
		if rn.isLTR {
			for _, r := range rn.runes {
				out.WriteRune(r)
			}
			continue
		}
		// Split RTL run into base+combining-mark clusters and emit in reverse
		var clusters [][]rune
		for _, r := range rn.runes {
			if isTransparentMark(r) && len(clusters) > 0 {
				clusters[len(clusters)-1] = append(clusters[len(clusters)-1], r)
			} else {
				clusters = append(clusters, []rune{mirrorBracket(r)})
			}
		}
		for ci := len(clusters) - 1; ci >= 0; ci-- {
			for _, r := range clusters[ci] {
				out.WriteRune(r)
			}
		}
	}
	return out.String()
}
