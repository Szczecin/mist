package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
)

// makeTrayICO renders a small 16/32 px ICO (PNG-compressed entries) at runtime:
// a white frosted-glass tile carrying the Mist mark (big dot + hollow arm
// curling into the zigzag with a rounded break and small dot on 32 px).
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

// Logo geometry in the 40x40 viewBox shared with the SVG logo (v12).
var (
	trayTileTop    = rgb255(0xFFFFFF)
	trayTileMid    = rgb255(0xF7F8F7)
	trayTileBottom = rgb255(0xE7EBEA)
	trayInk        = rgb255(0x0D100F)
	trayPaper      = [3]float64{1, 1, 1}

	trayArmStart = [2]float64{9.65, 21.2}
	trayArmEnd   = [2]float64{30.35, 8.4}
	trayTail     = [][2]float64{{25.874, 14.039}, {14.95, 27.8}, {24.246, 22.288}, {19.45, 33.2}}
	trayRailCut  = [][2]float64{{25.387, 10.764}, {29.937, 7.95}, {28.149, 5.058}, {23.598, 7.872}}
	trayCaps     = [][2]float64{{24.795, 9.807}, {29.345, 6.993}}
)

const (
	trayBigDotX   = 13.35
	trayBigDotY   = 8.4
	trayBigDotR   = 4.2
	traySmallDotX = 27.07
	traySmallDotY = 8.4
	traySmallDotR = 0.95
	trayCapR      = 0.975
	trayGlyphW    = 5.4
	trayCoreW     = 1.5

	// Simplified 16 px variant: no break/small-dot detail, slightly bolder
	// strokes and bigger dot so the hook silhouette survives at 16 pixels.
	traySmallBoldW     = 6.0
	traySmallCoreW     = 1.8
	traySmallBigDotRad = 4.4
)

// trayGlyphSpec holds per-size rasterisation parameters.
type trayGlyphSpec struct {
	small   bool
	stroke  float64 // full stroke width
	core    float64 // white core width
	bigDotR float64
}

func trayGlyphSpecForSize(size int) trayGlyphSpec {
	if size <= 24 {
		return trayGlyphSpec{small: true, stroke: traySmallBoldW, core: traySmallCoreW, bigDotR: traySmallBigDotRad}
	}
	return trayGlyphSpec{small: false, stroke: trayGlyphW, core: trayCoreW, bigDotR: trayBigDotR}
}

func trayTileColor(vx, vy float64) [3]float64 {
	const inset = 1.0 // 40 * 0.025
	diag := clampF(((vx+vy)-2*inset)/(2*(40-2*inset)), 0, 1)
	if diag < 0.5 {
		return lerpRGB(trayTileTop, trayTileMid, diag/0.5)
	}
	return lerpRGB(trayTileMid, trayTileBottom, (diag-0.5)/0.5)
}

// roundBoxSDF returns the signed distance from (px,py) to a rounded box centred
// at (cx,cy) with half extents (hx,hy) and corner radius r. Negative is inside.
func roundBoxSDF(px, py, cx, cy, hx, hy, r float64) float64 {
	qx := math.Abs(px-cx) - (hx - r)
	qy := math.Abs(py-cy) - (hy - r)
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func distToSegment(px, py float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = clampF(((px-a[0])*dx+(py-a[1])*dy)/l2, 0, 1)
	}
	return math.Hypot(px-(a[0]+t*dx), py-(a[1]+t*dy))
}

func distToPolyline(px, py float64, pts [][2]float64) float64 {
	best := math.Inf(1)
	for i := 0; i+1 < len(pts); i++ {
		if d := distToSegment(px, py, pts[i], pts[i+1]); d < best {
			best = d
		}
	}
	return best
}

func pointInPolygon(px, py float64, poly [][2]float64) bool {
	inside := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if (yi > py) != (yj > py) && px < (xj-xi)*(py-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}

func renderTrayPNG(size int) []byte {
	const ss = 4
	w := size * ss
	img := image.NewRGBA(image.Rect(0, 0, w, w))
	spec := trayGlyphSpecForSize(size)
	half := spec.stroke / 2
	coreHalf := spec.core / 2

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
			tileSheen := func(c [3]float64) [3]float64 { return blendRGB(c, trayPaper, sheen*0.12) }
			col = tileSheen(col)
			if dEdge > -0.03 {
				col = blendRGB(col, trayInk, 0.14)
			}

			armD := distToSegment(vx, vy, trayArmStart, trayArmEnd)
			tailD := distToPolyline(vx, vy, trayTail)
			bigD := math.Hypot(vx-trayBigDotX, vy-trayBigDotY)

			if spec.small {
				// Simplified icon: continuous hollow arm curling into the tail.
				if armD <= half || tailD <= half {
					col = trayInk
				}
				if armD <= coreHalf {
					col = trayPaper
				}
				if bigD <= spec.bigDotR {
					col = trayInk
				}
			} else {
				// Master mark: strokes cut by the rounded break band, white core
				// line, rounded break caps, small dot, then the big dot.
				if (armD <= half || tailD <= half) && !pointInPolygon(vx, vy, trayRailCut) {
					col = trayInk
				}
				if armD <= coreHalf {
					col = trayPaper
				}
				for _, c := range trayCaps {
					if math.Hypot(vx-c[0], vy-c[1]) <= trayCapR {
						col = trayInk
					}
				}
				if math.Hypot(vx-traySmallDotX, vy-traySmallDotY) <= traySmallDotR {
					col = trayInk
				}
				if bigD <= spec.bigDotR {
					col = trayInk
				}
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
