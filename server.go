package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

//go:embed web/index.html
var webFS embed.FS

// App is the shared state behind the local UI and the core.
type App struct {
	mu             sync.Mutex
	cfg            StoredConfig
	profile        *Profile
	updated        time.Time
	core           Core
	tester         *Tester
	traffic        *TrafficMonitor
	token          string
	quit           func()
	autoCancel     context.CancelFunc
	lastError      string
	groupMonCancel context.CancelFunc
	lbCounter      map[string]int
	serviceMode    bool
}

func NewApp(cfg StoredConfig) (*App, error) {
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	app := &App{cfg: cfg, token: hex.EncodeToString(tok), tester: NewTester(), traffic: &TrafficMonitor{}, lbCounter: map[string]int{}}
	p, err := ensureProfiles(&app.cfg)
	if err != nil {
		return nil, err
	}
	if p == nil {
		p = &Profile{}
	}
	app.profile = p
	if p.UpdatedAt > 0 {
		app.updated = time.Unix(p.UpdatedAt, 0)
	} else if path, perr := profileDataPath(app.cfg.ActiveProfile); perr == nil {
		if fi, serr := os.Stat(path); serr == nil {
			app.updated = fi.ModTime()
		}
	}
	app.mu.Lock()
	app.reconfigureAutoUpdateLocked()
	app.mu.Unlock()
	return app, nil
}

type profileSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	UpdatedAt int64  `json:"updated_at,omitempty"`
	Active    bool   `json:"active"`
}

type groupSummary struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Members  []string `json:"members"`
	Selected string   `json:"selected"`
}

type providerSummary struct {
	Name     string `json:"name"`
	Behavior string `json:"behavior"`
	Rules    int    `json:"rules"`
	Err      string `json:"err,omitempty"`
}

type stateResponse struct {
	Running         bool                   `json:"running"`
	Node            string                 `json:"node"`
	Selected        string                 `json:"selected"`
	MixedPort       int                    `json:"mixed_port"`
	UIPort          int                    `json:"ui_port"`
	Subscription    string                 `json:"subscription_url"`
	UserAgent       string                 `json:"user_agent"`
	UpdatedAt       int64                  `json:"updated_at"`
	StartedAt       int64                  `json:"started_at"`
	Nodes           []nodeSummary          `json:"nodes"`
	Delays          map[string]DelayResult `json:"delays"`
	Testing         bool                   `json:"testing"`
	TestDone        int                    `json:"test_done"`
	TestTotal       int                    `json:"test_total"`
	TestURL         string                 `json:"test_url"`
	TestTimeout     int                    `json:"test_timeout"`
	TestConcurrency int                    `json:"test_concurrency"`
	Theme           string                 `json:"theme"`
	GlassLevel      int                    `json:"glass_level"`
	SystemProxy     bool                   `json:"system_proxy"`

	Mode                  string            `json:"mode"`
	Groups                []groupSummary    `json:"groups"`
	RuleCount             int               `json:"rule_count"`
	RuleSkipped           string            `json:"rule_skipped,omitempty"`
	RuleProviders         []providerSummary `json:"rule_providers"`
	Tun                   bool              `json:"tun"`
	ClashAPI              bool              `json:"clash_api"`
	ClashAPIPort          int               `json:"clash_api_port"`
	AutoUpdateMin         int               `json:"auto_update_min"`
	ExtraRules            string            `json:"extra_rules"`
	Script                string            `json:"script"`
	WebDAVURL             string            `json:"webdav_url"`
	WebDAVUser            string            `json:"webdav_user"`
	WebDAVPassSet         bool              `json:"webdav_pass_set"`
	AllowLAN              bool              `json:"allow_lan"`
	LANUser               string            `json:"lan_user"`
	LANPassSet            bool              `json:"lan_pass_set"`
	LANAddresses          []string          `json:"lan_addresses"`
	AutoStart             bool              `json:"auto_start"`
	AutoConnect           bool              `json:"auto_connect"`
	ClashAPISecret        string            `json:"clash_api_secret"`
	ActiveProfile         string            `json:"active_profile"`
	Profiles              []profileSummary  `json:"profiles"`
	StealthFingerprint    string            `json:"stealth_fingerprint"`
	StealthFragment       bool              `json:"stealth_fragment"`
	StealthRecordFragment bool              `json:"stealth_record_fragment"`
	StealthALPN           string            `json:"stealth_alpn"`
	Language              string            `json:"language"`
	URLHandler            bool              `json:"url_handler"`
	TunName               string            `json:"tun_name"`
	TunIPv6               bool              `json:"tun_ipv6"`
	TunAutoRoute          bool              `json:"tun_auto_route"`
	TunStrictRoute        bool              `json:"tun_strict_route"`
	TunStack              string            `json:"tun_stack"`
	TunMTU                int               `json:"tun_mtu"`
	TunRouteExclude       []string          `json:"tun_route_exclude"`
	ServiceMode           bool              `json:"service_mode"`
	GeoStatus             []geoStatus       `json:"geo_status"`
	LastError             string            `json:"last_error,omitempty"`
	Error                 string            `json:"error,omitempty"`
}

func (a *App) state() stateResponse {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stateLocked()
}

func (a *App) groupMembers(p *Profile, g ProxyGroup) []string {
	members := append([]string{}, g.Proxies...)
	for _, use := range g.Use {
		members = append(members, p.ProviderNodes[use]...)
	}
	return members
}

func (a *App) stateLocked() stateResponse {
	runningNode, port, started, running := a.core.Info()
	testing, done, total, delays := a.tester.Snapshot()
	p := a.profile
	st := stateResponse{
		Running:               running,
		Node:                  runningNode,
		Selected:              a.cfg.Selected,
		MixedPort:             a.cfg.MixedPort,
		UIPort:                a.cfg.UIPort,
		Subscription:          a.cfg.SubscriptionURL,
		UserAgent:             a.cfg.UserAgent,
		Nodes:                 summarize(p.Nodes),
		Delays:                delays,
		Testing:               testing,
		TestDone:              done,
		TestTotal:             total,
		TestURL:               a.cfg.TestURL,
		TestTimeout:           a.cfg.TestTimeout,
		TestConcurrency:       a.cfg.TestConcurrency,
		Theme:                 a.cfg.Theme,
		GlassLevel:            glassLevelValue(a.cfg),
		SystemProxy:           a.cfg.SystemProxy,
		Mode:                  a.cfg.Mode,
		RuleCount:             len(p.Rules),
		RuleSkipped:           p.LastRuleSkipped,
		Groups:                []groupSummary{},
		RuleProviders:         []providerSummary{},
		Tun:                   a.cfg.Tun,
		ClashAPI:              a.cfg.ClashAPI,
		ClashAPIPort:          a.cfg.ClashAPIPort,
		AutoUpdateMin:         a.cfg.AutoUpdateMin,
		ExtraRules:            a.cfg.ExtraRules,
		Script:                a.cfg.Script,
		WebDAVURL:             a.cfg.WebDAVURL,
		WebDAVUser:            a.cfg.WebDAVUser,
		WebDAVPassSet:         a.cfg.WebDAVPass != "",
		AllowLAN:              a.cfg.AllowLAN,
		LANUser:               a.cfg.LANUser,
		LANPassSet:            a.cfg.LANPass != "",
		LANAddresses:          []string{},
		AutoStart:             a.cfg.AutoStart,
		AutoConnect:           a.cfg.AutoConnect,
		ClashAPISecret:        a.cfg.ClashAPISecret,
		ActiveProfile:         a.cfg.ActiveProfile,
		Profiles:              []profileSummary{},
		StealthFingerprint:    a.cfg.StealthFingerprint,
		StealthFragment:       a.cfg.StealthFragment,
		StealthRecordFragment: a.cfg.StealthRecordFragment,
		StealthALPN:           a.cfg.StealthALPN,
		Language:              a.cfg.Language,
		URLHandler:            a.cfg.URLHandler,
		TunName:               tunInterfaceName(a.cfg),
		TunIPv6:               tunIPv6Enabled(a.cfg),
		TunAutoRoute:          tunAutoRouteEnabled(a.cfg),
		TunStrictRoute:        a.cfg.TunStrictRoute,
		TunStack:              a.cfg.TunStack,
		TunMTU:                a.cfg.TunMTU,
		TunRouteExclude:       tunRouteExcludeList(a.cfg),
		ServiceMode:           a.serviceMode,
		GeoStatus:             computeGeoStatus(p),
		LastError:             a.lastError,
	}
	for _, m := range a.cfg.Profiles {
		st.Profiles = append(st.Profiles, profileSummary{ID: m.ID, Name: m.Name, Kind: m.Kind, UpdatedAt: m.UpdatedAt, Active: m.ID == a.cfg.ActiveProfile})
	}
	if a.cfg.AllowLAN {
		st.LANAddresses = localIPv4s()
	}
	for _, g := range p.Groups {
		members := a.groupMembers(p, g)
		sel := a.cfg.GroupSelections[g.Name]
		if sel == "" && len(members) > 0 {
			sel = members[0]
		}
		st.Groups = append(st.Groups, groupSummary{Name: g.Name, Type: g.Type, Members: members, Selected: sel})
	}
	for _, rp := range p.RuleProviders {
		st.RuleProviders = append(st.RuleProviders, providerSummary{Name: rp.Name, Behavior: rp.Behavior, Rules: rp.RuleCount, Err: rp.Err})
	}
	if !a.updated.IsZero() {
		st.UpdatedAt = a.updated.Unix()
	}
	if running {
		st.StartedAt = started.Unix()
		st.MixedPort = port
	}
	return st
}

// --- core lifecycle (all *Locked helpers require a.mu) ---------------------

func (a *App) syncTrafficLocked() {
	if _, _, _, running := a.core.Info(); running && a.cfg.ClashAPI {
		a.traffic.Start(a.cfg.ClashAPIPort, a.cfg.ClashAPISecret)
	} else {
		a.traffic.Stop()
	}
}

func (a *App) startCoreLocked() error {
	eff := a.profile
	if !a.serviceMode {
		var err error
		eff, err = applyProfileScript(a.profile, a.cfg.Script)
		if err != nil {
			a.lastError = err.Error()
			return err
		}
	}
	raw, label, err := buildRuntimeConfig(eff, a.cfg)
	if err == nil && eff != a.profile {
		a.profile.LastRuleSkipped = eff.LastRuleSkipped
	}
	if err != nil {
		a.lastError = err.Error()
		return err
	}
	if p := coreLogPath(); p != "" {
		_ = os.WriteFile(p, nil, 0o600)
	}
	if err := a.core.StartConfig(raw, label, a.cfg.MixedPort); err != nil {
		a.lastError = err.Error()
		return err
	}
	a.lastError = ""
	a.syncTrafficLocked()
	a.syncGroupMonitorLocked()
	return nil
}

func (a *App) restartIfRunningLocked() error {
	if !a.core.Running() {
		return nil
	}
	return a.startCoreLocked()
}

// applyProfileChangeRestartLocked restarts the core for the new profile, or
// stops it when the new profile has no nodes yet. Callers hold a.mu.
func (a *App) applyProfileChangeRestartLocked() error {
	if !a.core.Running() {
		return nil
	}
	if a.profile == nil || len(a.profile.Nodes) == 0 {
		a.stopGroupMonitorLocked()
		a.core.Stop()
		a.traffic.Stop()
		a.lastError = ""
		return nil
	}
	return a.restartIfRunningLocked()
}

func (a *App) stopCore() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopGroupMonitorLocked()
	a.core.Stop()
	a.traffic.Stop()
	a.lastError = ""
	if a.cfg.SystemProxy {
		_ = systemProxyDisable()
		a.cfg.SystemProxy = false
		_ = saveConfig(a.cfg)
	}
}

// System proxy operations are package variables so tests can stub them
// without touching the real WinINet registry.
var (
	systemProxyEnable  = EnableSystemProxy
	systemProxyDisable = DisableSystemProxy
)

// --- subscription -----------------------------------------------------------

func (a *App) updateSubscription(ctx context.Context, subURL, userAgent string) error {
	a.mu.Lock()
	if strings.TrimSpace(subURL) == "" {
		subURL = a.cfg.SubscriptionURL
	}
	if userAgent == "" && subURL == a.cfg.SubscriptionURL {
		userAgent = a.cfg.UserAgent
	}
	a.mu.Unlock()

	raw, err := fetchSubscription(ctx, subURL, userAgent)
	if err != nil {
		return err
	}
	p, err := parseProfile(raw)
	if err != nil {
		return err
	}
	_ = resolveProviders(ctx, p, userAgent)
	p.UpdatedAt = time.Now().Unix()

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.SubscriptionURL = subURL
	a.cfg.UserAgent = userAgent
	found := false
	for _, n := range p.Nodes {
		if n.Name == a.cfg.Selected {
			found = true
			break
		}
	}
	if !found && len(p.Nodes) > 0 {
		a.cfg.Selected = p.Nodes[0].Name
	}
	// Drop group selections that no longer exist.
	validGroups := map[string]bool{}
	for _, g := range p.Groups {
		validGroups[g.Name] = true
	}
	for name := range a.cfg.GroupSelections {
		if !validGroups[name] {
			delete(a.cfg.GroupSelections, name)
		}
	}
	if idx, ok := findProfileMeta(&a.cfg, a.cfg.ActiveProfile); ok {
		a.cfg.Profiles[idx].Kind = "remote"
		a.cfg.Profiles[idx].URL = subURL
		a.cfg.Profiles[idx].UserAgent = userAgent
	}
	a.profile = p
	a.updated = time.Now()
	a.tester.mu.Lock()
	a.tester.results = map[string]DelayResult{}
	a.tester.mu.Unlock()
	if err := a.persistActiveProfileLocked(p); err != nil {
		return err
	}
	return a.restartIfRunningLocked()
}

// --- node selection ---------------------------------------------------------

func (a *App) selectNode(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := findNode(a.profile, name); !ok {
		return errors.New("node not found")
	}
	a.cfg.Selected = name
	a.syncActiveMetaLocked()
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	if a.cfg.Mode == "global" && a.core.Running() {
		return a.restartIfRunningLocked()
	}
	return nil
}

func (a *App) startCore() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.profile.Nodes) == 0 {
		return errors.New("no nodes: update the subscription first")
	}
	if _, ok := findNode(a.profile, a.cfg.Selected); !ok {
		a.cfg.Selected = a.profile.Nodes[0].Name
		_ = saveConfig(a.cfg)
	}
	return a.startCoreLocked()
}

// --- auto update (off by default) ------------------------------------------

func (a *App) reconfigureAutoUpdateLocked() {
	if a.autoCancel != nil {
		a.autoCancel()
		a.autoCancel = nil
	}
	if a.cfg.AutoUpdateMin <= 0 || a.cfg.SubscriptionURL == "" {
		return
	}
	interval := time.Duration(a.cfg.AutoUpdateMin) * time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	a.autoCancel = cancel
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.mu.Lock()
				u, ua := a.cfg.SubscriptionURL, a.cfg.UserAgent
				enabled := a.cfg.AutoUpdateMin > 0
				a.mu.Unlock()
				if !enabled || u == "" {
					continue
				}
				tctx, tcancel := context.WithTimeout(context.Background(), 120*time.Second)
				_ = a.updateSubscription(tctx, u, ua)
				tcancel()
			}
		}
	}()
}

// --- settings ---------------------------------------------------------------

type settingsRequest struct {
	MixedPort             int       `json:"mixed_port"`
	TestURL               string    `json:"test_url"`
	TestTimeout           int       `json:"test_timeout"`
	TestConcurrency       int       `json:"test_concurrency"`
	Theme                 string    `json:"theme"`
	GlassLevel            *int      `json:"glass_level"`
	Tun                   bool      `json:"tun"`
	ClashAPI              bool      `json:"clash_api"`
	ClashAPIPort          int       `json:"clash_api_port"`
	AutoUpdateMin         int       `json:"auto_update_min"`
	ExtraRules            string    `json:"extra_rules"`
	WebDAVURL             string    `json:"webdav_url"`
	WebDAVUser            string    `json:"webdav_user"`
	WebDAVPass            string    `json:"webdav_pass"`
	AllowLAN              bool      `json:"allow_lan"`
	LANUser               string    `json:"lan_user"`
	LANPass               string    `json:"lan_pass"`
	AutoStart             bool      `json:"auto_start"`
	AutoConnect           bool      `json:"auto_connect"`
	StealthFingerprint    string    `json:"stealth_fingerprint"`
	StealthFragment       bool      `json:"stealth_fragment"`
	StealthRecordFragment bool      `json:"stealth_record_fragment"`
	StealthALPN           string    `json:"stealth_alpn"`
	Language              string    `json:"language"`
	URLHandler            bool      `json:"url_handler"`
	Script                string    `json:"script"`
	TunName               string    `json:"tun_name"`
	TunIPv6               *bool     `json:"tun_ipv6"`
	TunAutoRoute          *bool     `json:"tun_auto_route"`
	TunStrictRoute        bool      `json:"tun_strict_route"`
	TunStack              string    `json:"tun_stack"`
	TunMTU                int       `json:"tun_mtu"`
	TunRouteExclude       *[]string `json:"tun_route_exclude"`
}

func (a *App) applySettings(req settingsRequest) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if req.MixedPort < 1024 || req.MixedPort > 65535 {
		return errors.New("local port must be between 1024 and 65535")
	}
	if !strings.HasPrefix(req.TestURL, "http://") && !strings.HasPrefix(req.TestURL, "https://") {
		return errors.New("test URL must start with http:// or https://")
	}
	if req.TestTimeout < 1 || req.TestTimeout > 60 {
		return errors.New("timeout must be between 1 and 60 seconds")
	}
	if req.TestConcurrency < 1 || req.TestConcurrency > 32 {
		return errors.New("concurrency must be between 1 and 32")
	}
	if req.Theme != "dark" && req.Theme != "light" && req.Theme != "system" {
		return errors.New("invalid theme")
	}
	glassLevel := glassLevelValue(a.cfg)
	if req.GlassLevel != nil {
		if *req.GlassLevel < 0 || *req.GlassLevel > 100 {
			return errors.New("glass intensity must be between 0 and 100")
		}
		glassLevel = *req.GlassLevel
	}
	if req.ClashAPIPort < 1024 || req.ClashAPIPort > 65535 {
		return errors.New("Clash API port must be between 1024 and 65535")
	}
	if req.ClashAPIPort == req.MixedPort || req.ClashAPIPort == a.cfg.UIPort {
		return errors.New("Clash API port conflicts with the mixed or UI port")
	}
	if req.AutoUpdateMin < 0 || req.AutoUpdateMin > 7*24*60 {
		return errors.New("auto update interval must be between 0 and 10080 minutes")
	}
	if req.WebDAVURL != "" && !strings.HasPrefix(req.WebDAVURL, "http://") && !strings.HasPrefix(req.WebDAVURL, "https://") {
		return errors.New("WebDAV URL must start with http:// or https://")
	}
	newLANPass := req.LANPass
	if req.LANUser == "" {
		// Clearing the username disables LAN authentication entirely.
		newLANPass = ""
	} else if newLANPass == "" {
		newLANPass = a.cfg.LANPass
	}
	if req.LANUser != "" && newLANPass == "" {
		return errors.New("LAN username requires a password")
	}
	if !validStealthFingerprint(req.StealthFingerprint) {
		return errors.New("invalid stealth fingerprint")
	}
	if req.Language != "en" && req.Language != "zh" {
		return errors.New("language must be en or zh")
	}
	if req.TunName != "" && !validTunName(req.TunName) {
		return errors.New("TUN interface name must be 1-64 characters: letters, digits, spaces, dots, dashes or underscores")
	}
	if req.TunStack != "" && !validTunStack(req.TunStack) {
		return errors.New("TUN stack must be system, gvisor or mixed")
	}
	if req.TunMTU != 0 && (req.TunMTU < 1280 || req.TunMTU > 65535) {
		return errors.New("TUN MTU must be between 1280 and 65535")
	}
	if req.TunRouteExclude != nil {
		if err := validateCIDRList(*req.TunRouteExclude); err != nil {
			return err
		}
	}
	if dav := strings.TrimSpace(req.WebDAVURL); dav != "" {
		u, err := url.Parse(dav)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("WebDAV URL must start with http:// or https://")
		}
		if u.Scheme != "https" && !isLoopbackHost(u.Hostname()) {
			return errors.New("WebDAV URL must use https:// (plain http is only allowed for 127.0.0.1/localhost)")
		}
	}
	// Service mode runs as LocalSystem and must never execute overrides from
	// the user-writable data directory. The stored script is ignored there.
	if !a.serviceMode && strings.TrimSpace(req.Script) != "" {
		if err := validateScript(a.profile, req.Script); err != nil {
			return errors.New("script: " + err.Error())
		}
	}

	old := a.cfg
	a.cfg.MixedPort = req.MixedPort
	a.cfg.TestURL = strings.TrimSpace(req.TestURL)
	a.cfg.TestTimeout = req.TestTimeout
	a.cfg.TestConcurrency = req.TestConcurrency
	a.cfg.Theme = req.Theme
	a.cfg.GlassLevel = intPtr(glassLevel)
	a.cfg.Tun = req.Tun
	a.cfg.ClashAPI = req.ClashAPI
	a.cfg.ClashAPIPort = req.ClashAPIPort
	a.cfg.AutoUpdateMin = req.AutoUpdateMin
	a.cfg.ExtraRules = req.ExtraRules
	a.cfg.WebDAVURL = strings.TrimSpace(req.WebDAVURL)
	a.cfg.WebDAVUser = req.WebDAVUser
	if req.WebDAVPass != "" {
		a.cfg.WebDAVPass = req.WebDAVPass
	}
	a.cfg.AllowLAN = req.AllowLAN
	a.cfg.LANUser = strings.TrimSpace(req.LANUser)
	a.cfg.LANPass = newLANPass
	a.cfg.AutoStart = req.AutoStart
	a.cfg.AutoConnect = req.AutoConnect
	a.cfg.StealthFingerprint = req.StealthFingerprint
	a.cfg.StealthFragment = req.StealthFragment
	a.cfg.StealthRecordFragment = req.StealthRecordFragment
	a.cfg.StealthALPN = normalizeALPNString(req.StealthALPN)
	a.cfg.Language = req.Language
	a.cfg.URLHandler = req.URLHandler
	if !a.serviceMode {
		a.cfg.Script = req.Script
	}
	if name := strings.TrimSpace(req.TunName); name != "" {
		a.cfg.TunName = name
	} else if !validTunName(a.cfg.TunName) {
		a.cfg.TunName = pickTunName()
	}
	if req.TunStack != "" {
		a.cfg.TunStack = req.TunStack
	} else if !validTunStack(a.cfg.TunStack) {
		a.cfg.TunStack = defaultTunStack
	}
	if req.TunMTU != 0 {
		a.cfg.TunMTU = req.TunMTU
	} else if a.cfg.TunMTU == 0 {
		a.cfg.TunMTU = defaultTunMTU
	}
	if req.TunIPv6 != nil {
		a.cfg.TunIPv6 = boolPtr(*req.TunIPv6)
	}
	if req.TunAutoRoute != nil {
		a.cfg.TunAutoRoute = boolPtr(*req.TunAutoRoute)
	}
	a.cfg.TunStrictRoute = req.TunStrictRoute
	if req.TunRouteExclude != nil {
		cleaned := make([]string, 0, len(*req.TunRouteExclude))
		for _, raw := range *req.TunRouteExclude {
			if s := strings.TrimSpace(raw); s != "" {
				cleaned = append(cleaned, s)
			}
		}
		a.cfg.TunRouteExclude = &cleaned
	} else if a.cfg.TunRouteExclude == nil {
		a.cfg.TunRouteExclude = ptrStringSlice(defaultTunRouteExcludeCopy())
	}
	if a.cfg.ClashAPI && a.cfg.ClashAPISecret == "" {
		sec := make([]byte, 16)
		if _, err := rand.Read(sec); err == nil {
			a.cfg.ClashAPISecret = hex.EncodeToString(sec)
		}
	}
	if old.AutoStart != a.cfg.AutoStart {
		if err := setAutoStart(a.cfg.AutoStart); err != nil {
			a.cfg = old
			return err
		}
	}
	if old.URLHandler != a.cfg.URLHandler {
		if err := setURLSchemeHandler(a.cfg.URLHandler); err != nil {
			a.cfg = old
			return err
		}
	}
	a.syncActiveMetaLocked()
	if err := saveConfig(a.cfg); err != nil {
		if old.AutoStart != a.cfg.AutoStart {
			_ = setAutoStart(old.AutoStart)
		}
		if old.URLHandler != a.cfg.URLHandler {
			_ = setURLSchemeHandler(old.URLHandler)
		}
		a.cfg = old
		return err
	}

	final := a.cfg
	extraChanged := old.ExtraRules != final.ExtraRules && final.Mode == "rule"
	stealthChanged := old.StealthFingerprint != final.StealthFingerprint ||
		old.StealthFragment != final.StealthFragment ||
		old.StealthRecordFragment != final.StealthRecordFragment ||
		old.StealthALPN != final.StealthALPN ||
		old.Script != final.Script
	tunOptsChanged := tunIPv6Enabled(old) != tunIPv6Enabled(final) ||
		tunAutoRouteEnabled(old) != tunAutoRouteEnabled(final) ||
		old.TunStrictRoute != final.TunStrictRoute ||
		old.TunStack != final.TunStack ||
		old.TunMTU != final.TunMTU ||
		strings.Join(tunRouteExcludeList(old), ",") != strings.Join(tunRouteExcludeList(final), ",")
	coreChanged := old.MixedPort != final.MixedPort || old.Tun != final.Tun || old.TunName != final.TunName || tunOptsChanged ||
		old.ClashAPI != final.ClashAPI || old.ClashAPIPort != final.ClashAPIPort ||
		old.ClashAPISecret != final.ClashAPISecret || extraChanged || stealthChanged ||
		old.AllowLAN != final.AllowLAN || old.LANUser != final.LANUser || old.LANPass != final.LANPass

	if a.core.Running() {
		if coreChanged {
			if err := a.startCoreLocked(); err != nil {
				return err
			}
		}
		if a.cfg.SystemProxy && old.MixedPort != final.MixedPort {
			_ = RefreshSystemProxy(final.MixedPort)
		}
	}
	a.reconfigureAutoUpdateLocked()
	return nil
}

func (a *App) setMode(mode string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if mode != "global" && mode != "rule" && mode != "direct" {
		return errors.New("mode must be global, rule or direct")
	}
	if mode == "rule" && len(a.profile.Rules) == 0 {
		return errors.New("this subscription has no rules")
	}
	a.cfg.Mode = mode
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	return a.restartIfRunningLocked()
}

func (a *App) setGroupSelections(sel map[string]string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	valid := map[string]ProxyGroup{}
	for _, g := range a.profile.Groups {
		valid[g.Name] = g
	}
	// Keep monitor-chosen values for automatic groups; only user choices for
	// select groups come from the UI.
	cleaned := map[string]string{}
	for _, g := range a.profile.Groups {
		if typ := strings.ToLower(g.Type); typ != "select" && typ != "" {
			if cur, ok := a.cfg.GroupSelections[g.Name]; ok && cur != "" {
				cleaned[g.Name] = cur
			}
		}
	}
	for name, member := range sel {
		g, ok := valid[name]
		if !ok {
			continue
		}
		if typ := strings.ToLower(g.Type); typ != "select" && typ != "" {
			continue
		}
		okMember := false
		for _, m := range a.groupMembers(a.profile, g) {
			if m == member {
				okMember = true
				break
			}
		}
		if okMember {
			cleaned[name] = member
		}
	}
	a.cfg.GroupSelections = cleaned
	a.syncActiveMetaLocked()
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	if a.cfg.Mode == "rule" {
		return a.restartIfRunningLocked()
	}
	return nil
}

// --- HTTP handlers ----------------------------------------------------------

func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/api/state", a.auth(a.handleState))
	mux.HandleFunc("/api/window/show", a.auth(a.handleWindowShow))
	mux.HandleFunc("/api/window/action", a.auth(a.handleWindowAction))
	mux.HandleFunc("/api/wallpaper", a.auth(a.handleWallpaper))
	mux.HandleFunc("/api/logs", a.auth(a.handleLogs))
	mux.HandleFunc("/api/traffic", a.auth(a.handleTraffic))
	mux.HandleFunc("/api/subscription", a.auth(a.handleSubscription))
	mux.HandleFunc("/api/import", a.auth(a.handleImport))
	mux.HandleFunc("/api/profiles/create", a.auth(a.handleProfileCreate))
	mux.HandleFunc("/api/profiles/select", a.auth(a.handleProfileSelect))
	mux.HandleFunc("/api/profiles/rename", a.auth(a.handleProfileRename))
	mux.HandleFunc("/api/profiles/delete", a.auth(a.handleProfileDelete))
	mux.HandleFunc("/api/node", a.auth(a.handleNodeGet))
	mux.HandleFunc("/api/node/update", a.auth(a.handleNodeUpdate))
	mux.HandleFunc("/api/geo/download", a.auth(a.handleGeoDownload))
	mux.HandleFunc("/api/audit", a.auth(a.handleAudit))
	mux.HandleFunc("/api/audit/tls", a.auth(a.handleAuditTLS))
	mux.HandleFunc("/api/connections", a.auth(a.handleConnections))
	mux.HandleFunc("/api/connections/close", a.auth(a.handleConnectionsClose))
	mux.HandleFunc("/api/select", a.auth(a.handleSelect))
	mux.HandleFunc("/api/start", a.auth(a.handleStart))
	mux.HandleFunc("/api/stop", a.auth(a.handleStop))
	mux.HandleFunc("/api/test", a.auth(a.handleTest))
	mux.HandleFunc("/api/test-one", a.auth(a.handleTestOne))
	mux.HandleFunc("/api/settings", a.auth(a.handleSettings))
	mux.HandleFunc("/api/mode", a.auth(a.handleMode))
	mux.HandleFunc("/api/groups", a.auth(a.handleGroups))
	mux.HandleFunc("/api/sysproxy", a.auth(a.handleSysproxy))
	mux.HandleFunc("/api/webdav/backup", a.auth(a.handleWebDAVBackup))
	mux.HandleFunc("/api/webdav/restore", a.auth(a.handleWebDAVRestore))
	mux.HandleFunc("/api/quit", a.auth(a.handleQuit))
	// Reject DNS-rebinding style requests whose Host is not a loopback name,
	// and add baseline browser hardening headers everywhere.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			writeErr(w, http.StatusForbidden, errors.New("forbidden host"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			// Same-origin only for the token-authenticated API, and cap request
			// bodies so a local caller cannot exhaust memory.
			if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
				writeErr(w, http.StatusForbidden, errors.New("forbidden origin"))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		mux.ServeHTTP(w, r)
	})
}

func (a *App) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Mist-Token")), []byte(a.token)) != 1 {
			writeErr(w, http.StatusForbidden, errors.New("forbidden"))
			return
		}
		next(w, r)
	}
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	raw, err := fs.ReadFile(webFS, "web/index.html")
	if err != nil {
		http.Error(w, "ui not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = w.Write(raw)
}

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

// handleWindowShow brings the desktop window back from the tray (or reopens it
// if it was closed).
func (a *App) handleWindowShow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	go openMistWindow(fmt.Sprintf("http://127.0.0.1:%d/", a.cfg.UIPort), a.token)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleWindowAction handles the custom title bar buttons (minimize, maximize,
// close to tray, drag start/move/end) for the borderless WebView2 window.
func (a *App) handleWindowAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Action     string `json:"action"`
		Theme      string `json:"theme"`
		GlassLevel *int   `json:"glass_level"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ok := false
	if req.Action == "theme" {
		level := defaultGlassLevel
		if req.GlassLevel != nil {
			level = *req.GlassLevel
		}
		ok = mistWindowApplyAppearance(req.Theme, level)
	} else {
		ok = mistWindowAction(req.Action)
	}
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("window action unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleTraffic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	writeJSON(w, http.StatusOK, a.traffic.Snapshot())
}

// handleLogs returns the tail of the current core log file.
func (a *App) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	text := ""
	if p := coreLogPath(); p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			const max = 24 << 10
			if len(raw) > max {
				raw = raw[len(raw)-max:]
			}
			text = string(raw)
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

func (a *App) handleSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		URL       string `json:"url"`
		UserAgent string `json:"user_agent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.updateSubscription(r.Context(), req.URL, req.UserAgent); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

// handleImport replaces the current profile with pasted Clash YAML or share
// links (vless://, anytls://, trojan://, optionally base64 encoded).
func (a *App) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		writeErr(w, http.StatusBadRequest, errors.New("paste Clash YAML or vless:// anytls:// trojan:// links first"))
		return
	}
	p, err := parseProfile([]byte(text))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p.UpdatedAt = time.Now().Unix()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.profile = p
	a.updated = time.Now()
	if len(p.Nodes) > 0 {
		a.cfg.Selected = p.Nodes[0].Name
	}
	a.cfg.GroupSelections = map[string]string{}
	a.cfg.ExtraRules = ""
	a.cfg.SubscriptionURL = ""
	a.cfg.UserAgent = ""
	if idx, ok := findProfileMeta(&a.cfg, a.cfg.ActiveProfile); ok {
		a.cfg.Profiles[idx].Kind = "local"
		a.cfg.Profiles[idx].URL = ""
		a.cfg.Profiles[idx].UserAgent = ""
	}
	if a.cfg.Mode == "rule" && len(p.Rules) == 0 {
		a.cfg.Mode = "global"
	}
	a.tester.mu.Lock()
	a.tester.results = map[string]DelayResult{}
	a.tester.mu.Unlock()
	if err := a.persistActiveProfileLocked(p); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := a.restartIfRunningLocked(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.stateLocked())
}

func (a *App) handleSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.selectNode(req.Name); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	if err := a.startCore(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !a.serviceMode {
		if err := a.ensureSystemProxy(); err != nil {
			log.Printf("start: system proxy enable failed: %v", err)
		}
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	a.stopCore()
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Names []string `json:"names"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	a.mu.Lock()
	cfg := a.cfg
	all := append([]Node{}, a.profile.Nodes...)
	a.mu.Unlock()
	if len(all) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("no nodes to test"))
		return
	}
	nodes := all
	if len(req.Names) > 0 {
		want := make(map[string]bool, len(req.Names))
		for _, n := range req.Names {
			want[n] = true
		}
		nodes = nil
		for _, n := range all {
			if want[n.Name] {
				nodes = append(nodes, n)
			}
		}
		if len(nodes) == 0 {
			writeErr(w, http.StatusBadRequest, errors.New("no matching nodes"))
			return
		}
	}
	if err := a.tester.StartBatch(nodes, cfg.TestURL, time.Duration(cfg.TestTimeout)*time.Second, cfg.TestConcurrency, stealthFromConfig(cfg)); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleTestOne(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	cfg := a.cfg
	node, ok := findNode(a.profile, req.Name)
	a.mu.Unlock()
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("node not found"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(cfg.TestTimeout)*time.Second+5*time.Second)
	defer cancel()
	res := TestOne(ctx, node, cfg.TestURL, time.Duration(cfg.TestTimeout)*time.Second, stealthFromConfig(cfg))
	a.tester.mu.Lock()
	a.tester.results[node.Name] = res
	a.tester.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"name": node.Name, "result": res})
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req settingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.applySettings(req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.setMode(req.Mode); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleGroups(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Selections map[string]string `json:"selections"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.setGroupSelections(req.Selections); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

// ensureSystemProxy turns the Windows system proxy on after a successful
// Start, so one click starts both the local proxy and system-wide routing.
func (a *App) ensureSystemProxy() error {
	a.mu.Lock()
	enabled := a.cfg.SystemProxy
	running := a.core.Running()
	a.mu.Unlock()
	if !running || enabled {
		return nil
	}
	return a.setSystemProxy(true)
}

// setSystemProxy enables or disables the Windows system proxy and persists the
// setting. On disable the original proxy values are restored from the backup.
func (a *App) setSystemProxy(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if enabled {
		if !a.core.Running() {
			return errors.New("start the proxy before enabling the system proxy")
		}
		if err := systemProxyEnable(a.cfg.MixedPort); err != nil {
			return err
		}
		a.cfg.SystemProxy = true
	} else {
		if err := systemProxyDisable(); err != nil {
			return err
		}
		a.cfg.SystemProxy = false
	}
	return saveConfig(a.cfg)
}

func (a *App) handleSysproxy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.setSystemProxy(req.Enabled); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleWebDAVBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	a.mu.Lock()
	cfg := a.cfg
	p := a.profile
	a.mu.Unlock()
	if err := webdavBackup(r.Context(), cfg, p, req.Passphrase); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleWebDAVRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	restored, p, allProfiles, err := webdavRestore(r.Context(), cfg, req.Passphrase)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = restored
	a.profile = p
	a.updated = time.Now()
	a.tester.mu.Lock()
	a.tester.results = map[string]DelayResult{}
	a.tester.mu.Unlock()
	for id, prof := range allProfiles {
		if prof == nil {
			continue
		}
		if err := saveProfileData(id, prof); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	a.syncActiveMetaLocked()
	if err := saveConfig(a.cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if a.cfg.ClashAPI && a.cfg.ClashAPISecret == "" {
		sec := make([]byte, 16)
		if _, err := rand.Read(sec); err == nil {
			a.cfg.ClashAPISecret = hex.EncodeToString(sec)
		}
	}
	if a.cfg.Mode == "rule" && len(p.Rules) == 0 {
		a.cfg.Mode = "global"
		_ = saveConfig(a.cfg)
	}
	if a.core.Running() {
		if err := a.startCoreLocked(); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	a.reconfigureAutoUpdateLocked()
	writeJSON(w, http.StatusOK, a.stateLocked())
}

func (a *App) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	a.stopCore()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	if a.quit != nil {
		go func() {
			time.Sleep(150 * time.Millisecond)
			a.quit()
		}()
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
