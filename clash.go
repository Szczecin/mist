package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// clashAPIRequest calls the local sing-box Clash API. It is only reachable
// when the user explicitly enabled Clash API and the core is running.
func (a *App) clashAPIRequest(method, path string, body []byte) ([]byte, error) {
	a.mu.Lock()
	enabled := a.cfg.ClashAPI
	port := a.cfg.ClashAPIPort
	secret := a.cfg.ClashAPISecret
	running := a.core.Running()
	a.mu.Unlock()
	if !running {
		return nil, errors.New("proxy is not running")
	}
	if !enabled {
		return nil, errors.New("Clash API is disabled in Settings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Clash API returned HTTP %d", resp.StatusCode)
	}
	return raw, nil
}

type connectionEntry struct {
	ID         string   `json:"id"`
	Host       string   `json:"host"`
	Network    string   `json:"network"`
	Type       string   `json:"type"`
	Upload     int64    `json:"upload"`
	Download   int64    `json:"download"`
	Chains     []string `json:"chains"`
	Rule       string   `json:"rule"`
	Start      string   `json:"start"`
	Process    string   `json:"process,omitempty"`
}

func (a *App) connectionsSnapshot() ([]connectionEntry, int64, int64, error) {
	raw, err := a.clashAPIRequest(http.MethodGet, "/connections", nil)
	if err != nil {
		return nil, 0, 0, err
	}
	var doc struct {
		DownloadTotal int64 `json:"downloadTotal"`
		UploadTotal   int64 `json:"uploadTotal"`
		Connections   []struct {
			ID       string `json:"id"`
			Upload   int64  `json:"upload"`
			Download int64  `json:"download"`
			Start    string `json:"start"`
			Chains   []string `json:"chains"`
			Rule     string `json:"rule"`
			Metadata struct {
				Network         string `json:"network"`
				Type            string `json:"type"`
				Host            string `json:"host"`
				DestinationIP   string `json:"destinationIP"`
				DestinationPort int    `json:"destinationPort"`
				SniffHost       string `json:"sniffHost"`
				ProcessPath     string `json:"processPath"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, 0, 0, fmt.Errorf("invalid Clash API response: %w", err)
	}
	out := make([]connectionEntry, 0, len(doc.Connections))
	for _, c := range doc.Connections {
		host := c.Metadata.Host
		if host == "" {
			host = c.Metadata.SniffHost
		}
		if host == "" && c.Metadata.DestinationIP != "" {
			host = fmt.Sprintf("%s:%d", c.Metadata.DestinationIP, c.Metadata.DestinationPort)
		}
		if host == "" {
			host = "(unknown)"
		}
		out = append(out, connectionEntry{
			ID: c.ID, Host: host, Network: c.Metadata.Network, Type: c.Metadata.Type,
			Upload: c.Upload, Download: c.Download, Chains: c.Chains, Rule: c.Rule,
			Start: c.Start, Process: c.Metadata.ProcessPath,
		})
	}
	return out, doc.DownloadTotal, doc.UploadTotal, nil
}

func (a *App) handleConnections(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	list, down, up, err := a.connectionsSnapshot()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"connections":    list,
		"download_total": down,
		"upload_total":   up,
	})
}

func (a *App) handleConnectionsClose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	if _, err := a.clashAPIRequest(http.MethodDelete, "/connections", nil); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
