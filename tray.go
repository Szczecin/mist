package main

import (
	"fmt"
	"log"
	"sync"
	"time"

	"fyne.io/systray"
)

// trayController owns the notification-area icon and its menu. Closing the UI
// window leaves Mist running here; Exit stops the proxy and restores the
// system proxy before quitting.
type trayController struct {
	app   *App
	uiURL string
	quit  func()

	mStatus   *systray.MenuItem
	mOpen     *systray.MenuItem
	mSysProxy *systray.MenuItem
	mExit     *systray.MenuItem

	stopCh    chan struct{}
	closeOnce sync.Once
	goneOnce  sync.Once

	lastStatus     string
	lastSysChecked bool
}

func newTrayController(app *App, uiURL string, quit func()) *trayController {
	return &trayController{app: app, uiURL: uiURL, quit: quit, stopCh: make(chan struct{})}
}

func (t *trayController) onReady() {
	systray.SetIcon(makeTrayICO())
	systray.SetTooltip("Mist")
	t.mStatus = systray.AddMenuItem("Stopped", "Mist status")
	t.mStatus.Disable()
	systray.AddSeparator()
	t.mOpen = systray.AddMenuItem("Open Mist", "Open the Mist window")
	t.mSysProxy = systray.AddMenuItemCheckbox("System proxy", "Start or stop Mist and toggle the Windows system proxy", false)
	systray.AddSeparator()
	t.mExit = systray.AddMenuItem("Exit Mist", "Stop the proxy, restore the system proxy and exit")
	systray.SetOnTapped(func() { t.openUI() })

	go t.syncLoop()
	go t.clickLoop()
}

func (t *trayController) onExit() {
	t.closeOnce.Do(func() { close(t.stopCh) })
	t.goneOnce.Do(func() {
		// Last line of defence if the process is leaving through a path other
		// than the tray Exit item: close the UI window and stop the tunnel.
		closeMistWindow()
		t.app.stopCore()
	})
}

func (t *trayController) openUI() {
	log.Printf("tray: open UI")
	openMistWindow(t.uiURL, t.app.token)
}

// toggleMaster is the tray's single on/off control: it starts the core with
// the system proxy, stops both, or retries the system proxy if the core is up.
func (t *trayController) toggleMaster() {
	running := t.app.core.Running()
	t.app.mu.Lock()
	sysproxy := t.app.cfg.SystemProxy
	t.app.mu.Unlock()
	if running && sysproxy {
		t.app.stopCore()
		log.Printf("tray: stopped and restored system proxy")
		return
	}
	if running {
		if err := t.app.setSystemProxy(true); err != nil {
			log.Printf("tray: system proxy error: %v", err)
		}
		return
	}
	if err := t.app.startCore(); err != nil {
		log.Printf("tray: start failed: %v", err)
		return
	}
	if err := t.app.ensureSystemProxy(); err != nil {
		log.Printf("tray: system proxy error: %v", err)
	}
}

func (t *trayController) clickLoop() {
	for {
		select {
		case <-t.stopCh:
			return
		case <-t.mOpen.ClickedCh:
			t.openUI()
		case <-t.mSysProxy.ClickedCh:
			t.toggleMaster()
		case <-t.mExit.ClickedCh:
			log.Printf("tray: exit requested")
			if t.quit != nil {
				t.quit()
			}
			return
		}
	}
}

func (t *trayController) syncLoop() {
	ticker := time.NewTicker(600 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-t.stopCh:
			return
		case <-ticker.C:
		}
		st := t.app.state()
		status := "Stopped"
		if st.Running {
			status = fmt.Sprintf("Connected on 127.0.0.1:%d", st.MixedPort)
		} else if st.LastError != "" {
			e := st.LastError
			if len(e) > 42 {
				e = e[:42] + "…"
			}
			status = "Start failed: " + e
		}
		if status != t.lastStatus {
			t.lastStatus = status
			t.mStatus.SetTitle(status)
			systray.SetTooltip("Mist — " + status)
		}
		if st.SystemProxy != t.lastSysChecked {
			t.lastSysChecked = st.SystemProxy
			if st.SystemProxy {
				t.mSysProxy.Check()
			} else {
				t.mSysProxy.Uncheck()
			}
		}
	}
}
