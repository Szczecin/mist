package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
)

type DelayResult struct {
	MS  int    `json:"ms"`
	Err string `json:"err,omitempty"`
	At  int64  `json:"at,omitempty"`
}

// Tester runs HTTP delay probes through individual nodes, one lightweight
// sing-box instance per probe.
type Tester struct {
	mu      sync.Mutex
	results map[string]DelayResult
	testing bool
	done    int
	total   int
}

func NewTester() *Tester {
	return &Tester{results: map[string]DelayResult{}}
}

func (t *Tester) Snapshot() (testing bool, done, total int, results map[string]DelayResult) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]DelayResult, len(t.results))
	for k, v := range t.results {
		out[k] = v
	}
	return t.testing, t.done, t.total, out
}

func (t *Tester) setResult(name string, res DelayResult) {
	t.mu.Lock()
	t.results[name] = res
	t.done++
	t.mu.Unlock()
}

// TestOne measures how long one node needs to fetch testURL through the node.
func TestOne(ctx context.Context, node Node, testURL string, timeout time.Duration, stealth StealthOptions) DelayResult {
	res := DelayResult{At: time.Now().Unix()}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	outbound, err := nodeOutbound(node, stealth)
	if err != nil {
		res.Err = shortErr(err)
		return res
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		res.Err = shortErr(err)
		return res
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	cfg := map[string]any{
		"log": map[string]any{"disabled": true},
		"inbounds": []any{
			map[string]any{"type": "mixed", "tag": "in", "listen": "127.0.0.1", "listen_port": port},
		},
		"outbounds": []any{outbound, map[string]any{"type": "direct", "tag": "direct"}},
		"route":     map[string]any{"final": "proxy"},
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		res.Err = shortErr(err)
		return res
	}
	inst, cancel, err := startBox(raw)
	if err != nil {
		res.Err = shortErr(err)
		return res
	}
	defer func() {
		_ = inst.Close()
		cancel()
	}()

	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", port), nil, proxy.Direct)
	if err != nil {
		res.Err = shortErr(err)
		return res
	}
	ctxDialer, hasCtx := dialer.(proxy.ContextDialer)
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
			if hasCtx {
				return ctxDialer.DialContext(c, network, addr)
			}
			return dialer.Dial(network, addr)
		},
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		res.Err = shortErr(err)
		return res
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		res.Err = shortErr(err)
		res.At = time.Now().Unix()
		return res
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	res.At = time.Now().Unix()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		res.Err = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return res
	}
	res.MS = int(time.Since(start).Milliseconds())
	return res
}

// StartBatch tests all nodes concurrently and stores results for the UI.
func (t *Tester) StartBatch(nodes []Node, testURL string, timeout time.Duration, concurrency int, stealth StealthOptions) error {
	t.mu.Lock()
	if t.testing {
		t.mu.Unlock()
		return fmt.Errorf("a latency test is already running")
	}
	t.testing = true
	t.done = 0
	t.total = len(nodes)
	for _, n := range nodes {
		delete(t.results, n.Name)
	}
	t.mu.Unlock()

	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > len(nodes) {
		concurrency = len(nodes)
	}
	if concurrency < 1 {
		concurrency = 1
	}

	go func() {
		jobs := make(chan Node)
		var wg sync.WaitGroup
		for i := 0; i < concurrency; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for n := range jobs {
					ctx, cancel := context.WithTimeout(context.Background(), timeout+5*time.Second)
					res := TestOne(ctx, n, testURL, timeout, stealth)
					cancel()
					t.setResult(n.Name, res)
				}
			}()
		}
		for _, n := range nodes {
			jobs <- n
		}
		close(jobs)
		wg.Wait()
		t.mu.Lock()
		t.testing = false
		t.mu.Unlock()
	}()
	return nil
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 90 {
		s = s[:90] + "…"
	}
	return s
}
