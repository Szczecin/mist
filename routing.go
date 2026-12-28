package main

import (
	"encoding/json"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

// minGroupProbeInterval is the floor for automatic group probing (sing-box
// urltest and the fallback/loadbalance health monitor). Keeping it high and
// adding jitter avoids a recognizable periodic probe rhythm.
const minGroupProbeInterval = 300

func coreLogPath() string {
	dir, err := dataDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "core.log")
}

// buildRuntimeConfig turns the cached profile + settings into a sing-box JSON
// config. Global mode sends everything through the selected node; Rule mode
// maps Clash rules, groups and rule-sets onto sing-box route rules.
func buildRuntimeConfig(p *Profile, cfg StoredConfig) ([]byte, string, error) {
	if p == nil || len(p.Nodes) == 0 {
		return nil, "", errors.New("no nodes: update the subscription first")
	}
	switch cfg.Mode {
	case "direct":
		return buildDirectConfig(cfg)
	case "rule":
		return buildRuleConfig(p, cfg)
	default:
		node, ok := findNode(p, cfg.Selected)
		if !ok {
			node = p.Nodes[0]
		}
		return buildGlobalConfig(node, cfg)
	}
}

func findNode(p *Profile, name string) (Node, bool) {
	if p == nil {
		return Node{}, false
	}
	for _, n := range p.Nodes {
		if n.Name == name {
			return n, true
		}
	}
	return Node{}, false
}

func baseTopLevel(cfg StoredConfig) map[string]any {
	listen := "127.0.0.1"
	if cfg.AllowLAN {
		listen = "0.0.0.0"
	}
	mixed := map[string]any{
		"type":        "mixed",
		"tag":         "in",
		"listen":      listen,
		"listen_port": cfg.MixedPort,
	}
	if cfg.AllowLAN && cfg.LANUser != "" && cfg.LANPass != "" {
		mixed["users"] = []any{
			map[string]any{"username": cfg.LANUser, "password": cfg.LANPass},
		}
	}
	inbounds := []any{mixed}
	logCfg := map[string]any{"level": "info", "timestamp": true}
	if p := coreLogPath(); p != "" {
		logCfg["output"] = p
	} else {
		logCfg = map[string]any{"disabled": true}
	}
	// A local resolver is defined for every mode so outbound server domain
	// names resolve explicitly; addTunDNS replaces this block with the TUN
	// hijack DNS configuration when TUN is enabled.
	route := map[string]any{
		"default_domain_resolver": map[string]any{"server": "dns-local"},
	}
	baseDNS := map[string]any{
		"servers":  []any{map[string]any{"type": "local", "tag": "dns-local"}},
		"final":    "dns-local",
		"strategy": "prefer_ipv4",
	}
	if cfg.Tun {
		addrs := []any{"172.19.0.1/30"}
		dnsAddrs := []any{"172.19.0.2"}
		if tunIPv6Enabled(cfg) {
			addrs = append(addrs, tunIPv6Address)
			dnsAddrs = append(dnsAddrs, tunIPv6DNSAddress)
		}
		stack := cfg.TunStack
		if !validTunStack(stack) {
			stack = defaultTunStack
		}
		mtu := cfg.TunMTU
		if mtu < 1280 || mtu > 65535 {
			mtu = defaultTunMTU
		}
		tunInbound := map[string]any{
			"type":           "tun",
			"tag":            "tun-in",
			"interface_name": tunInterfaceName(cfg),
			"address":        addrs,
			"mtu":            mtu,
			"dns_mode":       "hijack",
			"dns_address":    dnsAddrs,
			"auto_route":     tunAutoRouteEnabled(cfg),
			"strict_route":   cfg.TunStrictRoute,
			"stack":          stack,
		}
		if excluded := tunRouteExcludeList(cfg); len(excluded) > 0 {
			list := make([]any, 0, len(excluded))
			for _, cidr := range excluded {
				list = append(list, cidr)
			}
			tunInbound["route_exclude_address"] = list
		}
		inbounds = append(inbounds, tunInbound)
		route["auto_detect_interface"] = true
	}
	top := map[string]any{
		"log":       logCfg,
		"dns":       baseDNS,
		"inbounds":  inbounds,
		"outbounds": []any{},
		"route":     route,
	}
	if cfg.ClashAPI {
		top["experimental"] = map[string]any{
			"clash_api": map[string]any{
				"external_controller": fmt.Sprintf("127.0.0.1:%d", cfg.ClashAPIPort),
				"secret":              cfg.ClashAPISecret,
			},
		}
	}
	return top
}

// addTunDNS configures DNS for TUN mode: queries are resolved by a TCP DNS
// server reached through detourTag (or locally in Direct mode), and port 53
// traffic on the TUN interface is hijacked before any routing rules run.
func addTunDNS(top map[string]any, cfg StoredConfig, detourTag string) {
	if !cfg.Tun {
		return
	}
	route := top["route"].(map[string]any)
	servers := []any{
		map[string]any{"type": "local", "tag": "dns-local"},
	}
	final := "dns-local"
	if detourTag != "" {
		// DNS-over-HTTPS through the selected node on TCP 443 is far more
		// likely to work through restrictive nodes than raw TCP/53, and keeps
		// the query encrypted between this machine and the resolver.
		servers = append(servers, map[string]any{
			"type": "https", "tag": "dns-proxy",
			"server": "1.1.1.1", "server_port": 443, "path": "/dns-query",
			"detour": detourTag,
		})
		final = "dns-proxy"
	}
	top["dns"] = map[string]any{
		"servers":  servers,
		"final":    final,
		"strategy": "prefer_ipv4",
	}
	route["default_domain_resolver"] = map[string]any{"server": "dns-local"}
	base := []any{
		map[string]any{"action": "sniff"},
		map[string]any{"protocol": "dns", "action": "hijack-dns"},
	}
	if existing, ok := route["rules"].([]any); ok {
		base = append(base, existing...)
	}
	route["rules"] = base
}

func buildGlobalConfig(node Node, cfg StoredConfig) ([]byte, string, error) {
	outbound, err := nodeOutbound(node, stealthFromConfig(cfg))
	if err != nil {
		return nil, "", err
	}
	top := baseTopLevel(cfg)
	top["outbounds"] = []any{outbound, map[string]any{"type": "direct", "tag": "direct"}}
	top["route"].(map[string]any)["final"] = "proxy"
	addTunDNS(top, cfg, "proxy")
	raw, err := json.Marshal(top)
	return raw, node.Name, err
}

func buildDirectConfig(cfg StoredConfig) ([]byte, string, error) {
	top := baseTopLevel(cfg)
	top["outbounds"] = []any{map[string]any{"type": "direct", "tag": "direct"}}
	top["route"].(map[string]any)["final"] = "direct"
	addTunDNS(top, cfg, "")
	raw, err := json.Marshal(top)
	return raw, "Direct mode", err
}

func isLogicalOp(s string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "AND", "OR", "NOT":
		return true
	}
	return false
}

// splitTopLevel splits s on sep that is not inside parentheses.
func splitTopLevel(s string, sep byte) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func wrappableParens(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '(' {
			depth++
		} else if s[i] == ')' {
			depth--
			if depth == 0 && i != len(s)-1 {
				return false
			}
		}
	}
	return depth == 0
}

type ruleContext struct {
	p            *Profile
	cfg          StoredConfig
	ruleSets     []any
	usedRuleSets map[string]bool
	providerBy   map[string]*RuleProvider
	skipped      map[string]int
	geoMissing   map[string]bool
	needProcess  bool
}

func (c *ruleContext) provider(name string) (*RuleProvider, bool) {
	rp, ok := c.providerBy[name]
	if !ok || rp.LocalPath == "" || rp.Err != "" {
		return nil, false
	}
	return rp, true
}

func (c *ruleContext) useProvider(rp *RuleProvider) {
	if !c.usedRuleSets[rp.Name] {
		c.usedRuleSets[rp.Name] = true
		c.ruleSets = append(c.ruleSets, map[string]any{
			"type": "local", "tag": rp.Name, "format": "source", "path": rp.LocalPath,
		})
	}
}

func (c *ruleContext) useGeo(kind, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	tag, path, ok := geoLookup(kind, name)
	if !ok {
		c.geoMissing[kind+":"+name] = true
		return "", false
	}
	if !c.usedRuleSets[tag] {
		c.usedRuleSets[tag] = true
		c.ruleSets = append(c.ruleSets, map[string]any{
			"type": "local", "tag": tag, "format": "binary", "path": path,
		})
	}
	return tag, true
}

// condition builds a match-only sing-box rule from one Clash condition.
func (c *ruleContext) condition(typ, payload string) (map[string]any, bool) {
	typ = strings.ToUpper(strings.TrimSpace(typ))
	payload = strings.TrimSpace(payload)
	switch typ {
	case "DOMAIN":
		return map[string]any{"domain": []string{payload}}, payload != ""
	case "DOMAIN-SUFFIX":
		return map[string]any{"domain_suffix": []string{payload}}, payload != ""
	case "DOMAIN-KEYWORD":
		return map[string]any{"domain_keyword": []string{payload}}, payload != ""
	case "DOMAIN-REGEX":
		return map[string]any{"domain_regex": []string{payload}}, payload != ""
	case "IP-CIDR", "IP-CIDR6":
		return map[string]any{"ip_cidr": []string{payload}}, payload != ""
	case "SRC-IP-CIDR":
		return map[string]any{"source_ip_cidr": []string{payload}}, payload != ""
	case "DST-PORT":
		port := toInt(payload)
		if port <= 0 || port > 65535 {
			return nil, false
		}
		return map[string]any{"port": []int{port}}, true
	case "SRC-PORT":
		port := toInt(payload)
		if port <= 0 || port > 65535 {
			return nil, false
		}
		return map[string]any{"source_port": []int{port}}, true
	case "NETWORK":
		net := strings.ToLower(payload)
		if net != "tcp" && net != "udp" {
			return nil, false
		}
		return map[string]any{"network": []string{net}}, true
	case "PROCESS-NAME":
		c.needProcess = true
		return map[string]any{"process_name": []string{payload}}, payload != ""
	case "RULE-SET":
		rp, ok := c.provider(payload)
		if !ok {
			return nil, false
		}
		c.useProvider(rp)
		return map[string]any{"rule_set": []string{rp.Name}}, true
	case "GEOSITE":
		tag, ok := c.useGeo("geosite", payload)
		if !ok {
			return nil, false
		}
		return map[string]any{"rule_set": []string{tag}}, true
	case "GEOIP":
		tag, ok := c.useGeo("geoip", payload)
		if !ok {
			return nil, false
		}
		return map[string]any{"rule_set": []string{tag}}, true
	}
	return nil, false
}

// logical builds a sing-box logical rule from Clash's AND/OR/NOT expression.
// arg is the parenthesised payload, e.g. "((DOMAIN,a.com),(NETWORK,UDP))".
func (c *ruleContext) logical(op, arg string) (map[string]any, bool) {
	arg = strings.TrimSpace(arg)
	if !wrappableParens(arg) {
		return nil, false
	}
	inner := strings.TrimSpace(arg[1 : len(arg)-1])
	parts := splitTopLevel(inner, ',')
	var subs []any
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		if wrappableParens(part) {
			part = strings.TrimSpace(part[1 : len(part)-1])
		}
		toks := splitTopLevel(part, ',')
		for i := range toks {
			toks[i] = strings.TrimSpace(toks[i])
		}
		if len(toks) >= 2 && isLogicalOp(toks[0]) {
			sub, ok := c.logical(toks[0], strings.Join(toks[1:], ","))
			if !ok {
				return nil, false
			}
			subs = append(subs, sub)
			continue
		}
		if len(toks) < 2 {
			return nil, false
		}
		cond, ok := c.condition(toks[0], strings.Join(toks[1:], ","))
		if !ok {
			return nil, false
		}
		subs = append(subs, cond)
	}
	if len(subs) == 0 {
		return nil, false
	}
	return map[string]any{"type": "logical", "mode": strings.ToLower(op), "rules": subs}, true
}

func (c *ruleContext) skip(key string) {
	c.skipped[key]++
}

// probeIntervalSeconds clamps an automatic group interval to the configured
// floor and adds up to 20% random jitter so probes do not fire on a fixed
// schedule. Each config build / monitor cycle draws fresh jitter.
func probeIntervalSeconds(sec, def int) string {
	if sec <= 0 {
		sec = def
	}
	if sec < minGroupProbeInterval {
		sec = minGroupProbeInterval
	}
	jitter := mrand.IntN(sec/5 + 1)
	return fmt.Sprintf("%ds", sec+jitter)
}

func groupMemberNames(p *Profile, g ProxyGroup) []string {
	members := append([]string{}, g.Proxies...)
	for _, use := range g.Use {
		members = append(members, p.ProviderNodes[use]...)
	}
	return members
}

func buildRuleConfig(p *Profile, cfg StoredConfig) ([]byte, string, error) {
	stealth := stealthFromConfig(cfg)
	allRules := make([]ClashRule, 0, len(p.Rules)+16)
	for _, line := range strings.Split(cfg.ExtraRules, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if r, ok := parseClashRule(line); ok {
			allRules = append(allRules, r)
		}
	}
	allRules = append(allRules, p.Rules...)
	if len(allRules) == 0 {
		return nil, "", errors.New("rule mode requires a subscription with rules")
	}

	nodeTag := make(map[string]string, len(p.Nodes))
	outbounds := make([]any, 0, len(p.Nodes)+len(p.Groups)+3)
	for i, n := range p.Nodes {
		tag := fmt.Sprintf("n%d", i)
		out, err := nodeOutbound(n, stealth)
		if err != nil {
			continue
		}
		out["tag"] = tag
		nodeTag[n.Name] = tag
		outbounds = append(outbounds, out)
	}
	outbounds = append(outbounds,
		map[string]any{"type": "direct", "tag": "direct"},
		map[string]any{"type": "block", "tag": "block"},
	)

	groupByName := make(map[string]ProxyGroup, len(p.Groups))
	for _, g := range p.Groups {
		groupByName[g.Name] = g
	}
	// Figure out which groups have at least one usable member (transitively).
	validGroup := map[string]bool{}
	rawTag := func(name string) (string, bool) {
		switch strings.ToUpper(strings.TrimSpace(name)) {
		case "DIRECT":
			return "direct", true
		case "REJECT", "REJECT-DROP", "BLOCK":
			return "block", true
		}
		if t, ok := nodeTag[name]; ok {
			return t, true
		}
		if g, ok := groupByName[name]; ok && validGroup[g.Name] {
			return "g:" + g.Name, true
		}
		return "", false
	}
	for changed := true; changed; {
		changed = false
		for _, g := range p.Groups {
			if validGroup[g.Name] {
				continue
			}
			for _, m := range groupMemberNames(p, g) {
				if t, ok := rawTag(m); ok && t != "" {
					validGroup[g.Name] = true
					changed = true
					break
				}
			}
		}
	}
	memberTag := func(name string) (string, bool) {
		name = strings.TrimSpace(name)
		switch strings.ToUpper(name) {
		case "DIRECT":
			return "direct", true
		case "REJECT", "REJECT-DROP", "BLOCK":
			return "block", true
		}
		if t, ok := nodeTag[name]; ok {
			return t, true
		}
		if g, ok := groupByName[name]; ok && validGroup[g.Name] {
			return "g:" + g.Name, true
		}
		return "", false
	}
	defaultMember := func(g ProxyGroup) (string, string) {
		members := groupMemberNames(p, g)
		if sel := cfg.GroupSelections[g.Name]; sel != "" {
			for _, m := range members {
				if m == sel {
					if t, ok := memberTag(m); ok {
						return t, m
					}
				}
			}
		}
		for _, m := range members {
			if t, ok := memberTag(m); ok {
				return t, m
			}
		}
		return "", ""
	}

	for _, g := range p.Groups {
		if !validGroup[g.Name] {
			continue
		}
		tag := "g:" + g.Name
		typ := strings.ToLower(g.Type)
		seen := map[string]bool{}
		var members []string
		for _, m := range groupMemberNames(p, g) {
			t, ok := memberTag(m)
			if !ok || seen[t] {
				continue
			}
			seen[t] = true
			members = append(members, t)
		}
		if len(members) == 0 {
			continue
		}
		if typ == "urltest" {
			url := g.URL
			if url == "" {
				url = cfg.TestURL
			}
			out := map[string]any{
				"type":      "urltest",
				"tag":       tag,
				"outbounds": members,
				"url":       url,
				"interval":  probeIntervalSeconds(g.Interval, 300),
				"tolerance": 50,
			}
			outbounds = append(outbounds, out)
			continue
		}
		// select, fallback and loadbalance are emitted as selector outbounds:
		// select uses the user's choice, fallback/loadbalance use the member
		// chosen by the background group monitor.
		out := map[string]any{
			"type":      "selector",
			"tag":       tag,
			"outbounds": members,
		}
		if defTag, _ := defaultMember(g); defTag != "" {
			out["default"] = defTag
		}
		outbounds = append(outbounds, out)
	}

	ctx := &ruleContext{
		p: p, cfg: cfg, usedRuleSets: map[string]bool{},
		providerBy: map[string]*RuleProvider{},
		skipped:    map[string]int{}, geoMissing: map[string]bool{},
	}
	for i := range p.RuleProviders {
		ctx.providerBy[p.RuleProviders[i].Name] = &p.RuleProviders[i]
	}

	rules := make([]any, 0, len(allRules))
	finalTag := ""
	for _, r := range allRules {
		if r.Type == "MATCH" {
			tag, ok := memberTag(r.Target)
			if !ok {
				ctx.skip("MATCH unresolved")
				continue
			}
			finalTag = tag
			break
		}
		var cond map[string]any
		var ok bool
		if isLogicalOp(r.Type) {
			cond, ok = ctx.logical(r.Type, r.Payload)
			if !ok {
				ctx.skip("LOGICAL")
				continue
			}
		} else {
			cond, ok = ctx.condition(r.Type, r.Payload)
			if !ok {
				ctx.skip(r.Type)
				continue
			}
		}
		tag, ok := memberTag(r.Target)
		if !ok {
			ctx.skip("unresolved target")
			continue
		}
		cond["outbound"] = tag
		rules = append(rules, cond)
	}
	if finalTag == "" {
		if tag, ok := memberTag(cfg.Selected); ok {
			finalTag = tag
		} else if len(nodeTag) > 0 {
			for _, tag := range nodeTag {
				finalTag = tag
				break
			}
		} else {
			finalTag = "direct"
		}
	}

	top := baseTopLevel(cfg)
	top["outbounds"] = outbounds
	route := top["route"].(map[string]any)
	dnsDetour := ""
	if tag, ok := nodeTag[cfg.Selected]; ok {
		dnsDetour = tag
	} else if len(nodeTag) > 0 {
		for _, tag := range nodeTag {
			dnsDetour = tag
			break
		}
	}
	addTunDNS(top, cfg, dnsDetour)
	if baseRules, ok := route["rules"].([]any); ok && len(baseRules) > 0 {
		rules = append(baseRules, rules...)
	}
	route["rules"] = rules
	route["final"] = finalTag
	if len(ctx.ruleSets) > 0 {
		route["rule_set"] = ctx.ruleSets
	}
	if ctx.needProcess {
		route["find_process"] = true
	}

	parts := make([]string, 0, len(ctx.skipped)+len(ctx.geoMissing))
	for k, v := range ctx.skipped {
		parts = append(parts, fmt.Sprintf("%s=%d", k, v))
	}
	for k := range ctx.geoMissing {
		parts = append(parts, "missing "+k)
	}
	if len(parts) > 0 {
		sortStrings(parts)
		p.LastRuleSkipped = strings.Join(parts, ", ")
	} else {
		p.LastRuleSkipped = ""
	}
	raw, err := json.Marshal(top)
	return raw, "Rule mode", err
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

var _ = os.Stat
