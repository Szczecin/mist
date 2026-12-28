package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
)

// makeTrayICO renders a small 16/32 px ICO (PNG-compressed entries) at runtime:
// a rounded pine tile with three white fog lines and an amber dot.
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
	buf.WriteByte(byte(size)) // width (0 means 256)
	buf.WriteByte(byte(size)) // height
	buf.WriteByte(0)          // color count
	buf.WriteByte(0)          // reserved
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))      // planes
	_ = binary.Write(buf, binary.LittleEndian, uint16(32))     // bit count
	_ = binary.Write(buf, binary.LittleEndian, length)          // bytes in resource
	_ = binary.Write(buf, binary.LittleEndian, offset)          // image offset
}

func renderTrayPNG(size int) []byte {
	const ss = 4
	w := size * ss
	img := image.NewRGBA(image.Rect(0, 0, w, w))
	top := [3]float64{0x3C / 255.0, 0x7D / 255.0, 0x6D / 255.0}
	bottom := [3]float64{0x24 / 255.0, 0x5A / 255.0, 0x4D / 255.0}
	amber := [3]float64{0xEF / 255.0, 0xB4 / 255.0, 0x4E / 255.0}
	white := [3]float64{1, 1, 1}
	blend := func(c, over [3]float64, alpha float64) [3]float64 {
		return [3]float64{c[0] + (over[0]-c[0])*alpha, c[1] + (over[1]-c[1])*alpha, c[2] + (over[2]-c[2])*alpha}
	}
	for py := 0; py < w; py++ {
		for px := 0; px < w; px++ {
			// sample center in 0..1 space
			x := (float64(px) + 0.5) / float64(w)
			y := (float64(py) + 0.5) / float64(w)

			// rounded square mask
			const inset = 0.02
			const r = 0.27
			cx, cy := clampF(x, inset+r, 1-inset-r), clampF(y, inset+r, 1-inset-r)
			dx, dy := x-cx, y-cy
			if math.Hypot(dx, dy) > r {
				continue // transparent corner
			}

			col := blend(top, bottom, clampF((y-inset)/(1-2*inset), 0, 1))
			// three mist waves; the middle one carries full weight, top and
			// bottom are softer so the mark stays light in the tray.
			if x >= 0.20 && x <= 0.64 {
				t := (x - 0.20) / 0.44
				for i, yc := range []float64{0.32, 0.49, 0.66} {
					wave := yc + 0.045*math.Sin(t*math.Pi*2)
					if math.Abs(y-wave) <= 0.036 {
						alpha := 1.0
						if i == 0 {
							alpha = 0.55
						} else if i == 2 {
							alpha = 0.72
						}
						col = blend(col, white, alpha)
						break
					}
				}
			}
			// amber node at the right end of the middle wave, with a soft ring
			d := math.Hypot(x-0.78, y-0.49)
			if d <= 0.145 && d >= 0.105 {
				col = blend(col, amber, 0.40)
			}
			if d <= 0.08 {
				col = amber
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
