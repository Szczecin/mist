package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSealedStorageRoundtrip(t *testing.T) {
	dataDirOverride = t.TempDir()
	defer func() { dataDirOverride = "" }()
	cfg := defaultConfig()
	cfg.WebDAVURL = "https://dav.example/secret-path.json"
	cfg.WebDAVPass = "super-secret-pass"
	cfg.LANPass = "lan-secret"
	cfg.ClashAPI = true
	cfg.ClashAPISecret = "clash-secret"
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	cp, _ := configPath()
	raw, _ := os.ReadFile(cp)
	if !strings.HasPrefix(string(raw), sealPrefix) {
		t.Fatalf("config is not sealed: %.30q", raw)
	}
	for _, secret := range []string{"super-secret-pass", "lan-secret", "clash-secret", "dav.example"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("plaintext secret %q found in config file", secret)
		}
	}
	got := loadConfig()
	if got.WebDAVPass != "super-secret-pass" || got.WebDAVURL != cfg.WebDAVURL || got.ClashAPISecret != "clash-secret" || got.LANPass != "lan-secret" || got.TunName != cfg.TunName {
		t.Fatalf("sealed config roundtrip mismatch: %+v", got)
	}
	// Legacy plaintext configs still load.
	legacy, _ := json.Marshal(defaultConfig())
	if err := os.WriteFile(cp, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	if l := loadConfig(); l.MixedPort == 0 {
		t.Fatalf("legacy plaintext config failed to load")
	}

	prof := &Profile{Nodes: []Node{{Name: "n1", Type: "trojan", Server: "s.example", Port: 443, Password: "node-secret"}}}
	if err := saveProfileData("abc123", prof); err != nil {
		t.Fatal(err)
	}
	pp, _ := profileDataPath("abc123")
	rawp, _ := os.ReadFile(pp)
	if !strings.HasPrefix(string(rawp), sealPrefix) || strings.Contains(string(rawp), "node-secret") {
		t.Fatalf("profile is not sealed: %.30q", rawp)
	}
	loaded, err := loadProfileData("abc123")
	if err != nil || len(loaded.Nodes) != 1 || loaded.Nodes[0].Password != "node-secret" {
		t.Fatalf("sealed profile roundtrip: %v %+v", err, loaded)
	}
	if err := os.WriteFile(pp, []byte(`{"nodes":[{"name":"legacy","type":"trojan","server":"l.example","port":443,"password":"p"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if loaded, err = loadProfileData("abc123"); err != nil || len(loaded.Nodes) != 1 || loaded.Nodes[0].Name != "legacy" {
		t.Fatalf("legacy plaintext profile load: %v", err)
	}
	if _, err := profileDataPath("../escape"); err == nil {
		t.Fatalf("invalid profile id accepted by profileDataPath")
	}
}

func TestWebDAVEncryptionAndHTTPS(t *testing.T) {
	if _, err := webdavDo(context.Background(), "GET", "http://example.com/backup.json", "", "", nil); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected https enforcement, got %v", err)
	}
	dataDirOverride = t.TempDir()
	defer func() { dataDirOverride = "" }()
	var stored []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			stored, _ = io.ReadAll(r.Body)
		case http.MethodGet:
			_, _ = w.Write(stored)
		}
	}))
	defer srv.Close()
	pa := &Profile{Nodes: []Node{{Name: "A", Type: "trojan", Server: "secret-host.example", Port: 443, Password: "pw"}}}
	cfg := defaultConfig()
	cfg.WebDAVURL = srv.URL + "/backup.json"
	cfg.Profiles = []ProfileMeta{{ID: "p1", Name: "One", Kind: "local"}}
	cfg.ActiveProfile = "p1"
	const pass = "correct horse battery"
	if err := webdavBackup(context.Background(), cfg, pa, pass); err != nil {
		t.Fatalf("backup: %v", err)
	}
	if !strings.HasPrefix(string(stored), webdavEncPrefix) || strings.Contains(string(stored), "secret-host.example") {
		t.Fatalf("backup is not encrypted")
	}
	if _, _, _, err := webdavRestore(context.Background(), cfg, ""); err == nil {
		t.Fatalf("missing passphrase should fail")
	}
	if _, _, _, err := webdavRestore(context.Background(), cfg, "wrong"); err == nil {
		t.Fatalf("wrong passphrase should fail")
	}
	_, active, all, err := webdavRestore(context.Background(), cfg, pass)
	if err != nil || active == nil || len(active.Nodes) != 1 || active.Nodes[0].Server != "secret-host.example" || len(all) != 1 {
		t.Fatalf("restore failed: %v", err)
	}
	// Legacy unencrypted backups still restore with an empty passphrase.
	if err := webdavBackup(context.Background(), cfg, pa, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := webdavRestore(context.Background(), cfg, ""); err != nil {
		t.Fatalf("legacy plain backup restore failed: %v", err)
	}
}

func TestScriptSandbox(t *testing.T) {
	p := &Profile{
		Nodes: []Node{{Name: "A", Type: "vless", Server: "a.example", Port: 443, UUID: "11111111-1111-1111-1111-111111111111"}},
		Rules: []ClashRule{{Type: "DOMAIN-SUFFIX", Payload: "example.com", Target: "DIRECT"}},
	}
	out, err := applyProfileScript(p, `function main(c) { c.nodes[0].fingerprint = 'chrome159'; c.rules.unshift({type:'DOMAIN', payload:'x.local', target:'DIRECT'}); return c; }`)
	if err != nil || out.Nodes[0].Fingerprint != "chrome159" || len(out.Rules) != 2 {
		t.Fatalf("valid script failed: %v %+v", err, out)
	}
	if p.Nodes[0].Fingerprint != "" || len(p.Rules) != 1 {
		t.Fatalf("script mutated the stored profile")
	}
	for _, bad := range []struct {
		script string
		substr string
	}{
		{`const x = 1;`, "must define"},
		{`function main(c) {`, ""},
		{`function main(c) { return null; }`, "must return"},
		{`function main(c) { return { nodes: [] }; }`, "no nodes"},
		{`function main(c) { while (true) {} }`, "timed out"},
	} {
		_, err := applyProfileScript(p, bad.script)
		if err == nil || (bad.substr != "" && !strings.Contains(err.Error(), bad.substr)) {
			t.Fatalf("script %q: expected error containing %q, got %v", bad.script, bad.substr, err)
		}
	}
	if got, err := applyProfileScript(p, "  "); err != nil || got != p {
		t.Fatalf("blank script should be a no-op")
	}
}

func TestAuditOfflineAndTLS(t *testing.T) {
	p := &Profile{Nodes: []Node{
		{Name: "n1", Type: "vless", Server: "203.0.113.5", Port: 1443, SNI: "www.apple.com", Fingerprint: "firefox"},
		{Name: "n2", Type: "vless", Server: "203.0.113.5", Port: 1443, SNI: "www.apple.com"},
		{Name: "n3", Type: "vless", Server: "203.0.113.5", Port: 1443, SNI: ""},
		{Name: "n4", Type: "trojan", Server: "node.example.com", Port: 443, SNI: "cdn.example.net", SkipCertVerify: true},
		{Name: "n5", Type: "trojan", Server: "node2.example.com", Port: 8443, SNI: "cdn.example.net"},
		{Name: "n6", Type: "trojan", Server: "node3.example.com", Port: 443, SNI: "cdn.example.net"},
	}}
	rep := auditProfile(p, nil)
	codes := map[string]auditFinding{}
	for _, f := range rep.Findings {
		codes[f.Code] = f
	}
	for _, want := range []string{"shared_endpoint", "nonstandard_port", "ip_literal", "missing_sni", "skip_verify", "shared_sni", "weak_fingerprint"} {
		if _, ok := codes[want]; !ok {
			t.Fatalf("missing finding %q; got %v", want, codes)
		}
	}
	if codes["shared_endpoint"].Severity != "medium" {
		t.Fatalf("shared_endpoint severity = %s", codes["shared_endpoint"].Severity)
	}
	if rep.NodeCount != 6 || rep.SNICount != 2 || rep.EndpointCount != 4 {
		t.Fatalf("unexpected summary: %+v", rep)
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	host, portStr, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)
	node := Node{Name: "local", Type: "trojan", Server: host, Port: port, SNI: "mismatch.example"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	checks := auditCheckNodes(ctx, []Node{node, node})
	if len(checks) != 2 || !checks[0].OK {
		t.Fatalf("local TLS check failed: %+v", checks)
	}
	if !checks[0].SelfSigned || checks[0].HostnameOK || checks[0].TLSVersion == "" || checks[0].ALPN == "" {
		t.Fatalf("unexpected TLS check result: %+v", checks[0])
	}
	rep2 := auditProfile(p, checks)
	foundSelf := false
	for _, f := range rep2.Findings {
		if f.Code == "self_signed" && f.Severity == "high" {
			foundSelf = true
		}
	}
	if !foundSelf || rep2.TLSChecks[1].Name != "local" {
		t.Fatalf("TLS findings not derived: %+v", rep2.Findings)
	}
}

func testFreePort(t *testing.T, exclude ...int) int {
	t.Helper()
	for attempt := 0; attempt < 20; attempt++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		ok := true
		for _, e := range exclude {
			if p == e {
				ok = false
			}
		}
		if ok {
			return p
		}
	}
	t.Fatal("could not allocate free port")
	return 0
}

func TestHeadlessServiceHardening(t *testing.T) {
	tmpDir, _ := os.MkdirTemp("", "mist-svc-test-")
	defer func() { dataDirOverride = ""; _ = os.RemoveAll(tmpDir) }()
	dataDirOverride = tmpDir
	uiPort := testFreePort(t)
	mixedPort := testFreePort(t, uiPort)
	nodes := []Node{{Name: "SvcNode", Type: "trojan", Server: "127.0.0.1", Port: 1, Password: "x"}}
	nb, _ := json.Marshal(nodes)
	if err := os.WriteFile(tmpDir+"/nodes.json", nb, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := defaultConfig()
	cfg.UIPort = uiPort
	cfg.MixedPort = mixedPort
	cfg.AutoConnect = false
	cfg.ClashAPI = false
	// Would break core start if it were executed in service mode.
	cfg.Script = `function main(c) { c.nodes = []; return c; }`
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	stopCh := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- runHeadlessService(stopCh) }()
	base := "http://127.0.0.1:" + strconv.Itoa(uiPort)
	var htmlText string
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(base + "/")
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				htmlText = string(b)
				for h, want := range map[string]string{
					"Content-Security-Policy":      "",
					"X-Content-Type-Options":       "nosniff",
					"X-Frame-Options":              "DENY",
					"Referrer-Policy":              "no-referrer",
					"Cross-Origin-Opener-Policy":   "same-origin",
					"Cross-Origin-Resource-Policy": "same-origin",
				} {
					got := resp.Header.Get(h)
					if got == "" || (want != "" && got != want) {
						close(stopCh)
						t.Fatalf("header %s = %q", h, got)
					}
				}
				if resp.Header.Get("Permissions-Policy") == "" {
					close(stopCh)
					t.Fatalf("missing Permissions-Policy")
				}
			}
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if htmlText == "" {
		close(stopCh)
		t.Fatalf("service UI did not start")
	}
	tok, err := readUITokenFile()
	if err != nil || len(tok) < 32 {
		close(stopCh)
		t.Fatalf("ui token file: %v", err)
	}
	if strings.Contains(htmlText, tok) || strings.Contains(htmlText, `name="mist-token"`) {
		close(stopCh)
		t.Fatalf("token leaked into HTML response")
	}
	// Non-loopback Host and cross-site Origin are rejected.
	req, _ := http.NewRequest("GET", base+"/", nil)
	req.Host = "evil.example"
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 403 {
		close(stopCh)
		t.Fatalf("bad Host should be 403, got %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	stateNoTok, _ := http.Get(base + "/api/state")
	if stateNoTok.StatusCode != 403 {
		close(stopCh)
		t.Fatalf("state without token = %d", stateNoTok.StatusCode)
	}
	stateNoTok.Body.Close()
	originReq, _ := http.NewRequest("GET", base+"/api/state", nil)
	originReq.Header.Set("X-Mist-Token", tok)
	originReq.Header.Set("Origin", "http://evil.example")
	if resp, err := http.DefaultClient.Do(originReq); err != nil || resp.StatusCode != 403 {
		close(stopCh)
		t.Fatalf("bad Origin should be 403, got %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	apiReq := func(method, path, body, origin string) (int, []byte) {
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("X-Mist-Token", tok)
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			close(stopCh)
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, b
	}
	code, sb := apiReq("GET", "/api/state", "", base)
	if code != 200 || !strings.Contains(string(sb), `"service_mode":true`) {
		close(stopCh)
		t.Fatalf("state with token: %d %.200s", code, sb)
	}
	var st map[string]any
	_ = json.Unmarshal(sb, &st)
	// Wrong token rejected.
	badReq, _ := http.NewRequest("GET", base+"/api/state", nil)
	badReq.Header.Set("X-Mist-Token", strings.Repeat("0", len(tok)))
	if resp, err := http.DefaultClient.Do(badReq); err != nil || resp.StatusCode != 403 {
		close(stopCh)
		t.Fatalf("wrong token should be 403, got %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	// Saving settings in service mode must ignore script changes.
	b2, _ := json.Marshal(map[string]any{
		"mixed_port": mixedPort, "test_url": st["test_url"], "test_timeout": st["test_timeout"], "test_concurrency": st["test_concurrency"],
		"theme": "light", "tun": false, "clash_api": false, "clash_api_port": st["clash_api_port"], "auto_update_min": 0,
		"extra_rules": "", "script": "function main(c){ /*new-script-marker*/ return c; }", "webdav_url": "", "webdav_user": "", "webdav_pass": "",
		"allow_lan": false, "lan_user": "", "lan_pass": "", "auto_start": false, "auto_connect": false,
		"stealth_fingerprint": "chrome159", "stealth_fragment": false, "stealth_record_fragment": false, "stealth_alpn": "",
		"language": "zh", "url_handler": false,
	})
	code, sb = apiReq("POST", "/api/settings", string(b2), base)
	if code != 200 || strings.Contains(string(sb), "new-script-marker") {
		close(stopCh)
		t.Fatalf("settings in service mode: %d %.200s", code, sb)
	}
	code, sb = apiReq("POST", "/api/start", "{}", base)
	if code != 200 || !strings.Contains(string(sb), `"running":true`) {
		close(stopCh)
		t.Fatalf("service mode should ignore stored script on start: %d %.300s", code, sb)
	}
	code, sb = apiReq("GET", "/api/audit", "", base)
	if code != 200 || !strings.Contains(string(sb), `"node_count":1`) {
		close(stopCh)
		t.Fatalf("audit endpoint: %d %.200s", code, sb)
	}
	apiReq("POST", "/api/stop", "{}", base)
	close(stopCh)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("headless service returned: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("headless service did not stop")
	}
	if _, err := os.Stat(tmpDir + "/ui.token"); !os.IsNotExist(err) {
		t.Fatalf("ui.token should be removed on stop, stat err=%v", err)
	}
}


