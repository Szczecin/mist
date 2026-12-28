package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Node is a normalized proxy node. Only fields needed to build a sing-box
// outbound are kept; the client ignores any client-fingerprint supplied by the
// subscription and always uses its own browser-matched uTLS profile.
type Node struct {
	Name             string `json:"name"`
	Type             string `json:"type"`
	Server           string `json:"server"`
	Port             int    `json:"port"`
	UUID             string `json:"uuid,omitempty"`
	Flow             string `json:"flow,omitempty"`
	Password         string `json:"password,omitempty"`
	SNI              string `json:"sni,omitempty"`
	Network          string `json:"network,omitempty"`
	RealityPublicKey string   `json:"pbk,omitempty"`
	RealityShortID   string   `json:"sid,omitempty"`
	SkipCertVerify   bool     `json:"skip_cert_verify,omitempty"`
	Fingerprint      string   `json:"fingerprint,omitempty"`
	Fragment         bool     `json:"fragment,omitempty"`
	RecordFragment   bool     `json:"record_fragment,omitempty"`
	ALPN             []string `json:"alpn,omitempty"`
}

const defaultBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36"

func fetchSubscription(ctx context.Context, subURL, userAgent string) ([]byte, error) {
	subURL = strings.TrimSpace(subURL)
	if subURL == "" {
		return nil, errors.New("subscription URL is empty")
	}
	parsed, err := url.Parse(subURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("subscription URL must be http or https")
	}
	// Plain HTTP exposes subscription URLs (often bearer tokens) and the node
	// list to the network. Only loopback is allowed without TLS.
	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return nil, errors.New("subscription URL must use https:// (plain http is only allowed for 127.0.0.1/localhost)")
	}
	return httpGet(ctx, subURL, userAgent)
}

func nodeFromMap(p map[string]any) (Node, bool) {
	typ := strings.ToLower(str(p["type"]))
	name := str(p["name"])
	server := str(p["server"])
	port := toInt(p["port"])
	if name == "" || server == "" || port <= 0 {
		return Node{}, false
	}
	n := Node{Name: name, Type: typ, Server: server, Port: port}
	n.SNI = firstNonEmpty(str(p["servername"]), str(p["sni"]))
	n.Network = str(p["network"])
	n.SkipCertVerify = toBool(p["skip-cert-verify"])
	if alpn := listStrings(p["alpn"]); len(alpn) > 0 {
		n.ALPN = alpn
	}
	switch typ {
	case "vless":
		n.UUID = str(p["uuid"])
		n.Flow = str(p["flow"])
		reality, _ := p["reality-opts"].(map[string]any)
		if reality != nil {
			n.RealityPublicKey = firstNonEmpty(str(reality["public-key"]), str(reality["public_key"]))
			n.RealityShortID = firstNonEmpty(str(reality["short-id"]), str(reality["short_id"]))
		}
		n.Password = ""
		if n.UUID == "" {
			return Node{}, false
		}
		if tlsFlag, ok := p["tls"].(bool); ok && !tlsFlag && n.RealityPublicKey == "" {
			// plaintext VLESS is not supported by this minimal client
			return Node{}, false
		}
	case "anytls":
		n.Password = str(p["password"])
		if n.Password == "" || n.SNI == "" {
			return Node{}, false
		}
	case "trojan":
		n.Password = str(p["password"])
		if n.Password == "" {
			return Node{}, false
		}
	default:
		return Node{}, false
	}
	return n, true
}

func dedupeNames(nodes []Node) []Node {
	seen := map[string]int{}
	for i := range nodes {
		base := nodes[i].Name
		seen[base]++
		if seen[base] > 1 {
			nodes[i].Name = fmt.Sprintf("%s #%d", base, seen[base])
		}
	}
	return nodes
}

func parseLinkList(data []byte) ([]Node, error) {
	text := strings.TrimSpace(string(data))
	candidates := [][]byte{[]byte(text)}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if dec, err := enc.DecodeString(strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, text)); err == nil {
			candidates = append(candidates, dec)
		}
	}
	for _, c := range candidates {
		var nodes []Node
		for _, line := range strings.Split(string(c), "\n") {
			line = strings.TrimSpace(line)
			var (
				n   Node
				err error
			)
			switch {
			case strings.HasPrefix(line, "vless://"):
				n, err = parseVLESSUri(line)
			case strings.HasPrefix(line, "anytls://"):
				n, err = parseAnyTLSUri(line)
			case strings.HasPrefix(line, "trojan://"):
				n, err = parseTrojanUri(line)
			}
			if err == nil && n.Name != "" {
				nodes = append(nodes, n)
			}
		}
		if len(nodes) > 0 {
			return dedupeNames(nodes), nil
		}
	}
	return nil, errors.New("not a Clash YAML and no parseable URI links found")
}

func uriName(u *url.URL, host string) string {
	if u.Fragment != "" {
		if s, err := url.PathUnescape(u.Fragment); err == nil && s != "" {
			return s
		}
		return u.Fragment
	}
	return host
}

func parseVLESSUri(line string) (Node, error) {
	u, err := url.Parse(line)
	if err != nil {
		return Node{}, err
	}
	host, port := u.Hostname(), uriPort(u)
	q := u.Query()
	typ := strings.ToLower(q.Get("type"))
	if typ != "" && typ != "tcp" && typ != "raw" {
		return Node{}, errors.New("unsupported transport")
	}
	n := Node{
		Name:    uriName(u, u.Host),
		Type:    "vless",
		Server:  host,
		Port:    port,
		UUID:    u.User.Username(),
		Flow:    q.Get("flow"),
		SNI:     firstNonEmpty(q.Get("sni"), q.Get("peer")),
		Network: "tcp",
	}
	switch strings.ToLower(q.Get("security")) {
	case "reality":
		n.RealityPublicKey = q.Get("pbk")
		n.RealityShortID = q.Get("sid")
		if n.RealityPublicKey == "" || n.SNI == "" {
			return Node{}, errors.New("incomplete reality parameters")
		}
	case "tls":
		n.SNI = firstNonEmpty(n.SNI, host)
	default:
		return Node{}, errors.New("plaintext vless is not supported")
	}
	if b, err := strconv.ParseBool(q.Get("allowInsecure")); err == nil {
		n.SkipCertVerify = b
	}
	return n, nil
}

func parseAnyTLSUri(line string) (Node, error) {
	u, err := url.Parse(line)
	if err != nil {
		return Node{}, err
	}
	if u.User == nil {
		return Node{}, errors.New("missing password")
	}
	pass := u.User.Username()
	if pw, ok := u.User.Password(); ok && pass == "" {
		pass = pw
	}
	q := u.Query()
	n := Node{
		Name:   uriName(u, u.Host),
		Type:   "anytls",
		Server: u.Hostname(),
		Port:   uriPort(u),
		Password: pass,
		SNI:    firstNonEmpty(q.Get("sni"), q.Get("peer"), u.Hostname()),
	}
	if n.Password == "" || n.Port <= 0 {
		return Node{}, errors.New("incomplete anytls link")
	}
	if q.Get("insecure") == "1" || q.Get("allowInsecure") == "1" {
		n.SkipCertVerify = true
	}
	return n, nil
}

func parseTrojanUri(line string) (Node, error) {
	u, err := url.Parse(line)
	if err != nil {
		return Node{}, err
	}
	if u.User == nil {
		return Node{}, errors.New("missing password")
	}
	q := u.Query()
	n := Node{
		Name:     uriName(u, u.Host),
		Type:     "trojan",
		Server:   u.Hostname(),
		Port:     uriPort(u),
		Password: u.User.Username(),
		SNI:      firstNonEmpty(q.Get("sni"), q.Get("peer"), u.Hostname()),
	}
	if n.Password == "" || n.Port <= 0 {
		return Node{}, errors.New("incomplete trojan link")
	}
	if q.Get("allowInsecure") == "1" || q.Get("allowInsecure") == "true" {
		n.SkipCertVerify = true
	}
	return n, nil
}

func uriPort(u *url.URL) int {
	p, _ := strconv.Atoi(u.Port())
	return p
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.Itoa(int(x))
	default:
		return ""
	}
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case uint64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func toBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(x)
		return b
	default:
		return false
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// nodeSummaries is what the UI receives; it never includes credentials.
type nodeSummary struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server"`
	Port   int    `json:"port"`
	Detail string `json:"detail"`
}

func summarize(nodes []Node) []nodeSummary {
	out := make([]nodeSummary, 0, len(nodes))
	for _, n := range nodes {
		detail := "TLS"
		if n.Type == "vless" {
			if n.RealityPublicKey != "" {
				detail = "Reality"
			}
			if n.Flow != "" {
				detail += " with Vision"
			}
		} else if n.Type == "anytls" {
			detail = "TLS with padding"
		}
		out = append(out, nodeSummary{Name: n.Name, Type: n.Type, Server: n.Server, Port: n.Port, Detail: detail})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
