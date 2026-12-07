package servers

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PlayerAction is a quick action on a connected player that has no list of
// its own (op, whitelist and ban go through AddToList / RemoveFromList).
type PlayerAction struct {
	Kind   string // "message" | "gamemode" | "teleport" | "kick"
	Player string
	Mode   string // gamemode: survival | creative | adventure | spectator
	Target string // teleport: another connected player
	Text   string // message (required) or kick reason (optional)
}

// maxGameText bounds a private message or an in-game warning.
const maxGameText = 256

var gameModes = []string{"survival", "creative", "adventure", "spectator"}

// validGameText reports whether s can be sent to the game as is: one line,
// 1 to max characters, no control character and no § (formatting code).
func validGameText(s string, maxRunes int) bool {
	n := utf8.RuneCountInString(s)
	if strings.TrimSpace(s) == "" || n > maxRunes || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '§' || r == ' ' || r == ' ' {
			return false
		}
	}
	return true
}

// playerCommand checks a and builds its RCON command. online are the names of
// the last "list" reading: a name must be there exactly, as the game spells it.
func playerCommand(a PlayerAction, online []string) (string, error) {
	if !playerName.MatchString(a.Player) {
		return "", FieldError{"name", "name_invalid"}
	}
	if !slices.Contains(online, a.Player) {
		return "", FieldError{"name", "player_offline"}
	}
	switch a.Kind {
	case "message":
		if !validGameText(a.Text, maxGameText) {
			return "", FieldError{"text", "text_invalid"}
		}
		return "tell " + a.Player + " " + a.Text, nil
	case "gamemode":
		if !slices.Contains(gameModes, a.Mode) {
			return "", FieldError{"mode", "mode_invalid"}
		}
		return "gamemode " + a.Mode + " " + a.Player, nil
	case "teleport":
		if a.Target == a.Player {
			return "", FieldError{"target", "target_self"}
		}
		if !playerName.MatchString(a.Target) || !slices.Contains(online, a.Target) {
			return "", FieldError{"target", "target_offline"}
		}
		return "tp " + a.Player + " " + a.Target, nil
	case "kick":
		cmd := "kick " + a.Player
		if strings.TrimSpace(a.Text) != "" {
			if !validGameText(a.Text, 4096) {
				return "", FieldError{"text", "text_invalid"}
			}
			cmd += " " + cleanReason(a.Text)
		}
		return cmd, nil
	}
	return "", FieldError{"action", "action_invalid"}
}

// onlineNames reads who is connected now (not the 2 s cache: an action must
// name someone who is really there).
func (s *Service) onlineNames(ctx context.Context, id string) ([]string, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.State != StateOnline {
		return nil, ErrNotRunning
	}
	out, err := s.rcon(ctx, id, "list")
	if err != nil {
		return nil, err
	}
	p, _ := ParseList(out)
	return p.Names, nil
}

// DoPlayerAction runs a quick action on a connected player. Kind may also be
// ban, op, deop or whitelist, which go through the server's lists. The text
// of a private message is never written to the audit.
func (s *Service) DoPlayerAction(ctx context.Context, id string, a PlayerAction) error {
	online, err := s.onlineNames(ctx, id)
	if err != nil {
		return err
	}
	switch a.Kind {
	case "ban", "op", "deop", "whitelist":
		if !playerName.MatchString(a.Player) {
			return FieldError{"name", "name_invalid"}
		}
		if !slices.Contains(online, a.Player) {
			return FieldError{"name", "player_offline"}
		}
		switch a.Kind {
		case "ban":
			if strings.TrimSpace(a.Text) != "" && !validGameText(a.Text, 4096) {
				return FieldError{"text", "text_invalid"}
			}
			return s.AddToList(ctx, id, Bans, a.Player, a.Text)
		case "op":
			return s.AddToList(ctx, id, Ops, a.Player, "")
		case "deop":
			return s.RemoveFromList(ctx, id, Ops, a.Player)
		default:
			return s.AddToList(ctx, id, Whitelist, a.Player, "")
		}
	}
	cmd, err := playerCommand(a, online)
	if err != nil {
		return err
	}
	out, err := s.rcon(ctx, id, cmd)
	if err != nil {
		return err
	}
	for _, t := range []string{a.Text, cleanReason(a.Text)} {
		if t != "" {
			out = strings.ReplaceAll(out, t, "")
		}
	}
	if notFound.MatchString(out) {
		return FieldError{"name", "player_offline"}
	}
	details := map[string]any{"action": a.Kind, "player": a.Player}
	switch a.Kind {
	case "gamemode":
		details["mode"] = a.Mode
	case "teleport":
		details["target"] = a.Target
	case "kick":
		if r := cleanReason(a.Text); r != "" {
			details["reason"] = r
		}
	}
	s.record(ctx, "server.player_action", id, details)
	return nil
}
