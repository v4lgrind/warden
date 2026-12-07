package servers

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"warden/internal/console"
	"warden/internal/mclog"
)

// EventLogPattern: a line of a server's log matched one of its alert patterns.
const EventLogPattern = "log_pattern"

const (
	maxPatterns      = 20
	maxPatternLen    = 200
	maxPatternName   = 60
	patternQuiet     = 5 * time.Minute
	patternLineRunes = 300
)

// LogPattern is an alert: a Go regular expression matched against each line.
type LogPattern struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
}

// patternHit is one match worth an event.
type patternHit struct {
	ID         int64
	Name       string
	Pattern    string
	Line       string
	Suppressed int // matches skipped since the previous event of this pattern
}

type compiledPattern struct {
	LogPattern
	re         *regexp.Regexp
	last       time.Time
	suppressed int
}

// patternMatcher matches lines against one server's patterns, one event per
// pattern every 5 minutes at most.
type patternMatcher struct {
	patterns []*compiledPattern
}

// load replaces the patterns, keeping the quiet period of those unchanged.
func (m *patternMatcher) load(ps []LogPattern) {
	old := map[int64]*compiledPattern{}
	for _, p := range m.patterns {
		old[p.ID] = p
	}
	m.patterns = m.patterns[:0]
	for _, p := range ps {
		re, err := regexp.Compile(p.Pattern)
		if err != nil {
			continue // checked when saved; a pattern from an older Go is skipped
		}
		c := &compiledPattern{LogPattern: p, re: re}
		if o, ok := old[p.ID]; ok && o.Pattern == p.Pattern {
			c.last, c.suppressed = o.last, o.suppressed
		}
		m.patterns = append(m.patterns, c)
	}
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func (m *patternMatcher) feed(line string, now time.Time) []patternHit {
	if console.IsNoise(line) {
		return nil
	}
	var hits []patternHit
	for _, p := range m.patterns {
		if !p.re.MatchString(line) {
			continue
		}
		if !p.last.IsZero() && now.Sub(p.last) < patternQuiet {
			p.suppressed++
			continue
		}
		hits = append(hits, patternHit{ID: p.ID, Name: p.Name, Pattern: p.Pattern, Line: clipRunes(mclog.Message(line), patternLineRunes), Suppressed: p.suppressed})
		p.last, p.suppressed = now, 0
	}
	return hits
}

func validPattern(name, pattern string) error {
	switch {
	case utf8.RuneCountInString(strings.TrimSpace(name)) > maxPatternName:
		return FieldError{"name", "name_too_long"}
	case strings.TrimSpace(pattern) == "":
		return FieldError{"pattern", "pattern_invalid"}
	case utf8.RuneCountInString(pattern) > maxPatternLen:
		return FieldError{"pattern", "pattern_too_long"}
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return FieldError{"pattern", "pattern_invalid"}
	}
	return nil
}

// LogPatterns lists a server's alert patterns, oldest first.
func (s *Service) LogPatterns(ctx context.Context, id string) ([]LogPattern, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, pattern FROM log_patterns WHERE server_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []LogPattern{}
	for rows.Next() {
		var p LogPattern
		if err := rows.Scan(&p.ID, &p.Name, &p.Pattern); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddLogPattern adds an alert pattern (20 per server at most).
func (s *Service) AddLogPattern(ctx context.Context, id, name, pattern string) (LogPattern, error) {
	if _, err := s.load(ctx, id); err != nil {
		return LogPattern{}, err
	}
	name = strings.TrimSpace(name)
	if err := validPattern(name, pattern); err != nil {
		return LogPattern{}, err
	}
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM log_patterns WHERE server_id = ?`, id).Scan(&n); err != nil {
		return LogPattern{}, err
	}
	if n >= maxPatterns {
		return LogPattern{}, FieldError{"pattern", "pattern_limit"}
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO log_patterns(server_id, name, pattern, created_at) VALUES (?, ?, ?, ?)`,
		id, name, pattern, s.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return LogPattern{}, err
	}
	pid, _ := res.LastInsertId()
	s.patternsChanged(id)
	s.record(ctx, "server.log_pattern", id, map[string]any{"action": "add", "pattern": pattern})
	return LogPattern{ID: pid, Name: name, Pattern: pattern}, nil
}

// UpdateLogPattern changes an alert pattern.
func (s *Service) UpdateLogPattern(ctx context.Context, id string, pid int64, name, pattern string) error {
	name = strings.TrimSpace(name)
	if err := validPattern(name, pattern); err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE log_patterns SET name = ?, pattern = ? WHERE id = ? AND server_id = ?`, name, pattern, pid, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.patternsChanged(id)
	s.record(ctx, "server.log_pattern", id, map[string]any{"action": "update", "pattern": pattern})
	return nil
}

// RemoveLogPattern deletes an alert pattern.
func (s *Service) RemoveLogPattern(ctx context.Context, id string, pid int64) error {
	var pattern string
	err := s.DB.QueryRowContext(ctx, `SELECT pattern FROM log_patterns WHERE id = ? AND server_id = ?`, pid, id).Scan(&pattern)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM log_patterns WHERE id = ?`, pid); err != nil {
		return err
	}
	s.patternsChanged(id)
	s.record(ctx, "server.log_pattern", id, map[string]any{"action": "remove", "pattern": pattern})
	return nil
}

// patternsChanged tells the log watcher of the server to reload its patterns.
func (s *Service) patternsChanged(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.patternGen == nil {
		s.patternGen = map[string]int{}
	}
	s.patternGen[id]++
}

func (s *Service) patternGeneration(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.patternGen[id]
}

func (s *Service) reportPattern(ctx context.Context, id string, h patternHit) {
	s.event(ctx, id, EventLogPattern, map[string]any{"patternId": h.ID, "name": h.Name, "pattern": h.Pattern,
		"line": h.Line, "suppressed": h.Suppressed})
}
