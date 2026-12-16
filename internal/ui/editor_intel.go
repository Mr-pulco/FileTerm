package ui

import (
	"fileterm/internal/fs"
	"regexp"
	"sort"
	"strings"
)

// SymbolKind classifies an extracted code symbol or completion item.
type SymbolKind int

const (
	SymFunc SymbolKind = iota
	SymType
	SymVar
	SymParam
	SymSection
	SymKeyword
)

func (k SymbolKind) Icon() string {
	switch k {
	case SymFunc:
		return "ƒ"
	case SymType:
		return "◆"
	case SymVar:
		return "𝑥"
	case SymParam:
		return "𝑝"
	case SymSection:
		return "#"
	default:
		return "•"
	}
}

// EditorSymbol represents a function, type, variable, parameter, or section in the active file.
type EditorSymbol struct {
	Kind   SymbolKind
	Name   string
	Detail string
	Line   int // 0-indexed
}

// CompletionItem represents one autocomplete suggestion in the editor.
type CompletionItem struct {
	Label  string
	Detail string
	Kind   SymbolKind
}

var (
	reGoFunc      = regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)\s*(\([^)]*\))`)
	reGoType      = regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+(\w+)`)
	reGoVar       = regexp.MustCompile(`^(?:var|const)\s+([A-Za-z_]\w*)(?:\s+([^=]+))?`)
	reGoShortVar  = regexp.MustCompile(`^([A-Za-z_]\w*)\s*:=`)
	reJSFunc      = regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*(\([^)]*\))`)
	reJSArrow     = regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(\([^)]*\))\s*=>`)
	reJSType      = regexp.MustCompile(`^(?:export\s+)?(?:class|interface|type)\s+([A-Za-z_$][\w$]*)`)
	reJSVar       = regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)`)
	rePyFunc      = regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z_]\w*)\s*(\([^)]*\))`)
	rePyClass     = regexp.MustCompile(`^class\s+([A-Za-z_]\w*)`)
	rePyVar       = regexp.MustCompile(`^([A-Za-z_]\w*)\s*=[^=]`)
	rePSFunc      = regexp.MustCompile(`(?i)^function\s+([A-Za-z_][\w-]*)\s*(\([^)]*\))?`)
	rePSVar       = regexp.MustCompile(`^(\$[A-Za-z_]\w*)\s*=`)
	rePSParam     = regexp.MustCompile(`(\$[A-Za-z_]\w*)`)
	reShFunc      = regexp.MustCompile(`^(?:function\s+)?([A-Za-z_]\w*)\s*\(\s*\)`)
	reShVar       = regexp.MustCompile(`^(?:export\s+|local\s+)?([A-Za-z_]\w*)=`)
	reJSONKey     = regexp.MustCompile(`^\s{1,4}"([^"]+)"\s*:`)
	reHTMLID      = regexp.MustCompile(`id=["']([^"']+)["']`)
	reCSSSelector = regexp.MustCompile(`^([.#]?[A-Za-z_][\w\-\s,.:>#]+)\s*\{`)
)

// extractEditorSymbols parses lines for functions (with parameters), types, variables, and headings.
func extractEditorSymbols(lines [][]rune, ext string) []EditorSymbol {
	ext = strings.ToLower(ext)
	var syms []EditorSymbol
	inPSParam := false

	for i, rs := range lines {
		raw := string(rs)
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}

		switch ext {
		case ".go":
			if m := reGoFunc.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymFunc, Name: m[1], Detail: m[2], Line: i})
			} else if m := reGoType.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymType, Name: m[1], Detail: m[2], Line: i})
			} else if m := reGoVar.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymVar, Name: m[1], Detail: strings.TrimSpace(m[2]), Line: i})
			} else if m := reGoShortVar.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymVar, Name: m[1], Line: i})
			}

		case ".js", ".ts", ".jsx", ".tsx", ".mjs", ".cjs":
			if m := reJSFunc.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymFunc, Name: m[1], Detail: m[2], Line: i})
			} else if m := reJSArrow.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymFunc, Name: m[1], Detail: m[2], Line: i})
			} else if m := reJSType.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymType, Name: m[1], Line: i})
			} else if m := reJSVar.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymVar, Name: m[1], Line: i})
			}

		case ".py":
			if m := rePyFunc.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymFunc, Name: m[1], Detail: m[2], Line: i})
			} else if m := rePyClass.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymType, Name: m[1], Line: i})
			} else if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
				if m := rePyVar.FindStringSubmatch(trimmed); m != nil {
					syms = append(syms, EditorSymbol{Kind: SymVar, Name: m[1], Line: i})
				}
			}

		case ".ps1", ".psm1", ".psd1":
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "param(") || lower == "param" {
				inPSParam = true
			}
			if inPSParam {
				for _, pm := range rePSParam.FindAllStringSubmatch(trimmed, -1) {
					syms = append(syms, EditorSymbol{Kind: SymParam, Name: pm[1], Detail: "param", Line: i})
				}
				if strings.Contains(trimmed, ")") {
					inPSParam = false
				}
				continue
			}
			if m := rePSFunc.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymFunc, Name: m[1], Detail: m[2], Line: i})
			} else if m := rePSVar.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymVar, Name: m[1], Line: i})
			}

		case ".sh", ".bash", ".zsh":
			if m := reShFunc.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymFunc, Name: m[1], Detail: "()", Line: i})
			} else if m := reShVar.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymVar, Name: m[1], Line: i})
			}

		case ".md":
			if strings.HasPrefix(trimmed, "#") {
				title := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
				if title != "" {
					syms = append(syms, EditorSymbol{Kind: SymSection, Name: title, Line: i})
				}
			}

		case ".json":
			if m := reJSONKey.FindStringSubmatch(raw); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymSection, Name: m[1], Line: i})
			}

		case ".html", ".htm", ".xml", ".svg":
			if m := reHTMLID.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymSection, Name: "#" + m[1], Line: i})
			}

		case ".css", ".scss":
			if m := reCSSSelector.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymSection, Name: strings.TrimSpace(m[1]), Line: i})
			}

		default:
			if m := reJSFunc.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymFunc, Name: m[1], Detail: m[2], Line: i})
			} else if m := rePyVar.FindStringSubmatch(trimmed); m != nil {
				syms = append(syms, EditorSymbol{Kind: SymVar, Name: m[1], Line: i})
			}
		}
	}
	return syms
}

func wordPrefixAtCursor(e CodeEditor) string {
	if e.Row < 0 || e.Row >= len(e.Lines) {
		return ""
	}
	line := e.Lines[e.Row]
	col := e.Col
	if col > len(line) {
		col = len(line)
	}
	ext := strings.ToLower(e.Ext)
	allowDot := ext == ".go" || ext == ".js" || ext == ".ts" || ext == ".jsx" || ext == ".tsx" || ext == ".py" || ext == ".java"
	allowSlash := ext == ".bat" || ext == ".cmd"
	start := col
	for start > 0 {
		r := line[start-1]
		if isIdentChar(r) || (allowDot && r == '.') || (allowSlash && r == '/') {
			start--
			continue
		}
		break
	}
	if start == col {
		return ""
	}
	return string(line[start:col])
}

var editorPSCmdlets = []string{
	"Get-ChildItem", "New-Item", "Remove-Item", "Copy-Item", "Move-Item",
	"Set-Location", "Get-Location", "Get-Content", "Set-Content", "Add-Content",
	"Out-File", "Invoke-WebRequest", "Invoke-RestMethod", "Where-Object",
	"ForEach-Object", "Select-Object", "Sort-Object", "Format-Table",
	"ConvertTo-Json", "ConvertFrom-Json", "Test-Path", "Start-Process",
	"Get-Process", "Stop-Process", "Get-Service", "Write-Host", "Write-Output",
	"Write-Error", "Read-Host", "Import-Module",
}

var langBuiltinsMap = map[string][]CompletionItem{
	".go": {
		{Label: "fmt.Println", Detail: "(a ...any)", Kind: SymFunc},
		{Label: "fmt.Sprintf", Detail: "(format string, a ...any)", Kind: SymFunc},
		{Label: "fmt.Errorf", Detail: "(format string, a ...any)", Kind: SymFunc},
		{Label: "os.ReadFile", Detail: "(name string)", Kind: SymFunc},
		{Label: "os.WriteFile", Detail: "(name string, data []byte, perm)", Kind: SymFunc},
		{Label: "os.MkdirAll", Detail: "(path string, perm)", Kind: SymFunc},
		{Label: "os.Open", Detail: "(name string)", Kind: SymFunc},
		{Label: "strings.Contains", Detail: "(s, substr string)", Kind: SymFunc},
		{Label: "strings.HasPrefix", Detail: "(s, prefix string)", Kind: SymFunc},
		{Label: "strings.HasSuffix", Detail: "(s, suffix string)", Kind: SymFunc},
		{Label: "strings.Split", Detail: "(s, sep string)", Kind: SymFunc},
		{Label: "strings.Join", Detail: "(elems []string, sep string)", Kind: SymFunc},
		{Label: "strings.TrimSpace", Detail: "(s string)", Kind: SymFunc},
		{Label: "filepath.Join", Detail: "(elem ...string)", Kind: SymFunc},
		{Label: "json.Marshal", Detail: "(v any)", Kind: SymFunc},
		{Label: "json.Unmarshal", Detail: "(data []byte, v any)", Kind: SymFunc},
		{Label: "errors.New", Detail: "(text string)", Kind: SymFunc},
		{Label: "context.Background", Detail: "()", Kind: SymFunc},
		{Label: "time.Now", Detail: "()", Kind: SymFunc},
	},
	".js": {
		{Label: "console.log", Detail: "(...data)", Kind: SymFunc},
		{Label: "console.error", Detail: "(...data)", Kind: SymFunc},
		{Label: "JSON.stringify", Detail: "(value)", Kind: SymFunc},
		{Label: "JSON.parse", Detail: "(text)", Kind: SymFunc},
		{Label: "Promise.all", Detail: "(values)", Kind: SymFunc},
		{Label: "fetch", Detail: "(input, init)", Kind: SymFunc},
		{Label: "setTimeout", Detail: "(cb, ms)", Kind: SymFunc},
		{Label: "setInterval", Detail: "(cb, ms)", Kind: SymFunc},
		{Label: "Array.isArray", Detail: "(arg)", Kind: SymFunc},
		{Label: "Object.keys", Detail: "(obj)", Kind: SymFunc},
		{Label: "Object.entries", Detail: "(obj)", Kind: SymFunc},
		{Label: "document.querySelector", Detail: "(selectors)", Kind: SymFunc},
		{Label: "addEventListener", Detail: "(type, listener)", Kind: SymFunc},
	},
	".py": {
		{Label: "print", Detail: "(*values)", Kind: SymFunc},
		{Label: "len", Detail: "(obj)", Kind: SymFunc},
		{Label: "range", Detail: "(start, stop, step)", Kind: SymFunc},
		{Label: "enumerate", Detail: "(iterable)", Kind: SymFunc},
		{Label: "isinstance", Detail: "(obj, class)", Kind: SymFunc},
		{Label: "sorted", Detail: "(iterable, key)", Kind: SymFunc},
		{Label: "open", Detail: "(file, mode)", Kind: SymFunc},
		{Label: "os.path.join", Detail: "(*paths)", Kind: SymFunc},
		{Label: "json.loads", Detail: "(s)", Kind: SymFunc},
		{Label: "json.dumps", Detail: "(obj)", Kind: SymFunc},
		{Label: "subprocess.run", Detail: "(args)", Kind: SymFunc},
		{Label: "Exception", Detail: "class", Kind: SymType},
		{Label: "ValueError", Detail: "class", Kind: SymType},
	},
	".sh": {
		{Label: "echo", Detail: "cmd", Kind: SymFunc},
		{Label: "printf", Detail: "cmd", Kind: SymFunc},
		{Label: "grep", Detail: "cmd", Kind: SymFunc},
		{Label: "awk", Detail: "cmd", Kind: SymFunc},
		{Label: "sed", Detail: "cmd", Kind: SymFunc},
		{Label: "find", Detail: "cmd", Kind: SymFunc},
		{Label: "curl", Detail: "cmd", Kind: SymFunc},
		{Label: "chmod", Detail: "cmd", Kind: SymFunc},
		{Label: "systemctl", Detail: "cmd", Kind: SymFunc},
		{Label: "-rf", Detail: "flag", Kind: SymParam},
		{Label: "-la", Detail: "flag", Kind: SymParam},
		{Label: "--help", Detail: "flag", Kind: SymParam},
		{Label: "--version", Detail: "flag", Kind: SymParam},
		{Label: "--force", Detail: "flag", Kind: SymParam},
		{Label: "--recursive", Detail: "flag", Kind: SymParam},
	},
	".bat": {
		{Label: "echo", Detail: "cmd", Kind: SymFunc},
		{Label: "setlocal", Detail: "cmd", Kind: SymFunc},
		{Label: "endlocal", Detail: "cmd", Kind: SymFunc},
		{Label: "robocopy", Detail: "cmd", Kind: SymFunc},
		{Label: "xcopy", Detail: "cmd", Kind: SymFunc},
		{Label: "/b", Detail: "flag", Kind: SymParam},
		{Label: "/p", Detail: "flag", Kind: SymParam},
		{Label: "/s", Detail: "flag", Kind: SymParam},
		{Label: "/q", Detail: "flag", Kind: SymParam},
		{Label: "/f", Detail: "flag", Kind: SymParam},
		{Label: "/y", Detail: "flag", Kind: SymParam},
	},
	".rs": {
		{Label: "println!", Detail: "macro", Kind: SymFunc},
		{Label: "format!", Detail: "macro", Kind: SymFunc},
		{Label: "Option", Detail: "enum", Kind: SymType},
		{Label: "Result", Detail: "enum", Kind: SymType},
		{Label: "String", Detail: "struct", Kind: SymType},
		{Label: "Vec", Detail: "struct", Kind: SymType},
		{Label: "struct", Detail: "mot-clé", Kind: SymKeyword},
		{Label: "match", Detail: "mot-clé", Kind: SymKeyword},
		{Label: "impl", Detail: "mot-clé", Kind: SymKeyword},
	},
	".c": {
		{Label: "printf", Detail: "(fmt, ...)", Kind: SymFunc},
		{Label: "malloc", Detail: "(size)", Kind: SymFunc},
		{Label: "free", Detail: "(ptr)", Kind: SymFunc},
		{Label: "sizeof", Detail: "(type)", Kind: SymFunc},
		{Label: "struct", Detail: "mot-clé", Kind: SymKeyword},
		{Label: "typedef", Detail: "mot-clé", Kind: SymKeyword},
		{Label: "size_t", Detail: "type", Kind: SymType},
		{Label: "uint8_t", Detail: "type", Kind: SymType},
		{Label: "uint32_t", Detail: "type", Kind: SymType},
	},
	".java": {
		{Label: "System.out.println", Detail: "(x)", Kind: SymFunc},
		{Label: "String", Detail: "class", Kind: SymType},
		{Label: "ArrayList", Detail: "class", Kind: SymType},
		{Label: "HashMap", Detail: "class", Kind: SymType},
		{Label: "public", Detail: "mot-clé", Kind: SymKeyword},
		{Label: "private", Detail: "mot-clé", Kind: SymKeyword},
		{Label: "interface", Detail: "mot-clé", Kind: SymKeyword},
		{Label: "implements", Detail: "mot-clé", Kind: SymKeyword},
	},
	".php": {
		{Label: "json_encode", Detail: "($value)", Kind: SymFunc},
		{Label: "json_decode", Detail: "($json)", Kind: SymFunc},
		{Label: "str_replace", Detail: "($search, $replace, $sub)", Kind: SymFunc},
		{Label: "var_dump", Detail: "($value)", Kind: SymFunc},
		{Label: "isset", Detail: "($var)", Kind: SymFunc},
		{Label: "empty", Detail: "($var)", Kind: SymFunc},
	},
	".html": {
		{Label: "class=", Detail: "attr", Kind: SymParam},
		{Label: "id=", Detail: "attr", Kind: SymParam},
		{Label: "href=", Detail: "attr", Kind: SymParam},
		{Label: "src=", Detail: "attr", Kind: SymParam},
		{Label: "type=", Detail: "attr", Kind: SymParam},
		{Label: "placeholder=", Detail: "attr", Kind: SymParam},
	},
	".css": {
		{Label: "display", Detail: "prop", Kind: SymParam},
		{Label: "flex-direction", Detail: "prop", Kind: SymParam},
		{Label: "justify-content", Detail: "prop", Kind: SymParam},
		{Label: "align-items", Detail: "prop", Kind: SymParam},
		{Label: "background-color", Detail: "prop", Kind: SymParam},
		{Label: "border-radius", Detail: "prop", Kind: SymParam},
		{Label: "font-size", Detail: "prop", Kind: SymParam},
		{Label: "position", Detail: "prop", Kind: SymParam},
	},
}

func builtinsForExt(ext string) []CompletionItem {
	switch ext {
	case ".ts", ".jsx", ".tsx", ".mjs", ".cjs":
		return langBuiltinsMap[".js"]
	case ".bash", ".zsh":
		return langBuiltinsMap[".sh"]
	case ".cmd":
		return langBuiltinsMap[".bat"]
	case ".cpp", ".h", ".hpp":
		return langBuiltinsMap[".c"]
	case ".htm":
		return langBuiltinsMap[".html"]
	case ".scss":
		return langBuiltinsMap[".css"]
	default:
		return langBuiltinsMap[ext]
	}
}

func computeCompletions(e CodeEditor, syms []EditorSymbol, manual bool) (string, []CompletionItem) {
	prefix := wordPrefixAtCursor(e)
	isFlag := strings.HasPrefix(prefix, "-") || strings.HasPrefix(prefix, "/")
	if !manual && !isFlag && len([]rune(prefix)) < 2 {
		return "", nil
	}
	if !manual && isFlag && len([]rune(prefix)) < 1 {
		return "", nil
	}
	q := fs.FoldAccents(prefix)
	seen := make(map[string]bool)
	var prefixMatches []CompletionItem
	var subMatches []CompletionItem

	addCandidate := func(label, detail string, kind SymbolKind) {
		if label == "" || label == prefix || seen[label] {
			return
		}
		seen[label] = true
		low := fs.FoldAccents(label)
		if q == "" || strings.HasPrefix(low, q) {
			prefixMatches = append(prefixMatches, CompletionItem{Label: label, Detail: detail, Kind: kind})
		} else if strings.Contains(low, q) {
			subMatches = append(subMatches, CompletionItem{Label: label, Detail: detail, Kind: kind})
		}
	}

	// 1. Extracted symbols (highest priority, with params/detail)
	for _, s := range syms {
		addCandidate(s.Name, s.Detail, s.Kind)
	}

	// 1b. Language builtins, stdlib & flags
	ext := strings.ToLower(e.Ext)
	if ext == ".ps1" || ext == ".psm1" || ext == ".psd1" {
		if isFlag {
			for _, fl := range psCommonFlags {
				addCandidate(fl, "param", SymParam)
			}
		} else {
			for _, cm := range editorPSCmdlets {
				addCandidate(cm, "cmdlet", SymFunc)
			}
			for _, fl := range psCommonFlags {
				addCandidate(fl, "param", SymParam)
			}
		}
	} else {
		for _, bi := range builtinsForExt(ext) {
			addCandidate(bi.Label, bi.Detail, bi.Kind)
		}
	}

	// 2. Identifiers from the current file
	for _, rs := range e.Lines {
		n := len(rs)
		for i := 0; i < n; i++ {
			if isIdentStart(rs[i]) {
				st := i
				i++
				for i < n && isIdentChar(rs[i]) {
					i++
				}
				w := string(rs[st:i])
				if len([]rune(w)) >= 2 {
					addCandidate(w, "", SymVar)
				}
			}
		}
	}

	// 3. Language keywords
	var kws []string
	for k := range keywordsForExt(e.Ext) {
		kws = append(kws, k)
	}
	sort.Strings(kws)
	for _, k := range kws {
		addCandidate(k, "mot-clé", SymKeyword)
	}

	out := append(prefixMatches, subMatches...)
	if len(out) > 8 {
		out = out[:8]
	}
	return prefix, out
}
