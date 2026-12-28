package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type geoStatus struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
}

func sanitizeGeoName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '!', r == '+':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func geoDir() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "geo")
	if err := os.MkdirAll(p, 0o700); err != nil {
		return "", err
	}
	return p, nil
}

func geoTag(kind, name string) string {
	return "geo:" + kind + ":" + sanitizeGeoName(name)
}

func geoFile(kind, name string) (string, error) {
	dir, err := geoDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, kind+"-"+sanitizeGeoName(name)+".srs"), nil
}

func geoLookup(kind, name string) (tag, path string, ok bool) {
	p, err := geoFile(kind, name)
	if err != nil {
		return "", "", false
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() < 16 {
		return "", "", false
	}
	return geoTag(kind, name), p, true
}

var geoRuleRe = regexp.MustCompile(`(?i)\b(GEOSITE|GEOIP),([^),]+)`)

// collectGeoNeeds scans plain and logical rules for GEOSITE / GEOIP names.
func collectGeoNeeds(p *Profile) []geoStatus {
	if p == nil {
		return nil
	}
	seen := map[string]geoStatus{}
	add := func(kind, name string) {
		kind = strings.ToLower(strings.TrimSpace(kind))
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		key := kind + ":" + strings.ToLower(name)
		_, _, ok := geoLookup(kind, name)
		seen[key] = geoStatus{Kind: kind, Name: name, Ready: ok}
	}
	for _, r := range p.Rules {
		if r.Type == "GEOSITE" || r.Type == "GEOIP" {
			add(r.Type, r.Payload)
			continue
		}
		if isLogicalOp(r.Type) {
			for _, m := range geoRuleRe.FindAllStringSubmatch(r.Payload, -1) {
				add(m[1], m[2])
			}
		}
	}
	out := make([]geoStatus, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func computeGeoStatus(p *Profile) []geoStatus {
	return collectGeoNeeds(p)
}

func downloadGeoOne(ctx context.Context, kind, name string) error {
	san := sanitizeGeoName(name)
	file, err := geoFile(kind, name)
	if err != nil {
		return err
	}
	repo := "sing-geosite"
	if kind == "geoip" {
		repo = "sing-geoip"
	}
	urls := []string{
		fmt.Sprintf("https://cdn.jsdelivr.net/gh/SagerNet/%s@rule-set/%s-%s.srs", repo, kind, san),
		fmt.Sprintf("https://raw.githubusercontent.com/SagerNet/%s/rule-set/%s-%s.srs", repo, kind, san),
	}
	var lastErr error
	for _, u := range urls {
		reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", defaultBrowserUA)
		client := &http.Client{Timeout: 30 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		cancel()
		if rerr != nil || resp.StatusCode != http.StatusOK || len(raw) < 16 {
			lastErr = fmt.Errorf("HTTP %d / %d bytes", resp.StatusCode, len(raw))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			return err
		}
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("download failed")
	}
	return lastErr
}

// handleGeoDownload downloads the missing rule-set files required by the
// active profile's GEOSITE / GEOIP rules.
func (a *App) handleGeoDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	a.mu.Lock()
	p := a.profile
	a.mu.Unlock()
	needs := collectGeoNeeds(p)
	var downloaded []string
	var errs []string
	for _, need := range needs {
		if need.Ready {
			continue
		}
		if err := downloadGeoOne(r.Context(), need.Kind, need.Name); err != nil {
			errs = append(errs, fmt.Sprintf("%s %s: %v", need.Kind, need.Name, err))
			continue
		}
		downloaded = append(downloaded, need.Kind+" "+need.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"downloaded": downloaded,
		"errors":     errs,
		"state":      a.state(),
	})
}

var _ = json.Marshal
