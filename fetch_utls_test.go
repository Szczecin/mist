//go:build with_utls

package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

func subTestCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Mist Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	leafKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return cert, pool
}

type subTeeConn struct {
	net.Conn
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *subTeeConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.buf.Write(p)
	c.mu.Unlock()
	return c.Conn.Write(p)
}

func (c *subTeeConn) captured() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.buf.Bytes()...)
}

type subTLSServer struct {
	srv     *httptest.Server
	accepts *atomic.Int32
}

func subNewTLSServer(t *testing.T, cert tls.Certificate, h2 bool, handler http.Handler) *subTLSServer {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	if h2 {
		srv.EnableHTTP2 = true
	} else {
		srv.TLS.NextProtos = []string{"http/1.1"}
		srv.EnableHTTP2 = false
	}
	var accepts atomic.Int32
	srv.Config.ConnState = func(c net.Conn, s http.ConnState) {
		if s == http.StateNew {
			accepts.Add(1)
		}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return &subTLSServer{srv: srv, accepts: &accepts}
}

func subNewTransport(pool *x509.CertPool, proxy func(*http.Request) (*url.URL, error), tee **subTeeConn) *subscriptionTransport {
	tr := &subscriptionTransport{
		proxyFunc: proxy,
		roots:     pool,
		idleTTL:   60 * time.Second,
		h2Pool:    map[poolKey][]*h2Conn{},
		h1Pool:    map[poolKey][]*h1Conn{},
		plainHTTP: &http.Transport{},
	}
	if tee != nil {
		tr.wrapConn = func(c net.Conn) net.Conn {
			tc := &subTeeConn{Conn: c}
			*tee = tc
			return tc
		}
	}
	return tr
}

func subNoProxy(*http.Request) (*url.URL, error) { return nil, nil }

func TestSubscriptionHTTP2FramesAndReuse(t *testing.T) {
	cert, pool := subTestCert(t)
	plain := []byte("proxies:\n  - name: test\n    type: trojan\n    server: example.com\n    port: 443\n    password: p\n")
	var gz bytes.Buffer
	gw := gzip.NewWriter(&gz)
	_, _ = gw.Write(plain)
	_ = gw.Close()
	var br bytes.Buffer
	bw := brotli.NewWriter(&br)
	_, _ = bw.Write(plain)
	_ = bw.Close()
	var zb bytes.Buffer
	zw := zlib.NewWriter(&zb)
	_, _ = zw.Write(plain)
	_ = zw.Close()
	zenc, _ := zstd.NewWriter(nil)
	zs := zenc.EncodeAll(plain, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(gz.Bytes())
		case "/br":
			w.Header().Set("Content-Encoding", "br")
			_, _ = w.Write(br.Bytes())
		case "/zstd":
			w.Header().Set("Content-Encoding", "zstd")
			_, _ = w.Write(zs)
		case "/deflate":
			w.Header().Set("Content-Encoding", "deflate")
			_, _ = w.Write(zb.Bytes())
		default:
			_, _ = w.Write(plain)
		}
	})

	hs2 := subNewTLSServer(t, cert, true, handler)
	var tee *subTeeConn
	tr := subNewTransport(pool, subNoProxy, &tee)
	client := &http.Client{Timeout: 15 * time.Second, Transport: tr}
	req, _ := http.NewRequest("GET", hs2.srv.URL+"/sub", nil)
	req.Header.Set("User-Agent", defaultBrowserUA)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("h2 fetch: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.Proto != "HTTP/2.0" || resp.StatusCode != 200 || !bytes.Equal(body, plain) {
		t.Fatalf("h2 first response wrong: %s %d", resp.Proto, resp.StatusCode)
	}
	wire := tee.captured()
	if !bytes.HasPrefix(wire, []byte(http2.ClientPreface)) {
		t.Fatalf("missing H2 preface")
	}
	fr := http2.NewFramer(io.Discard, bytes.NewReader(wire[len(http2.ClientPreface):]))
	f1, _ := fr.ReadFrame()
	sf, ok := f1.(*http2.SettingsFrame)
	if !ok {
		t.Fatalf("frame1 not SETTINGS: %T", f1)
	}
	var ids []http2.SettingID
	if err := sf.ForeachSetting(func(s http2.Setting) error { ids = append(ids, s.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 4 || ids[0] != http2.SettingHeaderTableSize || ids[1] != http2.SettingEnablePush || ids[2] != http2.SettingInitialWindowSize || ids[3] != http2.SettingMaxHeaderListSize {
		t.Fatalf("unexpected settings order: %v", ids)
	}
	f2, _ := fr.ReadFrame()
	wu, ok := f2.(*http2.WindowUpdateFrame)
	if !ok || wu.StreamID != 0 || wu.Increment != 15663105 {
		t.Fatalf("frame2 not Chrome WINDOW_UPDATE: %#v", f2)
	}
	f3, _ := fr.ReadFrame()
	hf, ok := f3.(*http2.HeadersFrame)
	if !ok || hf.StreamID != 1 || !hf.StreamEnded() || !hf.HeadersEnded() || !hf.HasPriority() {
		t.Fatalf("frame3 not expected HEADERS: %#v", f3)
	}
	if hf.Priority.StreamDep != 0 || !hf.Priority.Exclusive || hf.Priority.Weight != 0xff {
		t.Fatalf("unexpected priority: %+v", hf.Priority)
	}
	var names []string
	dec := hpack.NewDecoder(65536, func(h hpack.HeaderField) { names = append(names, h.Name) })
	_, _ = dec.Write(hf.HeaderBlockFragment())
	_ = dec.Close()
	wantHdr := []string{":method", ":authority", ":scheme", ":path", "sec-ch-ua", "sec-ch-ua-mobile", "sec-ch-ua-platform", "upgrade-insecure-requests", "user-agent", "accept", "sec-fetch-site", "sec-fetch-mode", "sec-fetch-user", "sec-fetch-dest", "accept-encoding", "accept-language", "priority"}
	if strings.Join(names, ",") != strings.Join(wantHdr, ",") {
		t.Fatalf("header order mismatch:\n got %v\nwant %v", names, wantHdr)
	}

	// Redirect + more requests reuse the same TCP connection.
	resp, err = client.Get(hs2.srv.URL + "/redirect")
	if err != nil {
		t.Fatalf("redirect: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.Request.URL.Path != "/final" || !bytes.Equal(body, plain) {
		t.Fatalf("redirect result wrong: %s", resp.Request.URL.Path)
	}
	for i := 0; i < 3; i++ {
		resp, err = client.Get(hs2.srv.URL + "/again")
		if err != nil {
			t.Fatalf("reuse request %d: %v", i, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !bytes.Equal(b, plain) || resp.Proto != "HTTP/2.0" {
			t.Fatalf("reuse response %d wrong", i)
		}
	}
	if got := hs2.accepts.Load(); got != 1 {
		t.Fatalf("H2 reuse expected 1 TCP connection, got %d", got)
	}
	if bytes.Count(tee.captured(), []byte(http2.ClientPreface)) != 1 {
		t.Fatalf("client sent more than one H2 preface on reused connection")
	}

	for _, enc := range []string{"gzip", "br", "zstd", "deflate"} {
		resp, err := client.Get(hs2.srv.URL + "/" + enc)
		if err != nil {
			t.Fatalf("%s: %v", enc, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !bytes.Equal(b, plain) || resp.Header.Get("Content-Encoding") != "" {
			t.Fatalf("%s decode mismatch", enc)
		}
	}
	if got := hs2.accepts.Load(); got != 1 {
		t.Fatalf("content-coding requests opened new connections: %d", got)
	}

	// Server closes idle connection -> transparent redial.
	hs2.srv.CloseClientConnections()
	time.Sleep(100 * time.Millisecond)
	resp, err = client.Get(hs2.srv.URL + "/after-close")
	if err != nil {
		t.Fatalf("request after server closed idle conn: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Equal(b, plain) || hs2.accepts.Load() != 2 {
		t.Fatalf("reconnect after server close failed: accepts=%d", hs2.accepts.Load())
	}

	// Idle TTL expiry opens a fresh connection.
	tr.idleTTL = 80 * time.Millisecond
	resp, err = client.Get(hs2.srv.URL + "/ttl1")
	if err != nil {
		t.Fatalf("ttl1: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	before := hs2.accepts.Load()
	time.Sleep(220 * time.Millisecond)
	resp, err = client.Get(hs2.srv.URL + "/ttl2")
	if err != nil {
		t.Fatalf("ttl2: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if hs2.accepts.Load() != before+1 {
		t.Fatalf("idle TTL did not expire connection")
	}
	tr.idleTTL = 60 * time.Second

	// HTTP/1.1-only server: header order + keep-alive reuse.
	hs1 := subNewTLSServer(t, cert, false, handler)
	var tee1 *subTeeConn
	tr1 := subNewTransport(pool, subNoProxy, &tee1)
	c1 := &http.Client{Timeout: 15 * time.Second, Transport: tr1}
	resp, err = c1.Get(hs1.srv.URL + "/h1")
	if err != nil {
		t.Fatalf("h1 fetch: %v", err)
	}
	b, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.Proto != "HTTP/1.1" || !bytes.Equal(b, plain) {
		t.Fatalf("h1 response wrong: %s", resp.Proto)
	}
	wire1 := string(tee1.captured())
	for _, want := range []string{"GET /h1 HTTP/1.1\r\n", "Host: 127.0.0.1:", "Connection: keep-alive\r\n", "sec-ch-ua: \"Google Chrome\";v=\"159\"", "Accept-Encoding: gzip, deflate, br, zstd\r\n"} {
		if !strings.Contains(wire1, want) {
			t.Fatalf("h1 request missing %q", want)
		}
	}
	resp, err = c1.Get(hs1.srv.URL + "/h1-second")
	if err != nil {
		t.Fatalf("h1 second fetch: %v", err)
	}
	b, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Equal(b, plain) || hs1.accepts.Load() != 1 {
		t.Fatalf("h1 keep-alive reuse failed: accepts=%d", hs1.accepts.Load())
	}
}

func subReadSOCKSAddr(r *bufio.Reader) (string, int, byte) {
	atyp, _ := r.ReadByte()
	var host string
	switch atyp {
	case 1:
		b := make([]byte, 4)
		_, _ = io.ReadFull(r, b)
		host = net.IP(b).String()
	case 4:
		b := make([]byte, 16)
		_, _ = io.ReadFull(r, b)
		host = net.IP(b).String()
	case 3:
		l, _ := r.ReadByte()
		b := make([]byte, l)
		_, _ = io.ReadFull(r, b)
		host = string(b)
	}
	pb := make([]byte, 2)
	_, _ = io.ReadFull(r, pb)
	return host, int(binary.BigEndian.Uint16(pb)), atyp
}

func TestSubscriptionProxySchemes(t *testing.T) {
	cert, pool := subTestCert(t)
	plain := []byte("hello-subscription")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(plain) })
	target := subNewTLSServer(t, cert, true, handler)
	tu, _ := url.Parse(target.srv.URL)
	var mu sync.Mutex

	relay := func(client net.Conn, targetAddr string) {
		up, err := net.DialTimeout("tcp", targetAddr, 5*time.Second)
		if err != nil {
			_ = client.Close()
			return
		}
		done := make(chan struct{}, 2)
		go func() { _, _ = io.Copy(up, client); done <- struct{}{} }()
		go func() { _, _ = io.Copy(client, up); done <- struct{}{} }()
		<-done
		_ = up.Close()
		_ = client.Close()
	}
	serveCONNECT := func(conn net.Conn, saw *[]string) {
		br := bufio.NewReader(conn)
		req, err := http.ReadRequest(br)
		if err != nil {
			_ = conn.Close()
			return
		}
		mu.Lock()
		*saw = append(*saw, req.Method+" "+req.Host+" auth="+req.Header.Get("Proxy-Authorization"))
		mu.Unlock()
		if req.Method != http.MethodConnect {
			_, _ = conn.Write([]byte("HTTP/1.1 405 Method Not Allowed\r\nContent-Length: 0\r\n\r\n"))
			_ = conn.Close()
			return
		}
		_, _ = conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
		relay(conn, req.Host)
	}

	// ---- plain HTTP CONNECT proxy with Basic auth + reuse.
	var sawHTTP []string
	httpProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sawHTTP = append(sawHTTP, r.Method+" "+r.Host+" auth="+r.Header.Get("Proxy-Authorization"))
		mu.Unlock()
		dst, err := net.DialTimeout("tcp", r.Host, 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		hj, _ := w.(http.Hijacker)
		conn, buf, _ := hj.Hijack()
		_, _ = buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = buf.Flush()
		go func() { _, _ = io.Copy(dst, conn); _ = dst.Close() }()
		go func() { _, _ = io.Copy(conn, dst); _ = conn.Close() }()
	}))
	defer httpProxy.Close()
	hpu, _ := url.Parse(httpProxy.URL)
	hpu.User = url.UserPassword("u1", "p1")
	tr := subNewTransport(pool, func(*http.Request) (*url.URL, error) { return hpu, nil }, nil)
	c := &http.Client{Timeout: 15 * time.Second, Transport: tr}
	for i := 0; i < 2; i++ {
		resp, err := c.Get(target.srv.URL + "/proxy-http")
		if err != nil {
			t.Fatalf("http proxy fetch %d: %v", i, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !bytes.Equal(b, plain) || resp.Proto != "HTTP/2.0" {
			t.Fatalf("http proxy response wrong: %s", resp.Proto)
		}
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("u1:p1"))
	if len(sawHTTP) != 1 || !strings.Contains(sawHTTP[0], "CONNECT 127.0.0.1:") || !strings.Contains(sawHTTP[0], wantAuth) {
		t.Fatalf("HTTP proxy saw unexpected CONNECTs: %v", sawHTTP)
	}
	if target.accepts.Load() != 1 {
		t.Fatalf("HTTP proxy reuse expected 1 target conn, got %d", target.accepts.Load())
	}

	// ---- HTTPS proxy (uTLS to proxy with ALPN http/1.1) + CONNECT.
	var sawHTTPS []string
	var httpsALPN string
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"http/1.1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(cn net.Conn) {
				tc := cn.(*tls.Conn)
				_ = tc.SetDeadline(time.Now().Add(10 * time.Second))
				if err := tc.Handshake(); err != nil {
					_ = tc.Close()
					return
				}
				mu.Lock()
				httpsALPN = tc.ConnectionState().NegotiatedProtocol
				mu.Unlock()
				_ = tc.SetDeadline(time.Time{})
				serveCONNECT(tc, &sawHTTPS)
			}(conn)
		}
	}()
	hpsu, _ := url.Parse("https://u2:p2@" + ln.Addr().String())
	trHTTPS := subNewTransport(pool, func(*http.Request) (*url.URL, error) { return hpsu, nil }, nil)
	cHTTPS := &http.Client{Timeout: 15 * time.Second, Transport: trHTTPS}
	before := target.accepts.Load()
	for i := 0; i < 2; i++ {
		resp, err := cHTTPS.Get(target.srv.URL + "/proxy-https")
		if err != nil {
			t.Fatalf("https proxy fetch %d: %v", i, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !bytes.Equal(b, plain) || resp.Proto != "HTTP/2.0" {
			t.Fatalf("https proxy response wrong: %s", resp.Proto)
		}
	}
	mu.Lock()
	gotHTTPS, gotALPN := append([]string{}, sawHTTPS...), httpsALPN
	mu.Unlock()
	wantAuth2 := "Basic " + base64.StdEncoding.EncodeToString([]byte("u2:p2"))
	if len(gotHTTPS) != 1 || !strings.Contains(gotHTTPS[0], "CONNECT 127.0.0.1:") || !strings.Contains(gotHTTPS[0], wantAuth2) || gotALPN != "http/1.1" {
		t.Fatalf("HTTPS proxy unexpected: %v alpn=%q", gotHTTPS, gotALPN)
	}
	if target.accepts.Load() != before+1 {
		t.Fatalf("HTTPS proxy reuse expected 1 new target conn, got %d", target.accepts.Load()-before)
	}

	// ---- SOCKS5 proxy with username/password auth and domain target.
	var sawSOCKS []string
	var socksAuthUsed bool
	var socksTargetDomain string
	socksLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socksLn.Close()
	go func() {
		for {
			conn, err := socksLn.Accept()
			if err != nil {
				return
			}
			go func(cn net.Conn) {
				defer cn.Close()
				br := bufio.NewReader(cn)
				hdr := make([]byte, 2)
				if _, err := io.ReadFull(br, hdr); err != nil || hdr[0] != 5 {
					return
				}
				methods := make([]byte, int(hdr[1]))
				if _, err := io.ReadFull(br, methods); err != nil {
					return
				}
				hasUserPass := false
				for _, m := range methods {
					if m == 0x02 {
						hasUserPass = true
					}
				}
				if hasUserPass {
					_, _ = cn.Write([]byte{5, 2})
					ah := make([]byte, 2)
					if _, err := io.ReadFull(br, ah); err != nil {
						return
					}
					user := make([]byte, int(ah[1]))
					_, _ = io.ReadFull(br, user)
					pl, _ := br.ReadByte()
					pass := make([]byte, int(pl))
					_, _ = io.ReadFull(br, pass)
					mu.Lock()
					socksAuthUsed = string(user) == "su" && string(pass) == "sp"
					mu.Unlock()
					if !socksAuthUsed {
						_, _ = cn.Write([]byte{1, 1})
						return
					}
					_, _ = cn.Write([]byte{1, 0})
				} else {
					_, _ = cn.Write([]byte{5, 0})
				}
				rh := make([]byte, 3)
				if _, err := io.ReadFull(br, rh); err != nil || rh[0] != 5 || rh[1] != 1 {
					return
				}
				host, port, atyp := subReadSOCKSAddr(br)
				mu.Lock()
				socksTargetDomain = host
				sawSOCKS = append(sawSOCKS, fmt.Sprintf("atyp=%d %s:%d", atyp, host, port))
				mu.Unlock()
				up, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprint(port)), 5*time.Second)
				if err != nil {
					_, _ = cn.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				_, _ = cn.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				done := make(chan struct{}, 2)
				go func() {
					if br.Buffered() > 0 {
						_, _ = io.CopyN(up, br, int64(br.Buffered()))
					}
					_, _ = io.Copy(up, cn)
					done <- struct{}{}
				}()
				go func() { _, _ = io.Copy(cn, up); done <- struct{}{} }()
				<-done
				_ = up.Close()
			}(conn)
		}
	}()
	socksURL, _ := url.Parse("socks5://su:sp@" + socksLn.Addr().String())
	trS := subNewTransport(pool, func(*http.Request) (*url.URL, error) { return socksURL, nil }, nil)
	cS := &http.Client{Timeout: 15 * time.Second, Transport: trS}
	before = target.accepts.Load()
	for i := 0; i < 2; i++ {
		resp, err := cS.Get("https://localhost:" + tu.Port() + "/via-socks5")
		if err != nil {
			t.Fatalf("socks5 fetch %d: %v", i, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !bytes.Equal(b, plain) || resp.Proto != "HTTP/2.0" {
			t.Fatalf("socks5 response wrong: %s %q", resp.Proto, b)
		}
	}
	mu.Lock()
	gotDomains, gotAuth := socksTargetDomain, socksAuthUsed
	gotSaw := append([]string{}, sawSOCKS...)
	mu.Unlock()
	if !gotAuth || gotDomains != "localhost" || len(gotSaw) != 1 || !strings.HasPrefix(gotSaw[0], "atyp=3 ") {
		t.Fatalf("SOCKS5 unexpected handshake: auth=%v domain=%q saw=%v", gotAuth, gotDomains, gotSaw)
	}
	if target.accepts.Load() != before+1 {
		t.Fatalf("SOCKS5 reuse expected 1 new target conn, got %d", target.accepts.Load()-before)
	}

	// ---- unknown proxy schemes fall back to the stdlib transport.
	badProxy, _ := url.Parse("socks4://127.0.0.1:1")
	trFallback := &subscriptionTransport{
		proxyFunc: func(*http.Request) (*url.URL, error) { return badProxy, nil },
		roots:     pool,
		idleTTL:   time.Minute,
		h2Pool:    map[poolKey][]*h2Conn{},
		h1Pool:    map[poolKey][]*h1Conn{},
		plainHTTP: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
	}
	cf := &http.Client{Timeout: 15 * time.Second, Transport: trFallback}
	resp, err := cf.Get(target.srv.URL + "/fallback")
	if err != nil {
		t.Fatalf("fallback fetch: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Equal(b, plain) {
		t.Fatalf("fallback body wrong")
	}
}

// TestSubscriptionLiveNetwork is opt-in because it needs internet access.
func TestSubscriptionLiveNetwork(t *testing.T) {
	if os.Getenv("MIST_LIVE_TEST") != "1" {
		t.Skip("set MIST_LIVE_TEST=1 to run the live HTTPS/2 fetch test")
	}
	live := &http.Client{Timeout: 25 * time.Second, Transport: newSubscriptionTransport()}
	for i := 0; i < 2; i++ {
		lr, err := live.Get("https://www.cloudflare.com/cdn-cgi/trace")
		if err != nil {
			t.Fatalf("live fetch %d: %v", i, err)
		}
		_, _ = io.ReadAll(io.LimitReader(lr.Body, 4096))
		_ = lr.Body.Close()
		if lr.StatusCode != 200 || lr.Proto != "HTTP/2.0" {
			t.Fatalf("live fetch unexpected: %s %d", lr.Proto, lr.StatusCode)
		}
	}
}
