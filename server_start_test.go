package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newStartTestApp(t *testing.T) *App {
	t.Helper()
	tmp := t.TempDir()
	oldDir := dataDirOverride
	dataDirOverride = tmp
	t.Cleanup(func() { dataDirOverride = oldDir })

	uiPort := testFreePort(t)
	mixedPort := testFreePort(t, uiPort)
	clashPort := testFreePort(t, uiPort, mixedPort)
	cfg := defaultConfig()
	cfg.UIPort = uiPort
	cfg.MixedPort = mixedPort
	cfg.ClashAPIPort = clashPort
	cfg.ClashAPI = false
	cfg.AutoUpdateMin = 0
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	app.profile.Nodes = []Node{{Name: "test-node", Type: "trojan", Server: "127.0.0.1", Port: 1, Password: "x"}}
	app.cfg.Selected = "test-node"
	t.Cleanup(func() { app.stopCore() })
	return app
}

func TestHandleStartEnablesSystemProxyAndStopRestores(t *testing.T) {
	app := newStartTestApp(t)

	enableCalls, disableCalls := 0, 0
	oldEnable, oldDisable := systemProxyEnable, systemProxyDisable
	systemProxyEnable = func(port int) error {
		enableCalls++
		if port != app.cfg.MixedPort {
			t.Errorf("enabled system proxy on port %d, want %d", port, app.cfg.MixedPort)
		}
		return nil
	}
	systemProxyDisable = func() error { disableCalls++; return nil }
	t.Cleanup(func() { systemProxyEnable, systemProxyDisable = oldEnable, oldDisable })

	rr := httptest.NewRecorder()
	app.handleStart(rr, httptest.NewRequest(http.MethodPost, "/api/start", strings.NewReader("{}")))
	if rr.Code != http.StatusOK {
		t.Fatalf("start status = %d, body %.200s", rr.Code, rr.Body.String())
	}
	var st stateResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Running || !st.SystemProxy || enableCalls != 1 || disableCalls != 0 {
		t.Fatalf("after start: running=%v system_proxy=%v enable=%d disable=%d", st.Running, st.SystemProxy, enableCalls, disableCalls)
	}

	rr = httptest.NewRecorder()
	app.handleStop(rr, httptest.NewRequest(http.MethodPost, "/api/stop", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("stop status = %d", rr.Code)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Running || st.SystemProxy || disableCalls != 1 {
		t.Fatalf("after stop: running=%v system_proxy=%v disable=%d", st.Running, st.SystemProxy, disableCalls)
	}
}

func TestHandleStartSurvivesSystemProxyError(t *testing.T) {
	app := newStartTestApp(t)

	oldEnable, oldDisable := systemProxyEnable, systemProxyDisable
	systemProxyEnable = func(port int) error { return errors.New("registry denied") }
	systemProxyDisable = func() error { return nil }
	t.Cleanup(func() { systemProxyEnable, systemProxyDisable = oldEnable, oldDisable })

	rr := httptest.NewRecorder()
	app.handleStart(rr, httptest.NewRequest(http.MethodPost, "/api/start", strings.NewReader("{}")))
	if rr.Code != http.StatusOK {
		t.Fatalf("start should still succeed when system proxy fails: %d %.200s", rr.Code, rr.Body.String())
	}
	var st stateResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Running || st.SystemProxy {
		t.Fatalf("after failed system proxy: running=%v system_proxy=%v", st.Running, st.SystemProxy)
	}
}
