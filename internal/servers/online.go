package servers

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// onlineCacheFor is how long a reading of the online players is shared by
// every request (tabs open on the same server).
const onlineCacheFor = 2 * time.Second

// OnlinePlayer is a connected player as the Players tab shows it. Nil fields
// could not be read (modded server, plugin that changes the output).
type OnlinePlayer struct {
	Name        string   `json:"name"`
	GameMode    *string  `json:"gameMode"`
	Dimension   *string  `json:"dimension"`
	Pos         *[3]int  `json:"pos"`
	Health      *float64 `json:"health"`
	Op          bool     `json:"op"`
	Whitelisted bool     `json:"whitelisted"`
}

type cachedOnline struct {
	players []OnlinePlayer
	at      time.Time
}

var (
	entityData = regexp.MustCompile(`has the following entity data: (.*)$`)
	posValue   = regexp.MustCompile(`^\[(-?[\d.]+)d?, (-?[\d.]+)d?, (-?[\d.]+)d?\]$`)
	numValue   = regexp.MustCompile(`^(-?[\d.]+)[fdbsL]?$`)
)

// ParseEntityData reads the value of "data get entity <name> <path>".
func ParseEntityData(out string) (string, bool) {
	out = strings.TrimSpace(sectionCode.ReplaceAllString(out, ""))
	m := entityData.FindStringSubmatch(out)
	if m == nil {
		return "", false
	}
	return strings.TrimSpace(m[1]), true
}

// rcon runs a game command without writing it to the audit: for Warden's own
// readings and for actions whose audit line is written by the caller.
func (s *Service) rcon(ctx context.Context, id, cmd string) (string, error) {
	return s.Engine.Exec(ctx, containerName(id), "rcon-cli", "--", cmd)
}

// OnlinePlayers reads who is connected, with their mode, place and health.
// A reading is shared for 2 s; nothing runs when nobody asks.
func (s *Service) OnlinePlayers(ctx context.Context, id string) ([]OnlinePlayer, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.State != StateOnline {
		return nil, ErrNotRunning
	}
	now := s.now()
	s.mu.Lock()
	if c, ok := s.online[id]; ok && now.Sub(c.at) < onlineCacheFor {
		s.mu.Unlock()
		return c.players, nil
	}
	s.mu.Unlock()
	// Requests arriving while a reading runs wait for it instead of starting
	// their own: one reading is 1 + 4 commands per player.
	res, err, _ := s.onlineFlight.Do(id, func() (any, error) { return s.readOnline(ctx, id, now) })
	if err != nil {
		return nil, err
	}
	return res.([]OnlinePlayer), nil
}

func (s *Service) readOnline(ctx context.Context, id string, now time.Time) ([]OnlinePlayer, error) {
	out, err := s.rcon(ctx, id, "list")
	if err != nil {
		return nil, err
	}
	list, _ := ParseList(out)
	ops, _ := s.ListEntries(ctx, id, Ops)
	white, _ := s.ListEntries(ctx, id, Whitelist)
	players := make([]OnlinePlayer, 0, len(list.Names))
	for _, name := range list.Names {
		p := OnlinePlayer{Name: name, Op: inList(ops, name), Whitelisted: inList(white, name)}
		if playerName.MatchString(name) {
			s.readEntity(ctx, id, &p)
		}
		players = append(players, p)
	}
	s.mu.Lock()
	if s.online == nil {
		s.online = map[string]cachedOnline{}
	}
	s.online[id] = cachedOnline{players: players, at: now}
	s.mu.Unlock()
	return players, nil
}

func inList(entries []ListEntry, name string) bool {
	for _, e := range entries {
		if strings.EqualFold(e.Name, name) {
			return true
		}
	}
	return false
}

func (s *Service) readEntity(ctx context.Context, id string, p *OnlinePlayer) {
	get := func(path string) (string, bool) {
		out, err := s.rcon(ctx, id, "data get entity "+p.Name+" "+path)
		if err != nil {
			return "", false
		}
		return ParseEntityData(out)
	}
	if v, ok := get("playerGameType"); ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < len(gameModes) {
			mode := gameModes[n]
			p.GameMode = &mode
		}
	}
	if v, ok := get("Dimension"); ok {
		if d, err := strconv.Unquote(v); err == nil && d != "" {
			p.Dimension = &d
		}
	}
	if v, ok := get("Pos"); ok {
		if m := posValue.FindStringSubmatch(v); m != nil {
			var pos [3]int
			okAll := true
			for i := range 3 {
				f, err := strconv.ParseFloat(m[i+1], 64)
				if err != nil {
					okAll = false
					break
				}
				pos[i] = int(math.Round(f))
			}
			if okAll {
				p.Pos = &pos
			}
		}
	}
	if v, ok := get("Health"); ok {
		if m := numValue.FindStringSubmatch(v); m != nil {
			if f, err := strconv.ParseFloat(m[1], 64); err == nil {
				p.Health = &f
			}
		}
	}
}
