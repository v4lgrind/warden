package servers

import (
	"strings"
	"testing"
	"time"

	"warden/internal/mclog"
)

var (
	errEntry = mclog.Entry{Level: "ERROR", Text: "Could not save chunk 12, 40\njava.io.IOException: disk\n\tat a.B.c(B.java:1)"}
	lagEntry = mclog.Entry{Level: "WARN", Text: "Can't keep up! Is the server overloaded? Running 2504ms or 50 ticks behind"}
	online   = func() bool { return true }
	offline  = func() bool { return false }
)

func TestDetectorStartupErrorsNoBadge(t *testing.T) {
	var d detector
	got := d.feed(errEntry, t0, offline)
	if len(got) != 1 || got[0].Kind != EventLogStartupError || got[0].Badge {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got[0].Excerpt, "IOException") {
		t.Fatalf("excerpt = %q", got[0].Excerpt)
	}
}

func TestDetectorOncePerSignaturePerSession(t *testing.T) {
	var d detector
	if got := d.feed(errEntry, t0, online); len(got) != 1 || got[0].Kind != EventLogError || !got[0].Badge {
		t.Fatalf("first: %+v", got)
	}
	again := errEntry
	again.Text = strings.Replace(errEntry.Text, "12, 40", "99, -3", 1)
	if got := d.feed(again, t0.Add(time.Minute), online); len(got) != 0 {
		t.Fatalf("repeat: %+v", got)
	}
	other := mclog.Entry{Level: "ERROR", Text: "Failed to handle packet"}
	if got := d.feed(other, t0.Add(2*time.Minute), online); len(got) != 1 {
		t.Fatalf("other error: %+v", got)
	}
	info := mclog.Entry{Level: "INFO", Text: "Alex joined the game"}
	if got := d.feed(info, t0, online); len(got) != 0 {
		t.Fatalf("info: %+v", got)
	}
}

func TestDetectorNewSessionResets(t *testing.T) {
	var d detector
	d.reset(t0)
	d.feed(errEntry, t0, online)
	d.reset(t0.Add(time.Hour))
	if got := d.feed(errEntry, t0.Add(2*time.Hour), online); len(got) != 1 {
		t.Fatalf("new session: %+v", got)
	}
}

func TestDetectorLagNeedsThreeInFiveMinutes(t *testing.T) {
	var d detector
	at := func(m, s int) time.Time { return t0.Add(time.Duration(m)*time.Minute + time.Duration(s)*time.Second) }
	if got := append(d.feed(lagEntry, at(0, 0), online), d.feed(lagEntry, at(2, 0), online)...); len(got) != 0 {
		t.Fatalf("two: %+v", got)
	}
	got := d.feed(lagEntry, at(4, 59), online)
	if len(got) != 1 || got[0].Kind != EventLag || !got[0].Badge {
		t.Fatalf("third within 5 min: %+v", got)
	}
	// Quiet for 30 minutes after a lag alert.
	for m := 5; m < 30; m++ {
		if got := d.feed(lagEntry, at(m, 0), online); len(got) != 0 {
			t.Fatalf("during quiet time at %d min: %+v", m, got)
		}
	}

	var spread detector
	for _, m := range []int{0, 3, 6} {
		if got := spread.feed(lagEntry, at(m, 0), online); len(got) != 0 {
			t.Fatalf("spread over 6 min at %d: %+v", m, got)
		}
	}
}
