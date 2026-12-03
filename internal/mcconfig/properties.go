// Package mcconfig reads and edits Minecraft server configuration files
// without losing anything: unknown keys, comments, ordering, spacing and line
// endings survive every edit, and only the values that change are rewritten.
package mcconfig

import (
	"strconv"
	"strings"
)

// Properties is a Java .properties file kept as its original lines.
type Properties struct {
	entries []*entry
	eol     string // line ending used for new lines
}

type entry struct {
	raw   string // original text, line ending(s) included
	key   string // "" for blank lines and comments
	value string // unescaped
	sep   string // raw separator between key and value, e.g. "=", " = ", ":"
	eol   string // line ending of the entry's last physical line ("" at EOF)
	dirty bool
}

// ParseProperties reads a .properties file (UTF-8, Java syntax).
func ParseProperties(b []byte) (*Properties, error) {
	p := &Properties{}
	lines := splitLines(string(b))
	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		text, eol := trimEOL(raw)
		if p.eol == "" && eol != "" {
			p.eol = eol
		}
		trimmed := strings.TrimLeft(text, " \t\f")
		if trimmed == "" || trimmed[0] == '#' || trimmed[0] == '!' {
			p.entries = append(p.entries, &entry{raw: raw, eol: eol})
			continue
		}
		// Join continuation lines: an odd number of trailing backslashes.
		logical := trimmed
		for endsWithContinuation(logical) && i+1 < len(lines) {
			i++
			raw += lines[i]
			next, nextEOL := trimEOL(lines[i])
			eol = nextEOL
			logical = logical[:len(logical)-1] + strings.TrimLeft(next, " \t\f")
		}
		key, sep, value := splitKeyValue(logical)
		p.entries = append(p.entries, &entry{raw: raw, key: unescape(key), value: unescape(value), sep: sep, eol: eol})
	}
	if p.eol == "" {
		p.eol = "\n"
	}
	return p, nil
}

// Get returns the value of key.
func (p *Properties) Get(key string) (string, bool) {
	if e := p.find(key); e != nil {
		return e.value, true
	}
	return "", false
}

// Keys returns the keys in file order.
func (p *Properties) Keys() []string {
	var keys []string
	for _, e := range p.entries {
		if e.key != "" {
			keys = append(keys, e.key)
		}
	}
	return keys
}

// Set changes key's value in place, or appends the key at the end.
func (p *Properties) Set(key, value string) {
	if e := p.find(key); e != nil {
		if e.value != value {
			e.value, e.dirty = value, true
		}
		return
	}
	if n := len(p.entries); n > 0 && p.entries[n-1].eol == "" {
		last := p.entries[n-1]
		last.eol = p.eol
		if !last.dirty {
			last.raw += p.eol
		}
	}
	p.entries = append(p.entries, &entry{key: key, value: value, sep: "=", eol: p.eol, dirty: true})
}

// Bytes renders the file: untouched lines verbatim, changed lines rewritten.
func (p *Properties) Bytes() []byte {
	var b strings.Builder
	for _, e := range p.entries {
		if e.dirty {
			b.WriteString(escape(e.key, true) + e.sep + escape(e.value, false) + e.eol)
		} else {
			b.WriteString(e.raw)
		}
	}
	return []byte(b.String())
}

func (p *Properties) find(key string) *entry {
	for _, e := range p.entries {
		if e.key == key {
			return e
		}
	}
	return nil
}

// splitLines splits after each \n, \r\n or lone \r, keeping the terminators.
func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n':
			out = append(out, s[start:i+1])
			start = i + 1
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			out = append(out, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func trimEOL(line string) (string, string) {
	switch {
	case strings.HasSuffix(line, "\r\n"):
		return line[:len(line)-2], "\r\n"
	case strings.HasSuffix(line, "\n"), strings.HasSuffix(line, "\r"):
		return line[:len(line)-1], line[len(line)-1:]
	}
	return line, ""
}

func endsWithContinuation(s string) bool {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

// splitKeyValue splits a logical line into key, raw separator and raw value.
func splitKeyValue(line string) (key, sep, value string) {
	i := 0
	for i < len(line) {
		c := line[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == '=' || c == ':' || c == ' ' || c == '\t' || c == '\f' {
			break
		}
		i++
	}
	if i > len(line) {
		i = len(line)
	}
	key = line[:i]
	j := i
	for j < len(line) && (line[j] == ' ' || line[j] == '\t' || line[j] == '\f') {
		j++
	}
	if j < len(line) && (line[j] == '=' || line[j] == ':') {
		j++
		for j < len(line) && (line[j] == ' ' || line[j] == '\t' || line[j] == '\f') {
			j++
		}
	}
	return key, line[i:j], line[j:]
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		switch s[i] {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 < len(s) {
				if r, err := strconv.ParseUint(s[i+1:i+5], 16, 32); err == nil {
					b.WriteRune(rune(r))
					i += 4
					continue
				}
			}
			b.WriteByte('u')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// escape follows java.util.Properties.store, except that non-ASCII stays as
// UTF-8 (Minecraft reads the file with a UTF-8 Reader).
func escape(s string, isKey bool) string {
	var b strings.Builder
	for i, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\f':
			b.WriteString(`\f`)
		case '=', ':', '#', '!':
			b.WriteByte('\\')
			b.WriteRune(r)
		case ' ':
			if isKey || i == 0 {
				b.WriteString(`\ `)
			} else {
				b.WriteByte(' ')
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
