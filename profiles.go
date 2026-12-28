package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// removeLegacyPlaintextFiles deletes the pre-profile-store plaintext caches
// (profile.json / nodes.json) after their contents were sealed into
// profiles/*.json, so credentials do not linger in plaintext on disk.
func removeLegacyPlaintextFiles() {
	if p, err := profilePath(); err == nil {
		_ = os.Remove(p)
	}
	if p, err := nodesCachePath(); err == nil {
		_ = os.Remove(p)
	}
}

func profilesDir() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "profiles")
	if err := os.MkdirAll(p, 0o700); err != nil {
		return "", err
	}
	return p, nil
}

// validProfileID restricts profile IDs to a safe filename alphabet so a
// tampered config.json or WebDAV backup cannot escape the profiles directory.
func validProfileID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func profileDataPath(id string) (string, error) {
	if !validProfileID(id) {
		return "", errors.New("invalid profile id")
	}
	dir, err := profilesDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, id+".json"), nil
}

func newProfileID() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		return "p" + time.Now().Format("150405")
	}
	return hex.EncodeToString(b)
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func profileNameFromURL(raw string) string {
	if raw == "" {
		return "Local profile"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "Remote profile"
	}
	return u.Hostname()
}

func loadProfileData(id string) (*Profile, error) {
	path, err := profileDataPath(id)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Profile{}, nil
		}
		return nil, err
	}
	raw, err = openSealed(raw)
	if err != nil {
		return nil, err
	}
	var p Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func saveProfileData(id string, p *Profile) error {
	path, err := profileDataPath(id)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	sealed, err := sealBytes(raw)
	if err != nil {
		return err
	}
	return atomicWrite(path, sealed)
}

func findProfileMeta(cfg *StoredConfig, id string) (int, bool) {
	for i := range cfg.Profiles {
		if cfg.Profiles[i].ID == id {
			return i, true
		}
	}
	return -1, false
}

func activeProfileIndex(cfg *StoredConfig) int {
	if i, ok := findProfileMeta(cfg, cfg.ActiveProfile); ok {
		return i
	}
	if len(cfg.Profiles) > 0 {
		cfg.ActiveProfile = cfg.Profiles[0].ID
		return 0
	}
	return -1
}

// ensureProfiles migrates the legacy single-profile cache (profile.json /
// nodes.json) into the profiles store and returns the active profile content.
func ensureProfiles(cfg *StoredConfig) (*Profile, error) {
	if len(cfg.Profiles) == 0 {
		legacy, _ := loadProfile()
		if legacy == nil {
			legacy = &Profile{}
		}
		kind := "local"
		name := "Local profile"
		if strings.TrimSpace(cfg.SubscriptionURL) != "" {
			kind = "remote"
			name = profileNameFromURL(cfg.SubscriptionURL)
		}
		meta := ProfileMeta{
			ID: "default", Name: name, Kind: kind,
			URL: cfg.SubscriptionURL, UserAgent: cfg.UserAgent,
			UpdatedAt: time.Now().Unix(), Selected: cfg.Selected,
			GroupSelections: cloneStringMap(cfg.GroupSelections), ExtraRules: cfg.ExtraRules,
		}
		cfg.Profiles = []ProfileMeta{meta}
		cfg.ActiveProfile = meta.ID
		if err := saveProfileData(meta.ID, legacy); err != nil {
			return nil, err
		}
		if err := saveConfig(*cfg); err != nil {
			return nil, err
		}
		removeLegacyPlaintextFiles()
		return legacy, nil
	}
	idx := activeProfileIndex(cfg)
	if idx < 0 {
		return &Profile{}, nil
	}
	meta := &cfg.Profiles[idx]
	p, err := loadProfileData(meta.ID)
	if err != nil {
		return nil, err
	}
	// The active meta is the source of truth for per-profile routing state.
	cfg.Selected = meta.Selected
	cfg.GroupSelections = cloneStringMap(meta.GroupSelections)
	cfg.ExtraRules = meta.ExtraRules
	cfg.Script = meta.Script
	cfg.SubscriptionURL = meta.URL
	cfg.UserAgent = meta.UserAgent
	if p == nil {
		p = &Profile{}
	}
	return p, nil
}

// syncActiveMetaLocked copies the current per-profile choices into the profile
// index. Callers must hold a.mu.
func (a *App) syncActiveMetaLocked() {
	idx := activeProfileIndex(&a.cfg)
	if idx < 0 {
		return
	}
	m := &a.cfg.Profiles[idx]
	m.Selected = a.cfg.Selected
	m.GroupSelections = cloneStringMap(a.cfg.GroupSelections)
	m.ExtraRules = a.cfg.ExtraRules
	m.Script = a.cfg.Script
	m.URL = a.cfg.SubscriptionURL
	m.UserAgent = a.cfg.UserAgent
	if !a.updated.IsZero() {
		m.UpdatedAt = a.updated.Unix()
	}
}

// persistActiveProfileLocked saves the active profile content and the config
// index. Callers must hold a.mu.
func (a *App) persistActiveProfileLocked(p *Profile) error {
	if p == nil {
		p = a.profile
	}
	a.syncActiveMetaLocked()
	if err := saveProfileData(a.cfg.ActiveProfile, p); err != nil {
		return err
	}
	return saveConfig(a.cfg)
}

// deepCopyProfile clones a profile through JSON so scripts and callers can
// modify the copy without touching stored state.
func deepCopyProfile(p *Profile) *Profile {
	if p == nil {
		return &Profile{}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return p
	}
	var cp Profile
	if err := json.Unmarshal(raw, &cp); err != nil {
		return p
	}
	return &cp
}

func copyProfileMeta(m ProfileMeta) ProfileMeta {
	m.GroupSelections = cloneStringMap(m.GroupSelections)
	return m
}
