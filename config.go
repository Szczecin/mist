package main

import (
	"encoding/json"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultUIPort          = 17890
	defaultMixedPort       = 17891
	defaultTestURL         = "http://www.gstatic.com/generate_204"
	defaultTestTimeout     = 5
	defaultTestConcurrency = 8
	defaultTheme           = "light"
	defaultGlassLevel      = 55 // 0..100, linear glass intensity (higher = more opaque/crisp)
	defaultClashAPIPort    = 19097
)

// StoredConfig is the small persistent configuration of the client.
type StoredConfig struct {
	SubscriptionURL string `json:"subscription_url"`
	UserAgent       string `json:"user_agent"`
	Selected        string `json:"selected"`
	MixedPort       int    `json:"mixed_port"`
	UIPort          int    `json:"ui_port"`
	TestURL         string `json:"test_url"`
	TestTimeout     int    `json:"test_timeout"`
	TestConcurrency int    `json:"test_concurrency"`
	Theme           string `json:"theme"`
	GlassLevel      *int   `json:"glass_level,omitempty"`
	SystemProxy     bool   `json:"system_proxy"`

	// Everything below is opt-in and off by default so the client stays quiet
	// unless a feature is explicitly enabled.
	Mode            string            `json:"mode"` // global | rule
	GroupSelections map[string]string `json:"group_selections,omitempty"`
	Script          string            `json:"script,omitempty"`
	Tun             bool              `json:"tun"`
	ClashAPI        bool              `json:"clash_api"`
	ClashAPIPort    int               `json:"clash_api_port"`
	ClashAPISecret  string            `json:"clash_api_secret,omitempty"`
	AutoUpdateMin   int               `json:"auto_update_min"`
	ExtraRules      string            `json:"extra_rules,omitempty"`
	WebDAVURL       string            `json:"webdav_url,omitempty"`
	WebDAVUser      string            `json:"webdav_user,omitempty"`
	WebDAVPass      string            `json:"webdav_pass,omitempty"`

	AllowLAN    bool   `json:"allow_lan"`
	LANUser     string `json:"lan_user,omitempty"`
	LANPass     string `json:"lan_password,omitempty"`
	AutoStart   bool   `json:"auto_start"`
	AutoConnect bool   `json:"auto_connect"`

	// Stealth defaults for all nodes that do not override them.
	StealthFingerprint    string `json:"stealth_fingerprint"`
	StealthFragment       bool   `json:"stealth_fragment"`
	StealthRecordFragment bool   `json:"stealth_record_fragment"`
	StealthALPN           string `json:"stealth_alpn,omitempty"`

	Language   string `json:"language"`
	URLHandler bool   `json:"url_handler"`
	TunName    string `json:"tun_name,omitempty"`

	// TUN options mirror the knobs Clash Verge exposes for mihomo. Pointer
	// fields distinguish "not set" (use defaults) from an explicit false/empty.
	TunIPv6         *bool     `json:"tun_ipv6,omitempty"`
	TunAutoRoute    *bool     `json:"tun_auto_route,omitempty"`
	TunStrictRoute  bool      `json:"tun_strict_route,omitempty"`
	TunStack        string    `json:"tun_stack,omitempty"`
	TunMTU          int       `json:"tun_mtu,omitempty"`
	TunRouteExclude *[]string `json:"tun_route_exclude,omitempty"`

	Profiles      []ProfileMeta `json:"profiles,omitempty"`
	ActiveProfile string        `json:"active_profile,omitempty"`
}

// ProfileMeta is the index entry of one subscription / local profile. The
// profile content itself lives in profiles/<ID>.json.
type ProfileMeta struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Kind            string            `json:"kind"` // remote | local
	URL             string            `json:"url,omitempty"`
	UserAgent       string            `json:"user_agent,omitempty"`
	UpdatedAt       int64             `json:"updated_at,omitempty"`
	Selected        string            `json:"selected,omitempty"`
	GroupSelections map[string]string `json:"group_selections,omitempty"`
	ExtraRules      string            `json:"extra_rules,omitempty"`
	Script          string            `json:"script,omitempty"`
}

// pickLocalPort returns a currently free TCP port on 127.0.0.1 from the
// 20000-45000 range, falling back to the OS ephemeral allocator.
func pickLocalPort() int {
	for i := 0; i < 24; i++ {
		p := 20000 + mrand.IntN(25000)
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			_ = ln.Close()
			return p
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0
	}
	defer ln.Close()
	if ta, ok := ln.Addr().(*net.TCPAddr); ok {
		return ta.Port
	}
	return 0
}

func distinctPort(other ...int) int {
	for i := 0; i < 32; i++ {
		p := pickLocalPort()
		if p == 0 {
			break
		}
		clash := false
		for _, o := range other {
			if o != 0 && p == o {
				clash = true
				break
			}
		}
		if !clash {
			return p
		}
	}
	return 0
}

func validTunName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == ' ' || c == '-' || c == '_' || c == '.' {
			continue
		}
		return false
	}
	return true
}

// pickTunName chooses a plausible, currently unused Windows adapter name so
// the TUN interface does not present a fixed client signature.
func pickTunName() string {
	existing := map[string]bool{}
	if ifs, err := net.Interfaces(); err == nil {
		for _, ifc := range ifs {
			existing[strings.ToLower(ifc.Name)] = true
		}
	}
	candidates := []string{
		"Ethernet 2", "Ethernet 3", "Ethernet 4", "Ethernet 5", "Ethernet 6", "Ethernet 7",
		"WLAN 2", "WLAN 3", "Local Area Connection 2", "Local Area Connection 3",
		"Corporate Network", "Office LAN",
	}
	start := mrand.IntN(len(candidates))
	for i := 0; i < len(candidates); i++ {
		c := candidates[(start+i)%len(candidates)]
		if !existing[strings.ToLower(c)] {
			return c
		}
	}
	for i := 0; i < 20; i++ {
		c := fmt.Sprintf("Ethernet %d", 8+mrand.IntN(40))
		if !existing[strings.ToLower(c)] {
			return c
		}
	}
	return "Ethernet 2"
}

func tunInterfaceName(cfg StoredConfig) string {
	if n := strings.TrimSpace(cfg.TunName); validTunName(n) {
		return n
	}
	return "Mist"
}

const (
	defaultTunStack   = "system"
	defaultTunMTU     = 1500
	tunIPv6Address    = "fd7a:9c2b:4e11::1/126"
	tunIPv6DNSAddress = "fd7a:9c2b:4e11::2"
)

// defaultTunRouteExclude keeps private, link-local, CGNAT and multicast
// destinations out of the tunnel so LAN access keeps working in Global mode.
var defaultTunRouteExclude = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16",
	"100.64.0.0/10", "224.0.0.0/4", "255.255.255.255/32",
	"fc00::/7", "fe80::/10", "ff00::/8",
}

func boolPtr(b bool) *bool { return &b }

func defaultTunRouteExcludeCopy() []string {
	return append([]string{}, defaultTunRouteExclude...)
}

func tunIPv6Enabled(cfg StoredConfig) bool {
	return cfg.TunIPv6 == nil || *cfg.TunIPv6
}

func tunAutoRouteEnabled(cfg StoredConfig) bool {
	return cfg.TunAutoRoute == nil || *cfg.TunAutoRoute
}

func tunRouteExcludeList(cfg StoredConfig) []string {
	if cfg.TunRouteExclude == nil {
		return defaultTunRouteExcludeCopy()
	}
	return append([]string{}, (*cfg.TunRouteExclude)...)
}

func validTunStack(s string) bool {
	return s == "system" || s == "gvisor" || s == "mixed"
}

// validateCIDRList rejects malformed route exclusions before they reach
// sing-box, where a bad prefix would only fail at core start.
func validateCIDRList(list []string) error {
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, err := netip.ParsePrefix(s); err != nil {
			return fmt.Errorf("invalid route exclusion %q: expected CIDR like 192.168.0.0/16", raw)
		}
	}
	return nil
}

func defaultConfig() StoredConfig {
	uiPort := distinctPort()
	mixedPort := distinctPort(uiPort)
	clashPort := distinctPort(uiPort, mixedPort)
	if uiPort == 0 {
		uiPort = defaultUIPort
	}
	if mixedPort == 0 || mixedPort == uiPort {
		mixedPort = defaultMixedPort
	}
	if clashPort == 0 || clashPort == uiPort || clashPort == mixedPort {
		clashPort = defaultClashAPIPort
	}
	return StoredConfig{
		MixedPort:          mixedPort,
		UIPort:             uiPort,
		TestURL:            defaultTestURL,
		TestTimeout:        defaultTestTimeout,
		TestConcurrency:    defaultTestConcurrency,
		Theme:              defaultTheme,
		GlassLevel:         intPtr(defaultGlassLevel),
		Mode:               "global",
		ClashAPIPort:       clashPort,
		StealthFingerprint: stealthFingerprint,
		Language:           "zh",
		TunName:            pickTunName(),
		TunIPv6:            boolPtr(true),
		TunAutoRoute:       boolPtr(true),
		TunStack:           defaultTunStack,
		TunMTU:             defaultTunMTU,
		TunRouteExclude:    ptrStringSlice(defaultTunRouteExcludeCopy()),
	}
}

func ptrStringSlice(s []string) *[]string { return &s }

func intPtr(v int) *int { return &v }

func clampGlassLevel(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func glassLevelValue(cfg StoredConfig) int {
	if cfg.GlassLevel == nil {
		return defaultGlassLevel
	}
	return clampGlassLevel(*cfg.GlassLevel)
}

func validStealthFingerprint(fp string) bool {
	switch fp {
	case stealthFingerprint, "chrome", "firefox", "safari", "ios", "edge", "android", "random", "randomized",
		"chrome120", "firefox120", "safari16", "360", "qq":
		return true
	}
	return false
}

func normalizeConfig(cfg *StoredConfig) {
	if cfg.MixedPort == 0 {
		cfg.MixedPort = distinctPort()
		if cfg.MixedPort == 0 {
			cfg.MixedPort = defaultMixedPort
		}
	}
	if cfg.UIPort == 0 {
		cfg.UIPort = distinctPort(cfg.MixedPort)
		if cfg.UIPort == 0 || cfg.UIPort == cfg.MixedPort {
			cfg.UIPort = defaultUIPort
		}
	}
	if strings.TrimSpace(cfg.TunName) == "" || !validTunName(cfg.TunName) {
		cfg.TunName = pickTunName()
	}
	if !validTunStack(cfg.TunStack) {
		cfg.TunStack = defaultTunStack
	}
	if cfg.TunMTU < 1280 || cfg.TunMTU > 65535 {
		cfg.TunMTU = defaultTunMTU
	}
	if cfg.TunRouteExclude == nil {
		cfg.TunRouteExclude = ptrStringSlice(defaultTunRouteExcludeCopy())
	} else {
		var cleaned []string
		for _, raw := range *cfg.TunRouteExclude {
			if s := strings.TrimSpace(raw); s != "" && validateCIDRList([]string{s}) == nil {
				cleaned = append(cleaned, s)
			}
		}
		cfg.TunRouteExclude = ptrStringSlice(cleaned)
	}
	if cfg.TestURL == "" {
		cfg.TestURL = defaultTestURL
	}
	if cfg.TestTimeout <= 0 {
		cfg.TestTimeout = defaultTestTimeout
	}
	if cfg.TestConcurrency <= 0 {
		cfg.TestConcurrency = defaultTestConcurrency
	}
	if cfg.Theme != "light" && cfg.Theme != "dark" && cfg.Theme != "system" {
		cfg.Theme = defaultTheme
	}
	if cfg.GlassLevel == nil {
		cfg.GlassLevel = intPtr(defaultGlassLevel)
	} else {
		cfg.GlassLevel = intPtr(clampGlassLevel(*cfg.GlassLevel))
	}
	if cfg.Mode != "rule" && cfg.Mode != "direct" {
		cfg.Mode = "global"
	}
	if cfg.ClashAPIPort < 1024 || cfg.ClashAPIPort > 65535 || cfg.ClashAPIPort == cfg.UIPort || cfg.ClashAPIPort == cfg.MixedPort {
		cfg.ClashAPIPort = distinctPort(cfg.UIPort, cfg.MixedPort)
		if cfg.ClashAPIPort == 0 {
			cfg.ClashAPIPort = defaultClashAPIPort
		}
	}
	if cfg.AutoUpdateMin < 0 || cfg.AutoUpdateMin > 7*24*60 {
		cfg.AutoUpdateMin = 0
	}
	if cfg.GroupSelections == nil {
		cfg.GroupSelections = map[string]string{}
	}
	if !validStealthFingerprint(cfg.StealthFingerprint) {
		cfg.StealthFingerprint = stealthFingerprint
	}
	if cfg.Language != "en" && cfg.Language != "zh" {
		cfg.Language = "zh"
	}
}

var dataDirOverride string

func dataDir() (string, error) {
	if dataDirOverride != "" {
		if err := os.MkdirAll(dataDirOverride, 0o700); err != nil {
			return "", err
		}
		return dataDirOverride, nil
	}
	if custom := os.Getenv("MIST_HOME"); custom != "" {
		if err := os.MkdirAll(custom, 0o700); err != nil {
			return "", err
		}
		return custom, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "Mist")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func configPath() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func nodesCachePath() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "nodes.json"), nil
}

func loadConfig() StoredConfig {
	cfg := defaultConfig()
	path, err := configPath()
	if err != nil {
		return cfg
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	raw, err = openSealed(raw)
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return defaultConfig()
	}
	normalizeConfig(&cfg)
	return cfg
}

func saveConfig(cfg StoredConfig) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	sealed, err := sealBytes(raw)
	if err != nil {
		return err
	}
	return atomicWrite(path, sealed)
}

func loadCachedNodes() ([]Node, error) {
	path, err := nodesCachePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var nodes []Node
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return nil, err
	}
	return nodes, nil
}

func saveCachedNodes(nodes []Node) error {
	path, err := nodesCachePath()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(nodes, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, raw)
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
