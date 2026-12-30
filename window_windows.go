//go:build windows

package main

import (
	"encoding/binary"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	webview "github.com/jchv/go-webview2"
)

// The Mist desktop window is a borderless WebView2 host: the page draws its
// own title bar (tinted like the glass UI), while WebView2 supplies the
// Chromium engine. This avoids the default Chrome app window frame, whose
// native title bar ignores the page theme.

var (
	winUser32 = syscall.NewLazyDLL("user32.dll")
	winDwmapi = syscall.NewLazyDLL("dwmapi.dll")

	procGetWindowRectW             = winUser32.NewProc("GetWindowRect")
	procSetWindowPosW              = winUser32.NewProc("SetWindowPos")
	procShowWindowW                = winUser32.NewProc("ShowWindow")
	procIsZoomedW                  = winUser32.NewProc("IsZoomed")
	procGetCursorPosW              = winUser32.NewProc("GetCursorPos")
	procGetWindowLongPtrW          = winUser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW          = winUser32.NewProc("SetWindowLongPtrW")
	procSetForegroundWindowW       = winUser32.NewProc("SetForegroundWindow")
	procSendMessageW               = winUser32.NewProc("SendMessageW")
	procPostMessageW               = winUser32.NewProc("PostMessageW")
	procCreateIconFromResourceW    = winUser32.NewProc("CreateIconFromResourceEx")
	procDwmSetWindowAttributeW     = winDwmapi.NewProc("DwmSetWindowAttribute")
	procSetLayeredWindowAttributes = winUser32.NewProc("SetLayeredWindowAttributes")
	procCallWindowProcW            = winUser32.NewProc("CallWindowProcW")
)

var (
	mistOldWndProc      uintptr
	mistWndProcCallback = syscall.NewCallback(mistWindowProc)
)

// mistWindowProc makes the WebView2 client cover the whole borderless window.
// Keeping WS_THICKFRAME for native resizing otherwise leaves a ~7 px invisible
// non-client frame around the page, which shows the desktop as a stray edge.
func mistWindowProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if msg == 0x0083 && wParam != 0 { // WM_NCCALCSIZE
		return 0
	}
	if mistOldWndProc == 0 {
		return 0
	}
	r, _, _ := procCallWindowProcW.Call(mistOldWndProc, hwnd, msg, wParam, lParam)
	return r
}

type winPoint struct{ X, Y int32 }
type winRect struct{ Left, Top, Right, Bottom int32 }

type mistWindowState struct {
	mu      sync.Mutex
	wv      webview.WebView
	hwnd    uintptr
	opening bool
}

var mistWin mistWindowState

var mistDrag struct {
	mu     sync.Mutex
	offX   int32
	offY   int32
	active bool
}

var mistResize struct {
	mu     sync.Mutex
	active bool
	edges  string
	start  winRect
	cursor winPoint
}

// openMistWindow opens (or re-shows) the in-process WebView2 window. If
// WebView2 is unavailable it falls back to a Chrome/Edge app window.
func openMistWindow(baseURL, token string) {
	url := baseURL
	if strings.Contains(url, "?") {
		url += "&window=webview"
	} else {
		url += "?window=webview"
	}
	if token != "" {
		url += "#t=" + token
	}
	mistWin.mu.Lock()
	if mistWin.hwnd != 0 {
		hwnd := mistWin.hwnd
		mistWin.mu.Unlock()
		showMistWindow(hwnd)
		return
	}
	if mistWin.opening {
		mistWin.mu.Unlock()
		return
	}
	mistWin.opening = true
	mistWin.mu.Unlock()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if runMistWindow(url) {
			return
		}
		mistWin.mu.Lock()
		mistWin.opening = false
		mistWin.mu.Unlock()
		log.Printf("webview2 unavailable; falling back to browser app window")
		openBrowserWindow(baseURL, token)
	}()
}

func runMistWindow(url string) bool {
	dataPath := ""
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		dataPath = filepath.Join(local, "Mist", "webview2")
		_ = os.MkdirAll(dataPath, 0o700)
	}
	w := webview.NewWithOptions(webview.WebViewOptions{
		DataPath:  dataPath,
		AutoFocus: true,
		WindowOptions: webview.WindowOptions{
			Title:  "Mist",
			Width:  1240,
			Height: 820,
			Center: true,
		},
	})
	if w == nil {
		return false
	}
	hwnd := uintptr(w.Window())
	makeMistWindowBorderless(hwnd)
	setMistWindowIcon(hwnd)

	mistWin.mu.Lock()
	mistWin.wv = w
	mistWin.hwnd = hwnd
	mistWin.opening = false
	mistWin.mu.Unlock()

	w.Navigate(url)
	w.Run()

	mistWin.mu.Lock()
	if mistWin.hwnd == hwnd {
		mistWin.wv = nil
		mistWin.hwnd = 0
	}
	mistWin.mu.Unlock()
	return true
}

// closeMistWindow closes the desktop window (used by tray Exit, the UI Quit
// button and process shutdown) and makes sure a fallback browser window is
// terminated as well, so quitting never leaves an orphan window behind.
func closeMistWindow() {
	stopFallbackBrowser()
	mistWin.mu.Lock()
	hwnd := mistWin.hwnd
	mistWin.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, 0x0010, 0, 0) // WM_CLOSE
	}
}

var (
	fallbackBrowserMu sync.Mutex
	fallbackBrowser   *os.Process
)

func setFallbackBrowserProcess(p *os.Process) {
	fallbackBrowserMu.Lock()
	fallbackBrowser = p
	fallbackBrowserMu.Unlock()
}

func stopFallbackBrowser() {
	fallbackBrowserMu.Lock()
	p := fallbackBrowser
	fallbackBrowser = nil
	fallbackBrowserMu.Unlock()
	if p != nil {
		_ = p.Kill()
	}
}

// requestShowExistingWindow asks a running Mist instance to show its window
// again (used when mist.exe is launched a second time). It returns false if no
// instance answered.
func requestShowExistingWindow(baseURL, token string) bool {
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/window/show", nil)
	if err != nil {
		return false
	}
	req.Header.Set("X-Mist-Token", token)
	client := &http.Client{Timeout: 2000 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func showMistWindow(hwnd uintptr) {
	if z, _, _ := procIsZoomedW.Call(hwnd); z != 0 {
		procShowWindowW.Call(hwnd, 9) // SW_RESTORE
	} else {
		procShowWindowW.Call(hwnd, 5) // SW_SHOW
	}
	procSetForegroundWindowW.Call(hwnd)
}

// makeMistWindowBorderless strips the native caption/frame and keeps the
// resize border, so the page itself provides the title bar.
func makeMistWindowBorderless(hwnd uintptr) {
	const (
		gwlStyle        = ^uintptr(15) // GWL_STYLE (-16)
		gwlWndProc      = ^uintptr(3)  // GWLP_WNDPROC (-4)
		wsCaption       = 0x00C00000
		wsVisible       = 0x10000000
		wsPopup         = 0x80000000
		wsThickFrame    = 0x00040000
		wsMinimizeBox   = 0x00020000
		wsMaximizeBox   = 0x00010000
		wsSysMenu       = 0x00080000
		swpFrameChanged = 0x0020
		swpNoMove       = 0x0002
		swpNoSize       = 0x0001
		swpNoZOrder     = 0x0004
	)
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	style &^= wsCaption
	style |= wsVisible | wsPopup | wsThickFrame | wsMinimizeBox | wsMaximizeBox | wsSysMenu
	procSetWindowLongPtrW.Call(hwnd, gwlStyle, style)
	oldProc, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlWndProc, mistWndProcCallback)
	mistOldWndProc = oldProc
	procSetWindowPosW.Call(hwnd, 0, 0, 0, 0, 0, swpFrameChanged|swpNoMove|swpNoSize|swpNoZOrder)
	// Prefer rounded corners on Windows 11; ignored on older builds.
	corner := uint32(2) // DWMWCP_ROUND
	procDwmSetWindowAttributeW.Call(hwnd, 33, uintptr(unsafe.Pointer(&corner)), 4)
	// Drop the 1 px DWM outline so the top edge blends into the glass surface.
	borderNone := uint32(0xFFFFFFFE) // DWMWA_COLOR_NONE
	procDwmSetWindowAttributeW.Call(hwnd, 34, uintptr(unsafe.Pointer(&borderNone)), 4)
	// Make the whole window semi-transparent (layered alpha) so the real
	// desktop shows through the frosted-glass UI. The exact opacity depends on
	// theme and glass strength (see mistWindowOpacity).
	const (
		gwlExStyle  = ^uintptr(19) // GWL_EXSTYLE (-20)
		wsExLayered = 0x00080000
		lwaAlpha    = 0x00000002
	)
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	exStyle |= wsExLayered
	procSetWindowLongPtrW.Call(hwnd, gwlExStyle, exStyle)
	procSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(mistWindowOpacity("light", defaultGlassLevel)), lwaAlpha)
}

// 0..255 window opacity for the layered Mist window. The glass intensity
// slider (0..100) maps linearly between these bounds; higher means less
// see-through and crisper text/buttons. Dark theme is always a little more
// opaque so white text holds contrast over bright wallpapers.
const (
	mistWindowOpacityLightMin = 160 // level 0   (~63% opaque)
	mistWindowOpacityLightMax = 255 // level 100 (opaque)
	mistWindowOpacityDarkMin  = 176 // level 0   (~69% opaque)
	mistWindowOpacityDarkMax  = 255 // level 100 (opaque)
)

func mistWindowOpacity(theme string, level int) byte {
	lo, hi := mistWindowOpacityLightMin, mistWindowOpacityLightMax
	if theme == "dark" {
		lo, hi = mistWindowOpacityDarkMin, mistWindowOpacityDarkMax
	}
	frac := float64(clampGlassLevel(level)) / 100
	return byte(math.Round(float64(lo) + float64(hi-lo)*frac))
}

// mistWindowApplyAppearance updates the layered-window opacity when the page
// switches theme or moves the glass intensity slider (0..100).
func mistWindowApplyAppearance(theme string, level int) bool {
	theme = strings.ToLower(strings.TrimSpace(theme))
	if theme != "light" && theme != "dark" {
		return false
	}
	if level < 0 || level > 100 {
		return false
	}
	mistWin.mu.Lock()
	hwnd := mistWin.hwnd
	mistWin.mu.Unlock()
	if hwnd == 0 {
		return false
	}
	procSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(mistWindowOpacity(theme, level)), 0x00000002)
	return true
}

// setMistWindowIcon applies the runtime-rendered ICO as small/large window
// icons (taskbar, Alt+Tab).
func setMistWindowIcon(hwnd uintptr) {
	ico := makeTrayICO()
	if len(ico) < 6+16*2 {
		return
	}
	set := func(entry int, kind uintptr) {
		off := 6 + entry*16
		size := binary.LittleEndian.Uint32(ico[off+8 : off+12])
		pos := binary.LittleEndian.Uint32(ico[off+12 : off+16])
		if size == 0 || int(pos+size) > len(ico) {
			return
		}
		data := ico[pos : pos+size]
		h, _, _ := procCreateIconFromResourceW.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 1, 0x00030000, 0, 0, 0)
		if h != 0 {
			procSendMessageW.Call(hwnd, 0x0080 /* WM_SETICON */, kind, h)
		}
	}
	set(0, 0) // ICON_SMALL (16 px)
	set(1, 1) // ICON_BIG (32 px)
}

// mistWindowAction handles the custom title bar controls requested by the page
// through POST /api/window/action.
func mistWindowAction(action string) bool {
	mistWin.mu.Lock()
	hwnd := mistWin.hwnd
	mistWin.mu.Unlock()
	if hwnd == 0 {
		return false
	}
	switch action {
	case "min":
		procShowWindowW.Call(hwnd, 6) // SW_MINIMIZE
	case "max":
		if z, _, _ := procIsZoomedW.Call(hwnd); z != 0 {
			procShowWindowW.Call(hwnd, 9) // SW_RESTORE
		} else {
			procShowWindowW.Call(hwnd, 3) // SW_MAXIMIZE
		}
	case "close":
		procShowWindowW.Call(hwnd, 0) // SW_HIDE (keep running in tray)
	case "dragStart":
		var pt winPoint
		if ok, _, _ := procGetCursorPosW.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
			restored := false
			if z, _, _ := procIsZoomedW.Call(hwnd); z != 0 {
				procShowWindowW.Call(hwnd, 9) // SW_RESTORE
				restored = true
			}
			var rc winRect
			if ok2, _, _ := procGetWindowRectW.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok2 != 0 {
				offX := pt.X - rc.Left
				offY := pt.Y - rc.Top
				if restored {
					// Keep the cursor inside the restored window's title bar.
					if offX < 40 || offX > rc.Right-rc.Left-40 {
						offX = (rc.Right - rc.Left) / 2
					}
					if offY < 0 || offY > 34 {
						offY = 19
					}
				}
				mistDrag.mu.Lock()
				mistDrag.offX = offX
				mistDrag.offY = offY
				mistDrag.active = true
				mistDrag.mu.Unlock()
			}
		}
	case "dragMove":
		mistDrag.mu.Lock()
		active, ox, oy := mistDrag.active, mistDrag.offX, mistDrag.offY
		mistDrag.mu.Unlock()
		if active {
			var pt winPoint
			if ok, _, _ := procGetCursorPosW.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
				const swpNoSize = 0x0001
				const swpNoZOrder = 0x0004
				const swpNoActivate = 0x0010
				procSetWindowPosW.Call(hwnd, 0, uintptr(int(pt.X-ox)), uintptr(int(pt.Y-oy)), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
			}
		}
	case "dragEnd":
		mistDrag.mu.Lock()
		mistDrag.active = false
		mistDrag.mu.Unlock()
	case "resizeMove":
		mistResize.mu.Lock()
		active, edges, start, startPt := mistResize.active, mistResize.edges, mistResize.start, mistResize.cursor
		mistResize.mu.Unlock()
		if active {
			var pt winPoint
			if ok, _, _ := procGetCursorPosW.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
				dx, dy := pt.X-startPt.X, pt.Y-startPt.Y
				left, top, right, bottom := start.Left, start.Top, start.Right, start.Bottom
				const minW, minH = 720, 540
				if strings.Contains(edges, "e") {
					right += dx
				}
				if strings.Contains(edges, "w") {
					left += dx
					if right-left < minW {
						left = right - minW
					}
				}
				if strings.Contains(edges, "s") {
					bottom += dy
				}
				if strings.Contains(edges, "n") {
					top += dy
					if bottom-top < minH {
						top = bottom - minH
					}
				}
				const swpNoZOrder = 0x0004
				const swpNoActivate = 0x0010
				procSetWindowPosW.Call(hwnd, 0, uintptr(int(left)), uintptr(int(top)), uintptr(int(right-left)), uintptr(int(bottom-top)), swpNoZOrder|swpNoActivate)
			}
		}
	case "resizeEnd":
		mistResize.mu.Lock()
		mistResize.active = false
		mistResize.mu.Unlock()
	default:
		if strings.HasPrefix(action, "resize:") {
			edges := action[len("resize:"):]
			valid := false
			switch len(edges) {
			case 1:
				valid = strings.ContainsAny(edges, "nsew")
			case 2:
				a, b := edges[0], edges[1]
				valid = (strings.ContainsRune("ns", rune(a)) && strings.ContainsRune("ew", rune(b))) ||
					(strings.ContainsRune("ew", rune(a)) && strings.ContainsRune("ns", rune(b)))
			}
			if !valid {
				return false
			}
			var pt winPoint
			if ok, _, _ := procGetCursorPosW.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
				return false
			}
			if z, _, _ := procIsZoomedW.Call(hwnd); z != 0 {
				return true // do not resize while maximized
			}
			var rc winRect
			if ok, _, _ := procGetWindowRectW.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
				return false
			}
			mistResize.mu.Lock()
			mistResize.active = true
			mistResize.edges = edges
			mistResize.start = rc
			mistResize.cursor = pt
			mistResize.mu.Unlock()
			return true
		}
		return false
	}
	return true
}
