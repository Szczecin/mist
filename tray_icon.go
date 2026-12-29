package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
	"strconv"
	"strings"
)

// makeTrayICO renders a small 16/32 px ICO (PNG-compressed entries) at runtime:
// a light glass tile tinted from the desktop wallpaper, with a freehand ink
// stroke (mist "w") that ends in an ink dot.
func makeTrayICO() []byte {
	png16 := renderTrayPNG(16)
	png32 := renderTrayPNG(32)
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // type: icon
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2)) // count
	offset := uint32(6 + 16*2)
	writeICODirEntry(&buf, 16, uint32(len(png16)), offset)
	offset += uint32(len(png16))
	writeICODirEntry(&buf, 32, uint32(len(png32)), offset)
	buf.Write(png16)
	buf.Write(png32)
	return buf.Bytes()
}

func writeICODirEntry(buf *bytes.Buffer, size, length, offset uint32) {
	buf.WriteByte(byte(size))                                  // width (0 means 256)
	buf.WriteByte(byte(size))                                  // height
	buf.WriteByte(0)                                           // color count
	buf.WriteByte(0)                                           // reserved
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))      // planes
	_ = binary.Write(buf, binary.LittleEndian, uint16(32))     // bit count
	_ = binary.Write(buf, binary.LittleEndian, uint32(length)) // bytes in resource
	_ = binary.Write(buf, binary.LittleEndian, uint32(offset)) // image offset
}

// trayLogoColors holds the light-theme logo palette derived from the current
// desktop wallpaper (same hue rules as the UI's applyWallpaperTheme).
type trayLogoColors struct {
	tile1, tile2, tile3 [3]float64
	ink1, ink2, dot     [3]float64
	border, halo        [3]float64
}

func rgb255(hex uint32) [3]float64 {
	return [3]float64{float64(hex>>16&0xFF) / 255.0, float64(hex>>8&0xFF) / 255.0, float64(hex&0xFF) / 255.0}
}

func lerpRGB(a, b [3]float64, t float64) [3]float64 {
	t = clampF(t, 0, 1)
	return [3]float64{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

func blendRGB(c, over [3]float64, alpha float64) [3]float64 {
	return [3]float64{c[0] + (over[0]-c[0])*alpha, c[1] + (over[1]-c[1])*alpha, c[2] + (over[2]-c[2])*alpha}
}

func hslToRGB(h, s, l float64) [3]float64 {
	h = math.Mod(math.Mod(h, 360)+360, 360)
	s = clampF(s, 0, 1)
	l = clampF(l, 0, 1)
	c := (1 - math.Abs(2*l-1)) * s
	hp := h / 60
	x := c * (1 - math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float64
	switch {
	case hp < 1:
		r, g = c, x
	case hp < 2:
		r, g = x, c
	case hp < 3:
		g, b = c, x
	case hp < 4:
		g, b = x, c
	case hp < 5:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := l - c/2
	return [3]float64{r + m, g + m, b + m}
}

// parseHexRGB converts "#RRGGBB" into 0..255 components.
func parseHexRGB(s string) (int, int, int, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v >> 16 & 0xFF), int(v >> 8 & 0xFF), int(v & 0xFF), true
}

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	r, g, b = r/255, g/255, b/255
	maxC, minC := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (maxC + minC) / 2
	if maxC == minC {
		return 0, 0, l
	}
	d := maxC - minC
	if l > 0.5 {
		s = d / (2 - maxC - minC)
	} else {
		s = d / (maxC + minC)
	}
	switch maxC {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func hueDistance(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 360)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// trayLogoColorsFromPalette derives the light-theme tile/ink palette from the
// wallpaper palette the same way the UI does. Neutral wallpapers keep pine.
func trayLogoColorsFromPalette(pal wallpaperPalette) trayLogoColors {
	accentH, accentS := 168.0, 0.38
	neutral := true
	type chromaColor struct {
		h, s, chroma, w float64
	}
	var cols []chromaColor
	if pal.OK {
		weights := pal.Weights
		for i, hex := range pal.Colors {
			r, g, b, ok := parseHexRGB(hex)
			if !ok {
				continue
			}
			ch := (float64(maxInt(r, maxInt(g, b))) - float64(minInt(r, minInt(g, b)))) / 255
			h, s, l := rgbToHSL(float64(r), float64(g), float64(b))
			if ch < 0.10 || l < 0.06 || l > 0.94 {
				continue
			}
			w := 0.04
			if i < len(weights) && weights[i] > 0 {
				w = weights[i]
			}
			cols = append(cols, chromaColor{h, s, ch, w})
		}
	}
	if len(cols) > 0 {
		neutral = false
		best := cols[0]
		bestScore := cols[0].w * (0.35 + cols[0].chroma)
		for _, c := range cols[1:] {
			if sc := c.w * (0.35 + c.chroma); sc > bestScore {
				best, bestScore = c, sc
			}
		}
		sx, sy := 0.0, 0.0
		for _, c := range cols {
			if hueDistance(c.h, best.h) <= 34 {
				w := c.w * (0.4 + c.chroma)
				rad := c.h * math.Pi / 180
				sx += math.Cos(rad) * w
				sy += math.Sin(rad) * w
			}
		}
		if math.Abs(sx)+math.Abs(sy) > 1e-6 {
			accentH = math.Mod(math.Atan2(sy, sx)*180/math.Pi+360, 360)
		}
		accentS = clampF(best.s, 0.25, 0.9)
	}
	aS := 0.30
	if !neutral {
		aS = clampF(0.24+accentS*0.20, 0.26, 0.38)
	}
	ts := clampF(aS*0.8+0.14, 0.20, 0.46)
	return trayLogoColors{
		tile1:  hslToRGB(accentH, ts, 0.972),
		tile2:  hslToRGB(accentH, ts+0.03, 0.922),
		tile3:  hslToRGB(accentH, ts+0.06, 0.842),
		ink1:   hslToRGB(accentH, clampF(aS+0.10, 0.28, 0.46), 0.22),
		ink2:   hslToRGB(accentH, clampF(aS+0.06, 0.26, 0.42), 0.375),
		dot:    hslToRGB(accentH, clampF(aS+0.16, 0.32, 0.52), 0.42),
		halo:   hslToRGB(accentH, clampF(aS+0.10, 0.28, 0.46), 0.42),
		border: hslToRGB(accentH, clampF(aS+0.05, 0.26, 0.40), 0.22),
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// trayStrokeCenterline returns the freehand "w" centerline in the 40x40
// viewBox shared with the SVG logo (Catmull-Rom through five pen points).
func trayStrokeCenterline() [][2]float64 {
	pts := [][2]float64{{8.1, 14.4}, {12.9, 26.6}, {18.5, 15.2}, {23.9, 26.8}, {30.5, 12.8}}
	const perSeg = 24
	var out [][2]float64
	for i := 0; i < len(pts)-1; i++ {
		p0 := pts[maxInt(0, i-1)]
		p1 := pts[i]
		p2 := pts[i+1]
		p3 := pts[minInt(len(pts)-1, i+2)]
		for k := 0; k < perSeg; k++ {
			u := float64(k) / perSeg
			u2, u3 := u*u, u*u*u
			x := 0.5 * (2*p1[0] + (-p0[0]+p2[0])*u + (2*p0[0]-5*p1[0]+4*p2[0]-p3[0])*u2 + (-p0[0]+3*p1[0]-3*p2[0]+p3[0])*u3)
			y := 0.5 * (2*p1[1] + (-p0[1]+p2[1])*u + (2*p0[1]-5*p1[1]+4*p2[1]-p3[1])*u2 + (-p0[1]+3*p1[1]-3*p2[1]+p3[1])*u3)
			out = append(out, [2]float64{x, y})
		}
	}
	out = append(out, pts[len(pts)-1])
	return out
}

type trayDisc struct {
	x, y, r float64
}

// trayStrokeDiscs samples the brush stroke as overlapping discs with a width
// profile matched to the SVG segments.
func trayStrokeDiscs() []trayDisc {
	pts := trayStrokeCenterline()
	cum := make([]float64, len(pts))
	for i := 1; i < len(pts); i++ {
		cum[i] = cum[i-1] + math.Hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1])
	}
	total := cum[len(cum)-1]
	keys := []struct{ t, w float64 }{{0, 1.1}, {0.06, 1.6}, {0.22, 2.65}, {0.46, 1.55}, {0.74, 2.75}, {0.94, 1.7}, {1.0, 1.95}}
	widthAt := func(t float64) float64 {
		for j := 0; j < len(keys)-1; j++ {
			if t >= keys[j].t && t <= keys[j+1].t {
				f := (t - keys[j].t) / (keys[j+1].t - keys[j].t)
				f = (1 - math.Cos(f*math.Pi)) / 2
				return keys[j].w + (keys[j+1].w-keys[j].w)*f
			}
		}
		return keys[len(keys)-1].w
	}
	discs := make([]trayDisc, 0, len(pts))
	for i, p := range pts {
		discs = append(discs, trayDisc{p[0], p[1], widthAt(cum[i]/total) / 2})
	}
	return discs
}

// roundBoxSDF returns the signed distance from (px,py) to a rounded box centred
// at (cx,cy) with half extents (hx,hy) and corner radius r. Negative is inside.
func roundBoxSDF(px, py, cx, cy, hx, hy, r float64) float64 {
	qx := math.Abs(px-cx) - (hx - r)
	qy := math.Abs(py-cy) - (hy - r)
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func renderTrayPNG(size int) []byte {
	const ss = 4
	w := size * ss
	img := image.NewRGBA(image.Rect(0, 0, w, w))
	lc := trayLogoColorsFromPalette(currentWallpaperPalette())
	discs := trayStrokeDiscs()
	white := [3]float64{1, 1, 1}

	for py := 0; py < w; py++ {
		for px := 0; px < w; px++ {
			// sample centre in 0..1 space
			x := (float64(px) + 0.5) / float64(w)
			y := (float64(py) + 0.5) / float64(w)

			// rounded square mask
			const inset = 0.025
			const r = 0.275
			dEdge := roundBoxSDF(x, y, 0.5, 0.5, 0.5-inset, 0.5-inset, r)
			if dEdge > 0 {
				continue // transparent outside the rounded tile
			}
			// light diagonal glass-tile gradient
			diag := clampF((x+y-2*inset)/(2*(1-2*inset)), 0, 1)
			var col [3]float64
			if diag < 0.5 {
				col = lerpRGB(lc.tile1, lc.tile2, diag/0.5)
			} else {
				col = lerpRGB(lc.tile2, lc.tile3, (diag-0.5)/0.5)
			}
			// hairline border for definition on light and dark taskbars
			if dEdge > -0.028 {
				col = blendRGB(col, lc.border, 0.22)
			}

			// glyph coordinates in the 40x40 viewBox
			vx, vy := x*40, y*40
			// soft ink halo around the final dot
			if math.Hypot(vx-30.65, vy-12.5) <= 3.6 {
				col = blendRGB(col, lc.halo, 0.20)
			}
			// freehand brush stroke (union of variable-radius discs)
			for _, d := range discs {
				if math.Hypot(vx-d.x, vy-d.y) <= d.r {
					col = lerpRGB(lc.ink1, lc.ink2, (vx-7)/26)
					break
				}
			}
			// ink dot where the stroke ends + specular highlight
			if math.Hypot(vx-30.65, vy-12.5) <= 2.3 {
				col = lc.dot
			}
			if math.Hypot(vx-29.88, vy-11.72) <= 1.05 {
				col = blendRGB(col, white, 0.55)
			}
			i := img.PixOffset(px, py)
			img.Pix[i] = uint8(col[0] * 255)
			img.Pix[i+1] = uint8(col[1] * 255)
			img.Pix[i+2] = uint8(col[2] * 255)
			img.Pix[i+3] = 255
		}
	}

	// downsample to target size
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a, covered int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					i := img.PixOffset(x*ss+sx, y*ss+sy)
					pa := int(img.Pix[i+3])
					if pa > 0 {
						r += int(img.Pix[i])
						g += int(img.Pix[i+1])
						b += int(img.Pix[i+2])
						covered++
					}
					a += pa
				}
			}
			n := ss * ss
			if covered == 0 {
				continue
			}
			o := out.PixOffset(x, y)
			out.Pix[o] = uint8(r / covered)
			out.Pix[o+1] = uint8(g / covered)
			out.Pix[o+2] = uint8(b / covered)
			out.Pix[o+3] = uint8(a / n)
		}
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	_ = enc.Encode(&buf, out)
	return buf.Bytes()
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
