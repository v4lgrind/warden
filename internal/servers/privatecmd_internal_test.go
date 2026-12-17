package servers

import "testing"

func TestWithoutPrivateText(t *testing.T) {
	for in, want := range map[string]string{
		"tell Steve mon code est 1234":        "tell Steve …",
		"minecraft:msg @a[name=Steve] secret": "minecraft:msg @a[name=Steve] …",
		"W Steve secret":                      "W Steve …",
		"execute as @a run tell Steve secret": "execute as @a run tell Steve …",
		"say bonjour à tous":                  "say bonjour à tous",
		"tellraw @a {\"text\":\"annonce\"}":   "tellraw @a {\"text\":\"annonce\"}",
		"whitelist add Steve":                 "whitelist add Steve",
		"tell Steve":                          "tell Steve",
	} {
		if got := withoutPrivateText(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
