package main

import (
	"bufio"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// wallpaperPalette describes the dominant colours of the current desktop
// wallpaper. The UI derives its glass tint, backdrop washes and accent colour
// from these values so the window harmonises with the desktop behind it.
type wallpaperPalette struct {
	OK      bool      `json:"ok"`
	Colors  []string  `json:"colors,omitempty"`
	Weights []float64 `json:"weights,omitempty"`
	Avg     string    `json:"avg,omitempty"`
	Dark    bool      `json:"dark,omitempty"`
}

const (
	spiGetDeskWallpaper = 0x0073
	maxWallpaperBytes   = 128 << 20
	wallpaperCacheTTL   = 2 * time.Second
)

var (
	user32DLL                 = syscall.NewLazyDLL("user32.dll")
	procSystemParametersInfoW = user32DLL.NewProc("SystemParametersInfoW")
)

// spiWallpaperPath asks Windows for the current desktop wallpaper path.
func spiWallpaperPath() string {
	buf := make([]uint16, 1024)
	r, _, _ := procSystemParametersInfoW.Call(spiGetDeskWallpaper, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])), 0)
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// wallpaperCandidates lists potential wallpaper files in priority order.
// MIST_WALLPAPER is an explicit override used for testing and custom setups.
func wallpaperCandidates() []string {
	var raw []string
	if p := strings.TrimSpace(os.Getenv("MIST_WALLPAPER")); p != "" {
		raw = append(raw, p)
	}
	if p := spiWallpaperPath(); p != "" {
		raw = append(raw, p)
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		themes := filepath.Join(appData, "Microsoft", "Windows", "Themes")
		raw = append(raw, filepath.Join(themes, "TranscodedWallpaper"))
		if entries, err := os.ReadDir(filepath.Join(themes, "CachedFiles")); err == nil {
			type cached struct {
				path string
				mod  time.Time
			}
			var files []cached
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				switch strings.ToLower(filepath.Ext(e.Name())) {
				case ".jpg", ".jpeg", ".png", ".gif", "":
				default:
					continue
				}
				if info, err := e.Info(); err == nil {
					files = append(files, cached{filepath.Join(themes, "CachedFiles", e.Name()), info.ModTime()})
				}
			}
			sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
			for _, f := range files {
				raw = append(raw, f.path)
			}
		}
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		key := strings.ToLower(filepath.Clean(p))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

// loadWallpaperPalette decodes one image file and extracts its palette.
func loadWallpaperPalette(path string) (wallpaperPalette, error) {
	f, err := os.Open(path)
	if err != nil {
		return wallpaperPalette{}, err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	cfg, _, err := image.DecodeConfig(br)
	if err != nil {
		return wallpaperPalette{}, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 32768 || cfg.Height > 32768 || int64(cfg.Width)*int64(cfg.Height) > 120_000_000 {
		return wallpaperPalette{}, errors.New("wallpaper dimensions out of range")
	}
	if _, err := f.Seek(0, 0); err != nil {
		return wallpaperPalette{}, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return wallpaperPalette{}, err
	}
	pal := paletteFromImage(img)
	if !pal.OK {
		return wallpaperPalette{}, errors.New("empty wallpaper")
	}
	return pal, nil
}

// paletteFromImage samples the image on a fixed grid and splits it into a
// dominant neutral tone (background / shadows) plus up to four distinct
// chromatic hue clusters. That gives the UI both the wallpaper's overall mood
// and its accent colours without letting large flat areas hide small vivid
// details.
func paletteFromImage(img image.Image) wallpaperPalette {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return wallpaperPalette{OK: false}
	}
	const grid = 88
	const hueBins = 24
	const chromaThreshold = 26.0 // max-min in 0..255; ignores near-gray pixels
	type bucket struct {
		n              int
		sr, sg, sb, sw float64
	}
	var hueBuckets [hueBins]bucket
	var neutralBuckets [4]bucket
	total := 0
	var sumR, sumG, sumB, sumLum float64
	for gy := 0; gy < grid; gy++ {
		for gx := 0; gx < grid; gx++ {
			x := b.Min.X + (gx*w+w/grid/2)/grid
			y := b.Min.Y + (gy*h+h/grid/2)/grid
			if x >= b.Max.X {
				x = b.Max.X - 1
			}
			if y >= b.Max.Y {
				y = b.Max.Y - 1
			}
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			r, g, bl := float64(c.R), float64(c.G), float64(c.B)
			total++
			sumR += r
			sumG += g
			sumB += bl
			sumLum += 0.2126*r + 0.7152*g + 0.0722*bl

			maxC, minC := math.Max(r, math.Max(g, bl)), math.Min(r, math.Min(g, bl))
			chroma := maxC - minC
			l := (maxC + minC) / 510.0
			if chroma >= chromaThreshold && l >= 0.06 && l <= 0.94 {
				var hh float64
				switch maxC {
				case r:
					hh = (g - bl) / chroma
				case g:
					hh = (bl-r)/chroma + 2
				default:
					hh = (r-g)/chroma + 4
				}
				hh *= 60
				if hh < 0 {
					hh += 360
				}
				idx := int(hh/15) % hueBins
				bk := &hueBuckets[idx]
				bk.n++
				// weight each pixel by its chroma so vivid details shape the hue
				bk.sr += r * chroma
				bk.sg += g * chroma
				bk.sb += bl * chroma
				bk.sw += chroma
			} else {
				idx := int(l * 4)
				if idx > 3 {
					idx = 3
				}
				bk := &neutralBuckets[idx]
				bk.n++
				bk.sr += r
				bk.sg += g
				bk.sb += bl
				bk.sw++
			}
		}
	}
	if total == 0 {
		return wallpaperPalette{OK: false}
	}
	avgR, avgG, avgB := sumR/float64(total), sumG/float64(total), sumB/float64(total)
	avgLum := sumLum / float64(total) / 255.0

	type candidate struct {
		r, g, b float64
		n       int
		hue     float64
	}
	dist := func(a, c candidate) float64 {
		dr, dg, db := a.r-c.r, a.g-c.g, a.b-c.b
		return math.Sqrt(dr*dr + dg*dg + db*db)
	}
	hueDist := func(a, c float64) float64 {
		d := math.Mod(math.Abs(a-c), 360)
		if d > 180 {
			d = 360 - d
		}
		return d
	}
	var neutral []candidate
	for i := range neutralBuckets {
		bk := &neutralBuckets[i]
		if bk.n == 0 || bk.sw == 0 {
			continue
		}
		neutral = append(neutral, candidate{bk.sr / bk.sw, bk.sg / bk.sw, bk.sb / bk.sw, bk.n, 0})
	}
	sort.Slice(neutral, func(i, j int) bool { return neutral[i].n > neutral[j].n })
	var pickedNeutral []candidate
	for _, c := range neutral {
		if len(pickedNeutral) >= 2 {
			break
		}
		if len(pickedNeutral) == 1 && (float64(c.n) < 0.06*float64(total) || dist(c, pickedNeutral[0]) < 45) {
			continue
		}
		pickedNeutral = append(pickedNeutral, c)
	}

	var chromaList []candidate
	for i := range hueBuckets {
		bk := &hueBuckets[i]
		if bk.n == 0 || bk.sw == 0 {
			continue
		}
		chromaList = append(chromaList, candidate{bk.sr / bk.sw, bk.sg / bk.sw, bk.sb / bk.sw, bk.n, float64(i)*15 + 7.5})
	}
	sort.Slice(chromaList, func(i, j int) bool {
		if chromaList[i].n != chromaList[j].n {
			return chromaList[i].n > chromaList[j].n
		}
		return chromaList[i].hue < chromaList[j].hue
	})
	var pickedChroma []candidate
	for _, c := range chromaList {
		if len(pickedChroma) >= 4 {
			break
		}
		far := true
		for _, p := range pickedChroma {
			if hueDist(c.hue, p.hue) < 28 {
				far = false
				break
			}
		}
		if far {
			pickedChroma = append(pickedChroma, c)
		}
	}

	all := append(append([]candidate{}, pickedNeutral...), pickedChroma...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].n > all[j].n })
	if len(all) > 5 {
		all = all[:5]
	}
	if len(all) < 2 {
		all = append(all, candidate{avgR, avgG, avgB, total, 0})
	}

	pal := wallpaperPalette{OK: true, Dark: avgLum < 0.42, Avg: hexColor(avgR, avgG, avgB)}
	sumN := 0
	for _, c := range all {
		sumN += c.n
	}
	for _, c := range all {
		pal.Colors = append(pal.Colors, hexColor(c.r, c.g, c.b))
		pal.Weights = append(pal.Weights, float64(c.n)/float64(sumN))
	}
	return pal
}

func hexColor(r, g, b float64) string {
	cl := func(v float64) int {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return int(math.Round(v))
	}
	return fmt.Sprintf("#%02X%02X%02X", cl(r), cl(g), cl(b))
}

type wallpaperCache struct {
	mu        sync.Mutex
	checkedAt time.Time
	sig       string
	pal       wallpaperPalette
}

var wpCache wallpaperCache

// currentWallpaperPalette returns the cached palette for the desktop
// wallpaper, re-reading it when the file changes. Failures return ok=false and
// the UI falls back to its built-in palette.
func currentWallpaperPalette() wallpaperPalette {
	wpCache.mu.Lock()
	defer wpCache.mu.Unlock()
	now := time.Now()
	if !wpCache.checkedAt.IsZero() && now.Sub(wpCache.checkedAt) < wallpaperCacheTTL {
		return wpCache.pal
	}
	wpCache.checkedAt = now
	for _, path := range wallpaperCandidates() {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxWallpaperBytes {
			continue
		}
		sig := fmt.Sprintf("%s|%d|%d", strings.ToLower(path), info.Size(), info.ModTime().UnixNano())
		if sig == wpCache.sig && wpCache.pal.OK {
			return wpCache.pal
		}
		pal, err := loadWallpaperPalette(path)
		if err != nil {
			continue
		}
		wpCache.sig = sig
		wpCache.pal = pal
		return pal
	}
	wpCache.sig = ""
	wpCache.pal = wallpaperPalette{OK: false}
	return wpCache.pal
}

func (a *App) handleWallpaper(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, currentWallpaperPalette())
}

// currentWallpaperFile returns the first readable wallpaper image path and its
// detected MIME type.
func currentWallpaperFile() (string, string) {
	for _, path := range wallpaperCandidates() {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxWallpaperBytes {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		head := make([]byte, 512)
		n, _ := f.Read(head)
		f.Close()
		if n == 0 {
			continue
		}
		ct := http.DetectContentType(head[:n])
		if !strings.HasPrefix(ct, "image/") {
			continue
		}
		return path, ct
	}
	return "", ""
}

// handleWallpaperImage serves the current desktop wallpaper image so the UI can
// render it directly behind translucent frosted-glass panels.
func (a *App) handleWallpaperImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	path, ct := currentWallpaperFile()
	if path == "" {
		writeErr(w, http.StatusNotFound, errors.New("wallpaper image unavailable"))
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("wallpaper image unavailable"))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, f)
}
