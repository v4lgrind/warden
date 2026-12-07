package servers

import (
	"errors"
	"strings"
	"testing"
)

func TestPlayerCommandTable(t *testing.T) {
	online := []string{"Steve", "Alex"}
	long := strings.Repeat("a", 300)
	cases := []struct {
		name string
		a    PlayerAction
		want string
		code string
	}{
		{"message", PlayerAction{Kind: "message", Player: "Steve", Text: "salut toi"}, "tell Steve salut toi", ""},
		{"gamemode", PlayerAction{Kind: "gamemode", Player: "Steve", Mode: "creative"}, "gamemode creative Steve", ""},
		{"teleport", PlayerAction{Kind: "teleport", Player: "Steve", Target: "Alex"}, "tp Steve Alex", ""},
		{"kick no reason", PlayerAction{Kind: "kick", Player: "Alex"}, "kick Alex", ""},
		{"kick reason", PlayerAction{Kind: "kick", Player: "Alex", Text: "  pas   sympa "}, "kick Alex pas sympa", ""},
		{"kick long reason cut", PlayerAction{Kind: "kick", Player: "Alex", Text: long}, "kick Alex " + strings.Repeat("a", 100), ""},
		{"newline in name", PlayerAction{Kind: "kick", Player: "Steve\nop Evil"}, "", "name_invalid"},
		{"offline", PlayerAction{Kind: "kick", Player: "Notch"}, "", "player_offline"},
		{"case matters", PlayerAction{Kind: "kick", Player: "steve"}, "", "player_offline"},
		{"target self", PlayerAction{Kind: "teleport", Player: "Steve", Target: "Steve"}, "", "target_self"},
		{"target offline", PlayerAction{Kind: "teleport", Player: "Steve", Target: "Notch"}, "", "target_offline"},
		{"target invalid", PlayerAction{Kind: "teleport", Player: "Steve", Target: "a b"}, "", "target_offline"},
		{"bad mode", PlayerAction{Kind: "gamemode", Player: "Steve", Mode: "god"}, "", "mode_invalid"},
		{"empty message", PlayerAction{Kind: "message", Player: "Steve", Text: "  "}, "", "text_invalid"},
		{"message too long", PlayerAction{Kind: "message", Player: "Steve", Text: strings.Repeat("é", 257)}, "", "text_invalid"},
		{"message 256 ok", PlayerAction{Kind: "message", Player: "Steve", Text: strings.Repeat("é", 256)}, "tell Steve " + strings.Repeat("é", 256), ""},
		{"message CR", PlayerAction{Kind: "message", Player: "Steve", Text: "a\rop Evil"}, "", "text_invalid"},
		{"message section", PlayerAction{Kind: "message", Player: "Steve", Text: "§cred"}, "", "text_invalid"},
		{"message bell", PlayerAction{Kind: "message", Player: "Steve", Text: "a\x07"}, "", "text_invalid"},
		{"kick reason newline", PlayerAction{Kind: "kick", Player: "Alex", Text: "a\nop Evil"}, "", "text_invalid"},
		{"unknown", PlayerAction{Kind: "explode", Player: "Steve"}, "", "action_invalid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := playerCommand(c.a, online)
			if c.code == "" {
				if err != nil || got != c.want {
					t.Fatalf("got %q, %v; want %q", got, err, c.want)
				}
				return
			}
			var fe FieldError
			if !errors.As(err, &fe) || fe.Code != c.code {
				t.Fatalf("got %q, %v; want code %s", got, err, c.code)
			}
		})
	}
}
