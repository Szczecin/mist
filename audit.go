package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type auditFinding struct {
	Severity string   `json:"severity"` // high | medium | low | info
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Nodes    []string `json:"nodes,omitempty"`
}

type auditTLSResult struct {
	Name       string `json:"name"`
	Type       string `json:"type,omitempty"`
	Server     string `json:"server"`
	Port       int    `json:"port"`
	SNI        string `json:"sni,omitempty"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	TLSVersion string `json:"tls_version,omitempty"`
	ALPN       string `json:"alpn,omitempty"`
	Subject    string `json:"subject,omitempty"`
	Issuer     string `json:"issuer,omitempty"`
	NotAfter   int64  `json:"not_after,omitempty"`
	DaysLeft   int    `json:"days_left,omitempty"`
	SelfSigned bool   `json:"self_signed"`
	HostnameOK bool   `json:"hostname_ok"`
	ChainOK    bool   `json:"chain_ok"`
	SkipVerify bool   `json:"skip_verify"`
}

type auditReport struct {
	NodeCount     int              `json:"node_count"`
	EndpointCount int              `json:"endpoint_count"`
	SNICount      int              `json:"sni_count"`
	Severity      map[string]int   `json:"severity"`
	Findings      []auditFinding   `json:"findings"`
	TLSChecks     []auditTLSResult `json:"tls_checks,omitempty"`
	GeneratedAt   int64            `json:"generated_at"`
}

func (r *auditReport) add(sev, code, title, detail string, nodes []string) {
	if len(nodes) > 24 {
		nodes = append(append([]string{}, nodes[:24]...), fmt.Sprintf("+%d", len(nodes)-24))
	}
	r.Findings = append(r.Findings, auditFinding{Severity: sev, Code: code, Title: title, Detail: detail, Nodes: nodes})
	r.Severity[sev]++
}

var auditSeverityRank = map[string]int{"high": 0, "medium": 1, "low": 2, "info": 3}

func auditTLSVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	}
	return fmt.Sprintf("0x%04x", v)
}

func auditProfile(p *Profile, tlsChecks []auditTLSResult) auditReport {
	rep := auditReport{
		Severity:    map[string]int{"high": 0, "medium": 0, "low": 0, "info": 0},
		TLSChecks:   tlsChecks,
		GeneratedAt: time.Now().Unix(),
	}
	if p == nil {
		return rep
	}
	rep.NodeCount = len(p.Nodes)
	if len(p.Nodes) == 0 {
		return rep
	}
	stdPorts := map[int]bool{443: true, 8443: true, 2053: true, 2083: true, 2087: true, 2096: true}
	endpointNodes := map[string][]string{}
	portNodes := map[int][]string{}
	sniEndpoints := map[string]map[string]bool{}
	sniCount := map[string]int{}
	var ipNodes, noSNI, skipVerify, fpOverride []string
	for _, n := range p.Nodes {
		key := fmt.Sprintf("%s:%d", n.Server, n.Port)
		endpointNodes[key] = append(endpointNodes[key], n.Name)
		portNodes[n.Port] = append(portNodes[n.Port], n.Name)
		if net.ParseIP(n.Server) != nil {
			ipNodes = append(ipNodes, n.Name)
		}
		if sni := strings.TrimSpace(n.SNI); sni == "" {
			noSNI = append(noSNI, n.Name)
		} else {
			sniCount[sni]++
			if sniEndpoints[sni] == nil {
				sniEndpoints[sni] = map[string]bool{}
			}
			sniEndpoints[sni][key] = true
		}
		if n.SkipCertVerify {
			skipVerify = append(skipVerify, n.Name)
		}
		if fp := strings.TrimSpace(n.Fingerprint); fp != "" && fp != "chrome159" && fp != "chrome" {
			fpOverride = append(fpOverride, n.Name)
		}
	}
	rep.EndpointCount = len(endpointNodes)
	rep.SNICount = len(sniCount)

	var shared []string
	maxShare := 0
	for key, names := range endpointNodes {
		if len(names) > maxShare {
			maxShare = len(names)
		}
		if len(names) >= 2 {
			shared = append(shared, fmt.Sprintf("%s ×%d", key, len(names)))
		}
	}
	sort.Strings(shared)
	if len(shared) > 0 {
		sev := "low"
		if maxShare >= 3 {
			sev = "medium"
		}
		if len(shared) > 8 {
			shared = append(shared[:8], "…")
		}
		rep.add(sev, "shared_endpoint", "Shared entry endpoint", strings.Join(shared, ", "), nil)
	}

	var badPorts []string
	var badPortNodes []string
	for port, names := range portNodes {
		if !stdPorts[port] {
			badPorts = append(badPorts, fmt.Sprintf("%d ×%d", port, len(names)))
			badPortNodes = append(badPortNodes, names...)
		}
	}
	sort.Strings(badPorts)
	if len(badPorts) > 0 {
		rep.add("medium", "nonstandard_port", "Non-standard entry port", strings.Join(badPorts, ", "), badPortNodes)
	}
	if len(ipNodes) > 0 {
		rep.add("medium", "ip_literal", "IP-literal server address", fmt.Sprintf("%d nodes", len(ipNodes)), ipNodes)
	}
	if len(noSNI) > 0 {
		rep.add("medium", "missing_sni", "Missing SNI", fmt.Sprintf("%d nodes", len(noSNI)), noSNI)
	}
	if len(skipVerify) > 0 {
		rep.add("medium", "skip_verify", "Certificate verification disabled", fmt.Sprintf("%d nodes", len(skipVerify)), skipVerify)
	}

	type sniShare struct {
		sni string
		n   int
	}
	var shares []sniShare
	for sni, eps := range sniEndpoints {
		if len(eps) >= 3 {
			shares = append(shares, sniShare{sni, len(eps)})
		}
	}
	sort.Slice(shares, func(i, j int) bool {
		if shares[i].n != shares[j].n {
			return shares[i].n > shares[j].n
		}
		return shares[i].sni < shares[j].sni
	})
	if len(shares) > 0 {
		var parts []string
		for i, s := range shares {
			if i >= 4 {
				parts = append(parts, "…")
				break
			}
			parts = append(parts, fmt.Sprintf("%s ×%d", s.sni, s.n))
		}
		rep.add("low", "shared_sni", "Camouflage SNI reused across endpoints", strings.Join(parts, ", "), nil)
	}
	if len(fpOverride) > 0 {
		rep.add("info", "weak_fingerprint", "Non-Chrome TLS fingerprint override", fmt.Sprintf("%d nodes", len(fpOverride)), fpOverride)
	}

	// Findings derived from the TLS checks.
	var selfSigned, untrusted, hostnameBad, expired, expiring, failed []string
	var firstErr string
	for _, c := range tlsChecks {
		if !c.OK {
			failed = append(failed, c.Name)
			if firstErr == "" {
				firstErr = c.Error
			}
			continue
		}
		if c.SelfSigned {
			selfSigned = append(selfSigned, c.Name)
		} else if !c.ChainOK {
			untrusted = append(untrusted, c.Name)
		}
		if !c.HostnameOK {
			hostnameBad = append(hostnameBad, c.Name)
		}
		if c.DaysLeft < 0 {
			expired = append(expired, c.Name)
		} else if c.DaysLeft <= 21 {
			expiring = append(expiring, c.Name)
		}
	}
	if len(selfSigned) > 0 {
		rep.add("high", "self_signed", "Self-signed certificate", fmt.Sprintf("%d nodes", len(selfSigned)), selfSigned)
	}
	if len(untrusted) > 0 {
		rep.add("high", "untrusted_cert", "Certificate chain not trusted", fmt.Sprintf("%d nodes", len(untrusted)), untrusted)
	}
	if len(hostnameBad) > 0 {
		rep.add("high", "hostname_mismatch", "Certificate does not match SNI/host", fmt.Sprintf("%d nodes", len(hostnameBad)), hostnameBad)
	}
	if len(expired) > 0 {
		rep.add("high", "cert_expired", "Certificate expired", fmt.Sprintf("%d nodes", len(expired)), expired)
	}
	if len(expiring) > 0 {
		rep.add("medium", "cert_expiring", "Certificate expires soon", fmt.Sprintf("%d nodes (≤21 days)", len(expiring)), expiring)
	}
	if len(failed) > 0 {
		rep.add("medium", "tls_error", "TLS handshake failed", firstErr, failed)
	}
	sort.SliceStable(rep.Findings, func(i, j int) bool {
		return auditSeverityRank[rep.Findings[i].Severity] < auditSeverityRank[rep.Findings[j].Severity]
	})
	return rep
}

func checkNodeTLS(ctx context.Context, n Node) auditTLSResult {
	res := auditTLSResult{Name: n.Name, Type: n.Type, Server: n.Server, Port: n.Port, SNI: n.SNI, SkipVerify: n.SkipCertVerify}
	addr := net.JoinHostPort(n.Server, fmt.Sprint(n.Port))
	d := net.Dialer{Timeout: 6 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	tc := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, ServerName: strings.TrimSpace(n.SNI), NextProtos: []string{"h2", "http/1.1"}})
	if err := tc.HandshakeContext(ctx); err != nil {
		res.Error = err.Error()
		return res
	}
	cs := tc.ConnectionState()
	res.OK = true
	res.TLSVersion = auditTLSVersionName(cs.Version)
	res.ALPN = cs.NegotiatedProtocol
	if len(cs.PeerCertificates) > 0 {
		leaf := cs.PeerCertificates[0]
		res.Subject = leaf.Subject.CommonName
		res.Issuer = leaf.Issuer.CommonName
		res.NotAfter = leaf.NotAfter.Unix()
		res.DaysLeft = int(time.Until(leaf.NotAfter).Hours() / 24)
		res.SelfSigned = leaf.CheckSignatureFrom(leaf) == nil
		verifyName := res.SNI
		if verifyName == "" {
			verifyName = n.Server
		}
		res.HostnameOK = leaf.VerifyHostname(verifyName) == nil
		inter := x509.NewCertPool()
		for _, c := range cs.PeerCertificates[1:] {
			inter.AddCert(c)
		}
		_, verr := leaf.Verify(x509.VerifyOptions{
			DNSName:       verifyName,
			Intermediates: inter,
			KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		})
		var hostErr x509.HostnameError
		res.ChainOK = verr == nil || errors.As(verr, &hostErr)
	}
	return res
}

func auditCheckNodes(ctx context.Context, nodes []Node) []auditTLSResult {
	type tlsKey struct {
		addr, sni string
	}
	type target struct {
		key  tlsKey
		name string
		node Node
	}
	// One TLS handshake per unique endpoint+SNI; nodes sharing it reuse the result.
	base := map[tlsKey]auditTLSResult{}
	targets := make([]target, 0, len(nodes))
	for _, n := range nodes {
		k := tlsKey{net.JoinHostPort(n.Server, fmt.Sprint(n.Port)), strings.TrimSpace(n.SNI)}
		targets = append(targets, target{key: k, name: n.Name, node: n})
		if _, ok := base[k]; !ok {
			base[k] = auditTLSResult{}
		}
	}
	uniq := map[tlsKey]Node{}
	for _, tg := range targets {
		if _, ok := uniq[tg.key]; !ok {
			uniq[tg.key] = tg.node
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for k, n := range uniq {
		wg.Add(1)
		go func(k tlsKey, n Node) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res := checkNodeTLS(ctx, n)
			mu.Lock()
			base[k] = res
			mu.Unlock()
		}(k, n)
	}
	wg.Wait()
	out := make([]auditTLSResult, 0, len(targets))
	for _, tg := range targets {
		res := base[tg.key]
		res.Name = tg.name
		res.Type = tg.node.Type
		out = append(out, res)
	}
	return out
}

func (a *App) handleAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	a.mu.Lock()
	p := a.profile
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, auditProfile(p, nil))
}

func (a *App) handleAuditTLS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Names []string `json:"names"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	a.mu.Lock()
	p := a.profile
	a.mu.Unlock()
	if p == nil || len(p.Nodes) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("no nodes to audit"))
		return
	}
	nodes := p.Nodes
	if len(req.Names) > 0 {
		want := map[string]bool{}
		for _, n := range req.Names {
			want[n] = true
		}
		var picked []Node
		for _, n := range nodes {
			if want[n.Name] {
				picked = append(picked, n)
			}
		}
		if len(picked) > 0 {
			nodes = picked
		}
	}
	if len(nodes) > 120 {
		nodes = nodes[:120]
	}
	checks := auditCheckNodes(r.Context(), nodes)
	writeJSON(w, http.StatusOK, auditProfile(p, checks))
}
