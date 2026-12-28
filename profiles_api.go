package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func firstNodeName(p *Profile, preferred string) string {
	if p == nil || len(p.Nodes) == 0 {
		return preferred
	}
	if preferred != "" {
		for _, n := range p.Nodes {
			if n.Name == preferred {
				return preferred
			}
		}
	}
	return p.Nodes[0].Name
}

func filterGroupSelections(p *Profile, in map[string]string) map[string]string {
	out := map[string]string{}
	if p == nil {
		return out
	}
	for _, g := range p.Groups {
		if sel, ok := in[g.Name]; ok && sel != "" {
			for _, m := range groupMemberNames(p, g) {
				if m == sel {
					out[g.Name] = sel
					break
				}
			}
		}
	}
	return out
}

func (a *App) applyProfileMetaToCfg(meta ProfileMeta) {
	a.cfg.Selected = meta.Selected
	a.cfg.GroupSelections = cloneStringMap(meta.GroupSelections)
	a.cfg.ExtraRules = meta.ExtraRules
	a.cfg.Script = meta.Script
	a.cfg.SubscriptionURL = meta.URL
	a.cfg.UserAgent = meta.UserAgent
}

// importProfileText parses text and replaces the active profile content.
func (a *App) importProfileText(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("paste Clash YAML or vless:// anytls:// trojan:// links first")
	}
	p, err := parseProfile([]byte(text))
	if err != nil {
		return err
	}
	p.UpdatedAt = time.Now().Unix()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.profile = p
	a.updated = time.Now()
	a.cfg.Selected = firstNodeName(p, "")
	a.cfg.GroupSelections = map[string]string{}
	a.cfg.ExtraRules = ""
	a.cfg.Script = ""
	a.cfg.SubscriptionURL = ""
	a.cfg.UserAgent = ""
	if idx, ok := findProfileMeta(&a.cfg, a.cfg.ActiveProfile); ok {
		a.cfg.Profiles[idx].Kind = "local"
		a.cfg.Profiles[idx].URL = ""
		a.cfg.Profiles[idx].UserAgent = ""
		a.cfg.Profiles[idx].Script = ""
	}
	if a.cfg.Mode == "rule" && len(p.Rules) == 0 {
		a.cfg.Mode = "global"
	}
	a.tester.mu.Lock()
	a.tester.results = map[string]DelayResult{}
	a.tester.mu.Unlock()
	if err := a.persistActiveProfileLocked(p); err != nil {
		return err
	}
	return a.restartIfRunningLocked()
}

// createProfile builds a new remote or local profile and activates it.
func (a *App) createProfile(name, kind, subURL, text, ua string) error {
	kind = strings.ToLower(strings.TrimSpace(kind))
	name = strings.TrimSpace(name)
	subURL = strings.TrimSpace(subURL)
	var (
		p   *Profile
		err error
	)
	switch kind {
	case "remote":
		if subURL == "" {
			return errors.New("subscription URL is empty")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		raw, ferr := fetchSubscription(ctx, subURL, ua)
		if ferr != nil {
			return ferr
		}
		p, err = parseProfile(raw)
		if err != nil {
			return err
		}
		_ = resolveProviders(ctx, p, ua)
		if name == "" {
			name = profileNameFromURL(subURL)
		}
	case "local":
		text = strings.TrimSpace(text)
		if text == "" {
			return errors.New("paste Clash YAML or share links for the local profile")
		}
		p, err = parseProfile([]byte(text))
		if err != nil {
			return err
		}
		if name == "" {
			name = "Local profile"
		}
	default:
		return errors.New("profile kind must be remote or local")
	}
	p.UpdatedAt = time.Now().Unix()
	id := newProfileID()

	a.mu.Lock()
	defer a.mu.Unlock()
	// Persist the active profile state before switching away.
	if idx := activeProfileIndex(&a.cfg); idx >= 0 {
		a.syncActiveMetaLocked()
		if err := saveProfileData(a.cfg.ActiveProfile, a.profile); err != nil {
			return err
		}
	}
	meta := ProfileMeta{
		ID: id, Name: name, Kind: kind, URL: subURL, UserAgent: ua,
		UpdatedAt: p.UpdatedAt, Selected: firstNodeName(p, ""),
		GroupSelections: map[string]string{}, ExtraRules: "",
	}
	a.cfg.Profiles = append(a.cfg.Profiles, meta)
	a.cfg.ActiveProfile = id
	a.applyProfileMetaToCfg(meta)
	a.profile = p
	a.updated = time.Now()
	if a.cfg.Mode == "rule" && len(p.Rules) == 0 {
		a.cfg.Mode = "global"
	}
	a.tester.mu.Lock()
	a.tester.results = map[string]DelayResult{}
	a.tester.mu.Unlock()
	if err := saveProfileData(id, p); err != nil {
		return err
	}
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	return a.restartIfRunningLocked()
}

func (a *App) switchProfile(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id == a.cfg.ActiveProfile {
		return nil
	}
	idx, ok := findProfileMeta(&a.cfg, id)
	if !ok {
		return errors.New("profile not found")
	}
	oldIdx := activeProfileIndex(&a.cfg)
	if oldIdx >= 0 {
		a.syncActiveMetaLocked()
		if err := saveProfileData(a.cfg.ActiveProfile, a.profile); err != nil {
			return err
		}
	}
	meta := a.cfg.Profiles[idx]
	p, err := loadProfileData(id)
	if err != nil {
		return err
	}
	a.cfg.ActiveProfile = id
	a.applyProfileMetaToCfg(meta)
	a.cfg.Selected = firstNodeName(p, a.cfg.Selected)
	a.cfg.GroupSelections = filterGroupSelections(p, a.cfg.GroupSelections)
	a.profile = p
	if meta.UpdatedAt > 0 {
		a.updated = time.Unix(meta.UpdatedAt, 0)
	} else {
		a.updated = time.Time{}
	}
	if a.cfg.Mode == "rule" && len(p.Rules) == 0 {
		a.cfg.Mode = "global"
	}
	a.tester.mu.Lock()
	a.tester.results = map[string]DelayResult{}
	a.tester.mu.Unlock()
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	return a.applyProfileChangeRestartLocked()
}

func (a *App) renameProfile(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("profile name is empty")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	idx, ok := findProfileMeta(&a.cfg, id)
	if !ok {
		return errors.New("profile not found")
	}
	a.cfg.Profiles[idx].Name = name
	return saveConfig(a.cfg)
}

func (a *App) deleteProfile(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.cfg.Profiles) <= 1 {
		return errors.New("cannot delete the last profile")
	}
	idx, ok := findProfileMeta(&a.cfg, id)
	if !ok {
		return errors.New("profile not found")
	}
	active := id == a.cfg.ActiveProfile
	var nextID string
	if active {
		for i := range a.cfg.Profiles {
			if a.cfg.Profiles[i].ID != id {
				nextID = a.cfg.Profiles[i].ID
				break
			}
		}
	}
	a.cfg.Profiles = append(a.cfg.Profiles[:idx], a.cfg.Profiles[idx+1:]...)
	if active {
		metaIdx, _ := findProfileMeta(&a.cfg, nextID)
		meta := a.cfg.Profiles[metaIdx]
		p, err := loadProfileData(nextID)
		if err != nil {
			return err
		}
		a.cfg.ActiveProfile = nextID
		a.applyProfileMetaToCfg(meta)
		a.cfg.Selected = firstNodeName(p, a.cfg.Selected)
		a.cfg.GroupSelections = filterGroupSelections(p, a.cfg.GroupSelections)
		a.profile = p
		if meta.UpdatedAt > 0 {
			a.updated = time.Unix(meta.UpdatedAt, 0)
		} else {
			a.updated = time.Time{}
		}
		if a.cfg.Mode == "rule" && len(p.Rules) == 0 {
			a.cfg.Mode = "global"
		}
		a.tester.mu.Lock()
		a.tester.results = map[string]DelayResult{}
		a.tester.mu.Unlock()
	}
	if path, err := profileDataPath(id); err == nil {
		_ = os.Remove(path)
	}
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	if active {
		return a.applyProfileChangeRestartLocked()
	}
	return nil
}

// --- handlers ---------------------------------------------------------------

func (a *App) handleProfileCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		URL       string `json:"url"`
		Text      string `json:"text"`
		UserAgent string `json:"user_agent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.createProfile(req.Name, req.Kind, req.URL, req.Text, req.UserAgent); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleProfileSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.switchProfile(req.ID); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleProfileRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.renameProfile(req.ID, req.Name); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleProfileDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.deleteProfile(req.ID); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.state())
}

func (a *App) handleNodeGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	name := r.URL.Query().Get("name")
	a.mu.Lock()
	defer a.mu.Unlock()
	n, ok := findNode(a.profile, name)
	if !ok {
		writeErr(w, http.StatusNotFound, errors.New("node not found"))
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (a *App) handleNodeUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	var req struct {
		OriginalName string   `json:"original_name"`
		NewName      string   `json:"new_name"`
		Server       string   `json:"server"`
		Port         int      `json:"port"`
		UUID         string   `json:"uuid"`
		Flow         string   `json:"flow"`
		Password     string   `json:"password"`
		SNI          string   `json:"sni"`
		Network      string   `json:"network"`
		PBK          string   `json:"pbk"`
		SID          string   `json:"sid"`
		SkipCert     bool     `json:"skip_cert_verify"`
		Fingerprint  string   `json:"fingerprint"`
		Fragment     bool     `json:"fragment"`
		RecordFrag   bool     `json:"record_fragment"`
		ALPN         []string `json:"alpn"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.Server = strings.TrimSpace(req.Server)
	if req.Server == "" || req.Port < 1 || req.Port > 65535 {
		writeErr(w, http.StatusBadRequest, errors.New("server and port are required (port 1-65535)"))
		return
	}
	if req.Fingerprint != "" && !validStealthFingerprint(req.Fingerprint) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid fingerprint"))
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	idx := -1
	for i := range a.profile.Nodes {
		if a.profile.Nodes[i].Name == req.OriginalName {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeErr(w, http.StatusNotFound, errors.New("node not found"))
		return
	}
	n := &a.profile.Nodes[idx]
	newName := strings.TrimSpace(req.NewName)
	if newName != "" && newName != n.Name {
		for _, other := range a.profile.Nodes {
			if other.Name == newName {
				writeErr(w, http.StatusBadRequest, errors.New("another node already uses that name"))
				return
			}
		}
		oldName := n.Name
		same := func(s string) bool { return s == oldName }
		for gi := range a.profile.Groups {
			g := &a.profile.Groups[gi]
			for i, m := range g.Proxies {
				if same(m) {
					g.Proxies[i] = newName
				}
			}
		}
		for ri := range a.profile.Rules {
			if same(a.profile.Rules[ri].Target) {
				a.profile.Rules[ri].Target = newName
			}
		}
		for key, list := range a.profile.ProviderNodes {
			for i, m := range list {
				if same(m) {
					list[i] = newName
				}
			}
			a.profile.ProviderNodes[key] = list
		}
		if a.cfg.Selected == oldName {
			a.cfg.Selected = newName
		}
		for gname, sel := range a.cfg.GroupSelections {
			if sel == oldName {
				a.cfg.GroupSelections[gname] = newName
			}
		}
		n.Name = newName
	}
	switch n.Type {
	case "vless":
		if strings.TrimSpace(req.UUID) == "" {
			writeErr(w, http.StatusBadRequest, errors.New("VLESS requires a UUID"))
			return
		}
		n.UUID = strings.TrimSpace(req.UUID)
		n.Flow = strings.TrimSpace(req.Flow)
		n.RealityPublicKey = strings.TrimSpace(req.PBK)
		n.RealityShortID = strings.TrimSpace(req.SID)
	case "anytls", "trojan":
		if strings.TrimSpace(req.Password) == "" {
			writeErr(w, http.StatusBadRequest, errors.New("password is required"))
			return
		}
		n.Password = strings.TrimSpace(req.Password)
	}
	n.Server = req.Server
	n.Port = req.Port
	n.SNI = strings.TrimSpace(req.SNI)
	if req.Network != "" {
		n.Network = req.Network
	}
	n.SkipCertVerify = req.SkipCert
	n.Fingerprint = req.Fingerprint
	n.Fragment = req.Fragment
	n.RecordFragment = req.RecordFrag
	var alpn []string
	for _, a := range req.ALPN {
		if p := strings.TrimSpace(a); p != "" {
			alpn = append(alpn, p)
		}
	}
	n.ALPN = alpn
	a.tester.mu.Lock()
	delete(a.tester.results, n.Name)
	a.tester.mu.Unlock()
	if err := a.persistActiveProfileLocked(a.profile); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := a.restartIfRunningLocked(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, a.stateLocked())
}

// --- deep links -------------------------------------------------------------

type deepLinkAction struct {
	Kind string // remote | import
	URL  string
	Name string
	Text string
}

func parseDeepLinkArgs(args []string) []deepLinkAction {
	var actions []deepLinkAction
	var links []string
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		if arg == "" {
			continue
		}
		lower := strings.ToLower(arg)
		if strings.HasPrefix(lower, "mist://") {
			u, err := url.Parse(arg)
			if err != nil {
				continue
			}
			q := u.Query()
			target := q.Get("url")
			if strings.HasPrefix(lower, "mist://install-config") {
				if target != "" {
					actions = append(actions, deepLinkAction{Kind: "remote", URL: target, Name: profileNameFromURL(target)})
				}
			} else if strings.HasPrefix(lower, "mist://import") {
				if target != "" {
					if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
						actions = append(actions, deepLinkAction{Kind: "remote", URL: target, Name: profileNameFromURL(target)})
					} else {
						links = append(links, target)
					}
				}
				if text := q.Get("text"); text != "" {
					links = append(links, text)
				}
			}
			continue
		}
		if strings.HasPrefix(lower, "vless://") || strings.HasPrefix(lower, "anytls://") || strings.HasPrefix(lower, "trojan://") {
			links = append(links, arg)
		}
	}
	if len(links) > 0 {
		actions = append(actions, deepLinkAction{Kind: "import", Text: strings.Join(links, "\n")})
	}
	return actions
}

func (a *App) applyDeepLinks(args []string) {
	for _, act := range parseDeepLinkArgs(args) {
		var err error
		if act.Kind == "remote" {
			err = a.createProfile(act.Name, "remote", act.URL, "", "")
		} else {
			err = a.importProfileText(act.Text)
		}
		if err != nil {
			a.mu.Lock()
			a.lastError = err.Error()
			a.mu.Unlock()
		}
	}
}
