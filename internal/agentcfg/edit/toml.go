package edit

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// TOML is edited line by line: the file is scanned into table headers and
// key = value lines (values may span lines: arrays, multi-line strings),
// and a change replaces one value, inserts one line at the end of its
// table, or removes lines. Arrays of tables ([[x]]) are left alone.

type tkv struct {
	full             []string // table path + key path
	inArray          bool     // under an [[array]] header
	lineStart        int
	valStart, valEnd int
	lineEnd          int // past the newline of the value's last line
}

type thdr struct {
	path      []string
	array     bool
	lineStart int
	lineEnd   int
}

type tomlDoc struct {
	b    []byte
	kvs  []tkv
	hdrs []thdr
}

func openTOML(data []byte) (*tomlDoc, error) {
	d := &tomlDoc{b: append([]byte(nil), data...)}
	return d, d.parse()
}

func (d *tomlDoc) Bytes() []byte { return append([]byte(nil), d.b...) }

func (d *tomlDoc) parse() error {
	d.kvs, d.hdrs = nil, nil
	var table []string
	inArray := false
	b := d.b
	for i := 0; i < len(b); {
		ls := i
		i = skipBlank(b, i)
		if i >= len(b) {
			break
		}
		switch c := b[i]; {
		case c == '\n' || c == '\r' || c == '#':
			i = lineEnd(b, i)
		case c == '[':
			arr := i+1 < len(b) && b[i+1] == '['
			j := i + 1
			if arr {
				j++
			}
			path, k, err := tomlKey(b, j)
			if err != nil {
				return err
			}
			k = skipBlank(b, k)
			if k >= len(b) || b[k] != ']' || (arr && (k+1 >= len(b) || b[k+1] != ']')) {
				return tomlErr(b, k, "bad table header")
			}
			table, inArray = path, arr
			i = lineEnd(b, k)
			d.hdrs = append(d.hdrs, thdr{path: path, array: arr, lineStart: ls, lineEnd: i})
		default:
			key, k, err := tomlKey(b, i)
			if err != nil {
				return err
			}
			k = skipBlank(b, k)
			if k >= len(b) || b[k] != '=' {
				return tomlErr(b, k, "expected '='")
			}
			vs := skipBlank(b, k+1)
			ve, err := tomlValueEnd(b, vs)
			if err != nil {
				return err
			}
			full := append(append([]string{}, table...), key...)
			i = lineEnd(b, ve)
			d.kvs = append(d.kvs, tkv{full: full, inArray: inArray, lineStart: ls, valStart: vs, valEnd: ve, lineEnd: i})
		}
	}
	return nil
}

func tomlErr(b []byte, i int, what string) error {
	line := strings.Count(string(b[:min(i, len(b))]), "\n") + 1
	return fmt.Errorf("edit: invalid TOML at line %d: %s", line, what)
}

// tomlKey reads a dotted key starting at i.
func tomlKey(b []byte, i int) ([]string, int, error) {
	var parts []string
	for {
		i = skipBlank(b, i)
		if i >= len(b) {
			return nil, i, tomlErr(b, i, "expected a key")
		}
		switch b[i] {
		case '"', '\'':
			e, err := tomlStringEnd(b, i)
			if err != nil {
				return nil, i, err
			}
			parts = append(parts, tomlUnquote(string(b[i:e])))
			i = e
		default:
			s := i
			for i < len(b) && isBare(b[i]) {
				i++
			}
			if i == s {
				return nil, i, tomlErr(b, i, "expected a key")
			}
			parts = append(parts, string(b[s:i]))
		}
		j := skipBlank(b, i)
		if j < len(b) && b[j] == '.' {
			i = j + 1
			continue
		}
		return parts, i, nil
	}
}

func isBare(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// tomlStringEnd returns the offset past the string starting at i.
func tomlStringEnd(b []byte, i int) (int, error) {
	q := b[i]
	if i+2 < len(b) && b[i+1] == q && b[i+2] == q { // multi-line
		for j := i + 3; j+2 < len(b); j++ {
			if q == '"' && b[j] == '\\' {
				j++
				continue
			}
			if b[j] == q && b[j+1] == q && b[j+2] == q {
				j += 3
				for j < len(b) && b[j] == q { // up to two quotes may close the content
					j++
				}
				return j, nil
			}
		}
		return 0, tomlErr(b, i, "unterminated string")
	}
	for j := i + 1; j < len(b); j++ {
		switch {
		case q == '"' && b[j] == '\\':
			j++
		case b[j] == q:
			return j + 1, nil
		case b[j] == '\n':
			return 0, tomlErr(b, j, "unterminated string")
		}
	}
	return 0, tomlErr(b, i, "unterminated string")
}

// tomlValueEnd returns the offset past the value starting at i.
func tomlValueEnd(b []byte, i int) (int, error) {
	if i >= len(b) {
		return i, tomlErr(b, i, "missing value")
	}
	switch b[i] {
	case '"', '\'':
		return tomlStringEnd(b, i)
	case '[', '{':
		depth := 0
		for j := i; j < len(b); j++ {
			switch b[j] {
			case '"', '\'':
				e, err := tomlStringEnd(b, j)
				if err != nil {
					return 0, err
				}
				j = e - 1
			case '#':
				for j < len(b) && b[j] != '\n' {
					j++
				}
			case '[', '{':
				depth++
			case ']', '}':
				depth--
				if depth == 0 {
					return j + 1, nil
				}
			}
		}
		return 0, tomlErr(b, i, "unterminated array or table")
	}
	j := i
	for j < len(b) && b[j] != '\n' && b[j] != '\r' && b[j] != '#' {
		j++
	}
	for j > i && (b[j-1] == ' ' || b[j-1] == '\t') {
		j--
	}
	return j, nil
}

func tomlUnquote(s string) string {
	switch {
	case strings.HasPrefix(s, `"""`):
		s = strings.TrimPrefix(strings.TrimSuffix(s[3:], `"""`), "\n")
		if u, err := strconv.Unquote(`"` + strings.ReplaceAll(s, "\n", `\n`) + `"`); err == nil {
			return u
		}
		return s
	case strings.HasPrefix(s, `'''`):
		return strings.TrimPrefix(strings.TrimSuffix(s[3:], `'''`), "\n")
	case strings.HasPrefix(s, `"`):
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return strings.Trim(s, `"`)
	case strings.HasPrefix(s, `'`):
		return strings.Trim(s, `'`)
	}
	return s
}

func eqPath(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hasPrefix(p, prefix []string) bool {
	return len(p) >= len(prefix) && eqPath(p[:len(prefix)], prefix)
}

func (d *tomlDoc) kv(path []string) *tkv {
	for i := range d.kvs {
		if !d.kvs[i].inArray && eqPath(d.kvs[i].full, path) {
			return &d.kvs[i]
		}
	}
	return nil
}

func (d *tomlDoc) hdr(path []string) *thdr {
	for i := range d.hdrs {
		if !d.hdrs[i].array && eqPath(d.hdrs[i].path, path) {
			return &d.hdrs[i]
		}
	}
	return nil
}

func (d *tomlDoc) Get(path ...string) (Raw, bool) {
	if kv := d.kv(path); kv != nil {
		return Raw(d.b[kv.valStart:kv.valEnd]), true
	}
	return "", false
}

func (d *tomlDoc) Has(path ...string) bool {
	for _, kv := range d.kvs {
		if !kv.inArray && hasPrefix(kv.full, path) {
			return true
		}
	}
	for _, h := range d.hdrs {
		if hasPrefix(h.path, path) {
			return true
		}
	}
	return false
}

func (d *tomlDoc) Str(path ...string) (string, bool) {
	r, ok := d.Get(path...)
	if !ok || len(r) == 0 || (r[0] != '"' && r[0] != '\'') {
		return "", false
	}
	return tomlUnquote(string(r)), true
}

func (d *tomlDoc) Set(v any, path ...string) error {
	if len(path) == 0 {
		return fmt.Errorf("edit: empty path")
	}
	nl := newline(d.b)
	if kv := d.kv(path); kv != nil {
		d.b = splice(d.b, kv.valStart, kv.valEnd, encodeTOML(v))
		return d.parse()
	}
	if m, ok := v.(map[string]any); ok {
		if d.Has(path...) { // an existing table: key by key
			for _, k := range sortedKeys(m) {
				if err := d.Set(m[k], append(append([]string{}, path...), k)...); err != nil {
					return err
				}
			}
			return nil
		}
		d.appendSection(path, m, nl)
		return d.parse()
	}
	// a plain value: into the deepest table that holds it
	tbl := []string{}
	for i := len(path) - 1; i > 0; i-- {
		if d.hdr(path[:i]) != nil {
			tbl = path[:i]
			break
		}
	}
	key := path[len(tbl):]
	if len(key) > 1 && !d.dotted(tbl, key[:len(key)-1]) {
		// a new [table] reads better than a dotted key
		d.appendSection(path[:len(path)-1], map[string]any{path[len(path)-1]: v}, nl)
		return d.parse()
	}
	line := tomlKeyText(key) + " = " + encodeTOML(v) + nl
	d.b = splice(d.b, d.insertAt(tbl), d.insertAt(tbl), line)
	return d.parse()
}

// dotted reports whether table tbl already uses dotted keys under prefix.
func (d *tomlDoc) dotted(tbl, prefix []string) bool {
	full := append(append([]string{}, tbl...), prefix...)
	for _, kv := range d.kvs {
		if !kv.inArray && hasPrefix(kv.full, full) && d.owner(kv) != nil && eqPath(d.owner(kv), tbl) {
			return true
		}
	}
	return false
}

// owner is the table path a key line sits under.
func (d *tomlDoc) owner(kv tkv) []string {
	t := []string{}
	for _, h := range d.hdrs {
		if h.lineStart > kv.lineStart {
			break
		}
		t = h.path
	}
	return t
}

// insertAt is where a new key line of table tbl goes: after its last key,
// else after its header, else (the root) before the first header.
func (d *tomlDoc) insertAt(tbl []string) int {
	at := -1
	if len(tbl) == 0 {
		at = 0
		if len(d.hdrs) > 0 {
			at = d.hdrs[0].lineStart
		}
		for _, kv := range d.kvs {
			if len(d.hdrs) == 0 || kv.lineStart < d.hdrs[0].lineStart {
				at = kv.lineEnd
			}
		}
		if at == 0 || len(d.hdrs) == 0 {
			return d.ensureEOL(at)
		}
		return at
	}
	h := d.hdr(tbl)
	at = h.lineEnd
	for _, kv := range d.kvs {
		if kv.lineStart >= h.lineStart && eqPath(d.owner(kv), tbl) {
			at = kv.lineEnd
		}
	}
	return d.ensureEOL(at)
}

// ensureEOL makes sure the text before at ends in a newline.
func (d *tomlDoc) ensureEOL(at int) int {
	if at > 0 && at == len(d.b) && d.b[at-1] != '\n' {
		d.b = append(d.b, newline(d.b)...)
		return len(d.b)
	}
	return at
}

// appendSection writes [path] with m's values at the end of the file;
// nested maps become their own [path.key] sections.
func (d *tomlDoc) appendSection(path []string, m map[string]any, nl string) {
	var sb strings.Builder
	var sub []string
	for _, k := range sortedKeys(m) {
		if _, ok := m[k].(map[string]any); ok {
			sub = append(sub, k)
			continue
		}
		sb.WriteString(tomlKeyText([]string{k}) + " = " + encodeTOML(m[k]) + nl)
	}
	if sb.Len() > 0 || len(sub) == 0 {
		text := "[" + tomlKeyText(path) + "]" + nl + sb.String()
		if len(d.b) > 0 {
			if d.b[len(d.b)-1] != '\n' {
				d.b = append(d.b, nl...)
			}
			text = nl + text
		}
		d.b = append(d.b, text...)
	}
	for _, k := range sub {
		d.appendSection(append(append([]string{}, path...), k), m[k].(map[string]any), nl)
	}
}

func (d *tomlDoc) Delete(path ...string) error {
	var cuts [][2]int
	for _, kv := range d.kvs {
		if !kv.inArray && hasPrefix(kv.full, path) {
			cuts = append(cuts, [2]int{kv.lineStart, kv.lineEnd})
		}
	}
	for i, h := range d.hdrs {
		if !hasPrefix(h.path, path) {
			continue
		}
		// the header and its keys; blank lines and comments after them
		// belong to what follows
		next := len(d.b) + 1
		if i+1 < len(d.hdrs) {
			next = d.hdrs[i+1].lineStart
		}
		end := h.lineEnd
		for _, kv := range d.kvs {
			if kv.lineStart > h.lineStart && kv.lineStart < next {
				end = max(end, kv.lineEnd)
			}
		}
		start := h.lineStart
		// take one blank line before the section with it
		if p := lineStart(d.b, max(start-1, 0)); start > 0 && strings.TrimSpace(string(d.b[p:start])) == "" {
			start = p
		}
		cuts = append(cuts, [2]int{start, end})
	}
	if len(cuts) == 0 {
		return nil
	}
	d.b = cutRanges(d.b, cuts)
	return d.parse()
}

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func tomlKeyText(path []string) string {
	parts := make([]string, len(path))
	for i, p := range path {
		if bareKey.MatchString(p) {
			parts[i] = p
		} else {
			parts[i] = tomlQuote(p)
		}
	}
	return strings.Join(parts, ".")
}

func tomlQuote(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			sb.WriteByte('\\')
			sb.WriteRune(r)
		case r == '\n':
			sb.WriteString(`\n`)
		case r == '\t':
			sb.WriteString(`\t`)
		case r == '\r':
			sb.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&sb, `\u%04X`, r)
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// encodeTOML renders v inline.
func encodeTOML(v any) string {
	switch t := v.(type) {
	case Raw:
		return string(t)
	case string:
		return tomlQuote(t)
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	case []string:
		parts := make([]string, len(t))
		for i, s := range t {
			parts[i] = tomlQuote(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(t))
		for i, s := range t {
			parts[i] = encodeTOML(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]string:
		m := map[string]any{}
		for k, s := range t {
			m[k] = s
		}
		return encodeTOML(m)
	case map[string]any:
		if len(t) == 0 {
			return "{}"
		}
		parts := []string{}
		for _, k := range sortedKeys(t) {
			parts = append(parts, tomlKeyText([]string{k})+" = "+encodeTOML(t[k]))
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	return tomlQuote(fmt.Sprint(v))
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// cutRanges removes the byte ranges, merging any that overlap.
func cutRanges(b []byte, cuts [][2]int) []byte {
	sort.Slice(cuts, func(i, j int) bool { return cuts[i][0] < cuts[j][0] })
	var merged [][2]int
	for _, c := range cuts {
		if n := len(merged); n > 0 && c[0] <= merged[n-1][1] {
			merged[n-1][1] = max(merged[n-1][1], c[1])
			continue
		}
		merged = append(merged, c)
	}
	for i := len(merged) - 1; i >= 0; i-- {
		b = splice(b, merged[i][0], merged[i][1], "")
	}
	return b
}
