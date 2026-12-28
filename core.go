package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
)

// stealthFingerprint is the name of the custom ClientHello profile registered
// in the patched sing-box uTLS client. It reproduces the Chrome 159 hello
// captured from the local browser (MLKEM hybrid key share, ML-DSA signature
// schemes, Chrome's extra 0xca34 extension).
const stealthFingerprint = "chrome159"

// Core wraps one running sing-box instance.
type Core struct {
	mu       sync.Mutex
	inst     *box.Box
	cancel   context.CancelFunc
	cfgBytes []byte
	node     string
	port     int
	started  time.Time
}

func (c *Core) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inst != nil
}

func (c *Core) Info() (node string, port int, started time.Time, running bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.node, c.port, c.started, c.inst != nil
}

// StartConfig stops any previous instance and starts a new one with the given
// sing-box JSON configuration. If the new config cannot start (for example a
// transient bind race right after the previous listener was closed), the old
// configuration is started again so a running tunnel is not lost.
func (c *Core) StartConfig(cfg []byte, label string, mixedPort int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	prevCfg, prevNode, prevPort := c.cfgBytes, c.node, c.port
	hadPrev := c.inst != nil
	c.stopLocked()
	instance, cancel, err := startBoxWithRetry(cfg, 6)
	if err != nil {
		if hadPrev && len(prevCfg) > 0 {
			if rollbackInst, rollbackCancel, rbErr := startBoxWithRetry(prevCfg, 6); rbErr == nil {
				c.inst = rollbackInst
				c.cancel = rollbackCancel
				c.cfgBytes = prevCfg
				c.node = prevNode
				c.port = prevPort
				c.started = time.Now()
			}
		}
		return err
	}
	c.inst = instance
	c.cancel = cancel
	c.cfgBytes = append([]byte(nil), cfg...)
	c.node = label
	c.port = mixedPort
	c.started = time.Now()
	return nil
}

// startBoxWithRetry retries transient bind failures that can happen while the
// previous listener is still being released by the OS.
func startBoxWithRetry(cfg []byte, attempts int) (*box.Box, context.CancelFunc, error) {
	var lastErr error
	for i := 0; i < attempts; i++ {
		instance, cancel, err := startBox(cfg)
		if err == nil {
			return instance, cancel, nil
		}
		lastErr = err
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "address already in use") || strings.Contains(msg, "bind") || strings.Contains(msg, "only one usage") {
			time.Sleep(time.Duration(100+60*i) * time.Millisecond)
			continue
		}
		break
	}
	return nil, nil, lastErr
}

func (c *Core) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLocked()
}

func (c *Core) stopLocked() {
	if c.inst != nil {
		_ = c.inst.Close()
		c.inst = nil
	}
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.cfgBytes = nil
	c.node = ""
	c.port = 0
	c.started = time.Time{}
}

// startBox builds and starts a sing-box instance from a JSON config.
func startBox(cfg []byte) (*box.Box, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(context.Background())
	ctx = include.Context(ctx)
	options, err := sjson.UnmarshalExtendedContext[option.Options](ctx, cfg)
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("core config rejected: %w", err)
	}
	if options.Log == nil {
		options.Log = &option.LogOptions{Level: "error"}
	}
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("core init failed: %w", err)
	}
	if err := instance.Start(); err != nil {
		_ = instance.Close()
		cancel()
		return nil, nil, fmt.Errorf("core start failed: %w", err)
	}
	return instance, cancel, nil
}

// StealthOptions are the global camouflage defaults from StoredConfig.
type StealthOptions struct {
	Fingerprint    string
	Fragment       bool
	RecordFragment bool
	ALPN           []string
}

func parseALPN(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func normalizeALPNString(s string) string {
	return strings.Join(parseALPN(s), ",")
}

func stealthFromConfig(cfg StoredConfig) StealthOptions {
	return StealthOptions{
		Fingerprint:    cfg.StealthFingerprint,
		Fragment:       cfg.StealthFragment,
		RecordFragment: cfg.StealthRecordFragment,
		ALPN:           parseALPN(cfg.StealthALPN),
	}
}

// nodeOutbound turns a parsed subscription node into a sing-box outbound
// object. Every TLS connection uses a browser-style uTLS hello; per-node
// overrides win over the global stealth defaults.
func nodeOutbound(node Node, stealth StealthOptions) (map[string]any, error) {
	fp := node.Fingerprint
	if fp == "" {
		fp = stealth.Fingerprint
	}
	if fp == "" {
		fp = stealthFingerprint
	}
	tls := map[string]any{
		"enabled":     true,
		"server_name": node.SNI,
		"utls": map[string]any{
			"enabled":     true,
			"fingerprint": fp,
		},
	}
	if node.SkipCertVerify {
		tls["insecure"] = true
	}
	if node.Fragment || stealth.Fragment {
		tls["fragment"] = true
	}
	if node.RecordFragment || stealth.RecordFragment {
		tls["record_fragment"] = true
	}
	alpn := node.ALPN
	if len(alpn) == 0 {
		alpn = stealth.ALPN
	}
	if len(alpn) > 0 {
		tls["alpn"] = alpn
	}

	outbound := map[string]any{
		"tag":         "proxy",
		"server":      node.Server,
		"server_port": node.Port,
	}
	switch node.Type {
	case "vless":
		outbound["type"] = "vless"
		outbound["uuid"] = node.UUID
		if node.Flow != "" {
			outbound["flow"] = node.Flow
		}
		if node.RealityPublicKey != "" {
			tls["reality"] = map[string]any{
				"enabled":    true,
				"public_key": node.RealityPublicKey,
				"short_id":   node.RealityShortID,
			}
		}
		outbound["tls"] = tls
	case "anytls":
		outbound["type"] = "anytls"
		outbound["password"] = node.Password
		outbound["tls"] = tls
	case "trojan":
		outbound["type"] = "trojan"
		outbound["password"] = node.Password
		outbound["tls"] = tls
	default:
		return nil, fmt.Errorf("unsupported node type: %s", node.Type)
	}
	return outbound, nil
}


