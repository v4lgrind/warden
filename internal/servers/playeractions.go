package servers

import (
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
