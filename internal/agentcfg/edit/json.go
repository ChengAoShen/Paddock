package edit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// JSON and JSONC: the file is scanned into value spans (comments and
// trailing commas allowed) and every change is a splice of the original
// text, so the rest of the file stays byte for byte.

type jnode struct {
	start, end int  // the value's span
	kind       byte // '{', '[', '"' or 0 for a literal
	members    []jmember
}

type jmember struct {
	key      string
	keyStart int
	val      *jnode
}

func (n *jnode) member(k string) (int, *jmember) {
	for i := range n.members {
		if n.members[i].key == k {
			return i, &n.members[i]
		}
	}
	return -1, nil
}

type jsonDoc struct {
	bom  bool
	b    []byte
	root *jnode
}

func openJSON(data []byte) (*jsonDoc, error) {
	d := &jsonDoc{}
	if bytes.HasPrefix(data, []byte("\xef\xbb\xbf")) {
		d.bom, data = true, data[3:]
	}
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}\n")
	}
	d.b = append([]byte(nil), data...)
	if err := d.parse(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *jsonDoc) parse() error {
	p := &jscan{s: d.b}
	p.ws()
	n, err := p.value()
	if err != nil {
		return err
	}
	if n.kind != '{' {
		return fmt.Errorf("edit: JSON document is not an object")
	}
	d.root = n
	return nil
}

func (d *jsonDoc) Bytes() []byte {
	if d.bom {
		return append([]byte("\xef\xbb\xbf"), d.b...)
	}
	return append([]byte(nil), d.b...)
}

func (d *jsonDoc) find(path []string) *jnode {
	n := d.root
	for _, k := range path {
		if n.kind != '{' {
			return nil
		}
		_, m := n.member(k)
		if m == nil {
			return nil
		}
		n = m.val
	}
	return n
}

func (d *jsonDoc) Get(path ...string) (Raw, bool) {
	n := d.find(path)
	if n == nil {
		return "", false
	}
	return Raw(d.b[n.start:n.end]), true
}

func (d *jsonDoc) Has(path ...string) bool { return d.find(path) != nil }

func (d *jsonDoc) Str(path ...string) (string, bool) {
	r, ok := d.Get(path...)
	if !ok {
		return "", false
	}
	var s string
	if json.Unmarshal([]byte(r), &s) != nil {
		return "", false
	}
	return s, true
}

// Value decodes the value at path (comments stripped).
func (d *jsonDoc) Value(path ...string) (any, bool) {
	r, ok := d.Get(path...)
	if !ok {
		return nil, false
	}
	var v any
	if json.Unmarshal(StripJSONC([]byte(r)), &v) != nil {
		return nil, false
	}
	return v, true
}

func (d *jsonDoc) Set(v any, path ...string) error {
	if len(path) == 0 {
		return fmt.Errorf("edit: empty path")
	}
	nl, u := newline(d.b), unit(d.b)
	obj := d.root
	for i, k := range path {
		_, m := obj.member(k)
		switch {
		case m == nil:
			d.insert(obj, k, nest(path[i+1:], v), nl, u)
			return d.parse()
		case i == len(path)-1 || m.val.kind != '{':
			ind := indentAt(d.b, m.keyStart)
			d.b = splice(d.b, m.val.start, m.val.end, encodeJSON(nest(path[i+1:], v), ind, u, nl))
			return d.parse()
		}
		obj = m.val
	}
	return nil
}

// insert adds "k": v as obj's last member.
func (d *jsonDoc) insert(obj *jnode, k string, v any, nl, u string) {
	key := quoteJSON(k)
	if len(obj.members) == 0 {
		ind := indentAt(d.b, obj.start)
		in := ind + u
		text := "{" + nl + in + key + ": " + encodeJSON(v, in, u, nl) + nl + ind + "}"
		d.b = splice(d.b, obj.start, obj.end, text)
		return
	}
	last := obj.members[len(obj.members)-1]
	ind := indentAt(d.b, last.keyStart)
	text := nl + ind + key + ": " + encodeJSON(v, ind, u, nl)
	j := skipBlank(d.b, last.val.end)
	if j < len(d.b) && d.b[j] == ',' { // a trailing comma already separates
		at := j + 1
		if c := skipBlank(d.b, at); bytes.HasPrefix(d.b[c:], []byte("//")) {
			at = lineEnd(d.b, c) - len(nl) // after the comment that ends the line
		}
		d.b = splice(d.b, at, at, text)
		return
	}
	at := last.val.end
	if c := skipBlank(d.b, at); bytes.HasPrefix(d.b[c:], []byte("//")) {
		at = lineEnd(d.b, c) - len(nl)
	}
	d.b = splice(d.b, at, at, text)
	d.b = splice(d.b, last.val.end, last.val.end, ",")
}

func (d *jsonDoc) Delete(path ...string) error {
	if len(path) == 0 {
		return nil
	}
	parent := d.find(path[:len(path)-1])
	if parent == nil || parent.kind != '{' {
		return nil
	}
	idx, m := parent.member(path[len(path)-1])
	if m == nil {
		return nil
	}
	start := m.keyStart
	own := false // the member starts its own line
	if ls := lineStart(d.b, start); strings.TrimLeft(string(d.b[ls:start]), " \t") == "" {
		start, own = ls, true
	}
	end := m.val.end
	j := skipBlank(d.b, end)
	comma := j < len(d.b) && d.b[j] == ','
	if comma {
		end = j + 1
	}
	if k := skipBlank(d.b, end); own {
		if bytes.HasPrefix(d.b[k:], []byte("//")) || k >= len(d.b) || d.b[k] == '\n' || d.b[k] == '\r' {
			end = lineEnd(d.b, k)
		}
	} else {
		end = k
	}
	cut := [][2]int{{start, end}}
	if !comma && idx > 0 { // the last member: drop the comma before it
		prev := parent.members[idx-1]
		p := &jscan{s: d.b, i: prev.val.end}
		p.ws()
		if p.i < len(d.b) && d.b[p.i] == ',' && p.i < start {
			cut = append(cut, [2]int{p.i, p.i + 1})
		}
	}
	for _, c := range cut { // cut[0] is after cut[1]
		d.b = splice(d.b, c[0], c[1], "")
	}
	return d.parse()
}

// encodeJSON renders v for a member whose line is indented ind.
func encodeJSON(v any, ind, u, nl string) string {
	if r, ok := v.(Raw); ok {
		return string(r)
	}
	v = rawToMessage(v)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent(ind, u)
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	s := strings.TrimRight(buf.String(), "\n")
	if nl != "\n" {
		s = strings.ReplaceAll(s, "\n", nl)
	}
	return s
}

// rawToMessage turns Raw values nested in maps into json.RawMessage.
func rawToMessage(v any) any {
	switch t := v.(type) {
	case Raw:
		return json.RawMessage(StripJSONC([]byte(t)))
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = rawToMessage(x)
		}
		return out
	}
	return v
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// skipBlank skips spaces and tabs (not newlines).
func skipBlank(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t') {
		i++
	}
	return i
}

// StripJSONC blanks out comments and trailing commas, leaving plain JSON
// with every offset unchanged.
func StripJSONC(b []byte) []byte {
	out := append([]byte(nil), b...)
	lastComma := -1
	for i := 0; i < len(out); i++ {
		switch c := out[i]; {
		case c == '"':
			lastComma = -1
			for i++; i < len(out) && out[i] != '"'; i++ {
				if out[i] == '\\' {
					i++
				}
			}
		case c == '/' && i+1 < len(out) && out[i+1] == '/':
			for ; i < len(out) && out[i] != '\n'; i++ {
				out[i] = ' '
			}
		case c == '/' && i+1 < len(out) && out[i+1] == '*':
			for ; i < len(out) && !(out[i] == '*' && i+1 < len(out) && out[i+1] == '/'); i++ {
				if out[i] != '\n' {
					out[i] = ' '
				}
			}
			if i+1 < len(out) {
				out[i], out[i+1] = ' ', ' '
				i++
			}
		case c == ',':
			lastComma = i
		case c == '}' || c == ']':
			if lastComma >= 0 {
				out[lastComma] = ' '
			}
			lastComma = -1
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
		default:
			lastComma = -1
		}
	}
	return out
}

// jscan reads JSONC into spans.
type jscan struct {
	s []byte
	i int
}

func (p *jscan) ws() {
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			p.i++
		case c == '/' && p.i+1 < len(p.s) && p.s[p.i+1] == '/':
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
		case c == '/' && p.i+1 < len(p.s) && p.s[p.i+1] == '*':
			end := bytes.Index(p.s[p.i+2:], []byte("*/"))
			if end < 0 {
				p.i = len(p.s)
				return
			}
			p.i += end + 4
		default:
			return
		}
	}
}

func (p *jscan) fail(what string) error {
	line := bytes.Count(p.s[:min(p.i, len(p.s))], []byte("\n")) + 1
	return fmt.Errorf("edit: invalid JSON at line %d: %s", line, what)
}

func (p *jscan) str() (int, int, error) {
	start := p.i
	for p.i++; p.i < len(p.s); p.i++ {
		switch p.s[p.i] {
		case '\\':
			p.i++
		case '"':
			p.i++
			return start, p.i, nil
		}
	}
	return 0, 0, p.fail("unterminated string")
}

func (p *jscan) value() (*jnode, error) {
	if p.i >= len(p.s) {
		return nil, p.fail("unexpected end")
	}
	n := &jnode{start: p.i}
	switch c := p.s[p.i]; c {
	case '{':
		n.kind = '{'
		p.i++
		for {
			p.ws()
			if p.i >= len(p.s) {
				return nil, p.fail("unterminated object")
			}
			if p.s[p.i] == '}' {
				p.i++
				break
			}
			if p.s[p.i] != '"' {
				return nil, p.fail("expected a key")
			}
			ks, ke, err := p.str()
			if err != nil {
				return nil, err
			}
			var key string
			if err := json.Unmarshal(p.s[ks:ke], &key); err != nil {
				return nil, p.fail("bad key")
			}
			p.ws()
			if p.i >= len(p.s) || p.s[p.i] != ':' {
				return nil, p.fail("expected ':'")
			}
			p.i++
			p.ws()
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			n.members = append(n.members, jmember{key: key, keyStart: ks, val: v})
			p.ws()
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
			}
		}
	case '[':
		n.kind = '['
		p.i++
		for {
			p.ws()
			if p.i >= len(p.s) {
				return nil, p.fail("unterminated array")
			}
			if p.s[p.i] == ']' {
				p.i++
				break
			}
			if _, err := p.value(); err != nil {
				return nil, err
			}
			p.ws()
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
			}
		}
	case '"':
		n.kind = '"'
		if _, _, err := p.str(); err != nil {
			return nil, err
		}
	default:
		for p.i < len(p.s) && !strings.ContainsRune(" \t\r\n,}]/", rune(p.s[p.i])) {
			p.i++
		}
		if p.i == n.start {
			return nil, p.fail(fmt.Sprintf("unexpected %q", c))
		}
	}
	n.end = p.i
	return n, nil
}
