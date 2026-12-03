package servers

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"

	"warden/internal/console"
	"warden/internal/mcconfig"
	"warden/internal/mclog"
)

// Log reading errors.
var (
	ErrLogNotFound   = errors.New("servers: log not found")
	ErrLogTooLarge   = errors.New("servers: log too large")
	ErrLogUnreadable = errors.New("servers: log unreadable")
)

// maxLogBytes bounds what one request reads (decompressed).
var maxLogBytes int64 = 256 << 20

const (
	defaultLogLimit = 300
	maxLogLimit     = 1000
	maxErrorLines   = 500
)

var logName = regexp.MustCompile(`^(latest\.log|\d{4}-\d{2}-\d{2}-\d+\.log\.gz)$`)

// LogFile is a log in the server's logs folder.
type LogFile struct {
	Name     string
	Size     int64
	Modified time.Time
}

// LogQuery selects entries: by level class (info, warn, error), by text,
// before an entry (its line number, 0 = end of file), at most Limit.
type LogQuery struct {
	Levels        []string
	Search        string
	Before, Limit int
}

// LogPage is a window of matching entries, oldest first.
type LogPage struct {
	Entries    []mclog.Entry
	HasMore    bool  // more matching entries before this window
	ErrorLines []int // line numbers of every error entry in the file
}

// ListLogs lists latest.log then the archived logs, newest first.
func (s *Service) ListLogs(ctx context.Context, id string) ([]LogFile, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), "logs")
	if errors.Is(err, fs.ErrNotExist) {
		return []LogFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []LogFile{}
	for _, e := range entries {
		if !logName.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, LogFile{Name: e.Name(), Size: info.Size(), Modified: info.ModTime().UTC()})
	}
	slices.SortFunc(out, func(a, b LogFile) int {
		switch {
		case a.Name == "latest.log":
			return -1
		case b.Name == "latest.log":
			return 1
		}
		return b.Modified.Compare(a.Modified)
	})
	return out, nil
}

// ReadLog reads one log file, never following links, within maxLogBytes.
func (s *Service) ReadLog(ctx context.Context, id, name string, q LogQuery) (LogPage, error) {
	if _, err := s.load(ctx, id); err != nil {
		return LogPage{}, err
	}
	if !logName.MatchString(name) {
		return LogPage{}, ErrLogNotFound
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return LogPage{}, err
	}
	defer func() { _ = root.Close() }()
	path := "logs/" + name
	st, err := root.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return LogPage{}, ErrLogNotFound
	}
	if err != nil {
		return LogPage{}, err
	}
	if !st.Mode().IsRegular() {
		return LogPage{}, mcconfig.ErrNotRegular
	}
	f, err := root.Open(path)
	if err != nil {
		return LogPage{}, err
	}
	defer func() { _ = f.Close() }()
	var r io.Reader = f
	if strings.HasSuffix(name, ".gz") {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return LogPage{}, ErrLogUnreadable
		}
		defer func() { _ = zr.Close() }()
		r = zr
	}
	lim := &limitReader{r: r, left: maxLogBytes}
	return readPage(mclog.NewScanner(lim), q, lim)
}

func readPage(sc *mclog.Scanner, q LogQuery, lim *limitReader) (LogPage, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLogLimit
	}
	limit = min(limit, maxLogLimit)
	levels := map[string]bool{}
	for _, l := range q.Levels {
		levels[l] = true
	}
	search := strings.ToLower(q.Search)
	page := LogPage{Entries: []mclog.Entry{}, ErrorLines: []int{}}
	for {
		e, ok := sc.Next()
		if !ok {
			break
		}
		if mclog.IsError(e) {
			page.ErrorLines = append(page.ErrorLines, e.N)
			if len(page.ErrorLines) > maxErrorLines {
				page.ErrorLines = page.ErrorLines[1:]
			}
		}
		// Each RCON command (vitals, player lists) logs two connection lines.
		if console.IsNoise(e.Text) {
			continue
		}
		if q.Before > 0 && e.N >= q.Before {
			continue
		}
		if len(levels) > 0 && !levels[mclog.LevelClass(e.Level)] {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(e.Text), search) {
			continue
		}
		page.Entries = append(page.Entries, e)
		if len(page.Entries) > limit {
			page.Entries = page.Entries[1:]
			page.HasMore = true
		}
	}
	if lim.exceeded {
		return LogPage{}, ErrLogTooLarge
	}
	if err := sc.Err(); err != nil {
		return LogPage{}, ErrLogUnreadable
	}
	return page, nil
}

// limitReader stops after left bytes and remembers it did.
type limitReader struct {
	r        io.Reader
	left     int64
	exceeded bool
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.left <= 0 {
		l.exceeded = true
		return 0, io.EOF
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	return n, err
}
