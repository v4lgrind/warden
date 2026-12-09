package servers

import (
	"strings"
	"testing"
	"time"
)

func matcherOf(patterns ...string) *patternMatcher {
	m := &patternMatcher{}
	var ps []LogPattern
	for i, p := range patterns {
		ps = append(ps, LogPattern{ID: int64(i + 1), Name: "p" + p, Pattern: p})
	}
	m.load(ps)
	return m
}

func TestPatternMatcherAntiSpam(t *testing.T) {
	m := matcherOf(`joined the game`)
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	line := "[10:00:00] [Server thread/INFO]: Alex joined the game"
	if hits := m.feed(line, t0); len(hits) != 1 || hits[0].Suppressed != 0 || hits[0].Line != "Alex joined the game" || hits[0].Name != "pjoined the game" {
		t.Fatalf("first hit = %+v", hits)
	}
	if hits := m.feed(line, t0.Add(20*time.Second)); len(hits) != 0 {
		t.Fatalf("second hit within 5 min = %+v", hits)
	}
	if hits := m.feed(line, t0.Add(time.Minute)); len(hits) != 0 {
		t.Fatalf("third hit within 5 min = %+v", hits)
	}
	hits := m.feed(line, t0.Add(6*time.Minute))
	if len(hits) != 1 || hits[0].Suppressed != 2 {
		t.Fatalf("hit after 6 min = %+v", hits)
	}
	if hits := m.feed(line, t0.Add(12*time.Minute)); len(hits) != 1 || hits[0].Suppressed != 0 {
		t.Fatalf("count not reset: %+v", hits)
	}
}

func TestPatternMatcherEachPatternApart(t *testing.T) {
	m := matcherOf(`Alex`, `joined`)
	if hits := m.feed("Alex joined the game", time.Now()); len(hits) != 2 {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestPatternSkipsRconNoise(t *testing.T) {
	m := matcherOf(`RCON`)
	if hits := m.feed("[10:00:00] [RCON Listener #1/INFO]: Thread RCON Client /127.0.0.1 started", time.Now()); len(hits) != 0 {
		t.Fatalf("noise matched: %+v", hits)
	}
}

func TestPatternLineIsClipped(t *testing.T) {
	m := matcherOf(`x`)
	long := strings.Repeat("x", 400)
	hits := m.feed(long, time.Now())
	if len([]rune(hits[0].Line)) != 300 {
		t.Fatalf("line length = %d", len([]rune(hits[0].Line)))
	}
}

func TestPatternLineKeepsOnlyTheMessage(t *testing.T) {
	m := matcherOf(`joined the game`)
	hits := m.feed("[20:34:26] [Server thread/INFO]: Alex joined the game", time.Now())
	if len(hits) != 1 || hits[0].Line != "Alex joined the game" {
		t.Fatalf("hits = %+v", hits)
	}
}
