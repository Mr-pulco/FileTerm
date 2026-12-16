package fs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// EXIFInfo holds extracted camera metadata from JPEG/TIFF/RAW files.
type EXIFInfo struct {
	Make        string
	Model       string
	Lens        string
	FocalLength string
	Aperture    string
	Shutter     string
	ISO         string
	DateTaken   string
}

// Summary returns a concise single-line summary of key exposure settings.
func (e *EXIFInfo) Summary() string {
	var parts []string
	cam := strings.TrimSpace(e.Model)
	if e.Make != "" && !strings.HasPrefix(strings.ToLower(cam), strings.ToLower(e.Make)) {
		cam = strings.TrimSpace(e.Make + " " + cam)
	}
	if cam != "" {
		parts = append(parts, cam)
	}
	if e.FocalLength != "" {
		parts = append(parts, e.FocalLength)
	}
	if e.Aperture != "" {
		parts = append(parts, e.Aperture)
	}
	if e.Shutter != "" {
		parts = append(parts, e.Shutter)
	}
	if e.ISO != "" {
		parts = append(parts, e.ISO)
	}
	return strings.Join(parts, " · ")
}

// FormatLines returns multi-line EXIF metadata for the preview panel.
func (e *EXIFInfo) FormatLines() []string {
	var out []string
	cam := strings.TrimSpace(e.Model)
	if e.Make != "" && !strings.HasPrefix(strings.ToLower(cam), strings.ToLower(e.Make)) {
		cam = strings.TrimSpace(e.Make + " " + cam)
	}
	if cam != "" {
		out = append(out, "Boîtier  : "+cam)
	}
	if e.Lens != "" {
		out = append(out, "Objectif : "+e.Lens)
	}
	if e.FocalLength != "" {
		out = append(out, "Focale   : "+e.FocalLength)
	}
	if e.Aperture != "" {
		out = append(out, "Ouverture: "+e.Aperture)
	}
	if e.Shutter != "" {
		out = append(out, "Vitesse  : "+e.Shutter)
	}
	if e.ISO != "" {
		out = append(out, "ISO      : "+e.ISO)
	}
	if e.DateTaken != "" {
		out = append(out, "Prise    : "+e.DateTaken)
	}
	return out
}

// IsEXIFExt returns true for extensions that commonly embed TIFF/EXIF headers.
func IsEXIFExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".tif", ".tiff", ".cr2", ".nef", ".arw", ".dng", ".orf", ".rw2":
		return true
	default:
		return false
	}
}

// ExtractEXIF parses EXIF metadata from a JPEG or TIFF/RAW file.
func ExtractEXIF(filePath string) (*EXIFInfo, error) {
	ext := strings.ToLower(filepath.Ext(filePath))
	if !IsEXIFExt(ext) {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Read up to 256 KiB (EXIF APP1 / IFD0 is near the start of the file)
	buf, err := io.ReadAll(io.LimitReader(f, 256*1024))
	if err != nil || len(buf) < 12 {
		return nil, os.ErrInvalid
	}

	var tiff []byte
	if ext == ".jpg" || ext == ".jpeg" {
		if buf[0] != 0xFF || buf[1] != 0xD8 {
			return nil, os.ErrInvalid
		}
		pos := 2
		for pos+4 < len(buf) {
			if buf[pos] != 0xFF {
				break
			}
			marker := buf[pos+1]
			if marker == 0xDA || marker == 0xD9 {
				break
			}
			segLen := int(binary.BigEndian.Uint16(buf[pos+2 : pos+4]))
			if segLen < 2 || pos+2+segLen > len(buf) {
				break
			}
			if marker == 0xE1 && segLen > 8 && bytes.Equal(buf[pos+4:pos+10], []byte("Exif\x00\x00")) {
				tiff = buf[pos+10 : pos+2+segLen]
				break
			}
			pos += 2 + segLen
		}
	} else {
		tiff = buf
	}

	if len(tiff) < 8 {
		return nil, os.ErrNotExist
	}

	var bo binary.ByteOrder
	if tiff[0] == 'I' && tiff[1] == 'I' {
		bo = binary.LittleEndian
	} else if tiff[0] == 'M' && tiff[1] == 'M' {
		bo = binary.BigEndian
	} else {
		return nil, os.ErrInvalid
	}

	ifd0Off := int(bo.Uint32(tiff[4:8]))
	info := &EXIFInfo{}
	exifIFDOff := 0

	readASCII := func(typ uint16, count uint32, valOffBytes []byte) string {
		if typ != 2 || count == 0 {
			return ""
		}
		var raw []byte
		if count <= 4 {
			raw = valOffBytes[:count]
		} else {
			off := int(bo.Uint32(valOffBytes))
			if off < 0 || off+int(count) > len(tiff) {
				return ""
			}
			raw = tiff[off : off+int(count)]
		}
		return strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
	}

	readRational := func(typ uint16, valOffBytes []byte) (uint32, uint32, bool) {
		if typ != 5 && typ != 10 {
			return 0, 0, false
		}
		off := int(bo.Uint32(valOffBytes))
		if off < 0 || off+8 > len(tiff) {
			return 0, 0, false
		}
		num := bo.Uint32(tiff[off : off+4])
		den := bo.Uint32(tiff[off+4 : off+8])
		if den == 0 {
			return 0, 0, false
		}
		return num, den, true
	}

	parseIFD := func(off int) {
		if off < 8 || off+2 > len(tiff) {
			return
		}
		count := int(bo.Uint16(tiff[off : off+2]))
		for i := 0; i < count; i++ {
			ent := off + 2 + i*12
			if ent+12 > len(tiff) {
				break
			}
			tag := bo.Uint16(tiff[ent : ent+2])
			typ := bo.Uint16(tiff[ent+2 : ent+4])
			cnt := bo.Uint32(tiff[ent+4 : ent+8])
			valBytes := tiff[ent+8 : ent+12]

			switch tag {
			case 0x010F: // Make
				if v := readASCII(typ, cnt, valBytes); v != "" {
					info.Make = v
				}
			case 0x0110: // Model
				if v := readASCII(typ, cnt, valBytes); v != "" {
					info.Model = v
				}
			case 0x0132: // DateTime
				if info.DateTaken == "" {
					info.DateTaken = readASCII(typ, cnt, valBytes)
				}
			case 0x8769: // ExifIFDPointer
				exifIFDOff = int(bo.Uint32(valBytes))
			case 0x9003: // DateTimeOriginal
				if v := readASCII(typ, cnt, valBytes); v != "" {
					info.DateTaken = v
				}
			case 0xA434: // LensModel
				if v := readASCII(typ, cnt, valBytes); v != "" {
					info.Lens = v
				}
			case 0x829A: // ExposureTime
				if n, d, ok := readRational(typ, valBytes); ok {
					if n >= d {
						info.Shutter = fmt.Sprintf("%.1fs", float64(n)/float64(d))
					} else if n > 0 {
						info.Shutter = fmt.Sprintf("1/%ds", d/n)
					}
				}
			case 0x829D: // FNumber
				if n, d, ok := readRational(typ, valBytes); ok {
					info.Aperture = fmt.Sprintf("f/%.1f", float64(n)/float64(d))
				}
			case 0x920A: // FocalLength
				if n, d, ok := readRational(typ, valBytes); ok {
					info.FocalLength = fmt.Sprintf("%.0fmm", float64(n)/float64(d))
				}
			case 0x8827: // ISOSpeedRatings
				if typ == 3 && cnt >= 1 {
					iso := bo.Uint16(valBytes[0:2])
					if iso > 0 {
						info.ISO = fmt.Sprintf("ISO %d", iso)
					}
				}
			}
		}
	}

	parseIFD(ifd0Off)
	if exifIFDOff > 0 {
		parseIFD(exifIFDOff)
	}
	if info.Summary() == "" && info.Lens == "" && info.DateTaken == "" {
		return nil, os.ErrNotExist
	}
	return info, nil
}
