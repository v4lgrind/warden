package mcconfig

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

var (
	// ErrMissingKey: the path does not exist in the document.
	ErrMissingKey = errors.New("mcconfig: key not found")
	// ErrNotScalar: the path names a mapping, a list or a block scalar.
	ErrNotScalar = errors.New("mcconfig: not a single-line scalar")
)

// find walks mapping keys along path and returns the value node and whether
// its parent mapping is written in flow style ({a: 1}).
func find(doc []byte, path []string) (*yaml.Node, bool, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(doc, &root); err != nil {
		return nil, false, err
	}
	n := &root
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	flow := false
	for _, key := range path {
		if n.Kind != yaml.MappingNode {
			return nil, false, ErrMissingKey
		}
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				next = n.Content[i+1]
				break
			}
		}
		if next == nil {
			return nil, false, ErrMissingKey
		}
		flow = n.Style&yaml.FlowStyle != 0
		n = next
	}
	return n, flow, nil
}

// YAMLGet returns the scalar value at path.
func YAMLGet(doc []byte, path []string) (string, bool) {
	n, _, err := find(doc, path)
	if err != nil || n.Kind != yaml.ScalarNode {
		return "", false
	}
	return n.Value, true
}

// YAMLSet replaces the scalar at path in place: only the value's own text
// changes, so comments, key order, indentation and every other byte survive.
func YAMLSet(doc []byte, path []string, value string) ([]byte, error) {
	n, flow, err := find(doc, path)
	if err != nil {
		return nil, err
	}
	if n.Kind != yaml.ScalarNode || n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return nil, ErrNotScalar
	}
	start, ok := offsetOf(doc, n.Line, n.Column)
	if !ok {
		return nil, ErrNotScalar
	}
	end, ok := scalarEnd(doc, start, n.Style, flow)
	if !ok {
		return nil, ErrNotScalar
	}
	var out bytes.Buffer
	out.Write(doc[:start])
	out.WriteString(renderScalar(value, n.Style, flow))
	out.Write(doc[end:])
	// Refuse to produce a document that no longer parses or reads back wrong.
	if got, ok := YAMLGet(out.Bytes(), path); !ok || got != value {
		return nil, ErrNotScalar
	}
	return out.Bytes(), nil
}

// offsetOf converts a 1-based line and column (in characters) to a byte offset.
func offsetOf(doc []byte, line, col int) (int, bool) {
	off := 0
	for l := 1; l < line; l++ {
		i := bytes.IndexByte(doc[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	for c := 1; c < col; c++ {
		if off >= len(doc) || doc[off] == '\n' {
			return 0, false
		}
		_, size := utf8.DecodeRune(doc[off:])
		off += size
	}
	return off, true
}

// scalarEnd finds where the scalar starting at start ends.
func scalarEnd(doc []byte, start int, style yaml.Style, flow bool) (int, bool) {
	switch {
	case style&yaml.DoubleQuotedStyle != 0:
		for i := start + 1; i < len(doc); i++ {
			switch doc[i] {
			case '\\':
				i++
			case '"':
				return i + 1, true
			case '\n':
				return 0, false
			}
		}
		return 0, false
	case style&yaml.SingleQuotedStyle != 0:
		for i := start + 1; i < len(doc); i++ {
			if doc[i] == '\'' {
				if i+1 < len(doc) && doc[i+1] == '\'' {
					i++
					continue
				}
				return i + 1, true
			}
			if doc[i] == '\n' {
				return 0, false
			}
		}
		return 0, false
	}
	i := start
	for i < len(doc) && doc[i] != '\n' && doc[i] != '\r' {
		if doc[i] == '#' && i > start && (doc[i-1] == ' ' || doc[i-1] == '\t') {
			break
		}
		if flow && (doc[i] == ',' || doc[i] == '}' || doc[i] == ']') {
			break
		}
		i++
	}
	for i > start && (doc[i-1] == ' ' || doc[i-1] == '\t') {
		i--
	}
	return i, true
}

// renderScalar writes value in the original quoting style when it can.
func renderScalar(value string, style yaml.Style, flow bool) string {
	switch {
	case style&yaml.SingleQuotedStyle != 0 && !strings.ContainsAny(value, "\n\r"):
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	case style&yaml.DoubleQuotedStyle != 0, !plainSafe(value, flow):
		r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
		return `"` + r.Replace(value) + `"`
	}
	return value
}

func plainSafe(v string, flow bool) bool {
	if v == "" || strings.TrimSpace(v) != v || strings.ContainsAny(v, "\n\r\t") {
		return false
	}
	if strings.ContainsRune("-?:,[]{}#&*!|>'\"%@`", rune(v[0])) && !isNumberLike(v) {
		return false
	}
	if strings.Contains(v, ": ") || strings.Contains(v, " #") || strings.HasSuffix(v, ":") {
		return false
	}
	if flow && strings.ContainsAny(v, ",[]{}") {
		return false
	}
	return true
}

func isNumberLike(v string) bool {
	if v[0] != '-' || len(v) < 2 {
		return false
	}
	return v[1] >= '0' && v[1] <= '9'
}
