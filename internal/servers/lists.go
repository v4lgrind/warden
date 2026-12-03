package servers

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"regexp"
	"strings"

	"warden/internal/mcconfig"
	"warden/internal/mojang"
)

// ListKind names one of the server's player lists.
type ListKind string

const (
	Whitelist ListKind = "whitelist"
	Ops       ListKind = "ops"
	Bans      ListKind = "bans"
	IPBans    ListKind = "ipbans"
)

// ErrMojangUnavailable: the player could not be resolved because Mojang did not answer.
var ErrMojangUnavailable = errors.New("servers: Mojang API unavailable")

// ListEntry is one entry of a player list, as the UI shows it.
type ListEntry struct {
	Name    string `json:"name,omitempty"`
	UUID    string `json:"uuid,omitempty"`
	IP      string `json:"ip,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Created string `json:"created,omitempty"`
	Level   int    `json:"level,omitempty"`
}

var (
	playerName = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)
	listFiles  = map[ListKind]string{Whitelist: "whitelist.json", Ops: "ops.json", Bans: "banned-players.json", IPBans: "banned-ips.json"}
	notFound   = regexp.MustCompile(`(?i)does not exist|unknown player|no player was found|not found`)
)

// ParseListKind validates a kind from a URL.
func ParseListKind(s string) (ListKind, bool) {
	k := ListKind(s)
	_, ok := listFiles[k]
	return k, ok
}

// readList reads a list file inside the server's data folder.
func readList(root *os.Root, name string) ([]map[string]any, error) {
	b, err := mcconfig.ReadFile(root, name)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(strings.TrimSpace(string(b))) == 0) {
		return []map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListEntries reads a player list from its JSON file (the game keeps it up to date).
func (s *Service) ListEntries(ctx context.Context, id string, kind ListKind) ([]ListEntry, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	raw, err := readList(root, listFiles[kind])
	if err != nil {
		return nil, err
	}
	out := make([]ListEntry, 0, len(raw))
	for _, r := range raw {
		e := ListEntry{}
		e.Name, _ = r["name"].(string)
		e.UUID, _ = r["uuid"].(string)
		e.IP, _ = r["ip"].(string)
		e.Reason, _ = r["reason"].(string)
		e.Created, _ = r["created"].(string)
		if l, ok := r["level"].(float64); ok {
			e.Level = int(l)
		}
		out = append(out, e)
	}
	return out, nil
}

func validTarget(kind ListKind, target string) bool {
	if kind == IPBans {
		return net.ParseIP(target) != nil
	}
	return playerName.MatchString(target)
}

func cleanReason(r string) string {
	r = strings.Join(strings.Fields(r), " ")
	if len([]rune(r)) > 100 {
		r = string([]rune(r)[:100])
	}
	return r
}

// listMode says how a list edit reaches the server: a command when it is
// online, the JSON file when its container is down. While it starts or stops
// the game may already hold the file in memory, so the edit has to wait.
func listMode(v View) (online bool, err error) {
	switch v.State {
	case StateOnline:
		return true, nil
	case StateStarting, StateStopping:
		return false, ErrBusy
	}
	return false, nil
}

// AddToList adds a player (or an IP for IPBans). A running server applies it
// at once through its own command; a stopped one gets its JSON file edited.
func (s *Service) AddToList(ctx context.Context, id string, kind ListKind, target, reason string) error {
	if !validTarget(kind, target) {
		return FieldError{"name", "name_invalid"}
	}
	reason = cleanReason(reason)
	v, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	online, err := listMode(v)
	if err != nil {
		return err
	}
	if online {
		cmd := map[ListKind]string{Whitelist: "whitelist add ", Ops: "op ", Bans: "ban ", IPBans: "ban-ip "}[kind] + target
		if (kind == Bans || kind == IPBans) && reason != "" {
			cmd += " " + reason
		}
		err = s.listCommand(ctx, id, cmd, reason)
	} else {
		err = s.editList(ctx, id, kind, target, reason)
	}
	if err == nil {
		s.record(ctx, "server.list_add", id, map[string]any{"list": string(kind), "target": target})
	}
	return err
}

// RemoveFromList is the reverse of AddToList.
func (s *Service) RemoveFromList(ctx context.Context, id string, kind ListKind, target string) error {
	if !validTarget(kind, target) {
		return FieldError{"name", "name_invalid"}
	}
	v, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	online, err := listMode(v)
	if err != nil {
		return err
	}
	if online {
		cmd := map[ListKind]string{Whitelist: "whitelist remove ", Ops: "deop ", Bans: "pardon ", IPBans: "pardon-ip "}[kind] + target
		err = s.listCommand(ctx, id, cmd, "")
	} else {
		err = s.removeFromFile(id, kind, target)
	}
	if err == nil {
		s.record(ctx, "server.list_remove", id, map[string]any{"list": string(kind), "target": target})
	}
	return err
}

func (s *Service) removeFromFile(id string, kind ListKind, target string) error {
	root, err := s.dataRoot(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	raw, err := readList(root, listFiles[kind])
	if err != nil {
		return err
	}
	kept := raw[:0]
	for _, r := range raw {
		if !matches(kind, r, target) {
			kept = append(kept, r)
		}
	}
	return writeList(root, listFiles[kind], kept)
}

// listCommand runs a list command; reason is cut out of the reply first, since
// the game echoes it and it could contain "not found".
func (s *Service) listCommand(ctx context.Context, id, cmd, reason string) error {
	out, err := s.Command(ctx, id, cmd)
	if err != nil {
		return err
	}
	if reason != "" {
		out = strings.ReplaceAll(out, reason, "")
	}
	if notFound.MatchString(out) {
		return FieldError{"name", "player_not_found"}
	}
	return nil
}

func matches(kind ListKind, r map[string]any, target string) bool {
	if kind == IPBans {
		ip, _ := r["ip"].(string)
		return ip == target
	}
	name, _ := r["name"].(string)
	return strings.EqualFold(name, target)
}

func (s *Service) editList(ctx context.Context, id string, kind ListKind, target, reason string) error {
	root, err := s.dataRoot(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	raw, err := readList(root, listFiles[kind])
	if err != nil {
		return err
	}
	for _, r := range raw {
		if matches(kind, r, target) {
			return nil // already there
		}
	}
	entry := map[string]any{}
	if kind == IPBans {
		entry["ip"] = target
	} else {
		uuid, name, err := s.resolvePlayer(ctx, id, target)
		if err != nil {
			return err
		}
		entry["uuid"], entry["name"] = uuid, name
	}
	switch kind {
	case Ops:
		entry["level"], entry["bypassesPlayerLimit"] = 4, false
	case Bans, IPBans:
		if reason == "" {
			reason = "Banned by Warden"
		}
		entry["created"] = s.now().UTC().Format("2006-01-02 15:04:05 -0700")
		entry["source"], entry["expires"], entry["reason"] = "Warden", "forever", reason
	}
	return writeList(root, listFiles[kind], append(raw, entry))
}

// resolvePlayer finds the UUID the server will use for a name: Mojang's in
// online mode, the derived offline UUID otherwise.
func (s *Service) resolvePlayer(ctx context.Context, id, name string) (string, string, error) {
	if c, err := s.GetConfig(ctx, id); err == nil && c.Values["online-mode"] == "false" {
		return mojang.OfflineUUID(name), name, nil
	}
	// One client for the service's life, so its 24-hour cache is reused.
	s.mu.Lock()
	if s.Mojang == nil {
		s.Mojang = &mojang.Client{}
	}
	client := s.Mojang
	s.mu.Unlock()
	uuid, canonical, err := client.Lookup(ctx, name)
	switch {
	case errors.Is(err, mojang.ErrNotFound):
		return "", "", FieldError{"name", "player_not_found"}
	case err != nil:
		return "", "", ErrMojangUnavailable
	}
	return uuid, canonical, nil
}

func writeList(root *os.Root, name string, entries []map[string]any) error {
	b, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return mcconfig.WriteFileAtomic(root, name, append(b, '\n'))
}
