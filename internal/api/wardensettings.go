package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"warden/internal/config"
	"warden/internal/curseforge"
	"warden/internal/notify"
)

// Notifier sends a test message to a destination (notify.Dispatcher).
type Notifier interface {
	Test(ctx context.Context, d config.Destination) error
}

// settingKind says how a key of PATCH /api/settings is read.
type settingKind int

const (
	kindString settingKind = iota
	kindInt
	kindBool
	kindSecret // "" keeps the stored value, null clears it
)

// editableSettings are the warden.yaml keys the Settings page may change.
// listen and data stay in the file: they need a restart and a terminal.
var editableSettings = map[string]settingKind{
	"server.public_url":      kindString,
	"ports.min":              kindInt,
	"ports.max":              kindInt,
	"journal.retention_days": kindInt,
	"oidc.enabled":           kindBool,
	"oidc.issuer":            kindString,
	"oidc.client_id":         kindString,
	"oidc.client_secret":     kindSecret,
	"curseforge.api_key":     kindSecret,
	"oidc.display_name":      kindString,
	"notifications.language": kindString,
}

func init() {
	for _, t := range config.ServerTypes {
		editableSettings["defaults.memory_mb."+t] = kindInt
	}
}

const destinationsKey = "notifications.destinations"

// secretFields are the fields of a destination that are secrets, by type.
func secretFields(typ string) []string {
	switch typ {
	case "discord":
		return []string{"url"}
	case "ntfy", "gotify":
		return []string{"token"}
	case "webhook":
		return []string{"secret"}
	}
	return nil
}

func field(d *config.Destination, name string) *string {
	switch name {
	case "url":
		return &d.URL
	case "token":
		return &d.Token
	case "secret":
		return &d.Secret
	}
	return nil
}

// withoutSecrets blanks a destination's secrets and says which were set.
func withoutSecrets(d config.Destination, secrets map[string]bool) config.Destination {
	for _, f := range secretFields(d.Type) {
		p := field(&d, f)
		if *p != "" {
			secrets[destinationsKey+"."+d.ID+"."+f] = true
		}
		*p = ""
	}
	return d
}

func (d Deps) handleGetWardenSettings(w http.ResponseWriter, r *http.Request) {
	cfg := d.Settings.Get()
	secrets := map[string]bool{"oidc.client_secret": cfg.OIDC.ClientSecret != "", "curseforge.api_key": cfg.CurseForge.APIKey != ""}
	dests := []config.Destination{}
	for _, dest := range cfg.EffectiveDestinations() {
		dests = append(dests, withoutSecrets(dest, secrets))
	}
	values := map[string]any{
		"server.public_url":      cfg.Server.PublicURL,
		"ports.min":              cfg.Ports.Min,
		"ports.max":              cfg.Ports.Max,
		"journal.retention_days": cfg.Journal.RetentionDays,
		"oidc.enabled":           cfg.OIDC.Enabled,
		"oidc.issuer":            cfg.OIDC.Issuer,
		"oidc.client_id":         cfg.OIDC.ClientID,
		"oidc.client_secret":     "",
		"curseforge.api_key":     "",
		"oidc.display_name":      d.ssoName(),
		"notifications.language": cfg.Notifications.Language,
		destinationsKey:          dests,
	}
	for _, t := range config.ServerTypes {
		values["defaults.memory_mb."+t] = cfg.Defaults.MemoryMB[t]
	}
	oidc := map[string]any{"redirectUrl": "", "linked": nil, "subjectFromFile": cfg.OIDC.AllowedSubject != ""}
	if cfg.Server.PublicURL != "" {
		oidc["redirectUrl"] = strings.TrimSuffix(cfg.Server.PublicURL, "/") + callbackPath
	}
	if d.Auth != nil {
		if link, ok, err := d.Auth.OIDCLink(r.Context()); err == nil && ok {
			oidc["linked"] = map[string]string{"subject": link.Subject}
		}
	}
	var configError any
	if err := d.Settings.LastError(); err != nil {
		var ve *config.ValidationError
		if errors.As(err, &ve) {
			configError = map[string]any{"line": ve.Line, "code": ve.Code, "field": ve.Path}
		} else {
			configError = map[string]any{"line": 0, "code": "config.yaml_invalid"}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"values": values, "locked": d.Settings.Locked(), "secrets": secrets,
		"restartRequired": d.Settings.RestartRequired(), "configError": configError, "oidc": oidc,
	})
}

// destinationIn is a destination as the Settings page sends it: a secret
// field left "" keeps the stored value, null clears it.
type destinationIn struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	URL    *string  `json:"url"`
	Topic  string   `json:"topic"`
	Token  *string  `json:"token"`
	Secret *string  `json:"secret"`
	Events []string `json:"events"`
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugID derives a destination id from its name, unique among taken.
func slugID(name string, taken map[string]bool) string {
	base := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(base) > 32 {
		base = strings.Trim(base[:32], "-")
	}
	if base == "" {
		base = "destination"
	}
	id := base
	for n := 2; taken[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

// mergeDestination fills the secrets left "" from the stored destination.
func mergeDestination(in destinationIn, stored map[string]config.Destination) config.Destination {
	out := config.Destination{ID: in.ID, Name: strings.TrimSpace(in.Name), Type: in.Type, Topic: in.Topic, Events: in.Events}
	old, had := stored[in.ID]
	secret := map[string]bool{}
	for _, f := range secretFields(in.Type) {
		secret[f] = true
	}
	for name, v := range map[string]*string{"url": in.URL, "token": in.Token, "secret": in.Secret} {
		p := field(&out, name)
		switch {
		case v == nil:
			*p = ""
		case *v == "" && secret[name] && had && old.Type == in.Type:
			*p = *field(&old, name)
		default:
			*p = strings.TrimSpace(*v)
		}
	}
	return out
}

func (d Deps) storedDestinations() map[string]config.Destination {
	out := map[string]config.Destination{}
	for _, dest := range d.Settings.Get().EffectiveDestinations() {
		out[dest.ID] = dest
	}
	return out
}

func settingsError(w http.ResponseWriter, err error) {
	var ve *config.ValidationError
	if errors.As(err, &ve) {
		writeFieldError(w, http.StatusUnprocessableEntity, ve.Code, ve.Path)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal")
}

func (d Deps) handlePatchWardenSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]json.RawMessage
	if !decodeJSON(w, r, &in) {
		return
	}
	changes := map[string]any{}
	for key, raw := range in {
		if key == destinationsKey {
			var list []destinationIn
			if json.Unmarshal(raw, &list) != nil {
				writeFieldError(w, http.StatusUnprocessableEntity, "bad_request", key)
				return
			}
			stored := d.storedDestinations()
			taken := map[string]bool{}
			for _, x := range list {
				taken[x.ID] = x.ID != ""
			}
			dests := make([]config.Destination, 0, len(list))
			for _, x := range list {
				if x.ID == "" {
					x.ID = slugID(x.Name, taken)
					taken[x.ID] = true
				}
				dests = append(dests, mergeDestination(x, stored))
			}
			changes[key] = dests
			// The J0 single webhook now lives in the list (id "discord"). One
			// forced by the environment stays: the list shows it under that id.
			if _, forced := d.Settings.Locked()["discord.webhook_url"]; d.Settings.Get().Discord.WebhookURL != "" && !forced {
				changes["discord.webhook_url"] = ""
			}
			continue
		}
		kind, ok := editableSettings[key]
		if !ok {
			writeFieldError(w, http.StatusUnprocessableEntity, "unknown_setting", key)
			return
		}
		var err error
		switch kind {
		case kindString:
			var s string
			err = json.Unmarshal(raw, &s)
			changes[key] = strings.TrimSpace(s)
		case kindInt:
			var n int
			err = json.Unmarshal(raw, &n)
			changes[key] = n
		case kindBool:
			var b bool
			err = json.Unmarshal(raw, &b)
			changes[key] = b
		case kindSecret:
			var s *string
			err = json.Unmarshal(raw, &s)
			switch {
			case s == nil:
				changes[key] = ""
			case *s == "":
				continue // unchanged
			default:
				changes[key] = strings.TrimSpace(*s)
			}
		}
		if err != nil {
			writeFieldError(w, http.StatusUnprocessableEntity, "bad_request", key)
			return
		}
	}
	if len(changes) > 0 {
		if err := d.Settings.Save(changes); err != nil {
			settingsError(w, err)
			return
		}
		keys := make([]string, 0, len(changes))
		for k := range changes {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if _, ok := changes["curseforge.api_key"]; ok && d.Servers != nil {
			if err := d.Servers.RebuildAll(r.Context()); err != nil {
				writeError(w, http.StatusInternalServerError, "internal")
				return
			}
		}
		_ = d.Audit.Record(r.Context(), actor(r), "settings.update", "", map[string]any{"keys": keys})
	}
	d.handleGetWardenSettings(w, r)
}

// handleTestNotification sends a test message; secrets left "" are the stored ones.
func (d Deps) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Destination destinationIn `json:"destination"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if d.Notifier == nil {
		writeError(w, http.StatusServiceUnavailable, "notify_unavailable")
		return
	}
	dest := mergeDestination(in.Destination, d.storedDestinations())
	err := d.Notifier.Test(r.Context(), dest)
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	var se *notify.SendError
	if !errors.As(err, &se) {
		se = &notify.SendError{Reason: "network"}
	}
	out := map[string]any{"ok": false, "reason": se.Reason}
	if se.Status != 0 {
		out["status"] = se.Status
	}
	writeJSON(w, http.StatusOK, out)
}

// handleTestCurseForgeKey checks a key (the one sent, else the stored one)
// against CurseForge, without saving it: ok, refused, unreachable or missing.
func (d Deps) handleTestCurseForgeKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &in) {
		return
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		key = d.Settings.Get().CurseForge.APIKey
	}
	base := d.CurseForgeURL
	if base == "" {
		base = "https://api.curseforge.com"
	}
	status := "ok"
	switch err := (&curseforge.Client{BaseURL: base, Key: key}).Test(r.Context()); {
	case err == nil:
	case errors.Is(err, curseforge.ErrKeyMissing):
		status = "missing"
	case errors.Is(err, curseforge.ErrKeyRefused):
		status = "refused"
	default:
		status = "unreachable"
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}
