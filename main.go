package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"fyne.io/systray"
)

func main() {
	noOpen := flag.Bool("no-open", false, "do not open the UI window")
	silent := flag.Bool("silent", false, "start in the background without opening the UI window")
	uiPort := flag.Int("ui-port", 0, "override UI port")
	mixedPort := flag.Int("mixed-port", 0, "override local mixed proxy port")
	homeDir := flag.String("home", "", "override the data directory")
	serviceMode := flag.Bool("service", false, "run as the Windows service MistService")
	installSvc := flag.Bool("install-service", false, "install and start the Windows service (needs administrator)")
	uninstallSvc := flag.Bool("uninstall-service", false, "stop and remove the Windows service (needs administrator)")
	flag.Parse()
	if *homeDir != "" {
		dataDirOverride = *homeDir
	}
	if *installSvc {
		if err := installMistService(); err != nil {
			fatalBox("Mist service install failed", err.Error())
		}
		return
	}
	if *uninstallSvc {
		if err := uninstallMistService(); err != nil {
			fatalBox("Mist service uninstall failed", err.Error())
		}
		return
	}
	if *serviceMode {
		if err := runAsService(); err != nil {
			log.Printf("service error: %v", err)
		}
		return
	}
	deepLinks := parseDeepLinkArgs(os.Args[1:])

	cfg := loadConfig()
	if *uiPort > 0 {
		cfg.UIPort = *uiPort
	}
	if *mixedPort > 0 {
		cfg.MixedPort = *mixedPort
	}
	normalizeConfig(&cfg)

	setupLogFile()
	addr := fmt.Sprintf("127.0.0.1:%d", cfg.UIPort)
	uiURL := "http://" + addr + "/"

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Likely another Mist instance owns the port: focus its UI instead.
		if mistIsRunning(addr) {
			if len(deepLinks) > 0 {
				if err := forwardDeepLinks(addr, os.Args[1:]); err != nil {
					log.Printf("deep link forward failed: %v", err)
				}
			}
			if !*noOpen && !*silent {
				tok, _ := readUITokenFile()
				if !requestShowExistingWindow(uiURL, tok) {
					openBrowserWindow(uiURL, tok)
				}
			}
			return
		}
		fatalBox("Mist", fmt.Sprintf("UI 端口 %d 被占用，无法启动。\n%s", cfg.UIPort, err))
		return
	}

	// Restore consistency for a system proxy that was left enabled by a
	// previous session.
	if cfg.SystemProxy {
		if bp, err := proxyBackupPath(); err == nil {
			if _, statErr := os.Stat(bp); statErr == nil {
				_ = RefreshSystemProxy(cfg.MixedPort)
			} else {
				ClearStaleSystemProxy(cfg.MixedPort)
				cfg.SystemProxy = false
				_ = saveConfig(cfg)
			}
		}
	}

	app, err := NewApp(cfg)
	if err != nil {
		fatalBox("Mist", fmt.Sprintf("初始化失败：%v", err))
		return
	}
	if err := writeUITokenFile(app.token); err != nil {
		log.Printf("write ui token file: %v", err)
	}

	// quitFunc is shared by the UI Quit button, the tray Exit item, the signal
	// handler and systray's onExit. It always stops the tunnel and restores the
	// Windows system proxy before the process ends.
	var quitOnce sync.Once
	var quitFunc func()
	tray := newTrayController(app, uiURL, nil)
	quitFunc = func() {
		quitOnce.Do(func() {
			closeMistWindow()
			app.stopCore()
			systray.Quit()
		})
	}
	tray.quit = quitFunc
	app.quit = func() { go quitFunc() }

	if len(deepLinks) > 0 {
		app.applyDeepLinks(os.Args[1:])
	}
	if cfg.AutoConnect {
		if err := app.startCore(); err != nil {
			log.Printf("auto connect failed: %v", err)
		} else if err := app.ensureSystemProxy(); err != nil {
			log.Printf("auto system proxy failed: %v", err)
		}
	}

	server := &http.Server{
		Handler:           app.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("ui server stopped: %v", err)
		}
	}()
	log.Printf("Mist UI: %s", uiURL)
	log.Printf("Local proxy will listen on 127.0.0.1:%d once started", cfg.MixedPort)
	if !*noOpen && !*silent {
		openMistWindow(uiURL, app.token)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Printf("signal received, quitting")
		quitFunc()
	}()

	log.Printf("tray icon starting")
	systray.Run(tray.onReady, tray.onExit)
	removeUITokenFile()
	log.Printf("Mist exited")
}

// setupLogFile sends logs to %APPDATA%\Mist\mist.log. The binary is built for
// the Windows GUI subsystem, so there is no console to print to.
func setupLogFile() {
	dir, err := dataDir()
	if err != nil {
		return
	}
	path := filepath.Join(dir, "mist.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 2<<20 {
		_ = os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(io.Writer(f))
	log.SetFlags(log.Ldate | log.Ltime)
}

func mistIsRunning(addr string) bool {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get("http://" + addr + "/api/state")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusForbidden
}

func fatalBox(title, text string) {
	log.Printf("%s: %s", title, text)
	if runtime.GOOS != "windows" {
		return
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	msgBox := user32.NewProc("MessageBoxW")
	t, err1 := syscall.UTF16PtrFromString(title)
	m, err2 := syscall.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return
	}
	_, _, _ = msgBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}

// openBrowserWindow is the fallback UI window launcher: a Chrome/Edge app
// window (no tabs / address bar). If neither browser is found, the default
// browser is used. The UI token is passed in the URL fragment so it never
// reaches the HTTP server or appears in any HTML response; the page stores it
// in sessionStorage and strips the fragment from the address immediately.
func openBrowserWindow(baseURL, token string) {
	url := baseURL
	if token != "" {
		url += "#t=" + token
	}
	if runtime.GOOS != "windows" {
		_ = exec.Command("xdg-open", url).Start()
		return
	}
	profileDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Mist", "ui-profile")
	_ = os.MkdirAll(profileDir, 0o700)
	candidates := []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	for _, exe := range candidates {
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		cmd := exec.Command(exe,
			"--app="+url,
			"--window-size=1240,820",
			"--user-data-dir="+profileDir,
			"--no-first-run",
			"--no-default-browser-check",
		)
		if err := cmd.Start(); err == nil {
			setFallbackBrowserProcess(cmd.Process)
			return
		}
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
