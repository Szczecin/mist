package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

// setURLSchemeHandler registers or removes the HKCU mist:// protocol handler.
func setURLSchemeHandler(enable bool) error {
	const base = `Software\Classes\mist`
	if !enable {
		for _, p := range []string{`Software\Classes\mist\shell\open\command`, `Software\Classes\mist\shell\open`, `Software\Classes\mist\shell`, `Software\Classes\mist`} {
			if err := registry.DeleteKey(registry.CURRENT_USER, p); err != nil && err != registry.ErrNotExist {
				return err
			}
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	if err := k.SetStringValue("", "URL:Mist Protocol"); err != nil {
		k.Close()
		return err
	}
	if err := k.SetStringValue("URL Protocol", ""); err != nil {
		k.Close()
		return err
	}
	_ = k.Close()
	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, base+`\shell\open\command`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer cmdKey.Close()
	return cmdKey.SetStringValue("", fmt.Sprintf("\"%s\" \"%%1\"", exe))
}

// forwardDeepLinks sends share links / subscription URLs from a second
// instance to the already running one through its local HTTP API.
func forwardDeepLinks(addr string, args []string) error {
	actions := parseDeepLinkArgs(args)
	if len(actions) == 0 {
		return nil
	}
	token, err := readUITokenFile()
	if err != nil {
		return fmt.Errorf("could not read UI token: %w", err)
	}
	client := &http.Client{Timeout: 150 * time.Second}
	post := func(path string, payload any) error {
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, "http://"+addr+path, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Mist-Token", token)
		r, err := client.Do(req)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			msg, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
			return fmt.Errorf("HTTP %d: %s", r.StatusCode, strings.TrimSpace(string(msg)))
		}
		return nil
	}
	var lastErr error
	for _, act := range actions {
		if act.Kind == "remote" {
			lastErr = post("/api/profiles/create", map[string]any{"name": act.Name, "kind": "remote", "url": act.URL})
		} else {
			lastErr = post("/api/import", map[string]any{"text": act.Text})
		}
	}
	return lastErr
}
