package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
)

// makeTrayICO renders a small 16/32 px ICO (PNG-compressed entries) at runtime:
// a light mist tile with three tapered pine ribbons and an amber node.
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

// Ribbon geometry in the 40x40 viewBox shared with the SVG logo.
type trayRibbon struct {
	x0, x1, yc, amp, wmax, taper, opacity float64
}

var trayRibbons = []trayRibbon{
	{8.2, 25.8, 12.6, 1.70, 1.95, 0.72, 0.55},
	{7.2, 29.6, 20.0, 1.95, 2.65, 0.72, 1.00},
	{8.6, 26.4, 27.4, 1.60, 1.95, 0.72, 0.72},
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
	tileTop := rgb255(0xFFFFFF)
	tileMid := rgb255(0xEFF7F3)
	tileBottom := rgb255(0xC4DFD4)
	pineDark := rgb255(0x123F35)
	pineLight := rgb255(0x2E7D6A)
	edgePine := rgb255(0x123F35)
	amber := rgb255(0xE09A32)
	amberHi := rgb255(0xFFE9C4)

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
			// light diagonal tile gradient
			diag := clampF((x+y-2*inset)/(2*(1-2*inset)), 0, 1)
			var col [3]float64
			if diag < 0.5 {
				col = lerpRGB(tileTop, tileMid, diag/0.5)
			} else {
				col = lerpRGB(tileMid, tileBottom, (diag-0.5)/0.5)
			}
			// hairline border for definition on light and dark taskbars
			if dEdge > -0.03 {
				col = blendRGB(col, edgePine, 0.18)
			}

			// tapered mist ribbons in the 40x40 viewBox
			vx, vy := x*40, y*40
			for _, rb := range trayRibbons {
				if vx < rb.x0 || vx > rb.x1 {
					continue
				}
				t := (vx - rb.x0) / (rb.x1 - rb.x0)
				yc := rb.yc - rb.amp*math.Sin(2*math.Pi*t)
				half := rb.wmax * 0.5 * math.Pow(math.Sin(math.Pi*t), rb.taper)
				if math.Abs(vy-yc) <= half {
					col = blendRGB(col, lerpRGB(pineDark, pineLight, t), rb.opacity)
					break
				}
			}

			// amber node ring + dot at the end of the middle ribbon
			dx, dy := vx-30.9, vy-20.0
			d := math.Hypot(dx, dy)
			if math.Abs(d-4.6) <= 0.6 {
				col = blendRGB(col, amber, 0.6)
			}
			if d <= 2.6 {
				col = amber
			}
			if math.Hypot(vx-30.05, vy-19.15) <= 0.85 {
				col = blendRGB(col, amberHi, 0.85)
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
