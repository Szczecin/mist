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
	mToggle   *systray.MenuItem
	mSysProxy *systray.MenuItem
	mExit     *systray.MenuItem

	stopCh    chan struct{}
	closeOnce sync.Once
	goneOnce  sync.Once

	lastStatus     string
	lastToggle     string
	lastSysChecked bool
	lastSysEnabled bool
}

func newTrayController(app *App, uiURL string, quit func()) *trayController {
	return &trayController{app: app, uiURL: uiURL, quit: quit, stopCh: make(chan struct{}), lastSysEnabled: true}
}

func (t *trayController) onReady() {
	systray.SetIcon(makeTrayICO())
	systray.SetTooltip("Mist")
	t.mStatus = systray.AddMenuItem("Stopped", "Mist status")
	t.mStatus.Disable()
	systray.AddSeparator()
	t.mOpen = systray.AddMenuItem("Open Mist", "Open the Mist window")
	t.mToggle = systray.AddMenuItem("Start proxy", "Start or stop the local proxy")
	t.mSysProxy = systray.AddMenuItemCheckbox("System proxy", "Use Mist as the Windows system proxy", false)
	t.mSysProxy.Disable()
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

func (t *trayController) toggleProxy() {
	if t.app.core.Running() {
		t.app.stopCore()
		log.Printf("tray: proxy stopped")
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

func (t *trayController) toggleSysProxy() {
	t.app.mu.Lock()
	target := !t.app.cfg.SystemProxy
	running := t.app.core.Running()
	t.app.mu.Unlock()
	if !running {
		return
	}
	if err := t.app.setSystemProxy(target); err != nil {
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
		case <-t.mToggle.ClickedCh:
			t.toggleProxy()
		case <-t.mSysProxy.ClickedCh:
			t.toggleSysProxy()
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
		toggle := "Start proxy"
		if st.Running {
			toggle = "Stop proxy"
		}
		if toggle != t.lastToggle {
			t.lastToggle = toggle
			t.mToggle.SetTitle(toggle)
		}
		if st.Running != t.lastSysEnabled {
			t.lastSysEnabled = st.Running
			if st.Running {
				t.mSysProxy.Enable()
			} else {
				t.mSysProxy.Disable()
			}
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
