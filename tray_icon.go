package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
)

// makeTrayICO renders a small 16/32 px ICO (PNG-compressed entries) at runtime:
// a white frosted-glass tile carrying a bold hand-drawn zigzag stroke and an
// ink dot at the top-right whose knockout gap cuts the stroke.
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
	trayTileMid    = rgb255(0xF7F8F7)
	trayTileBottom = rgb255(0xE7EBEA)
	trayInk        = rgb255(0x0D100F)
)

const (
	trayDotX       = 29.4
	trayDotY       = 8.4
	trayDotRadius  = 4.2
	trayKnockoutR  = 6.0
	trayGlyphWidth = 5.4

	// Small-size variant (16px tray entry): wider knockout ring, slightly
	// heavier stroke and a hair larger dot so the dot stays separated from the
	// strokes once a 40-unit viewBox is rasterised to 16 pixels.
	traySmallDotRadius  = 4.4
	traySmallKnockoutR  = 7.0
	traySmallGlyphWidth = 6.0
)

// trayGlyphSpec holds the per-size rasterisation parameters of the logo mark.
type trayGlyphSpec struct {
	pts  [][2]float64
	half float64
	dotR float64
	gapR float64
	dotX float64
	dotY float64
}

func trayGlyphSpecForSize(size int) trayGlyphSpec {
	if size <= 24 {
		return trayGlyphSpec{
			pts: trayStrokeCenterline(), half: traySmallGlyphWidth / 2,
			dotR: traySmallDotRadius, gapR: traySmallKnockoutR, dotX: trayDotX, dotY: trayDotY,
		}
	}
	return trayGlyphSpec{
		pts: trayStrokeCenterline(), half: trayGlyphWidth / 2,
		dotR: trayDotRadius, gapR: trayKnockoutR, dotX: trayDotX, dotY: trayDotY,
	}
}

func trayTileColor(vx, vy float64) [3]float64 {
	const inset = 1.0 // 40 * 0.025
	diag := clampF(((vx+vy)-2*inset)/(2*(40-2*inset)), 0, 1)
	if diag < 0.5 {
		return lerpRGB(trayTileTop, trayTileMid, diag/0.5)
	}
	return lerpRGB(trayTileMid, trayTileBottom, (diag-0.5)/0.5)
}

// trayStrokeCenterline returns the logo centerline: a straight five-point
// polyline (Scheme A) whose lower-right fold P3 sits on the D->P4 ray, so the
// shortened final stroke points at the dot centre D.
func trayStrokeCenterline() [][2]float64 {
	pts := [][2]float64{{8.7, 21.2}, {29.4, 8.4}, {14.0, 27.8}, {23.296, 22.288}, {18.5, 33.2}}
	const perSeg = 24
	var out [][2]float64
	for i := 0; i < len(pts)-1; i++ {
		for k := 0; k < perSeg; k++ {
			u := float64(k) / perSeg
			x := pts[i][0] + (pts[i+1][0]-pts[i][0])*u
			y := pts[i][1] + (pts[i+1][1]-pts[i][1])*u
			out = append(out, [2]float64{x, y})
		}
	}
	out = append(out, pts[len(pts)-1])
	return out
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
	spec := trayGlyphSpecForSize(size)
	pts := spec.pts
	half := spec.half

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
			// subtle top-left frosted highlight + hairline border
			sheen := clampF(1-(vx+vy)/80, 0, 1)
			col = blendRGB(col, [3]float64{1, 1, 1}, sheen*0.12)
			if dEdge > -0.03 {
				col = blendRGB(col, trayInk, 0.14)
			}

			// bold zigzag stroke: union of discs along the centreline
			for _, p := range pts {
				if math.Hypot(vx-p[0], vy-p[1]) <= half {
					col = trayInk
					break
				}
			}
			// knockout gap following the dot outline (cuts the stroke)
			dDot := math.Hypot(vx-spec.dotX, vy-spec.dotY)
			if dDot <= spec.gapR {
				col = trayTileColor(vx, vy)
				col = blendRGB(col, [3]float64{1, 1, 1}, sheen*0.12)
			}
			// ink dot in the top-right corner
			if dDot <= spec.dotR {
				col = trayInk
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
