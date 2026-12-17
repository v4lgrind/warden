package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"strings"
)

// NewSetupCode draws the code that proves, on a fresh Warden, that whoever
// creates the admin account can read its logs. 60 random bits: XXXX-XXXX-XXXX.
func NewSetupCode() string {
	t := rand.Text()
	return t[:4] + "-" + t[4:8] + "-" + t[8:12]
}

// SetupCodeMatches compares a typed code to the drawn one, ignoring case,
// spaces and dashes. Nothing matches an empty drawn code.
func SetupCodeMatches(drawn, typed string) bool {
	norm := func(s string) []byte {
		return []byte(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s)))
	}
	return drawn != "" && subtle.ConstantTimeCompare(norm(drawn), norm(typed)) == 1
}
