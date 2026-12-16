package fs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// TextEncoding identifies a character encoding supported by the editor.
type TextEncoding string

const (
	EncUTF8    TextEncoding = "utf8"
	EncUTF8BOM TextEncoding = "utf8-bom"
	EncUTF16LE TextEncoding = "utf16-le"
	EncUTF16BE TextEncoding = "utf16-be"
	EncCP1252  TextEncoding = "cp1252"
)

// AllTextEncodings lists supported encodings in display order.
var AllTextEncodings = []TextEncoding{
	EncUTF8,
	EncUTF8BOM,
	EncUTF16LE,
	EncUTF16BE,
	EncCP1252,
}

// ShortLabel returns a compact label suitable for the editor header button.
func (e TextEncoding) ShortLabel() string {
	switch e {
	case EncUTF8BOM:
		return "UTF-8 BOM"
	case EncUTF16LE:
		return "UTF-16 LE"
	case EncUTF16BE:
		return "UTF-16 BE"
	case EncCP1252:
		return "CP1252"
	default:
		return "UTF-8"
	}
}

// Label returns a human-readable description for the encoding selector.
func (e TextEncoding) Label() string {
	switch e {
	case EncUTF8BOM:
		return "UTF-8 (avec BOM)"
	case EncUTF16LE:
		return "UTF-16 LE (BOM)"
	case EncUTF16BE:
		return "UTF-16 BE (BOM)"
	case EncCP1252:
		return "Windows-1252 (ANSI)"
	default:
		return "UTF-8 (sans BOM)"
	}
}

// cp1252High maps bytes 0x80..0x9F to Unicode code points.
var cp1252High = [32]rune{
	0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD,
	0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178,
}

var cp1252Rev map[rune]byte

func init() {
	cp1252Rev = make(map[rune]byte, 32)
	for i, r := range cp1252High {
		if r != 0xFFFD {
			cp1252Rev[r] = byte(0x80 + i)
		}
	}
}

func decodeCP1252(data []byte) string {
	var b strings.Builder
	b.Grow(len(data))
	for _, c := range data {
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case c < 0xA0:
			b.WriteRune(cp1252High[c-0x80])
		default:
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}

func encodeCP1252(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
		case r >= 0xA0 && r <= 0xFF:
			out = append(out, byte(r))
		default:
			if b, ok := cp1252Rev[r]; ok {
				out = append(out, b)
			} else {
				out = append(out, '?')
			}
		}
	}
	return out
}

func decodeUTF16(data []byte, bigEndian bool) string {
	n := len(data) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		if bigEndian {
			u16[i] = binary.BigEndian.Uint16(data[2*i:])
		} else {
			u16[i] = binary.LittleEndian.Uint16(data[2*i:])
		}
	}
	return string(utf16.Decode(u16))
}

func encodeUTF16(s string, bigEndian bool) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(u16)*2)
	if bigEndian {
		out[0], out[1] = 0xFE, 0xFF
		for i, v := range u16 {
			binary.BigEndian.PutUint16(out[2+2*i:], v)
		}
	} else {
		out[0], out[1] = 0xFF, 0xFE
		for i, v := range u16 {
			binary.LittleEndian.PutUint16(out[2+2*i:], v)
		}
	}
	return out
}

// DecodeTextBytes detects the text encoding of data and returns normalized LF text.
func DecodeTextBytes(data []byte) (string, bool, TextEncoding, error) {
	var raw string
	enc := EncUTF8

	switch {
	case len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF:
		body := data[3:]
		if bytes.IndexByte(body, 0) != -1 || !utf8.Valid(body) {
			return "", false, EncUTF8, fmt.Errorf("fichier binaire non éditable en texte")
		}
		raw = string(body)
		enc = EncUTF8BOM
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		raw = decodeUTF16(data[2:], false)
		enc = EncUTF16LE
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		raw = decodeUTF16(data[2:], true)
		enc = EncUTF16BE
	default:
		if bytes.IndexByte(data, 0) != -1 {
			return "", false, EncUTF8, fmt.Errorf("fichier binaire non éditable en texte")
		}
		if utf8.Valid(data) {
			raw = string(data)
			enc = EncUTF8
		} else {
			raw = decodeCP1252(data)
			enc = EncCP1252
		}
	}

	raw = strings.ReplaceAll(raw, "\x00", "")
	hadCRLF := strings.Contains(raw, "\r\n")
	if hadCRLF {
		raw = strings.ReplaceAll(raw, "\r\n", "\n")
	}
	return raw, hadCRLF, enc, nil
}

// EncodeTextBytes encodes normalized text using the given line endings and TextEncoding.
func EncodeTextBytes(content string, useCRLF bool, enc TextEncoding) []byte {
	out := strings.ReplaceAll(content, "\x00", "")
	if useCRLF {
		out = strings.ReplaceAll(out, "\r\n", "\n")
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	switch enc {
	case EncUTF8BOM:
		b := make([]byte, 3+len(out))
		b[0], b[1], b[2] = 0xEF, 0xBB, 0xBF
		copy(b[3:], out)
		return b
	case EncUTF16LE:
		return encodeUTF16(out, false)
	case EncUTF16BE:
		return encodeUTF16(out, true)
	case EncCP1252:
		return encodeCP1252(out)
	default:
		return []byte(out)
	}
}

// ReadTextFileWithEncoding reads a local text file and detects its encoding and EOL style.
func ReadTextFileWithEncoding(path string, maxBytes int64) (string, bool, TextEncoding, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false, EncUTF8, err
	}
	if info.IsDir() {
		return "", false, EncUTF8, fmt.Errorf("impossible d'éditer un dossier")
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return "", false, EncUTF8, fmt.Errorf("fichier trop volumineux (%s > %s)", FormatSize(info.Size()), FormatSize(maxBytes))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, EncUTF8, err
	}
	return DecodeTextBytes(data)
}

// WriteTextFileWithEncoding writes content to path using useCRLF and enc.
func WriteTextFileWithEncoding(path, content string, useCRLF bool, enc TextEncoding) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode()
	}
	return os.WriteFile(path, EncodeTextBytes(content, useCRLF, enc), mode)
}
