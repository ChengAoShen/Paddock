package library

// A small TOML reader for importing MCP servers from Codex's config.toml
// (and pasted [mcp_servers.*] tables): tables, dotted keys, arrays of
// tables, strings of every kind, arrays, inline tables, booleans and
// numbers. Dates are kept as their text. It reads; editing stays with
// agentcfg/edit, which keeps comments and layout.

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type tomlReader struct {
	b []byte
	i int
}

func decodeTOML(b []byte) (map[string]any, error) {
	p := &tomlReader{b: b}
	root := map[string]any{}
	cur := root
	for {
		p.skipSpace(true)
		if p.i >= len(p.b) {
			return root, nil
		}
		if p.b[p.i] == '[' {
			arr := p.i+1 < len(p.b) && p.b[p.i+1] == '['
			if arr {
				p.i += 2
			} else {
				p.i++
			}
			key, err := p.key()
			if err != nil {
				return nil, err
			}
			p.skipSpace(false)
			want := "]"
			if arr {
				want = "]]"
			}
			if !strings.HasPrefix(string(p.b[p.i:]), want) {
				return nil, p.fail("bad table header")
			}
			p.i += len(want)
			if cur, err = tableAt(root, key, arr); err != nil {
				return nil, p.fail(err.Error())
			}
			if err := p.eol(); err != nil {
				return nil, err
			}
			continue
		}
		key, err := p.key()
		if err != nil {
			return nil, err
		}
		p.skipSpace(false)
		if p.i >= len(p.b) || p.b[p.i] != '=' {
			return nil, p.fail("expected '='")
		}
		p.i++
		p.skipSpace(false)
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		if err := setDotted(cur, key, v); err != nil {
			return nil, p.fail(err.Error())
		}
		if err := p.eol(); err != nil {
			return nil, err
		}
	}
}

// tableAt is the table at path under root, made as needed; for an array
// of tables a new table is appended.
func tableAt(root map[string]any, path []string, arr bool) (map[string]any, error) {
	t := root
	for n, k := range path {
		last := n == len(path)-1
		switch v := t[k].(type) {
		case nil:
			if last && arr {
				m := map[string]any{}
				t[k] = []any{m}
				return m, nil
			}
			m := map[string]any{}
			t[k] = m
			t = m
		case map[string]any:
			t = v
		case []any:
			if len(v) == 0 {
				return nil, fmt.Errorf("%s is not a table", k)
			}
			m, ok := v[len(v)-1].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s is not a table", k)
			}
			if last && arr {
				m = map[string]any{}
				t[k] = append(v, m)
				return m, nil
			}
			t = m
		default:
			return nil, fmt.Errorf("%s is not a table", k)
		}
	}
	return t, nil
}

func setDotted(t map[string]any, key []string, v any) error {
	for _, k := range key[:len(key)-1] {
		switch x := t[k].(type) {
		case nil:
			m := map[string]any{}
			t[k] = m
			t = m
		case map[string]any:
			t = x
		default:
			return fmt.Errorf("%s is not a table", k)
		}
	}
	t[key[len(key)-1]] = v
	return nil
}

func (p *tomlReader) fail(what string) error {
	line := strings.Count(string(p.b[:min(p.i, len(p.b))]), "\n") + 1
	return fmt.Errorf("TOML line %d: %s", line, what)
}

// skipSpace skips blanks and comments, and newlines too when nl is set.
func (p *tomlReader) skipSpace(nl bool) {
	for p.i < len(p.b) {
		switch c := p.b[p.i]; {
		case c == ' ' || c == '\t':
			p.i++
		case c == '#':
			for p.i < len(p.b) && p.b[p.i] != '\n' {
				p.i++
			}
		case nl && (c == '\n' || c == '\r'):
			p.i++
		default:
			return
		}
	}
}

func (p *tomlReader) eol() error {
	p.skipSpace(false)
	if p.i < len(p.b) && p.b[p.i] != '\n' && p.b[p.i] != '\r' {
		return p.fail("expected the end of the line")
	}
	return nil
}

func (p *tomlReader) key() ([]string, error) {
	var parts []string
	for {
		p.skipSpace(false)
		if p.i >= len(p.b) {
			return nil, p.fail("missing key")
		}
		var k string
		switch p.b[p.i] {
		case '"', '\'':
			s, err := p.str()
			if err != nil {
				return nil, err
			}
			k = s
		default:
			j := p.i
			for j < len(p.b) && (isBareKey(p.b[j])) {
				j++
			}
			if j == p.i {
				return nil, p.fail("bad key")
			}
			k, p.i = string(p.b[p.i:j]), j
		}
		parts = append(parts, k)
		p.skipSpace(false)
		if p.i < len(p.b) && p.b[p.i] == '.' {
			p.i++
			continue
		}
		return parts, nil
	}
}

func isBareKey(c byte) bool {
	return c == '_' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func (p *tomlReader) value() (any, error) {
	if p.i >= len(p.b) {
		return nil, p.fail("missing value")
	}
	switch c := p.b[p.i]; c {
	case '"', '\'':
		return p.str()
	case '[':
		p.i++
		var out []any
		for {
			p.skipSpace(true)
			if p.i >= len(p.b) {
				return nil, p.fail("unterminated array")
			}
			if p.b[p.i] == ']' {
				p.i++
				if out == nil {
					out = []any{}
				}
				return out, nil
			}
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			p.skipSpace(true)
			if p.i < len(p.b) && p.b[p.i] == ',' {
				p.i++
			}
		}
	case '{':
		p.i++
		m := map[string]any{}
		for {
			p.skipSpace(true)
			if p.i >= len(p.b) {
				return nil, p.fail("unterminated inline table")
			}
			if p.b[p.i] == '}' {
				p.i++
				return m, nil
			}
			k, err := p.key()
			if err != nil {
				return nil, err
			}
			p.skipSpace(false)
			if p.i >= len(p.b) || p.b[p.i] != '=' {
				return nil, p.fail("expected '='")
			}
			p.i++
			p.skipSpace(false)
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			if err := setDotted(m, k, v); err != nil {
				return nil, p.fail(err.Error())
			}
			p.skipSpace(true)
			if p.i < len(p.b) && p.b[p.i] == ',' {
				p.i++
			}
		}
	}
	j := p.i
	for j < len(p.b) && !strings.ContainsRune(",]}#\r\n", rune(p.b[j])) {
		j++
	}
	raw := strings.TrimSpace(string(p.b[p.i:j]))
	p.i = j
	switch raw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "":
		return nil, p.fail("missing value")
	}
	clean := strings.ReplaceAll(raw, "_", "")
	if n, err := strconv.ParseInt(clean, 0, 64); err == nil {
		return n, nil
	}
	if f, err := strconv.ParseFloat(clean, 64); err == nil {
		return f, nil
	}
	return raw, nil // a date or time, kept as text
}

// str reads a basic, literal or multi-line string.
func (p *tomlReader) str() (string, error) {
	q := p.b[p.i]
	multi := p.i+2 < len(p.b) && p.b[p.i+1] == q && p.b[p.i+2] == q
	if multi {
		p.i += 3
		if p.i < len(p.b) && p.b[p.i] == '\n' {
			p.i++
		} else if p.i+1 < len(p.b) && p.b[p.i] == '\r' && p.b[p.i+1] == '\n' {
			p.i += 2
		}
	} else {
		p.i++
	}
	var sb strings.Builder
	for p.i < len(p.b) {
		c := p.b[p.i]
		if c == q {
			if !multi {
				p.i++
				return sb.String(), nil
			}
			if p.i+2 < len(p.b) && p.b[p.i+1] == q && p.b[p.i+2] == q {
				p.i += 3
				for p.i < len(p.b) && p.b[p.i] == q { // up to two quotes may end the content
					sb.WriteByte(q)
					p.i++
				}
				return sb.String(), nil
			}
		}
		if !multi && (c == '\n' || c == '\r') {
			break
		}
		if c == '\\' && q == '"' {
			p.i++
			if p.i >= len(p.b) {
				break
			}
			e := p.b[p.i]
			switch e {
			case 'n':
				sb.WriteByte('\n')
			case 't':
				sb.WriteByte('\t')
			case 'r':
				sb.WriteByte('\r')
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'e':
				sb.WriteByte(0x1b)
			case '"', '\\':
				sb.WriteByte(e)
			case 'u', 'U':
				n := 4
				if e == 'U' {
					n = 8
				}
				if p.i+n >= len(p.b) {
					return "", p.fail("bad escape")
				}
				r, err := strconv.ParseUint(string(p.b[p.i+1:p.i+1+n]), 16, 32)
				if err != nil || !utf8.ValidRune(rune(r)) {
					return "", p.fail("bad escape")
				}
				sb.WriteRune(rune(r))
				p.i += n
			case '\n', '\r', ' ', '\t': // line-ending backslash in a multi-line string
				if !multi {
					return "", p.fail("bad escape")
				}
				for p.i < len(p.b) && strings.ContainsRune(" \t\r\n", rune(p.b[p.i])) {
					p.i++
				}
				continue
			default:
				return "", p.fail("bad escape")
			}
			p.i++
			continue
		}
		sb.WriteByte(c)
		p.i++
	}
	return "", p.fail("unterminated string")
}
