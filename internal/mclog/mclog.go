// Package mclog reads Minecraft server logs (Vanilla, Paper, Fabric and
// NeoForge formats): entries with their continuation lines, levels, errors.
package mclog

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"strings"
)

// MaxLine is the longest line kept; the rest of a longer line is dropped.
const MaxLine = 64 << 10

// Entry is one log record: its header line and the lines that follow it
// (stack traces). N is the line number of the header, from 1.
type Entry struct {
	N                   int
	Time, Thread, Level string
	Text                string // message, continuation lines joined with "\n"
}

// [14:02:03] [Server thread/INFO]: msg
// [03Dec2026 14:02:03.123] [main/INFO] [net.minecraft.server.Main/]: msg
var header = regexp.MustCompile(`^\[([^\]]+)\] \[([^\]]*)/([A-Z]+)\](?: \[[^\]]*\])?:? ?(.*)$`)

// Message is a raw log line without its "[time] [thread/LEVEL]:" header;
// a line without one comes back as it is.
func Message(line string) string {
	if m := header.FindStringSubmatch(line); m != nil {
		return m[4]
	}
	return line
}

// Assembler builds entries from lines fed one at a time.
type Assembler struct {
	cur  *Entry
	line int
}

// Feed adds the next line. It returns the previous entry once a new header
// line shows it is complete.
func (a *Assembler) Feed(line string) (Entry, bool) {
	a.line++
	if m := header.FindStringSubmatch(line); m != nil {
		prev := a.cur
		a.cur = &Entry{N: a.line, Time: m[1], Thread: m[2], Level: m[3], Text: m[4]}
		if prev != nil {
			return *prev, true
		}
		return Entry{}, false
	}
	if a.cur == nil { // lines before the first header
		a.cur = &Entry{N: a.line, Level: "INFO", Text: line}
		return Entry{}, false
	}
	if len(a.cur.Text) < MaxLine {
		a.cur.Text += "\n" + line
	}
	return Entry{}, false
}

// Flush returns the entry in progress, if any.
func (a *Assembler) Flush() (Entry, bool) {
	if a.cur == nil {
		return Entry{}, false
	}
	e := *a.cur
	a.cur = nil
	return e, true
}

// Scanner reads entries from a log.
type Scanner struct {
	r    *bufio.Reader
	a    Assembler
	err  error
	done bool
}

// NewScanner reads the log from r.
func NewScanner(r io.Reader) *Scanner { return &Scanner{r: bufio.NewReaderSize(r, 64<<10)} }

// Next returns the next entry; false at the end or on error (see Err).
func (s *Scanner) Next() (Entry, bool) {
	for !s.done {
		line, err := s.readLine()
		if err != nil {
			s.done = true
			if !errors.Is(err, io.EOF) {
				s.err = err
				return Entry{}, false
			}
			if line == "" {
				break
			}
		}
		if e, ok := s.a.Feed(line); ok {
			return e, true
		}
	}
	return s.a.Flush()
}

// Err returns the read error that stopped the scanner, if any.
func (s *Scanner) Err() error { return s.err }

// readLine returns one line without its end, cut at MaxLine.
func (s *Scanner) readLine() (string, error) {
	var b strings.Builder
	for {
		chunk, isPrefix, err := s.r.ReadLine()
		if b.Len() < MaxLine {
			b.Write(chunk[:min(len(chunk), MaxLine-b.Len())])
		}
		if err != nil {
			return b.String(), err
		}
		if !isPrefix {
			return b.String(), nil
		}
	}
}

var (
	exceptionLine = regexp.MustCompile(`(?m)^(?:Caused by: )?([\w.$]+(?:Exception|Error))(?::|$)`)
	numbers       = regexp.MustCompile(`0x[0-9a-fA-F]+|[0-9a-fA-F]{8,}|-?\d+(?:\.\d+)?`)
)

// IsError reports an error entry: level ERROR or FATAL, or a Java stack trace.
func IsError(e Entry) bool {
	if LevelClass(e.Level) == "error" {
		return true
	}
	return strings.Contains(e.Text, "\n\tat ") || strings.Contains(e.Text, "\nCaused by:")
}

// IsCantKeepUp reports the "server overloaded" warning.
func IsCantKeepUp(e Entry) bool { return strings.Contains(e.Text, "Can't keep up!") }

// LevelClass groups levels for filtering: "error", "warn" or "info".
func LevelClass(level string) string {
	switch level {
	case "ERROR", "FATAL":
		return "error"
	case "WARN", "WARNING":
		return "warn"
	}
	return "info"
}

// Signature identifies an error regardless of the numbers in it (entity ids,
// coordinates, timings): its first line plus the exception class, if any.
func Signature(e Entry) string {
	first, _, _ := strings.Cut(e.Text, "\n")
	sig := numbers.ReplaceAllString(first, "#")
	if m := exceptionLine.FindStringSubmatch(e.Text); m != nil {
		sig += " | " + m[1]
	}
	return sig
}
