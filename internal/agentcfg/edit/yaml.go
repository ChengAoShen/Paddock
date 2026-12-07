package edit

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// YAML is edited as block mappings: each "key:" line owns the lines
// indented under it, and a change rewrites one entry's value or inserts
// one entry after its siblings. Flow collections and lists are values to
// replace whole, never walked into. That covers the configs agents keep
// (Goose's config.yaml).

type ynode struct {
	key              string
	indent           int
	lineStart        int
	colon            int // offset of the ':'
	valStart, valEnd int // inline value, empty for a block
	end              int // past the last line it owns
	children         []*ynode
	childIndent      int
	hasList          bool
}

func (n *ynode) child(k string) *ynode {
	for _, c := range n.children {
		if c.key == k {
			return c
		}
	}
	return nil
}

func (n *ynode) inline() bool { return n.valEnd > n.valStart }

type yamlDoc struct {
	b    []byte
	root *ynode
}

func openYAML(data []byte) (*yamlDoc, error) {
	d := &yamlDoc{b: append([]byte(nil), data...)}
	return d, d.parse()
}

func (d *yamlDoc) Bytes() []byte { return append([]byte(nil), d.b...) }

func (d *yamlDoc) parse() error {
	b := d.b
	root := &ynode{indent: -1, childIndent: -1, end: len(b)}
	stack := []*ynode{root}
	for i := 0; i < len(b); {
		ls, le := i, lineEnd(b, i)
		i = le
		cs := skipBlank(b, ls)
		line := strings.TrimRight(string(b[cs:le]), "\r\n")
		if line == "" || line[0] == '#' || line == "---" || line == "..." {
			continue
		}
		if b[ls] == '\t' {
			return fmt.Errorf("edit: YAML indented with a tab")
		}
		ind := cs - ls
		isList := line == "-" || strings.HasPrefix(line, "- ")
		for len(stack) > 1 {
			top := stack[len(stack)-1]
			if ind > top.indent || ind == top.indent && isList && !top.inline() && len(top.children) == 0 {
				break
			}
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		for _, n := range stack[1:] {
			n.end = le
		}
		if isList {
			parent.hasList = true
			continue
		}
		key, colon, ok := yamlKey(b, cs, le)
		if !ok || parent.inline() || parent.hasList || (parent.childIndent >= 0 && ind != parent.childIndent) {
			continue // a scalar's continuation or content of a list
		}
		n := &ynode{key: key, indent: ind, lineStart: ls, colon: colon, end: le, childIndent: -1}
		n.valStart = skipBlank(b, colon+1)
		n.valEnd = yamlValueEnd(b, n.valStart, le)
		parent.children = append(parent.children, n)
		parent.childIndent = ind
		stack = append(stack, n)
	}
	d.root = root
	return nil
}

// yamlKey reads "key:" at i; colon is the ':' offset.
func yamlKey(b []byte, i, le int) (string, int, bool) {
	if i >= le {
		return "", 0, false
	}
	if q := b[i]; q == '"' || q == '\'' {
		j := i + 1
		for ; j < le && b[j] != q; j++ {
			if q == '"' && b[j] == '\\' {
				j++
			}
		}
		if j+1 >= le || b[j+1] != ':' {
			return "", 0, false
		}
		return yamlUnquote(string(b[i : j+1])), j + 1, true
	}
	if strings.ContainsRune("[{&*!|>%@`#", rune(b[i])) {
		return "", 0, false
	}
	for j := i; j < le; j++ {
		if b[j] == ':' && (j+1 >= le || b[j+1] == ' ' || b[j+1] == '\t' || b[j+1] == '\n' || b[j+1] == '\r') {
			return strings.TrimSpace(string(b[i:j])), j, true
		}
	}
	return "", 0, false
}

// yamlValueEnd is the end of an inline value, before any comment.
func yamlValueEnd(b []byte, i, le int) int {
	var q byte
	end := i
	for j := i; j < le && b[j] != '\n' && b[j] != '\r'; j++ {
		c := b[j]
		switch {
		case q != 0:
			if c == '\\' && q == '"' {
				j++
			} else if c == q {
				q = 0
			}
		case (c == '"' || c == '\'') && j == i:
			q = c
		case c == '#' && j > i && (b[j-1] == ' ' || b[j-1] == '\t'):
			return end
		}
		if c != ' ' && c != '\t' {
			end = j + 1
		}
	}
	return end
}

func yamlUnquote(s string) string {
	switch {
	case strings.HasPrefix(s, `"`):
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return strings.Trim(s, `"`)
	case strings.HasPrefix(s, `'`) && strings.HasSuffix(s, `'`) && len(s) >= 2:
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func (d *yamlDoc) find(path []string) *ynode {
	n := d.root
	for _, k := range path {
		if n = n.child(k); n == nil {
			return nil
		}
	}
	return n
}

func (d *yamlDoc) Get(path ...string) (Raw, bool) {
	n := d.find(path)
	if n == nil || n == d.root {
		return "", false
	}
	if n.inline() {
		return Raw(d.b[n.valStart:n.valEnd]), true
	}
	body := strings.TrimRight(string(d.b[lineEnd(d.b, n.colon):n.end]), "\r\n")
	if strings.TrimSpace(body) == "" {
		return "", true
	}
	return Raw("\n" + dedent(body)), true
}

func (d *yamlDoc) Has(path ...string) bool { return d.find(path) != nil }

func (d *yamlDoc) Str(path ...string) (string, bool) {
	n := d.find(path)
	if n == nil || !n.inline() {
		return "", false
	}
	return yamlUnquote(string(d.b[n.valStart:n.valEnd])), true
}

func (d *yamlDoc) Set(v any, path ...string) error {
	if len(path) == 0 {
		return fmt.Errorf("edit: empty path")
	}
	n := d.root
	for i, k := range path {
		c := n.child(k)
		rest := nest(path[i+1:], v)
		switch {
		case c == nil:
			if err := d.insert(n, k, rest); err != nil {
				return err
			}
			return d.parse()
		case i == len(path)-1 || c.inline() || c.hasList:
			d.replace(c, rest)
			return d.parse()
		}
		n = c
	}
	return nil
}

func (d *yamlDoc) replace(n *ynode, v any) {
	nl := newline(d.b)
	text := encodeYAML(v, n.indent, yamlUnit(d.b), nl) + nl
	end := n.end
	if end == len(d.b) && (end == 0 || d.b[end-1] != '\n') {
		text = strings.TrimSuffix(text, nl)
	}
	d.b = splice(d.b, n.colon+1, end, text)
}

func (d *yamlDoc) insert(parent *ynode, k string, v any) error {
	nl, u := newline(d.b), yamlUnit(d.b)
	if parent != d.root && parent.inline() {
		switch strings.TrimSpace(string(d.b[parent.valStart:parent.valEnd])) {
		case "{}", "null", "~":
			d.replace(parent, map[string]any{k: v})
			return nil
		}
		return fmt.Errorf("edit: %q holds an inline value, not a mapping", parent.key)
	}
	ind := parent.childIndent
	if ind < 0 {
		ind = parent.indent + u
		if parent == d.root {
			ind = 0
		}
	}
	text := strings.Repeat(" ", ind) + yamlKeyText(k) + ":" + encodeYAML(v, ind, u, nl) + nl
	at := parent.end
	if parent == d.root {
		at = len(d.b)
	}
	if at > 0 && d.b[at-1] != '\n' {
		text = nl + text
	}
	d.b = splice(d.b, at, at, text)
	return nil
}

func (d *yamlDoc) Delete(path ...string) error {
	n := d.find(path)
	if n == nil || n == d.root {
		return nil
	}
	d.b = splice(d.b, n.lineStart, n.end, "")
	return d.parse()
}

// yamlUnit is the document's indent width.
func yamlUnit(b []byte) int {
	if u := unit(b); u != "\t" {
		return len(u)
	}
	return 2
}

func dedent(s string) string {
	lines := strings.Split(s, "\n")
	m := -1
	for _, l := range lines {
		if t := strings.TrimLeft(l, " "); strings.TrimSpace(t) != "" {
			if in := len(l) - len(t); m < 0 || in < m {
				m = in
			}
		}
	}
	for i, l := range lines {
		if len(l) >= m && m > 0 {
			lines[i] = l[m:]
		}
	}
	return strings.Join(lines, "\n")
}

var yamlPlain = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./@+-]*$`)
var yamlSpecial = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|y|n|null|~|[-+]?[0-9][0-9_.eE+-]*|0x[0-9a-f]+|\.inf|\.nan)$`)

func yamlKeyText(k string) string {
	if yamlPlain.MatchString(k) {
		return k
	}
	b, _ := json.Marshal(k)
	return string(b)
}

func yamlScalar(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		if yamlPlain.MatchString(t) && !yamlSpecial.MatchString(t) {
			return t
		}
		b, _ := json.Marshal(t)
		return string(b)
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	}
	return yamlScalar(fmt.Sprint(v))
}

// encodeYAML renders v as what follows "key:" on a line indented ind:
// " scalar", or a newline and a block indented one level deeper.
func encodeYAML(v any, ind, u int, nl string) string {
	pad := strings.Repeat(" ", ind+u)
	switch t := v.(type) {
	case Raw:
		s := string(t)
		if !strings.HasPrefix(s, "\n") {
			if s == "" {
				return ""
			}
			return " " + s
		}
		lines := strings.Split(strings.TrimPrefix(s, "\n"), "\n")
		for i, l := range lines {
			if l != "" {
				lines[i] = pad + l
			}
		}
		return nl + strings.Join(lines, nl)
	case map[string]string:
		m := map[string]any{}
		for k, s := range t {
			m[k] = s
		}
		return encodeYAML(m, ind, u, nl)
	case map[string]any:
		if len(t) == 0 {
			return " {}"
		}
		var lines []string
		for _, k := range sortedKeys(t) {
			lines = append(lines, pad+yamlKeyText(k)+":"+encodeYAML(t[k], ind+u, u, nl))
		}
		return nl + strings.Join(lines, nl)
	case []string:
		l := make([]any, len(t))
		for i, s := range t {
			l[i] = s
		}
		return encodeYAML(l, ind, u, nl)
	case []any:
		if len(t) == 0 {
			return " []"
		}
		var lines []string
		for _, x := range t {
			switch x.(type) {
			case map[string]any:
				block := strings.TrimPrefix(encodeYAML(x, ind+u+2-u, u, nl), nl) // keys at ind+u+2
				lines = append(lines, pad+"- "+strings.TrimPrefix(block, strings.Repeat(" ", ind+u+2)))
			default:
				lines = append(lines, pad+"- "+yamlScalar(x))
			}
		}
		return nl + strings.Join(lines, nl)
	}
	return " " + yamlScalar(v)
}
