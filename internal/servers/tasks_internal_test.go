package servers

import "testing"

func TestFormatDelay(t *testing.T) {
	for _, c := range []struct {
		sec       int
		lang, out string
	}{
		{300, "fr", "5 minutes"},
		{60, "fr", "1 minute"},
		{10, "fr", "10 secondes"},
		{90, "fr", "90 secondes"},
		{3600, "fr", "1 heure"},
		{300, "en", "5 minutes"},
		{60, "en", "1 minute"},
		{10, "en", "10 seconds"},
		{3600, "en", "1 hour"},
		{30, "de", "30 secondes"},
	} {
		if got := formatDelay(c.sec, c.lang); got != c.out {
			t.Errorf("formatDelay(%d, %s) = %q, want %q", c.sec, c.lang, got, c.out)
		}
	}
}
