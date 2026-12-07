package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// setPath sets the value at a dotted path in a YAML document, creating the
// missing keys. A scalar keeps its node, so its comments and quoting stay; a
// list or a map replaces the node (comments inside it are not kept).
func setPath(doc *yaml.Node, dotted string, v any) error {
	if doc.Kind == 0 {
		*doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	n := doc.Content[0]
	keys := strings.Split(dotted, ".")
	for i, key := range keys {
		if n.Kind != yaml.MappingNode {
			return fmt.Errorf("config: %s: not a map", strings.Join(keys[:i], "."))
		}
		var next *yaml.Node
		for j := 0; j+1 < len(n.Content); j += 2 {
			if n.Content[j].Value == key {
				next = n.Content[j+1]
				break
			}
		}
		if next == nil {
			next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, next)
		}
		n = next
	}
	var enc yaml.Node
	if err := enc.Encode(v); err != nil {
		return err
	}
	if enc.Kind == yaml.ScalarNode && n.Kind == yaml.ScalarNode {
		style := n.Style
		if enc.Tag != "!!str" || n.Tag != "!!str" {
			style = enc.Style // a number stays unquoted even where a string was quoted
		}
		n.Tag, n.Value, n.Style = enc.Tag, enc.Value, style
		if n.Tag == "!!str" && n.Value == "" && n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) == 0 {
			n.Style = yaml.DoubleQuotedStyle
		}
		return nil
	}
	head, line, foot := n.HeadComment, n.LineComment, n.FootComment
	*n = enc
	n.HeadComment, n.LineComment, n.FootComment = head, line, foot
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" && n.Value == "" {
		n.Style = yaml.DoubleQuotedStyle
	}
	return nil
}

// encode writes doc with the two-space indentation of warden.yaml.
func encode(doc *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if err := e.Encode(doc); err != nil {
		return nil, err
	}
	if err := e.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// restoreBlankLines puts back the blank lines of orig that yaml.v3 drops:
// non-blank lines of both texts are aligned (longest common subsequence) and
// an output line gets the blank lines its original counterpart had above it.
func restoreBlankLines(orig, out []byte) []byte {
	split := func(b []byte) []string { return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") }
	ol, nl := split(orig), split(out)
	type line struct {
		text   string
		blanks int // blank lines right above it
	}
	var src []line
	blanks := 0
	for _, l := range ol {
		if strings.TrimSpace(l) == "" {
			blanks++
			continue
		}
		src = append(src, line{l, blanks})
		blanks = 0
	}
	trailing := blanks
	var dst []string
	for _, l := range nl {
		if strings.TrimSpace(l) != "" {
			dst = append(dst, l)
		}
	}
	// lcs[i][j]: common length of src[i:] and dst[j:].
	lcs := make([][]int, len(src)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(dst)+1)
	}
	for i := len(src) - 1; i >= 0; i-- {
		for j := len(dst) - 1; j >= 0; j-- {
			if src[i].text == dst[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var b strings.Builder
	i, j := 0, 0
	for j < len(dst) {
		switch {
		case i < len(src) && src[i].text == dst[j]:
			b.WriteString(strings.Repeat("\n", src[i].blanks))
			i++
		case i < len(src) && lcs[i+1][j] >= lcs[i][j+1]:
			// A line that is gone: its blank lines move to the next kept line.
			if i+1 < len(src) {
				src[i+1].blanks = max(src[i+1].blanks, src[i].blanks)
			}
			i++
			continue
		}
		b.WriteString(dst[j])
		b.WriteByte('\n')
		j++
	}
	b.WriteString(strings.Repeat("\n", trailing))
	return []byte(b.String())
}

// writeAtomic replaces path with data (temporary file, then rename), 0600.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".warden.yaml.*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
