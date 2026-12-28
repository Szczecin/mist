package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ProxyGroup mirrors a Clash proxy-groups entry. Only the fields needed for
// membership resolution and the UI are kept.
type ProxyGroup struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Proxies  []string `json:"proxies,omitempty"`
	Use      []string `json:"use,omitempty"`
	URL      string   `json:"url,omitempty"`
	Interval int      `json:"interval,omitempty"`
}

// ClashRule is one parsed Clash routing rule.
type ClashRule struct {
	Type      string `json:"type"`
	Payload   string `json:"payload"`
	Target    string `json:"target"`
	NoResolve bool   `json:"no_resolve,omitempty"`
}

// RuleProvider is a Clash rule-providers entry plus local conversion state.
type RuleProvider struct {
	Name      string `json:"name"`
	Type      string `json:"type"` // http | file
	Behavior  string `json:"behavior,omitempty"`
	URL       string `json:"url,omitempty"`
	Path      string `json:"path,omitempty"`
	Interval  int    `json:"interval,omitempty"`
	LocalPath string `json:"local_path,omitempty"`
	RuleCount int    `json:"rule_count,omitempty"`
	Err       string `json:"err,omitempty"`
}

// ProxyProvider is a Clash proxy-providers entry.
type ProxyProvider struct {
	Name     string            `json:"name"`
	Type     string            `json:"type"` // http | file
	URL      string            `json:"url,omitempty"`
	Path     string            `json:"path,omitempty"`
	Interval int               `json:"interval,omitempty"`
	Header   map[string]string `json:"header,omitempty"`
}

// Profile is everything cached from a subscription.
type Profile struct {
	Nodes          []Node              `json:"nodes"`
	Groups         []ProxyGroup        `json:"groups,omitempty"`
	Rules          []ClashRule         `json:"rules,omitempty"`
	RuleProviders  []RuleProvider      `json:"rule_providers,omitempty"`
	ProxyProviders []ProxyProvider     `json:"proxy_providers,omitempty"`
	ProviderNodes    map[string][]string `json:"provider_nodes,omitempty"`
	UpdatedAt        int64               `json:"updated_at,omitempty"`
	LastRuleSkipped  string              `json:"last_rule_skipped,omitempty"`
}

func profilePath() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "profile.json"), nil
}

func rulesetsDir() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "rulesets")
	if err := os.MkdirAll(p, 0o700); err != nil {
		return "", err
	}
	return p, nil
}

func loadProfile() (*Profile, error) {
	path, err := profilePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err == nil {
		var p Profile
		if jsonErr := json.Unmarshal(raw, &p); jsonErr == nil {
			return &p, nil
		}
	}
	// Fall back to the node-only cache from earlier builds.
	nodes, nerr := loadCachedNodes()
	if nerr == nil && len(nodes) > 0 {
		return &Profile{Nodes: nodes}, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &Profile{}, nil
}

func saveProfile(p *Profile) error {
	path, err := profilePath()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(path, raw); err != nil {
		return err
	}
	return saveCachedNodes(p.Nodes)
}

func parseProfile(data []byte) (*Profile, error) {
	p, err := parseClashYAMLProfile(data)
	if err == nil && len(p.Nodes) > 0 {
		return p, nil
	}
	nodes, lerr := parseLinkList(data)
	if lerr == nil && len(nodes) > 0 {
		return &Profile{Nodes: nodes}, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, lerr
}

func parseClashYAMLProfile(data []byte) (*Profile, error) {
	var doc struct {
		Proxies        []map[string]any          `yaml:"proxies"`
		ProxyGroups    []map[string]any          `yaml:"proxy-groups"`
		Rules          []string                  `yaml:"rules"`
		RuleProviders  map[string]map[string]any `yaml:"rule-providers"`
		ProxyProviders map[string]map[string]any `yaml:"proxy-providers"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid Clash YAML: %w", err)
	}
	if len(doc.Proxies) == 0 {
		return nil, errors.New("Clash YAML contains no proxies")
	}
	p := &Profile{}
	var nodes []Node
	for _, raw := range doc.Proxies {
		if n, ok := nodeFromMap(raw); ok {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("subscription contains no supported node types (vless/anytls/trojan)")
	}
	p.Nodes = dedupeNames(nodes)
	for _, g := range doc.ProxyGroups {
		group := ProxyGroup{
			Name:     str(g["name"]),
			Type:     strings.ToLower(firstNonEmpty(str(g["type"]), "select")),
			Proxies:  listStrings(g["proxies"]),
			Use:      listStrings(g["use"]),
			URL:      str(g["url"]),
			Interval: toInt(g["interval"]),
		}
		if group.Name != "" {
			p.Groups = append(p.Groups, group)
		}
	}
	for _, raw := range doc.Rules {
		if r, ok := parseClashRule(raw); ok {
			p.Rules = append(p.Rules, r)
		}
	}
	for name, rp := range doc.RuleProviders {
		p.RuleProviders = append(p.RuleProviders, RuleProvider{
			Name:     name,
			Type:     strings.ToLower(str(rp["type"])),
			Behavior: strings.ToLower(str(rp["behavior"])),
			URL:      str(rp["url"]),
			Path:     str(rp["path"]),
			Interval: toInt(rp["interval"]),
		})
	}
	for name, pp := range doc.ProxyProviders {
		p.ProxyProviders = append(p.ProxyProviders, ProxyProvider{
			Name:     name,
			Type:     strings.ToLower(str(pp["type"])),
			URL:      str(pp["url"]),
			Path:     str(pp["path"]),
			Interval: toInt(pp["interval"]),
			Header:   headerMap(pp["header"]),
		})
	}
	return p, nil
}

func parseClashRule(raw string) (ClashRule, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ClashRule{}, false
	}
	parts := splitTopLevel(s, ',')
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < 2 {
		return ClashRule{}, false
	}
	typ := strings.ToUpper(parts[0])
	if typ == "AND" || typ == "OR" || typ == "NOT" {
		if len(parts) < 3 {
			return ClashRule{}, false
		}
		target := parts[len(parts)-1]
		if target == "" {
			return ClashRule{}, false
		}
		return ClashRule{Type: typ, Payload: strings.Join(parts[1:len(parts)-1], ","), Target: target}, true
	}
	r := ClashRule{Type: typ}
	end := len(parts)
	if end > 2 && strings.EqualFold(parts[end-1], "no-resolve") {
		r.NoResolve = true
		end--
	}
	if typ == "MATCH" {
		r.Target = parts[end-1]
		return r, true
	}
	if end < 3 {
		return ClashRule{}, false
	}
	r.Target = parts[end-1]
	r.Payload = strings.Join(parts[1:end-1], ",")
	return r, true
}

func listStrings(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if s := str(item); s != "" {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, x...)
	case string:
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func headerMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]string{}
	for k, val := range m {
		switch x := val.(type) {
		case string:
			out[k] = x
		case []any:
			if len(x) > 0 {
				out[k] = str(x[0])
			}
		}
	}
	return out
}

// --- provider resolution (runs only during a subscription update, never in
// the background) -----------------------------------------------------------

// resolveProviders fetches proxy-providers and rule-providers and converts
// rule-provider payloads into local sing-box source rule-sets.
func resolveProviders(ctx context.Context, p *Profile, defaultUA string) []string {
	var warnings []string
	p.ProviderNodes = map[string][]string{}

	// proxy providers
	for _, pp := range p.ProxyProviders {
		if pp.Type != "http" || pp.URL == "" {
			continue
		}
		ua := defaultUA
		if pp.Header != nil {
			for k, v := range pp.Header {
				if strings.EqualFold(k, "User-Agent") && v != "" {
					ua = v
				}
			}
		}
		raw, err := httpGet(ctx, pp.URL, ua)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("proxy-provider %s: %v", pp.Name, err))
			continue
		}
		var providerNodes []Node
		if parsed, err := parseClashYAMLProfile(raw); err == nil && len(parsed.Nodes) > 0 {
			providerNodes = parsed.Nodes
		} else if links, err := parseLinkList(raw); err == nil && len(links) > 0 {
			providerNodes = links
		} else {
			warnings = append(warnings, fmt.Sprintf("proxy-provider %s: no nodes in response", pp.Name))
			continue
		}
		existing := map[string]bool{}
		for _, n := range p.Nodes {
			existing[n.Name] = true
		}
		for _, n := range providerNodes {
			base := n.Name
			if existing[base] {
				for i := 2; ; i++ {
					cand := fmt.Sprintf("%s #%d", base, i)
					if !existing[cand] {
						n.Name = cand
						break
					}
				}
			}
			existing[n.Name] = true
			p.Nodes = append(p.Nodes, n)
			p.ProviderNodes[pp.Name] = append(p.ProviderNodes[pp.Name], n.Name)
		}
	}

	// rule providers
	dir, err := rulesetsDir()
	if err != nil {
		warnings = append(warnings, "rulesets dir: "+err.Error())
		return warnings
	}
	for i := range p.RuleProviders {
		rp := &p.RuleProviders[i]
		rp.Err, rp.LocalPath, rp.RuleCount = "", "", 0
		var raw []byte
		switch rp.Type {
		case "file":
			path := rp.Path
			if path == "" {
				rp.Err = "empty path"
				continue
			}
			if !filepath.IsAbs(path) {
				if base, err := dataDir(); err == nil {
					path = filepath.Join(base, path)
				}
			}
			var rerr error
			raw, rerr = os.ReadFile(path)
			if rerr != nil {
				rp.Err = shortErr(rerr)
				continue
			}
		case "http", "":
			if rp.URL == "" {
				rp.Err = "empty url"
				continue
			}
			var ferr error
			raw, ferr = httpGet(ctx, rp.URL, defaultUA)
			if ferr != nil {
				rp.Err = shortErr(ferr)
				continue
			}
		default:
			rp.Err = "unsupported provider type"
			continue
		}
		var doc struct {
			Payload []string `yaml:"payload"`
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			rp.Err = "parse: " + shortErr(err)
			continue
		}
		rules := convertRuleProviderPayload(rp.Behavior, doc.Payload)
		if len(rules) == 0 {
			rp.Err = "no usable rules in payload"
			continue
		}
		out := map[string]any{"version": 1, "rules": rules}
		file := filepath.Join(dir, fmt.Sprintf("rp_%d.json", i))
		buf, _ := json.Marshal(out)
		if err := atomicWrite(file, buf); err != nil {
			rp.Err = shortErr(err)
			continue
		}
		rp.LocalPath = file
		rp.RuleCount = len(rules)
	}
	return warnings
}

func convertRuleProviderPayload(behavior string, payload []string) []map[string]any {
	switch behavior {
	case "ipcidr":
		var cidrs []string
		for _, line := range payload {
			s := strings.TrimSpace(line)
			if s != "" && !strings.HasPrefix(s, "#") {
				cidrs = append(cidrs, s)
			}
		}
		if len(cidrs) == 0 {
			return nil
		}
		return []map[string]any{{"ip_cidr": cidrs}}
	case "classical":
		agg := map[string][]string{}
		for _, line := range payload {
			r, ok := parseClashRule(strings.TrimSpace(line) + ",DIRECT")
			if !ok {
				continue
			}
			switch r.Type {
			case "DOMAIN":
				agg["domain"] = append(agg["domain"], r.Payload)
			case "DOMAIN-SUFFIX":
				agg["domain_suffix"] = append(agg["domain_suffix"], r.Payload)
			case "DOMAIN-KEYWORD":
				agg["domain_keyword"] = append(agg["domain_keyword"], r.Payload)
			case "IP-CIDR", "IP-CIDR6":
				agg["ip_cidr"] = append(agg["ip_cidr"], r.Payload)
			case "DST-PORT":
				if n := toInt(r.Payload); n > 0 && n <= 65535 {
					agg["port"] = append(agg["port"], r.Payload)
				}
			}
		}
		if len(agg) == 0 {
			return nil
		}
		rule := map[string]any{}
		for k, v := range agg {
			if k == "port" {
				var ports []int
				for _, s := range v {
					if n := toInt(s); n > 0 {
						ports = append(ports, n)
					}
				}
				rule[k] = ports
			} else {
				rule[k] = v
			}
		}
		return []map[string]any{rule}
	default: // domain
		var domains, suffixes []string
		for _, line := range payload {
			s := strings.TrimSpace(line)
			if s == "" || strings.HasPrefix(s, "#") {
				continue
			}
			switch {
			case strings.HasPrefix(s, "+."):
				suffixes = append(suffixes, strings.TrimPrefix(s, "+."))
			case strings.HasPrefix(s, "*."):
				suffixes = append(suffixes, strings.TrimPrefix(s, "*."))
			case strings.HasPrefix(s, "."):
				suffixes = append(suffixes, strings.TrimPrefix(s, "."))
			case strings.Contains(s, "*"):
				// unsupported wildcard form, skip
			default:
				domains = append(domains, s)
			}
		}
		rule := map[string]any{}
		if len(domains) > 0 {
			rule["domain"] = domains
		}
		if len(suffixes) > 0 {
			rule["domain_suffix"] = suffixes
		}
		if len(rule) == 0 {
			return nil
		}
		return []map[string]any{rule}
	}
}

// httpGet is a neutral HTTP GET used for subscription and provider downloads.
func httpGet(ctx context.Context, rawURL, userAgent string) ([]byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("only http/https URLs are supported")
	}
	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return nil, errors.New("only https:// URLs are allowed (plain http is limited to 127.0.0.1/localhost)")
	}
	if userAgent == "" {
		userAgent = defaultBrowserUA
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	client := &http.Client{
		Timeout:   120 * time.Second,
		Transport: defaultSubscriptionTransport(),
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("empty response")
	}
	return data, nil
}
