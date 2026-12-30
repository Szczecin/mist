package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestDefaultConfigAndNormalize(t *testing.T) {
	cfg := defaultConfig()
	if cfg.UIPort == cfg.MixedPort || cfg.UIPort == cfg.ClashAPIPort || cfg.MixedPort == cfg.ClashAPIPort {
		t.Fatalf("default ports collide: ui=%d mixed=%d clash=%d", cfg.UIPort, cfg.MixedPort, cfg.ClashAPIPort)
	}
	if cfg.UIPort == defaultUIPort || cfg.MixedPort == defaultMixedPort {
		t.Fatalf("default ports were not randomized: ui=%d mixed=%d", cfg.UIPort, cfg.MixedPort)
	}
	if !validTunName(cfg.TunName) || cfg.TunName == "Mist" {
		t.Fatalf("unexpected default TUN name: %q", cfg.TunName)
	}
	if !tunIPv6Enabled(cfg) || !tunAutoRouteEnabled(cfg) || cfg.TunStack != defaultTunStack || cfg.TunMTU != defaultTunMTU {
		t.Fatalf("unexpected TUN defaults: %+v", cfg)
	}
	if got := tunRouteExcludeList(cfg); len(got) != len(defaultTunRouteExclude) {
		t.Fatalf("unexpected default route exclusions: %v", got)
	}
	if cfg.GlassLevel == nil || *cfg.GlassLevel != defaultGlassLevel {
		t.Fatalf("default glass level = %v, want %d", cfg.GlassLevel, defaultGlassLevel)
	}

	// Legacy configs lack the new TUN fields: normalize must fill them.
	var legacy StoredConfig
	normalizeConfig(&legacy)
	if legacy.GlassLevel == nil || *legacy.GlassLevel != defaultGlassLevel {
		t.Fatalf("normalize did not fill default glass level: %v", legacy.GlassLevel)
	}
	legacy.GlassLevel = intPtr(-20)
	normalizeConfig(&legacy)
	if legacy.GlassLevel == nil || *legacy.GlassLevel != 0 {
		t.Fatalf("normalize did not clamp low glass level: %v", legacy.GlassLevel)
	}
	legacy.GlassLevel = intPtr(180)
	normalizeConfig(&legacy)
	if legacy.GlassLevel == nil || *legacy.GlassLevel != 100 {
		t.Fatalf("normalize did not clamp high glass level: %v", legacy.GlassLevel)
	}
	if glassLevelValue(StoredConfig{}) != defaultGlassLevel {
		t.Fatal("glassLevelValue fallback should be default")
	}
	if !tunIPv6Enabled(legacy) || !tunAutoRouteEnabled(legacy) || legacy.TunStack != defaultTunStack || legacy.TunMTU != defaultTunMTU {
		t.Fatalf("normalize did not fill TUN defaults: %+v", legacy)
	}
	if legacy.UIPort == 0 || legacy.MixedPort == 0 || legacy.UIPort == legacy.MixedPort {
		t.Fatalf("normalize did not fill distinct ports: %+v", legacy)
	}
	if len(tunRouteExcludeList(legacy)) != len(defaultTunRouteExclude) {
		t.Fatalf("normalize did not fill route exclusions")
	}
	if legacy.TunName == "" || !validTunName(legacy.TunName) {
		t.Fatalf("normalize did not fill TUN name: %q", legacy.TunName)
	}
}

func TestTunAndResolverConfig(t *testing.T) {
	node := Node{Name: "N", Type: "trojan", Server: "node.example.com", Port: 443, Password: "x"}

	// Non-TUN configs still carry a local resolver for outbound server domains.
	cfg := defaultConfig()
	raw, _, err := buildGlobalConfig(node, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	dns := m["dns"].(map[string]any)
	if dns["final"] != "dns-local" {
		t.Fatalf("non-TUN final dns = %v", dns["final"])
	}
	route := m["route"].(map[string]any)
	ddr, ok := route["default_domain_resolver"].(map[string]any)
	if !ok || ddr["server"] != "dns-local" {
		t.Fatalf("default_domain_resolver missing: %v", route["default_domain_resolver"])
	}

	// TUN config: IPv4 + IPv6 addresses, DoH through the selected node,
	// default route exclusions.
	cfg.Tun = true
	raw, _, err = buildGlobalConfig(node, cfg)
	if err != nil {
		t.Fatal(err)
	}
	m = nil
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var tun map[string]any
	for _, in := range m["inbounds"].([]any) {
		im := in.(map[string]any)
		if im["type"] == "tun" {
			tun = im
		}
	}
	if tun == nil {
		t.Fatalf("missing TUN inbound")
	}
	addrs := tun["address"].([]any)
	if len(addrs) != 2 || addrs[0] != "172.19.0.1/30" || addrs[1] != tunIPv6Address {
		t.Fatalf("unexpected TUN addresses: %v", addrs)
	}
	if _, ok := tun["route_exclude_address"].([]any); !ok {
		t.Fatalf("missing route_exclude_address")
	}
	if tun["auto_route"] != true || tun["strict_route"] != false || tun["stack"] != "system" || tun["mtu"].(float64) != 1500 {
		t.Fatalf("unexpected TUN defaults: %v", tun)
	}
	dns = m["dns"].(map[string]any)
	if dns["final"] != "dns-proxy" {
		t.Fatalf("TUN final dns = %v", dns["final"])
	}
	servers := dns["servers"].([]any)
	var doh map[string]any
	for _, s := range servers {
		sm := s.(map[string]any)
		if sm["tag"] == "dns-proxy" {
			doh = sm
		}
	}
	if doh == nil || doh["type"] != "https" || doh["server"] != "1.1.1.1" || doh["server_port"].(float64) != 443 || doh["path"] != "/dns-query" || doh["detour"] != "proxy" {
		t.Fatalf("unexpected DoH DNS server: %v", doh)
	}

	// IPv6 off + custom options.
	cfg.TunIPv6 = boolPtr(false)
	cfg.TunAutoRoute = boolPtr(false)
	cfg.TunStrictRoute = true
	cfg.TunStack = "gvisor"
	cfg.TunMTU = 1400
	cfg.TunRouteExclude = &[]string{"10.1.0.0/16"}
	raw, _, err = buildGlobalConfig(node, cfg)
	if err != nil {
		t.Fatal(err)
	}
	m = nil
	_ = json.Unmarshal(raw, &m)
	tun = nil
	for _, in := range m["inbounds"].([]any) {
		im := in.(map[string]any)
		if im["type"] == "tun" {
			tun = im
		}
	}
	if len(tun["address"].([]any)) != 1 || len(tun["dns_address"].([]any)) != 1 {
		t.Fatalf("IPv6-off still has IPv6 addresses: %v", tun["address"])
	}
	if tun["auto_route"] != false || tun["strict_route"] != true || tun["stack"] != "gvisor" || tun["mtu"].(float64) != 1400 {
		t.Fatalf("custom TUN options not applied: %v", tun)
	}
	ex := tun["route_exclude_address"].([]any)
	if len(ex) != 1 || ex[0] != "10.1.0.0/16" {
		t.Fatalf("custom route exclusion not applied: %v", ex)
	}
	cfg.TunRouteExclude = &[]string{}
	raw, _, _ = buildGlobalConfig(node, cfg)
	m = nil
	_ = json.Unmarshal(raw, &m)
	for _, in := range m["inbounds"].([]any) {
		im := in.(map[string]any)
		if im["type"] == "tun" {
			if _, exists := im["route_exclude_address"]; exists {
				t.Fatalf("empty exclusion list should omit route_exclude_address")
			}
		}
	}
}

func TestValidationHelpers(t *testing.T) {
	for _, bad := range []string{"10.0.0.0", "not-a-cidr", "999.1.1.0/24"} {
		if validateCIDRList([]string{bad}) == nil {
			t.Fatalf("validateCIDRList accepted %q", bad)
		}
	}
	if validateCIDRList([]string{"10.0.0.0/8", "fd00::/8"}) != nil {
		t.Fatal("validateCIDRList rejected valid CIDRs")
	}
	if validTunStack("bogus") || !validTunStack("mixed") {
		t.Fatal("validTunStack mismatch")
	}
	for _, bad := range []string{"", "bad/name", strings.Repeat("a", 65), "a\nb", "a:b"} {
		if validTunName(bad) {
			t.Fatalf("validTunName(%q) should be false", bad)
		}
	}
	if !validTunName("Ethernet 9") || !validTunName("Office_LAN-2") {
		t.Fatal("validTunName rejected valid names")
	}
	for _, fp := range []string{"chrome159", "chrome120", "firefox120", "safari16", "360", "qq", "randomized"} {
		if !validStealthFingerprint(fp) {
			t.Fatalf("fingerprint %q rejected", fp)
		}
	}
	if validStealthFingerprint("bogus") {
		t.Fatal("bogus fingerprint accepted")
	}
	for _, bad := range []string{"", "../evil", "a/b", "a.b"} {
		if validProfileID(bad) {
			t.Fatalf("validProfileID(%q) should be false", bad)
		}
	}
	if !validProfileID("default") || !validProfileID("034095c867") {
		t.Fatal("validProfileID rejected valid ids")
	}
}

func TestTimeoutSecondsAndProbeInterval(t *testing.T) {
	for i := 0; i < 20; i++ {
		for _, in := range []int{0, 30, 60, 120, 300} {
			sec, err := strconv.Atoi(strings.TrimSuffix(probeIntervalSeconds(in, 300), "s"))
			if err != nil {
				t.Fatalf("bad interval %q", probeIntervalSeconds(in, 300))
			}
			if sec < minGroupProbeInterval || sec > minGroupProbeInterval*6/5+1 {
				t.Fatalf("interval %d out of range for input %d", sec, in)
			}
		}
	}
}

func TestSubscriptionAndHttpSecurity(t *testing.T) {
	if _, err := fetchSubscription(context.Background(), "http://example.com/sub", ""); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("plain http subscription to public host should be rejected, got %v", err)
	}
	if _, err := httpGet(context.Background(), "http://example.com/file", ""); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("plain http fetch to public host should be rejected, got %v", err)
	}
	// Loopback http remains allowed (mock subscription servers, tests).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxies: []\n"))
	}))
	defer srv.Close()
	if _, err := fetchSubscription(context.Background(), srv.URL, ""); err != nil {
		t.Fatalf("loopback http subscription should work: %v", err)
	}
}

func TestLegacyMigrationSealsAndRemovesPlaintext(t *testing.T) {
	dataDirOverride = t.TempDir()
	defer func() { dataDirOverride = "" }()
	nodes := []Node{{Name: "Legacy", Type: "trojan", Server: "legacy.example", Port: 443, Password: "legacy-secret"}}
	raw, _ := json.Marshal(nodes)
	np, _ := nodesCachePath()
	if err := os.WriteFile(np, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := defaultConfig()
	p, err := ensureProfiles(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Nodes) != 1 || p.Nodes[0].Name != "Legacy" {
		t.Fatalf("legacy nodes not migrated: %+v", p.Nodes)
	}
	if _, err := os.Stat(np); !os.IsNotExist(err) {
		t.Fatalf("plaintext nodes.json was not removed after migration")
	}
	dp, _ := profileDataPath(cfg.ActiveProfile)
	stored, err := os.ReadFile(dp)
	if err != nil || !strings.HasPrefix(string(stored), sealPrefix) || strings.Contains(string(stored), "legacy-secret") {
		t.Fatalf("migrated profile not sealed on disk")
	}
	loaded, err := loadProfileData(cfg.ActiveProfile)
	if err != nil || len(loaded.Nodes) != 1 || loaded.Nodes[0].Password != "legacy-secret" {
		t.Fatalf("sealed migrated profile unreadable: %v", err)
	}

	// Older builds could also have a plaintext profile.json cache; it must be
	// migrated and removed as well.
	dataDirOverride = t.TempDir()
	pp, _ := profilePath()
	pj, _ := json.Marshal(Profile{Nodes: []Node{{Name: "ProfileNode", Type: "trojan", Server: "p.example", Port: 443, Password: "profile-secret"}}})
	if err := os.WriteFile(pp, pj, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg2 := defaultConfig()
	p2, err := ensureProfiles(&cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Nodes) != 1 || p2.Nodes[0].Name != "ProfileNode" {
		t.Fatalf("legacy profile.json not migrated: %+v", p2.Nodes)
	}
	if _, err := os.Stat(pp); !os.IsNotExist(err) {
		t.Fatalf("plaintext profile.json was not removed after migration")
	}
}
