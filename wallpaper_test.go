package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type testBand struct {
	from, to int
	c        color.NRGBA
}

func fillBands(w, h int, bands []testBand) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.NRGBA
			for _, b := range bands {
				if y >= b.from && y < b.to {
					c = b.c
					break
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func paletteHasColor(pal wallpaperPalette, r, g, b, tolerance int) bool {
	for _, h := range pal.Colors {
		if len(h) != 7 {
			continue
		}
		v, err := strconv.ParseUint(h[1:], 16, 32)
		if err != nil {
			continue
		}
		dr, dg, db := int(v>>16&0xFF)-r, int(v>>8&0xFF)-g, int(v&0xFF)-b
		if dr*dr+dg*dg+db*db <= tolerance*tolerance {
			return true
		}
	}
	return false
}

func TestPaletteFromImageExtractsDominantColors(t *testing.T) {
	img := fillBands(120, 120, []testBand{
		{0, 60, color.NRGBA{0xF2, 0xEF, 0xF1, 0xFF}},
		{60, 90, color.NRGBA{0x3E, 0x95, 0x90, 0xFF}},
		{90, 120, color.NRGBA{0xC2, 0x46, 0x6B, 0xFF}},
	})
	pal := paletteFromImage(img)
	if !pal.OK {
		t.Fatal("paletteFromImage returned ok=false")
	}
	if pal.Dark {
		t.Fatal("bright image classified as dark")
	}
	if len(pal.Colors) < 3 || len(pal.Colors) != len(pal.Weights) {
		t.Fatalf("expected at least 3 weighted colours, got %v / %v", pal.Colors, pal.Weights)
	}
	if len(pal.Avg) != 7 || pal.Avg[0] != '#' {
		t.Fatalf("unexpected avg colour %q", pal.Avg)
	}
	for _, want := range [][3]int{{0xF2, 0xEF, 0xF1}, {0x3E, 0x95, 0x90}, {0xC2, 0x46, 0x6B}} {
		if !paletteHasColor(pal, want[0], want[1], want[2], 24) {
			t.Fatalf("palette %v is missing colour %v", pal.Colors, want)
		}
	}
	sum := 0.0
	for _, w := range pal.Weights {
		sum += w
	}
	if math.Abs(sum-1) > 1e-6 {
		t.Fatalf("weights sum to %f", sum)
	}
}

func TestPaletteFromImageDetectsDarkWallpaper(t *testing.T) {
	img := fillBands(80, 80, []testBand{
		{0, 60, color.NRGBA{0x12, 0x16, 0x1B, 0xFF}},
		{60, 80, color.NRGBA{0x24, 0x4A, 0x54, 0xFF}},
	})
	pal := paletteFromImage(img)
	if !pal.OK || !pal.Dark {
		t.Fatalf("dark image not classified as dark: ok=%v dark=%v", pal.OK, pal.Dark)
	}
	if len(pal.Colors) == 0 {
		t.Fatal("dark palette has no colours")
	}
}

func TestPaletteFromImageSolidColour(t *testing.T) {
	img := fillBands(32, 32, []testBand{{0, 32, color.NRGBA{0x7A, 0x9C, 0x8E, 0xFF}}})
	pal := paletteFromImage(img)
	if !pal.OK || len(pal.Colors) == 0 {
		t.Fatalf("solid image produced no palette: %+v", pal)
	}
	if !paletteHasColor(pal, 0x7A, 0x9C, 0x8E, 2) {
		t.Fatalf("solid colour missing from %v", pal.Colors)
	}
}

func resetWallpaperCache() {
	wpCache.mu.Lock()
	wpCache.checkedAt = wpCache.checkedAt.Add(-wallpaperCacheTTL * 2)
	wpCache.sig = ""
	wpCache.pal = wallpaperPalette{}
	wpCache.mu.Unlock()
}

func TestWallpaperOverrideAndHandler(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wall.png")
	img := fillBands(64, 64, []testBand{
		{0, 40, color.NRGBA{0xF4, 0xF1, 0xF3, 0xFF}},
		{40, 64, color.NRGBA{0x4C, 0x8F, 0xA8, 0xFF}},
	})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	t.Setenv("MIST_WALLPAPER", path)
	resetWallpaperCache()
	pal := currentWallpaperPalette()
	if !pal.OK || len(pal.Colors) < 2 {
		t.Fatalf("override palette not loaded: %+v", pal)
	}

	app := &App{token: "test-token"}
	srv := httptest.NewServer(app.handler())
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/wallpaper", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthenticated status = %d, want 403", res.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/wallpaper", nil)
	req.Header.Set("X-Mist-Token", "test-token")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("authorized status = %d, want 200", res.StatusCode)
	}
	var got wallpaperPalette
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !got.OK || len(got.Colors) == 0 {
		t.Fatalf("handler returned %+v", got)
	}

	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/wallpaper", strings.NewReader("{}"))
	req.Header.Set("X-Mist-Token", "test-token")
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", res2.StatusCode)
	}
}

func TestWallpaperImageHandler(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wall.png")
	img := fillBands(32, 24, []testBand{
		{0, 12, color.NRGBA{0x30, 0x55, 0x80, 0xFF}},
		{12, 24, color.NRGBA{0xE0, 0xC0, 0x70, 0xFF}},
	})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MIST_WALLPAPER", path)

	app := &App{token: "test-token"}
	srv := httptest.NewServer(app.handler())
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/wallpaper/image", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthenticated status = %d, want 403", res.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/wallpaper/image", nil)
	req.Header.Set("X-Mist-Token", "test-token")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("authorized status = %d, want 200", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("content-type = %q, want image/png", ct)
	}
	if string(body) != string(want) {
		t.Fatalf("served %d bytes, want %d", len(body), len(want))
	}

	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/wallpaper/image", strings.NewReader("{}"))
	req.Header.Set("X-Mist-Token", "test-token")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", res.StatusCode)
	}
}
