package ui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"
)

// supportsSixel returns true when running inside a terminal known to support Sixel (e.g. Windows Terminal).
func supportsSixel() bool {
	if os.Getenv("WT_SESSION") != "" {
		return true
	}
	term := strings.ToLower(os.Getenv("TERM"))
	return strings.Contains(term, "sixel") || strings.Contains(term, "foot") || strings.Contains(term, "wezterm") || strings.Contains(term, "mlterm")
}

// encodeImageSixel decodes imgPath, scales it to fit maxPixW x maxPixH using box filtering,
// and returns a Sixel DCS sequence ready to write at the cursor position.
func encodeImageSixel(imgPath string, maxPixW, maxPixH int) (string, int, int, error) {
	f, err := os.Open(imgPath)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return "", 0, 0, err
	}
	b := img.Bounds()
	srcW := b.Dx()
	srcH := b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return "", 0, 0, fmt.Errorf("image vide")
	}

	if maxPixW < 40 {
		maxPixW = 40
	}
	if maxPixH < 40 {
		maxPixH = 40
	}

	targetW := maxPixW
	targetH := (srcH * targetW) / srcW
	if targetH > maxPixH {
		targetH = maxPixH
		targetW = (srcW * targetH) / srcH
	}
	if targetW < 1 {
		targetW = 1
	}
	if targetH < 1 {
		targetH = 1
	}

	// Build 248-color palette: 6x6x6 RGB cube (0..215) + 32 grayscale levels (216..247)
	var pal [248][3]int
	for ci := 0; ci < 216; ci++ {
		ri := ci / 36
		gi := (ci / 6) % 6
		bi := ci % 6
		pal[ci] = [3]int{(ri * 255) / 5, (gi * 255) / 5, (bi * 255) / 5}
	}
	for gi := 0; gi < 32; gi++ {
		v := (gi * 255) / 31
		pal[216+gi] = [3]int{v, v, v}
	}

	// Downsample into float/int RGB buffer for Floyd-Steinberg dithering
	rgbBuf := make([][3]int, targetW*targetH)
	for ty := 0; ty < targetH; ty++ {
		sy0 := b.Min.Y + (ty*srcH)/targetH
		sy1 := b.Min.Y + ((ty+1)*srcH)/targetH
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > b.Max.Y {
			sy1 = b.Max.Y
		}
		stepY := (sy1 - sy0) / 3
		if stepY < 1 {
			stepY = 1
		}
		for tx := 0; tx < targetW; tx++ {
			sx0 := b.Min.X + (tx*srcW)/targetW
			sx1 := b.Min.X + ((tx+1)*srcW)/targetW
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > b.Max.X {
				sx1 = b.Max.X
			}
			stepX := (sx1 - sx0) / 3
			if stepX < 1 {
				stepX = 1
			}
			var sr, sg, sb, cnt uint64
			for sy := sy0; sy < sy1; sy += stepY {
				for sx := sx0; sx < sx1; sx += stepX {
					r, g, bl, a := img.At(sx, sy).RGBA()
					if a == 0 {
						sr += 24
						sg += 24
						sb += 32
					} else {
						sr += uint64(r >> 8)
						sg += uint64(g >> 8)
						sb += uint64(bl >> 8)
					}
					cnt++
				}
			}
			if cnt == 0 {
				cnt = 1
			}
			rgbBuf[ty*targetW+tx] = [3]int{int(sr / cnt), int(sg / cnt), int(sb / cnt)}
		}
	}

	clamp255 := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return v
	}

	nearestPal := func(r, g, b int) uint8 {
		// Candidate 1: nearest 6x6x6 cube entry (with rounding)
		ri := (r*5 + 127) / 255
		gi := (g*5 + 127) / 255
		bi := (b*5 + 127) / 255
		c1 := ri*36 + gi*6 + bi
		dr := r - pal[c1][0]
		dg := g - pal[c1][1]
		db := b - pal[c1][2]
		d1 := dr*dr + dg*dg + db*db

		// Candidate 2: nearest grayscale ramp entry
		lum := (r*299 + g*587 + b*114 + 500) / 1000
		gIdx := 216 + (lum*31+127)/255
		dr2 := r - pal[gIdx][0]
		dg2 := g - pal[gIdx][1]
		db2 := b - pal[gIdx][2]
		d2 := dr2*dr2 + dg2*dg2 + db2*db2

		if d2 < d1 {
			return uint8(gIdx)
		}
		return uint8(c1)
	}

	idxBuf := make([]uint8, targetW*targetH)
	used := make([]bool, 248)
	for y := 0; y < targetH; y++ {
		for x := 0; x < targetW; x++ {
			pos := y*targetW + x
			r := clamp255(rgbBuf[pos][0])
			g := clamp255(rgbBuf[pos][1])
			bv := clamp255(rgbBuf[pos][2])

			ci := nearestPal(r, g, bv)
			idxBuf[pos] = ci
			used[ci] = true

			er := r - pal[ci][0]
			eg := g - pal[ci][1]
			eb := bv - pal[ci][2]

			if x+1 < targetW {
				p := pos + 1
				rgbBuf[p][0] += (er * 7) >> 4
				rgbBuf[p][1] += (eg * 7) >> 4
				rgbBuf[p][2] += (eb * 7) >> 4
			}
			if y+1 < targetH {
				if x > 0 {
					p := pos + targetW - 1
					rgbBuf[p][0] += (er * 3) >> 4
					rgbBuf[p][1] += (eg * 3) >> 4
					rgbBuf[p][2] += (eb * 3) >> 4
				}
				p := pos + targetW
				rgbBuf[p][0] += (er * 5) >> 4
				rgbBuf[p][1] += (eg * 5) >> 4
				rgbBuf[p][2] += (eb * 5) >> 4
				if x+1 < targetW {
					p := pos + targetW + 1
					rgbBuf[p][0] += er >> 4
					rgbBuf[p][1] += eg >> 4
					rgbBuf[p][2] += eb >> 4
				}
			}
		}
	}

	var out bytes.Buffer
	out.Grow(targetW * targetH / 2)
	// DCS Sixel header: P2=1 (transparent/no background), q=start, "1;1;W;H raster attrs
	fmt.Fprintf(&out, "\x1bP0;1;0q\"1;1;%d;%d", targetW, targetH)

	// Emit palette definitions for used colors only (0..100 scale)
	for ci := 0; ci < 248; ci++ {
		if !used[ci] {
			continue
		}
		var r100, g100, b100 int
		if ci >= 216 {
			v := ((ci - 216) * 100) / 31
			r100, g100, b100 = v, v, v
		} else {
			ri := ci / 36
			gi := (ci / 6) % 6
			bi := ci % 6
			r100 = (ri * 100) / 5
			g100 = (gi * 100) / 5
			b100 = (bi * 100) / 5
		}
		fmt.Fprintf(&out, "#%d;2;%d;%d;%d", ci, r100, g100, b100)
	}

	// Encode 6-pixel-high bands
	bandBits := make([]byte, targetW)
	var bandColors [248]bool
	for bandY := 0; bandY < targetH; bandY += 6 {
		for k := range bandColors {
			bandColors[k] = false
		}
		maxK := 6
		if bandY+maxK > targetH {
			maxK = targetH - bandY
		}
		for k := 0; k < maxK; k++ {
			rowOff := (bandY + k) * targetW
			for x := 0; x < targetW; x++ {
				bandColors[idxBuf[rowOff+x]] = true
			}
		}

		firstInBand := true
		for ci := 0; ci < 248; ci++ {
			if !bandColors[ci] {
				continue
			}
			if !firstInBand {
				out.WriteByte('$') // carriage return within same 6-px band
			}
			firstInBand = false
			fmt.Fprintf(&out, "#%d", ci)

			for x := 0; x < targetW; x++ {
				var bits byte
				for k := 0; k < maxK; k++ {
					if idxBuf[(bandY+k)*targetW+x] == uint8(ci) {
						bits |= 1 << uint(k)
					}
				}
				bandBits[x] = bits + 63
			}

			// RLE compression
			x := 0
			for x < targetW {
				ch := bandBits[x]
				run := 1
				for x+run < targetW && bandBits[x+run] == ch {
					run++
				}
				if run >= 4 {
					fmt.Fprintf(&out, "!%d%c", run, ch)
				} else {
					for j := 0; j < run; j++ {
						out.WriteByte(ch)
					}
				}
				x += run
			}
		}
		if bandY+6 < targetH {
			out.WriteByte('-') // next 6-px band
		}
	}

	out.WriteString("\x1b\\")
	return out.String(), srcW, srcH, nil
}
