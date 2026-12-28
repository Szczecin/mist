package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// The UI token is no longer embedded in the unauthenticated HTML page. It is
// written to a per-user file (protected by the data directory ACL) so a
// legitimate UI window, the single-instance launcher and deep-link forwarding
// can read it, while other local users and plain HTTP scrapers cannot.
func uiTokenPath() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ui.token"), nil
}

func writeUITokenFile(token string) error {
	p, err := uiTokenPath()
	if err != nil {
		return err
	}
	return atomicWrite(p, []byte(token+"\n"))
}

func removeUITokenFile() {
	if p, err := uiTokenPath(); err == nil {
		_ = os.Remove(p)
	}
}

func readUITokenFile() (string, error) {
	p, err := uiTokenPath()
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(raw))
	if len(tok) < 16 {
		return "", errors.New("invalid UI token file")
	}
	return tok, nil
}
