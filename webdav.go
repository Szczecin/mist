package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"
)

// webdavEncPrefix marks a client-side encrypted backup (AES-256-GCM with a
// scrypt-derived key). Plain JSON backups from older versions have no prefix.
const webdavEncPrefix = "MISTDAV-ENC1:"

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func deriveBackupKey(passphrase string, salt []byte) ([]byte, error) {
	return scrypt.Key([]byte(passphrase), salt, 32768, 8, 1, 32)
}

func encryptBackupPayload(plain []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return plain, nil
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key, err := deriveBackupKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, nonce, plain, nil)
	blob := make([]byte, 0, len(salt)+len(nonce)+len(ct))
	blob = append(blob, salt...)
	blob = append(blob, nonce...)
	blob = append(blob, ct...)
	return []byte(webdavEncPrefix + base64.StdEncoding.EncodeToString(blob)), nil
}

func decryptBackupPayload(raw []byte, passphrase string) ([]byte, error) {
	s := string(raw)
	if !strings.HasPrefix(s, webdavEncPrefix) {
		return raw, nil
	}
	if passphrase == "" {
		return nil, errors.New("backup is encrypted; enter the backup passphrase")
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(s, webdavEncPrefix)))
	if err != nil {
		return nil, errors.New("encrypted backup is corrupted")
	}
	if len(blob) < 16+12+16 {
		return nil, errors.New("encrypted backup is corrupted")
	}
	salt := blob[:16]
	key, err := deriveBackupKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := blob[16 : 16+gcm.NonceSize()]
	ct := blob[16+gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, errors.New("wrong backup passphrase or corrupted backup")
	}
	return plain, nil
}

type webdavPayload struct {
	Version  int                 `json:"version"`
	Config   StoredConfig        `json:"config"`
	Profile  *Profile            `json:"profile,omitempty"`
	Profiles map[string]*Profile `json:"profiles,omitempty"`
}

func webdavDo(ctx context.Context, method, target, user, pass string, body []byte) ([]byte, error) {
	if strings.TrimSpace(target) == "" {
		return nil, errors.New("WebDAV URL is not configured")
	}
	parsed, err := url.Parse(target)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("WebDAV URL must start with http:// or https://")
	}
	if parsed.Scheme != "https" && !isLoopbackHost(parsed.Hostname()) {
		return nil, errors.New("WebDAV URL must use https:// (plain http is only allowed for 127.0.0.1/localhost)")
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, err
	}
	if user != "" || pass != "" {
		req.SetBasicAuth(user, pass)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("WebDAV server returned HTTP %d", resp.StatusCode)
	}
	return data, nil
}

// collectAllProfiles builds a snapshot of every profile for backup.
func collectAllProfiles(cfg StoredConfig, active *Profile) map[string]*Profile {
	out := make(map[string]*Profile, len(cfg.Profiles))
	for _, m := range cfg.Profiles {
		if m.ID == cfg.ActiveProfile && active != nil {
			out[m.ID] = deepCopyProfile(active)
			continue
		}
		p, err := loadProfileData(m.ID)
		if err == nil && p != nil {
			out[m.ID] = p
		}
	}
	return out
}

func webdavBackup(ctx context.Context, cfg StoredConfig, p *Profile, passphrase string) error {
	payload := webdavPayload{Version: 2, Config: cfg, Profile: deepCopyProfile(p), Profiles: collectAllProfiles(cfg, p)}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	raw, err = encryptBackupPayload(raw, passphrase)
	if err != nil {
		return err
	}
	_, err = webdavDo(ctx, http.MethodPut, cfg.WebDAVURL, cfg.WebDAVUser, cfg.WebDAVPass, raw)
	return err
}

func webdavRestore(ctx context.Context, cfg StoredConfig, passphrase string) (StoredConfig, *Profile, map[string]*Profile, error) {
	raw, err := webdavDo(ctx, http.MethodGet, cfg.WebDAVURL, cfg.WebDAVUser, cfg.WebDAVPass, nil)
	if err != nil {
		return cfg, nil, nil, err
	}
	raw, err = decryptBackupPayload(raw, passphrase)
	if err != nil {
		return cfg, nil, nil, err
	}
	var payload webdavPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return cfg, nil, nil, fmt.Errorf("invalid backup file: %w", err)
	}
	profiles := payload.Profiles
	if len(profiles) == 0 && payload.Profile != nil {
		profiles = map[string]*Profile{cfg.ActiveProfile: payload.Profile}
	}
	if len(profiles) == 0 {
		return cfg, nil, nil, errors.New("backup contains no profiles")
	}

	restored := payload.Config
	// Keep this machine's ports and local-only switches.
	restored.UIPort = cfg.UIPort
	restored.MixedPort = cfg.MixedPort
	restored.SystemProxy = false
	restored.ClashAPI = false
	restored.Tun = false
	restored.AutoStart = cfg.AutoStart
	restored.URLHandler = cfg.URLHandler

	// Restore the profile list from the backup when present, otherwise keep
	// the local index and replace only the active profile content.
	if len(payload.Config.Profiles) > 0 {
		restored.Profiles = payload.Config.Profiles
		if _, ok := findProfileMeta(&restored, payload.Config.ActiveProfile); ok {
			restored.ActiveProfile = payload.Config.ActiveProfile
		} else if len(restored.Profiles) > 0 {
			restored.ActiveProfile = restored.Profiles[0].ID
		}
	} else {
		restored.Profiles = cfg.Profiles
		restored.ActiveProfile = cfg.ActiveProfile
	}
	// Drop index entries that have no profile data in the backup.
	var cleaned []ProfileMeta
	for _, m := range restored.Profiles {
		if !validProfileID(m.ID) {
			continue
		}
		if _, ok := profiles[m.ID]; ok {
			cleaned = append(cleaned, m)
		}
	}
	if len(cleaned) == 0 {
		return cfg, nil, nil, errors.New("backup profiles are empty")
	}
	restored.Profiles = cleaned
	if _, ok := findProfileMeta(&restored, restored.ActiveProfile); !ok {
		restored.ActiveProfile = restored.Profiles[0].ID
	}
	normalizeConfig(&restored)
	active := profiles[restored.ActiveProfile]
	if active == nil || len(active.Nodes) == 0 {
		return cfg, nil, nil, errors.New("backup active profile has no nodes")
	}
	return restored, active, profiles, nil
}
