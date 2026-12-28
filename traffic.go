package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

type TrafficSample struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type TrafficSnapshot struct {
	Samples   []TrafficSample `json:"samples"`
	UpTotal   int64           `json:"up_total"`
	DownTotal int64           `json:"down_total"`
	UpRate    int64           `json:"up_rate"`
	DownRate  int64           `json:"down_rate"`
}

// TrafficMonitor polls the local Clash API /connections endpoint while the
// Clash API is enabled and turns cumulative counters into per-second samples.
type TrafficMonitor struct {
	mu        sync.Mutex
	running   bool
	cancel    context.CancelFunc
	samples   []TrafficSample
	upTotal   int64
	downTotal int64
	upRate    int64
	downRate  int64
}

func (m *TrafficMonitor) Start(port int, secret string) {
	m.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.running = true
	m.cancel = cancel
	m.samples = nil
	m.upTotal, m.downTotal, m.upRate, m.downRate = 0, 0, 0, 0
	m.mu.Unlock()
	go m.loop(ctx, port, secret)
}

func (m *TrafficMonitor) Stop() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.running = false
	m.mu.Unlock()
}

func (m *TrafficMonitor) Snapshot() TrafficSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := TrafficSnapshot{
		UpTotal:   m.upTotal,
		DownTotal: m.downTotal,
		UpRate:    m.upRate,
		DownRate:  m.downRate,
	}
	out.Samples = append(out.Samples, m.samples...)
	return out
}

func (m *TrafficMonitor) loop(ctx context.Context, port int, secret string) {
	client := &http.Client{Timeout: 900 * time.Millisecond}
	url := fmt.Sprintf("http://127.0.0.1:%d/connections", port)
	var prevUp, prevDown int64 = -1, -1
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			continue
		}
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		var doc struct {
			DownloadTotal int64 `json:"downloadTotal"`
			UploadTotal   int64 `json:"uploadTotal"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		m.mu.Lock()
		if prevUp >= 0 {
			up := doc.UploadTotal - prevUp
			down := doc.DownloadTotal - prevDown
			if up < 0 {
				up = 0
			}
			if down < 0 {
				down = 0
			}
			m.upRate, m.downRate = up, down
			m.samples = append(m.samples, TrafficSample{Up: up, Down: down})
			if len(m.samples) > 60 {
				m.samples = m.samples[len(m.samples)-60:]
			}
		}
		m.upTotal, m.downTotal = doc.UploadTotal, doc.DownloadTotal
		m.mu.Unlock()
		prevUp, prevDown = doc.UploadTotal, doc.DownloadTotal
	}
}
