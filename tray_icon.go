package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
)

// makeTrayICO renders a small 16/32 px ICO (PNG-compressed entries) at runtime:
// a white sketch tile with diagonal hatch lines, a freehand ink "w" and an ink
// dot in the top-right corner whose knockout gap cuts the hatch lines.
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

// Logo geometry in the 40x40 viewBox shared with the SVG logo.
var (
	trayTileTop    = rgb255(0xFFFFFF)
	trayTileMid    = rgb255(0xFBFBF8)
	trayTileBottom = rgb255(0xF1F1EC)
	trayInkDark    = rgb255(0x0B0D0B)
	trayInkLight   = rgb255(0x2A2E2A)
	trayDotColor   = rgb255(0x111311)
	trayHatchColor = rgb255(0x111311)
)

const (
	trayHatchSpace     = 5.0
	trayDotX           = 30.6
	trayDotY           = 10.2
	trayDotRadius      = 2.75
	trayKnockoutRadius = 4.35
)

func trayTileColor(vx, vy float64) [3]float64 {
	const inset = 1.0 // 40 * 0.025
	diag := clampF(((vx+vy)-2*inset)/(2*(40-2*inset)), 0, 1)
	if diag < 0.5 {
		return lerpRGB(trayTileTop, trayTileMid, diag/0.5)
	}
	return lerpRGB(trayTileMid, trayTileBottom, (diag-0.5)/0.5)
}

// trayStrokeCenterline returns the freehand "w" centerline (Catmull-Rom
// through five pen points).
func trayStrokeCenterline() [][2]float64 {
	pts := [][2]float64{{7.2, 16.6}, {11.6, 27.6}, {17.1, 17.8}, {22.4, 28.4}, {27.8, 16.2}}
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

type trayHatchLine struct {
	c, amp, phase, width, opacity float64
}

var trayHatchLines = buildTrayHatchLines()

func buildTrayHatchLines() []trayHatchLine {
	var lines []trayHatchLine
	for i := 0; 1.0+float64(i)*trayHatchSpace < 80; i++ {
		amp := 0.35 + float64((i*37)%10)/22.0
		phase := float64((i*53)%360) * math.Pi / 180
		width := 0.55 + float64((i*29)%10)/18.0
		opacity := 0.34 + float64((i*17)%10)/28.0
		lines = append(lines, trayHatchLine{1.0 + float64(i)*trayHatchSpace, amp, phase, width, opacity})
	}
	return lines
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
	discs := trayStrokeDiscs()

	for py := 0; py < w; py++ {
		for px := 0; px < w; px++ {
			// sample centre in 0..1 space
			x := (float64(px) + 0.5) / float64(w)
			y := (float64(py) + 0.5) / float64(w)

			// rounded square mask
			const inset = 0.025
			const r = 0.2875
			dEdge := roundBoxSDF(x, y, 0.5, 0.5, 0.5-inset, 0.5-inset, r)
			if dEdge > 0 {
				continue // transparent outside the rounded tile
			}
			vx, vy := x*40, y*40
			col := trayTileColor(vx, vy)
			const borderWidth = 0.032
			if dEdge > -borderWidth {
				col = blendRGB(col, trayHatchColor, 0.14)
			}

			// diagonal sketch hatch lines (y = c - x + wobble)
			hatchAlpha := 0.9
			if size <= 16 {
				hatchAlpha = 0.62 // keep the 16 px icon readable
			}
			for _, ln := range trayHatchLines {
				yc := ln.c - vx + ln.amp*math.Sin(2*math.Pi*vx/40+ln.phase)
				if math.Abs(vy-yc) <= ln.width*0.5*math.Sqrt2 {
					col = blendRGB(col, trayHatchColor, ln.opacity*hatchAlpha)
					break
				}
			}

			// knockout gap + ink dot in the top-right corner
			dDot := math.Hypot(vx-trayDotX, vy-trayDotY)
			if dDot <= trayKnockoutRadius {
				col = trayTileColor(vx, vy)
			}

			// freehand brush stroke (union of variable-radius discs)
			for _, d := range discs {
				if math.Hypot(vx-d.x, vy-d.y) <= d.r {
					col = lerpRGB(trayInkDark, trayInkLight, (vx-6)/26)
					break
				}
			}
			if dDot <= trayDotRadius {
				col = trayDotColor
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
