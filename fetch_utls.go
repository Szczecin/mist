//go:build with_utls

package main

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	sbtls "github.com/sagernet/sing-box/common/tls"
	utls "github.com/metacubex/utls"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

const (
	maxSubBody = 32 << 20

	// Values captured from a real Chrome 159 (Windows) HTTP/2 request.
	chromeSecCHUA      = `"Google Chrome";v="159", "Not/A)Brand";v="8", "Chromium";v="159"`
	chromeAccept       = "text/html,application/xhtml+xml,application/xml;q=0.9,image/jxl,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7"
	chromeAcceptEncode = "gzip, deflate, br, zstd"
)

var (
	sharedSubOnce      sync.Once
	sharedSubTransport http.RoundTripper
)

// defaultSubscriptionTransport returns the process-wide transport used for
// subscription fetches so pooled connections and TLS/H2 state survive across
// updates instead of being recreated for every request.
func defaultSubscriptionTransport() http.RoundTripper {
	sharedSubOnce.Do(func() { sharedSubTransport = newSubscriptionTransport() })
	return sharedSubTransport
}

// subscriptionTransport fetches subscriptions with the same browser persona
// as the tunnel nodes: chrome159 uTLS ClientHello, Chrome's HTTP/2 SETTINGS /
// WINDOW_UPDATE / HEADERS priority pattern and header order (or the matching
// HTTP/1.1 request when the server does not negotiate h2), through direct
// connections, HTTP/HTTPS CONNECT proxies or SOCKS5 proxies. Connections are
// kept alive and reused (including HTTP/2 streams and persistent HPACK
// state) within an idle window.
type subscriptionTransport struct {
	proxyFunc func(*http.Request) (*url.URL, error)
	roots     *x509.CertPool
	wrapConn  func(net.Conn) net.Conn // test hook, applied after the target TLS handshake
	plainHTTP *http.Transport
	idleTTL   time.Duration

	mu     sync.Mutex
	h2Pool map[poolKey][]*h2Conn
	h1Pool map[poolKey][]*h1Conn
}

type poolKey struct {
	proxy string
	addr  string
}

func newSubscriptionTransport() http.RoundTripper {
	return &subscriptionTransport{
		proxyFunc: http.ProxyFromEnvironment,
		idleTTL:   60 * time.Second,
		h2Pool:    make(map[poolKey][]*h2Conn),
		h1Pool:    make(map[poolKey][]*h1Conn),
		plainHTTP: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ResponseHeaderTimeout: 45 * time.Second,
			TLSHandshakeTimeout:   20 * time.Second,
		},
	}
}

func supportedProxyScheme(s string) bool {
	switch strings.ToLower(s) {
	case "http", "https", "socks5", "socks5h":
		return true
	}
	return false
}

func (t *subscriptionTransport) proxyFor(req *http.Request) (*url.URL, error) {
	if t.proxyFunc != nil {
		return t.proxyFunc(req)
	}
	return http.ProxyFromEnvironment(req)
}

func (t *subscriptionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return t.plainHTTP.RoundTrip(req)
	}
	proxyURL, err := t.proxyFor(req)
	if err != nil {
		return nil, err
	}
	if proxyURL != nil && !supportedProxyScheme(proxyURL.Scheme) {
		// Unknown proxy schemes fall back to the standard library transport so
		// the fetch still works (with Go's TLS fingerprint).
		return t.plainHTTP.RoundTrip(req)
	}
	key := poolKey{addr: req.URL.Host}
	if proxyURL != nil {
		key.proxy = proxyURL.String()
	}
	ctx := req.Context()

	// Try an idle pooled connection first; if it turns out to be dead (server
	// closed it / sent GOAWAY) fall through to a fresh connection once.
	if h := t.popH2(key); h != nil {
		resp, err := h.roundTrip(ctx, req)
		if err == nil {
			t.putH2(key, h)
			resp.Request = req
			return resp, nil
		}
		h.close()
		if ctx.Err() != nil {
			return nil, err
		}
	}
	if h := t.popH1(key); h != nil {
		resp, err := h.roundTrip(ctx, req)
		if err == nil {
			if !resp.Close {
				t.putH1(key, h)
			} else {
				h.close()
			}
			resp.Request = req
			return resp, nil
		}
		h.close()
		if ctx.Err() != nil {
			return nil, err
		}
	}

	conn, proto, err := t.dialHTTPS(ctx, req, proxyURL)
	if err != nil {
		return nil, err
	}
	if proto == "h2" {
		h, err := newH2Conn(key, conn)
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		resp, err := h.roundTrip(ctx, req)
		if err != nil {
			h.close()
			return nil, err
		}
		t.putH2(key, h)
		resp.Request = req
		return resp, nil
	}
	h := newH1Conn(key, conn)
	resp, err := h.roundTrip(ctx, req)
	if err != nil {
		h.close()
		return nil, err
	}
	if !resp.Close {
		t.putH1(key, h)
	} else {
		h.close()
	}
	resp.Request = req
	return resp, nil
}

// CloseIdleConnections closes every pooled connection.
func (t *subscriptionTransport) CloseIdleConnections() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, list := range t.h2Pool {
		for _, h := range list {
			h.close()
		}
		delete(t.h2Pool, k)
	}
	for k, list := range t.h1Pool {
		for _, h := range list {
			h.close()
		}
		delete(t.h1Pool, k)
	}
}

func (t *subscriptionTransport) ttl() time.Duration {
	if t.idleTTL > 0 {
		return t.idleTTL
	}
	return 60 * time.Second
}

func (t *subscriptionTransport) popH2(key poolKey) *h2Conn {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.h2Pool[key]
	now := time.Now()
	for len(list) > 0 {
		h := list[len(list)-1]
		list = list[:len(list)-1]
		if h.closed || now.Sub(h.idleSince) > t.ttl() {
			h.close()
			continue
		}
		if len(list) == 0 {
			delete(t.h2Pool, key)
		} else {
			t.h2Pool[key] = list
		}
		return h
	}
	delete(t.h2Pool, key)
	return nil
}

func (t *subscriptionTransport) putH2(key poolKey, h *h2Conn) {
	if h.closed {
		h.close()
		return
	}
	h.idleSince = time.Now()
	t.mu.Lock()
	t.h2Pool[key] = append(t.h2Pool[key], h)
	t.mu.Unlock()
	time.AfterFunc(t.ttl()+time.Second, t.expireIdle)
}

func (t *subscriptionTransport) popH1(key poolKey) *h1Conn {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.h1Pool[key]
	now := time.Now()
	for len(list) > 0 {
		h := list[len(list)-1]
		list = list[:len(list)-1]
		if h.closed || now.Sub(h.idleSince) > t.ttl() {
			h.close()
			continue
		}
		if len(list) == 0 {
			delete(t.h1Pool, key)
		} else {
			t.h1Pool[key] = list
		}
		return h
	}
	delete(t.h1Pool, key)
	return nil
}

func (t *subscriptionTransport) putH1(key poolKey, h *h1Conn) {
	if h.closed {
		h.close()
		return
	}
	h.idleSince = time.Now()
	t.mu.Lock()
	t.h1Pool[key] = append(t.h1Pool[key], h)
	t.mu.Unlock()
	time.AfterFunc(t.ttl()+time.Second, t.expireIdle)
}

func (t *subscriptionTransport) expireIdle() {
	now := time.Now()
	ttl := t.ttl()
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, list := range t.h2Pool {
		keep := list[:0]
		for _, h := range list {
			if h.closed || now.Sub(h.idleSince) > ttl {
				h.close()
				continue
			}
			keep = append(keep, h)
		}
		if len(keep) == 0 {
			delete(t.h2Pool, k)
		} else {
			t.h2Pool[k] = keep
		}
	}
	for k, list := range t.h1Pool {
		keep := list[:0]
		for _, h := range list {
			if h.closed || now.Sub(h.idleSince) > ttl {
				h.close()
				continue
			}
			keep = append(keep, h)
		}
		if len(keep) == 0 {
			delete(t.h1Pool, k)
		} else {
			t.h1Pool[k] = keep
		}
	}
}

// bufferedConn preserves bytes already buffered while reading a proxy
// response before handing the connection to the next protocol layer.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// dialHTTPS establishes the raw connection (optionally through a proxy
// tunnel) and performs the chrome159 uTLS handshake with the target.
func (t *subscriptionTransport) dialHTTPS(ctx context.Context, req *http.Request, proxyURL *url.URL) (net.Conn, string, error) {
	raw, err := t.dialThroughProxy(ctx, req, proxyURL)
	if err != nil {
		return nil, "", err
	}
	uconn, err := t.handshakeUTLS(ctx, raw, req.URL.Hostname(), nil)
	if err != nil {
		_ = raw.Close()
		return nil, "", err
	}
	var conn net.Conn = uconn
	if t.wrapConn != nil {
		conn = t.wrapConn(conn)
	}
	return conn, uconn.ConnectionState().NegotiatedProtocol, nil
}

// handshakeUTLS runs a chrome159 ClientHello handshake on raw. When alpn is
// non-nil the ALPN offer is replaced (used for the HTTP/1.1 CONNECT hop to an
// HTTPS proxy) and ALPS extensions are dropped so the hello stays coherent.
func (t *subscriptionTransport) handshakeUTLS(ctx context.Context, raw net.Conn, serverName string, alpn []string) (*utls.UConn, error) {
	spec := sbtls.MistChrome159Spec()
	if spec == nil {
		return nil, errors.New("failed to build chrome159 ClientHello")
	}
	if len(alpn) > 0 {
		var exts []utls.TLSExtension
		for _, ext := range spec.Extensions {
			switch e := ext.(type) {
			case *utls.ALPNExtension:
				e.AlpnProtocols = append([]string{}, alpn...)
				exts = append(exts, e)
			case *utls.ApplicationSettingsExtension, *utls.ApplicationSettingsExtensionNew:
				// ALPS advertises h2 settings; drop it when only http/1.1 is offered.
			default:
				exts = append(exts, ext)
			}
		}
		spec.Extensions = exts
	}
	cfg := &utls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12}
	if t.roots != nil {
		cfg.RootCAs = t.roots
	}
	uconn := utls.UClient(raw, cfg, utls.HelloCustom)
	if err := uconn.ApplyPreset(spec); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if err := uconn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return uconn, nil
}

// dialThroughProxy returns a TCP connection to the request target, tunneling
// through HTTP, HTTPS (TLS to proxy), SOCKS5 or SOCKS5h proxies when set.
func (t *subscriptionTransport) dialThroughProxy(ctx context.Context, req *http.Request, proxyURL *url.URL) (net.Conn, error) {
	target := req.URL.Host
	if _, _, err := net.SplitHostPort(target); err != nil {
		target = net.JoinHostPort(target, "443")
	}
	d := &net.Dialer{Timeout: 15 * time.Second}
	if proxyURL == nil {
		return d.DialContext(ctx, "tcp", target)
	}
	switch strings.ToLower(proxyURL.Scheme) {
	case "http", "https":
		return t.dialHTTPConnect(ctx, d, proxyURL, target)
	case "socks5", "socks5h":
		host := req.URL.Hostname()
		_, port, _ := net.SplitHostPort(target)
		return t.dialSOCKS5(ctx, d, proxyURL, host, port)
	}
	return nil, fmt.Errorf("unsupported proxy scheme %q for subscription fetch", proxyURL.Scheme)
}

func (t *subscriptionTransport) dialHTTPConnect(ctx context.Context, d *net.Dialer, proxyURL *url.URL, target string) (net.Conn, error) {
	scheme := strings.ToLower(proxyURL.Scheme)
	paddr := proxyURL.Host
	if _, _, err := net.SplitHostPort(paddr); err != nil {
		if scheme == "https" {
			paddr = net.JoinHostPort(paddr, "443")
		} else {
			paddr = net.JoinHostPort(paddr, "80")
		}
	}
	raw, err := d.DialContext(ctx, "tcp", paddr)
	if err != nil {
		return nil, err
	}
	var conn net.Conn = raw
	if scheme == "https" {
		uconn, err := t.handshakeUTLS(ctx, raw, proxyURL.Hostname(), []string{"http/1.1"})
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		conn = uconn
	}
	deadline := time.Now().Add(20 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	var b strings.Builder
	fmt.Fprintf(&b, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Connection: Keep-Alive\r\n", target, target)
	if user := proxyURL.User; user != nil {
		pass, _ := user.Password()
		cred := base64.StdEncoding.EncodeToString([]byte(user.Username() + ":" + pass))
		fmt.Fprintf(&b, "Proxy-Authorization: Basic %s\r\n", cred)
	}
	b.WriteString("\r\n")
	if _, err := io.WriteString(conn, b.String()); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("proxy CONNECT failed: %s", resp.Status)
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

func (t *subscriptionTransport) dialSOCKS5(ctx context.Context, d *net.Dialer, proxyURL *url.URL, host, port string) (net.Conn, error) {
	paddr := proxyURL.Host
	if _, _, err := net.SplitHostPort(paddr); err != nil {
		paddr = net.JoinHostPort(paddr, "1080")
	}
	raw, err := d.DialContext(ctx, "tcp", paddr)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(20 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = raw.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	fail := func(err error) (net.Conn, error) {
		stop()
		_ = raw.Close()
		return nil, err
	}

	var methods []byte
	if proxyURL.User != nil {
		methods = []byte{0x00, 0x02}
	} else {
		methods = []byte{0x00}
	}
	greeting := append([]byte{0x05, byte(len(methods))}, methods...)
	if _, err := raw.Write(greeting); err != nil {
		return fail(err)
	}
	var sel [2]byte
	if _, err := io.ReadFull(raw, sel[:]); err != nil {
		return fail(err)
	}
	if sel[0] != 0x05 {
		return fail(errors.New("SOCKS5 proxy sent an invalid version"))
	}
	switch sel[1] {
	case 0x00:
		// no authentication
	case 0x02:
		if proxyURL.User == nil {
			return fail(errors.New("SOCKS5 proxy requires authentication"))
		}
		user := proxyURL.User.Username()
		pass, _ := proxyURL.User.Password()
		if len(user) > 255 || len(pass) > 255 {
			return fail(errors.New("SOCKS5 credentials too long"))
		}
		msg := []byte{0x01, byte(len(user))}
		msg = append(msg, user...)
		msg = append(msg, byte(len(pass)))
		msg = append(msg, pass...)
		if _, err := raw.Write(msg); err != nil {
			return fail(err)
		}
		var auth [2]byte
		if _, err := io.ReadFull(raw, auth[:]); err != nil {
			return fail(err)
		}
		if auth[1] != 0x00 {
			return fail(errors.New("SOCKS5 authentication failed"))
		}
	case 0xFF:
		return fail(errors.New("SOCKS5 proxy rejected all authentication methods"))
	default:
		return fail(fmt.Errorf("SOCKS5 proxy selected unsupported auth method 0x%02x", sel[1]))
	}

	reqBytes := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			reqBytes = append(reqBytes, 0x01)
			reqBytes = append(reqBytes, v4...)
		} else {
			reqBytes = append(reqBytes, 0x04)
			reqBytes = append(reqBytes, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return fail(errors.New("SOCKS5 target hostname too long"))
		}
		reqBytes = append(reqBytes, 0x03, byte(len(host)))
		reqBytes = append(reqBytes, host...)
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 0 || portNum > 65535 {
		return fail(errors.New("invalid target port for SOCKS5"))
	}
	reqBytes = append(reqBytes, byte(portNum>>8), byte(portNum))
	if _, err := raw.Write(reqBytes); err != nil {
		return fail(err)
	}
	var hdr [4]byte
	if _, err := io.ReadFull(raw, hdr[:]); err != nil {
		return fail(err)
	}
	if hdr[0] != 0x05 {
		return fail(errors.New("SOCKS5 proxy sent an invalid reply"))
	}
	if hdr[1] != 0x00 {
		return fail(fmt.Errorf("SOCKS5 CONNECT failed with reply code 0x%02x", hdr[1]))
	}
	var skip int
	switch hdr[3] {
	case 0x01:
		skip = 4 + 2
	case 0x04:
		skip = 16 + 2
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(raw, l[:]); err != nil {
			return fail(err)
		}
		skip = int(l[0]) + 2
	default:
		return fail(errors.New("SOCKS5 proxy sent an invalid address type"))
	}
	if _, err := io.ReadFull(raw, make([]byte, skip)); err != nil {
		return fail(err)
	}
	if !stop() {
		_ = raw.Close()
		return nil, ctx.Err()
	}
	_ = raw.SetDeadline(time.Time{})
	return raw, nil
}

type headerKV struct{ name, value string }

func requestUserAgent(req *http.Request) string {
	ua := strings.TrimSpace(req.Header.Get("User-Agent"))
	if ua == "" {
		ua = defaultBrowserUA
	}
	return ua
}

func requestAcceptLanguage(req *http.Request) string {
	al := strings.TrimSpace(req.Header.Get("Accept-Language"))
	if al == "" {
		al = "zh-CN,zh;q=0.9,en;q=0.8"
	}
	return al
}

func requestAuthority(req *http.Request) string {
	host := req.URL.Hostname()
	if port := req.URL.Port(); port != "" && port != "443" {
		return net.JoinHostPort(host, port)
	}
	return host
}

// h2RequestHeaders returns the header list in Chrome 159's order.
func h2RequestHeaders(req *http.Request) []headerKV {
	ua := requestUserAgent(req)
	chrome := strings.Contains(ua, "Chrome/")
	hs := []headerKV{
		{":method", http.MethodGet},
		{":authority", requestAuthority(req)},
		{":scheme", "https"},
		{":path", req.URL.RequestURI()},
	}
	if chrome {
		hs = append(hs,
			headerKV{"sec-ch-ua", chromeSecCHUA},
			headerKV{"sec-ch-ua-mobile", "?0"},
			headerKV{"sec-ch-ua-platform", `"Windows"`},
		)
	}
	hs = append(hs,
		headerKV{"upgrade-insecure-requests", "1"},
		headerKV{"user-agent", ua},
		headerKV{"accept", chromeAccept},
		headerKV{"sec-fetch-site", "none"},
		headerKV{"sec-fetch-mode", "navigate"},
		headerKV{"sec-fetch-user", "?1"},
		headerKV{"sec-fetch-dest", "document"},
		headerKV{"accept-encoding", chromeAcceptEncode},
		headerKV{"accept-language", requestAcceptLanguage(req)},
		headerKV{"priority", "u=0, i"},
	)
	return hs
}

// h1RequestHeaders returns the header list in Chrome 159's HTTP/1.1 order.
func h1RequestHeaders(req *http.Request) []headerKV {
	ua := requestUserAgent(req)
	chrome := strings.Contains(ua, "Chrome/")
	hs := []headerKV{
		{"Host", requestAuthority(req)},
		{"Connection", "keep-alive"},
	}
	if chrome {
		hs = append(hs,
			headerKV{"sec-ch-ua", chromeSecCHUA},
			headerKV{"sec-ch-ua-mobile", "?0"},
			headerKV{"sec-ch-ua-platform", `"Windows"`},
		)
	}
	hs = append(hs,
		headerKV{"Upgrade-Insecure-Requests", "1"},
		headerKV{"User-Agent", ua},
		headerKV{"Accept", chromeAccept},
		headerKV{"Sec-Fetch-Site", "none"},
		headerKV{"Sec-Fetch-Mode", "navigate"},
		headerKV{"Sec-Fetch-User", "?1"},
		headerKV{"Sec-Fetch-Dest", "document"},
		headerKV{"Accept-Encoding", chromeAcceptEncode},
		headerKV{"Accept-Language", requestAcceptLanguage(req)},
	)
	return hs
}

// ---------------------------------------------------------------------------
// HTTP/2 connection with persistent state (HPACK encoder/decoder, stream IDs)
// so consecutive requests reuse the same connection and dynamic table.
// ---------------------------------------------------------------------------

type h2Conn struct {
	key          poolKey
	conn         net.Conn
	fr           *http2.Framer
	dec          *hpack.Decoder
	enc          *hpack.Encoder
	encBuf       bytes.Buffer
	decFields    []hpack.HeaderField
	nextStream   uint32
	encTableSize uint32
	idleSince    time.Time
	closed       bool
}

func newH2Conn(key poolKey, conn net.Conn) (*h2Conn, error) {
	h := &h2Conn{
		key:          key,
		conn:         conn,
		fr:           http2.NewFramer(conn, bufio.NewReader(conn)),
		nextStream:   1,
		encTableSize: 4096,
	}
	h.enc = hpack.NewEncoder(&h.encBuf)
	h.enc.SetMaxDynamicTableSize(4096)
	h.enc.SetMaxDynamicTableSizeLimit(4096)
	h.dec = hpack.NewDecoder(65536, func(hf hpack.HeaderField) {
		h.decFields = append(h.decFields, hf)
	})
	if _, err := io.WriteString(conn, http2.ClientPreface); err != nil {
		return nil, err
	}
	if err := h.fr.WriteSettings(
		http2.Setting{ID: http2.SettingHeaderTableSize, Val: 65536},
		http2.Setting{ID: http2.SettingEnablePush, Val: 0},
		http2.Setting{ID: http2.SettingInitialWindowSize, Val: 6291456},
		http2.Setting{ID: http2.SettingMaxHeaderListSize, Val: 262144},
	); err != nil {
		return nil, err
	}
	if err := h.fr.WriteWindowUpdate(0, 15663105); err != nil {
		return nil, err
	}
	return h, nil
}

func (h *h2Conn) close() {
	if h.closed && h.conn == nil {
		return
	}
	h.closed = true
	if h.conn != nil {
		_ = h.conn.Close()
	}
}

func (h *h2Conn) roundTrip(ctx context.Context, req *http.Request) (*http.Response, error) {
	if h.closed {
		return nil, errors.New("HTTP/2 connection closed")
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = h.conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = h.conn.Close() })
	defer stop()

	streamID := h.nextStream
	h.nextStream += 2
	h.encBuf.Reset()
	for _, kv := range h2RequestHeaders(req) {
		if err := h.enc.WriteField(hpack.HeaderField{Name: kv.name, Value: kv.value}); err != nil {
			h.closed = true
			return nil, err
		}
	}
	block := append([]byte(nil), h.encBuf.Bytes()...)
	if err := h.fr.WriteHeaders(http2.HeadersFrameParam{
		StreamID:      streamID,
		BlockFragment: block,
		EndStream:     true,
		EndHeaders:    true,
		Priority:      http2.PriorityParam{StreamDep: 0, Exclusive: true, Weight: 0xff},
	}); err != nil {
		h.closed = true
		return nil, err
	}

	var status int
	var header http.Header
	var body bytes.Buffer
	var headerBlock []byte
	gotFinal, endStream := false, false
	contStream := uint32(0)
	contMine := false
	finishBlock := func() error {
		if _, err := h.dec.Write(headerBlock); err != nil {
			return err
		}
		if err := h.dec.Close(); err != nil {
			return err
		}
		headerBlock = headerBlock[:0]
		code := 0
		m := make(http.Header)
		for _, hf := range h.decFields {
			if hf.Name == ":status" {
				code, _ = strconv.Atoi(hf.Value)
				continue
			}
			if strings.HasPrefix(hf.Name, ":") {
				continue
			}
			m.Add(hf.Name, hf.Value)
		}
		h.decFields = h.decFields[:0]
		if code == 0 {
			return errors.New("malformed HTTP/2 response: missing :status")
		}
		if code >= 100 && code < 200 && code != 101 {
			return nil // informational; wait for the final response
		}
		status = code
		header = m
		gotFinal = true
		return nil
	}
	received := 0
	for {
		frame, err := h.fr.ReadFrame()
		if err != nil {
			h.closed = true
			return nil, err
		}
		switch f := frame.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				if err := h.fr.WriteSettingsAck(); err != nil {
					h.closed = true
					return nil, err
				}
				_ = f.ForeachSetting(func(s http2.Setting) error {
					if s.ID == http2.SettingHeaderTableSize && s.Val < h.encTableSize {
						h.enc.SetMaxDynamicTableSize(s.Val)
						h.encTableSize = s.Val
					}
					return nil
				})
			}
		case *http2.PingFrame:
			if !f.IsAck() {
				if err := h.fr.WritePing(true, f.Data); err != nil {
					h.closed = true
					return nil, err
				}
			}
		case *http2.HeadersFrame:
			if f.StreamID == streamID {
				if f.StreamEnded() {
					endStream = true
				}
				headerBlock = append(headerBlock, f.HeaderBlockFragment()...)
				if f.HeadersEnded() {
					if err := finishBlock(); err != nil {
						h.closed = true
						return nil, err
					}
					contStream = 0
				} else {
					contStream = streamID
					contMine = true
				}
			} else if !f.HeadersEnded() {
				// Header block for another stream; skip its CONTINUATION frames.
				contStream = f.StreamID
				contMine = false
			}
		case *http2.ContinuationFrame:
			if contStream != 0 && f.StreamID == contStream {
				if contMine {
					headerBlock = append(headerBlock, f.HeaderBlockFragment()...)
				}
				if f.HeadersEnded() {
					if contMine {
						if err := finishBlock(); err != nil {
							h.closed = true
							return nil, err
						}
					}
					contStream = 0
					contMine = false
				}
			}
		case *http2.DataFrame:
			if f.StreamID != streamID {
				continue
			}
			data := f.Data()
			if body.Len()+len(data) > maxSubBody {
				h.closed = true
				return nil, errors.New("subscription response too large")
			}
			_, _ = body.Write(data)
			received += len(data)
			if f.StreamEnded() {
				endStream = true
			}
		case *http2.RSTStreamFrame:
			if f.StreamID == streamID {
				h.closed = true
				return nil, fmt.Errorf("HTTP/2 stream reset: %v", f.ErrCode)
			}
		case *http2.GoAwayFrame:
			h.closed = true
			if !(endStream && gotFinal) {
				return nil, errors.New("server sent GOAWAY")
			}
		}
		if endStream && gotFinal {
			break
		}
	}
	// Replenish the connection-level flow-control window so the connection
	// can be reused for further requests.
	if received > 0 && !h.closed {
		_ = h.fr.WriteWindowUpdate(0, uint32(received))
	}
	_ = h.conn.SetDeadline(time.Time{})
	h.idleSince = time.Now()

	resp := &http.Response{
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode:    status,
		Proto:         "HTTP/2.0",
		ProtoMajor:    2,
		ProtoMinor:    0,
		Header:        header,
		Body:          io.NopCloser(bytes.NewReader(body.Bytes())),
		ContentLength: int64(body.Len()),
		Request:       req,
	}
	if err := decodeResponseBody(resp, body.Bytes()); err != nil {
		h.closed = true
		return nil, err
	}
	return resp, nil
}

// ---------------------------------------------------------------------------
// HTTP/1.1 keep-alive connection
// ---------------------------------------------------------------------------

type h1Conn struct {
	key       poolKey
	conn      net.Conn
	br        *bufio.Reader
	idleSince time.Time
	closed    bool
}

func newH1Conn(key poolKey, conn net.Conn) *h1Conn {
	return &h1Conn{key: key, conn: conn, br: bufio.NewReader(conn)}
}

func (h *h1Conn) close() {
	if h.closed && h.conn == nil {
		return
	}
	h.closed = true
	if h.conn != nil {
		_ = h.conn.Close()
	}
}

// roundTrip writes a Chrome-ordered HTTP/1.1 request over the uTLS
// connection and buffers the response body so the connection can be reused.
func (h *h1Conn) roundTrip(ctx context.Context, req *http.Request) (*http.Response, error) {
	if h.closed {
		return nil, errors.New("HTTP/1.1 connection closed")
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = h.conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = h.conn.Close() })
	defer stop()
	var b strings.Builder
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\n", req.URL.RequestURI())
	for _, kv := range h1RequestHeaders(req) {
		b.WriteString(kv.name)
		b.WriteString(": ")
		b.WriteString(kv.value)
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	if _, err := io.WriteString(h.conn, b.String()); err != nil {
		h.closed = true
		return nil, err
	}
	resp, err := http.ReadResponse(h.br, req)
	if err != nil {
		h.closed = true
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubBody+1))
	_ = resp.Body.Close()
	if err != nil {
		h.closed = true
		return nil, err
	}
	if len(body) > maxSubBody {
		h.closed = true
		return nil, errors.New("subscription response too large")
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	if err := decodeResponseBody(resp, body); err != nil {
		h.closed = true
		return nil, err
	}
	_ = h.conn.SetDeadline(time.Time{})
	h.idleSince = time.Now()
	return resp, nil
}

// decodeResponseBody decodes gzip/deflate/br/zstd bodies and replaces the
// response body with the decoded bytes, mirroring Go's transparent gzip
// handling but for every content coding Chrome advertises.
func decodeResponseBody(resp *http.Response, body []byte) error {
	enc := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	if enc == "" || enc == "identity" {
		return nil
	}
	var decoded []byte
	var err error
	switch enc {
	case "gzip", "x-gzip":
		zr, zerr := gzip.NewReader(bytes.NewReader(body))
		if zerr != nil {
			return zerr
		}
		decoded, err = io.ReadAll(io.LimitReader(zr, maxSubBody))
		_ = zr.Close()
	case "deflate":
		if zr, zerr := zlib.NewReader(bytes.NewReader(body)); zerr == nil {
			decoded, err = io.ReadAll(io.LimitReader(zr, maxSubBody))
			_ = zr.Close()
		} else {
			decoded, err = io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(body)), maxSubBody))
		}
	case "br":
		decoded, err = io.ReadAll(io.LimitReader(brotli.NewReader(bytes.NewReader(body)), maxSubBody))
	case "zstd":
		zr, zerr := zstd.NewReader(bytes.NewReader(body))
		if zerr != nil {
			return zerr
		}
		decoded, err = io.ReadAll(io.LimitReader(zr, maxSubBody))
		zr.Close()
	default:
		return fmt.Errorf("unsupported content-encoding %q", enc)
	}
	if err != nil {
		return err
	}
	resp.Body = io.NopCloser(bytes.NewReader(decoded))
	resp.ContentLength = int64(len(decoded))
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("Content-Length")
	return nil
}
