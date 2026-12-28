package main

import (
	"context"
	mrand "math/rand/v2"
	"strings"
	"time"
)

// syncGroupMonitorLocked starts or stops the background health monitor for
// fallback / loadbalance proxy groups. It only runs in Rule mode while the
// core is running and only when such groups exist. Callers hold a.mu.
func (a *App) syncGroupMonitorLocked() {
	a.stopGroupMonitorLocked()
	if !a.core.Running() || a.cfg.Mode != "rule" || a.profile == nil {
		return
	}
	hasAuto := false
	for _, g := range a.profile.Groups {
		t := strings.ToLower(g.Type)
		if t == "fallback" || t == "loadbalance" {
			hasAuto = true
			break
		}
	}
	if !hasAuto {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.groupMonCancel = cancel
	go a.groupMonitorLoop(ctx)
}

func (a *App) stopGroupMonitorLocked() {
	if a.groupMonCancel != nil {
		a.groupMonCancel()
		a.groupMonCancel = nil
	}
}

func (a *App) groupMonitorLoop(ctx context.Context) {
	nextRun := map[string]time.Time{}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		a.mu.Lock()
		if !a.core.Running() || a.cfg.Mode != "rule" {
			a.mu.Unlock()
			continue
		}
		p := a.profile
		cfgCopy := a.cfg
		groups := append([]ProxyGroup{}, p.Groups...)
		nodes := append([]Node{}, p.Nodes...)
		a.mu.Unlock()

		stealth := stealthFromConfig(cfgCopy)
		timeout := time.Duration(cfgCopy.TestTimeout) * time.Second
		changed := false

		for _, g := range groups {
			typ := strings.ToLower(g.Type)
			if typ != "fallback" && typ != "loadbalance" {
				continue
			}
			interval := g.Interval
			if interval < minGroupProbeInterval {
				interval = minGroupProbeInterval
			}
			now := time.Now()
			if next, ok := nextRun[g.Name]; ok && now.Before(next) {
				continue
			}
			// Jitter up to 25% breaks a fixed probe schedule.
			jitter := mrand.IntN(interval/4 + 1)
			nextRun[g.Name] = now.Add(time.Duration(interval+jitter) * time.Second)

			var candidates []Node
			for _, m := range groupMemberNames(p, g) {
				for _, n := range nodes {
					if n.Name == m {
						candidates = append(candidates, n)
						break
					}
				}
			}
			if len(candidates) == 0 {
				continue
			}
			if typ == "loadbalance" {
				a.mu.Lock()
				start := a.lbCounter[g.Name] % len(candidates)
				a.lbCounter[g.Name] = start + 1
				a.mu.Unlock()
				rotated := append([]Node{}, candidates[start:]...)
				rotated = append(rotated, candidates[:start]...)
				candidates = rotated
			}
			chosen := ""
			for _, n := range candidates {
				if ctx.Err() != nil {
					return
				}
				tctx, cancel := context.WithTimeout(ctx, timeout+4*time.Second)
				res := TestOne(tctx, n, cfgCopy.TestURL, timeout, stealth)
				cancel()
				if res.Err == "" {
					chosen = n.Name
					break
				}
			}
			if chosen == "" {
				continue
			}
			if cfgCopy.GroupSelections[g.Name] != chosen {
				changed = true
				cfgCopy.GroupSelections[g.Name] = chosen
				a.mu.Lock()
				if a.profile == p {
					a.cfg.GroupSelections[g.Name] = chosen
				}
				a.mu.Unlock()
			}
		}

		if !changed {
			continue
		}
		a.mu.Lock()
		if a.core.Running() && a.cfg.Mode == "rule" && a.profile == p {
			a.syncActiveMetaLocked()
			_ = saveConfig(a.cfg)
			if err := a.startCoreLocked(); err != nil {
				a.lastError = err.Error()
			}
		}
		a.mu.Unlock()
	}
}
