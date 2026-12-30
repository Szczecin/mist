package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestTraySmallVariantGeometry(t *testing.T) {
	small := trayGlyphSpecForSize(16)
	normal := trayGlyphSpecForSize(32)
	if small.gapR != traySmallKnockoutR || small.half != traySmallGlyphWidth/2 || small.dotR != traySmallDotRadius {
		t.Fatalf("unexpected small tray spec: %+v", small)
	}
	if normal.gapR != trayKnockoutR || normal.half != trayGlyphWidth/2 || normal.dotR != trayDotRadius {
		t.Fatalf("unexpected normal tray spec: %+v", normal)
	}
	if small.gapR-small.dotR <= normal.gapR-normal.dotR {
		t.Fatalf("small icon ring %.2f should be wider than master ring %.2f", small.gapR-small.dotR, normal.gapR-normal.dotR)
	}
}

func TestTrayICORendersLightTiles(t *testing.T) {
	ico := makeTrayICO()
	if len(ico) < 6+16*2 {
		t.Fatalf("ICO too small: %d bytes", len(ico))
	}
	if binary.LittleEndian.Uint16(ico[2:4]) != 1 || binary.LittleEndian.Uint16(ico[4:6]) != 2 {
		t.Fatal("unexpected ICO header")
	}
	for i, want := range []int{16, 32} {
		ent := ico[6+i*16 : 6+(i+1)*16]
		if int(ent[0]) != want || int(ent[1]) != want {
			t.Fatalf("entry %d: size %dx%d, want %d", i, ent[0], ent[1], want)
		}
		length := binary.LittleEndian.Uint32(ent[8:12])
		offset := binary.LittleEndian.Uint32(ent[12:16])
		if int(offset+length) > len(ico) {
			t.Fatalf("entry %d out of range", i)
		}
		img, err := png.Decode(bytes.NewReader(ico[offset : offset+length]))
		if err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
		if img.Bounds().Dx() != want || img.Bounds().Dy() != want {
			t.Fatalf("entry %d decoded to %v", i, img.Bounds())
		}
		// The tile corner must be transparent, the interior must be an opaque
		// light-toned surface.
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Fatalf("entry %d: corner alpha = %d, want 0", i, a)
		}
		r, g, b, a := img.At(want/4, want/4).RGBA()
		if a>>8 < 200 {
			t.Fatalf("entry %d: tile alpha = %d", i, a>>8)
		}
		lum := (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)) / 65535
		if lum < 0.62 {
			t.Fatalf("entry %d: tile luminance = %.2f, want light tile", i, lum)
		}
	}
}
