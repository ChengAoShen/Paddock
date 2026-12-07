package edit

import (
	"regexp"
	"strconv"
	"strings"
)

// dotenv files: KEY=VALUE lines (optionally "export KEY=VALUE"); comments
// and blank lines are kept. A path is a single key.

type envDoc struct{ b []byte }

func openEnv(data []byte) *envDoc { return &envDoc{b: append([]byte(nil), data...)} }

func (d *envDoc) Bytes() []byte { return append([]byte(nil), d.b...) }

var envLine = regexp.MustCompile(`^[ \t]*(?:export[ \t]+)?([A-Za-z_][A-Za-z0-9_]*)[ \t]*=[ \t]*`)

// find1 returns the last line assigning key (the one shells keep), where
// its value starts and ends.
func (d *envDoc) find1(key string) (ls, vs, ve, le int, ok bool) {
	var hit [4]int
	for i := 0; i < len(d.b); {
		s, e := i, lineEnd(d.b, i)
		i = e
		m := envLine.FindSubmatchIndex(d.b[s:e])
		if m == nil || string(d.b[s+m[2]:s+m[3]]) != key {
			continue
		}
		v2 := e
		for v2 > s+m[1] && (d.b[v2-1] == '\n' || d.b[v2-1] == '\r') {
			v2--
		}
		hit, ok = [4]int{s, s + m[1], v2, e}, true
	}
	return hit[0], hit[1], hit[2], hit[3], ok
}

func one(path []string) string {
	if len(path) != 1 {
		return ""
	}
	return path[0]
}

func (d *envDoc) Get(path ...string) (Raw, bool) {
	_, vs, ve, _, ok := d.find1(one(path))
	if !ok {
		return "", false
	}
	return Raw(d.b[vs:ve]), true
}

func (d *envDoc) Has(path ...string) bool { _, ok := d.Get(path...); return ok }

func (d *envDoc) Str(path ...string) (string, bool) {
	r, ok := d.Get(path...)
	if !ok {
		return "", false
	}
	s := strings.TrimSpace(string(r))
	switch {
	case strings.HasPrefix(s, `"`):
		if u, err := strconv.Unquote(s); err == nil {
			return u, true
		}
	case strings.HasPrefix(s, `'`) && strings.HasSuffix(s, `'`) && len(s) >= 2:
		return s[1 : len(s)-1], true
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s, true
}

func (d *envDoc) Set(v any, path ...string) error {
	key := one(path)
	if key == "" {
		return nil
	}
	val := envValue(v)
	if _, vs, ve, _, ok := d.find1(key); ok {
		d.b = splice(d.b, vs, ve, val)
		return nil
	}
	nl := newline(d.b)
	if len(d.b) > 0 && d.b[len(d.b)-1] != '\n' {
		d.b = append(d.b, nl...)
	}
	d.b = append(d.b, key+"="+val+nl...)
	return nil
}

func (d *envDoc) Delete(path ...string) error {
	for {
		ls, _, _, le, ok := d.find1(one(path))
		if !ok {
			return nil
		}
		d.b = splice(d.b, ls, le, "")
	}
}

func envValue(v any) string {
	if r, ok := v.(Raw); ok {
		return string(r)
	}
	s, ok := v.(string)
	if !ok {
		return yamlScalar(v)
	}
	if s == "" || strings.ContainsAny(s, " \t#'\"\\$`") {
		return strconv.Quote(s)
	}
	return s
}
