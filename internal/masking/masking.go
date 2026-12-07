// Package masking keeps secrets on the machine. With it on, the gateway
// swaps the secrets in what it sends a vendor (API keys, tokens, private
// keys, optionally emails and the user's own words) for placeholders like
// {{API_KEY_k3v9x2mq}}, and swaps them back in what the vendor answers,
// streamed deltas included, so the agent sees the real values and the
// vendor never does.
//
// A placeholder is a keyed hash of its value, the same every time, so a
// conversation reads the same turn after turn and the vendor's prompt
// cache and thinking signatures stay good. Values are held in memory only.
// The record kept for display has counts and kinds, never a value.
package masking

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Options says what to mask beyond secrets.
type Options struct {
	Emails bool
	Words  []string
}

// rule finds one kind of secret. group, when set, is the submatch to mask.
type rule struct {
	kind  string
	re    *regexp.Regexp
	group int
}

var secretRules = []rule{
	{"PRIVATE_KEY", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), 0},
	{"API_KEY", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_\-]{20,}`), 0},
	{"API_KEY", regexp.MustCompile(`\bsk-(?:proj-|or-v1-|sp-)?[A-Za-z0-9_\-]{20,}`), 0},
	{"GITHUB_TOKEN", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,})`), 0},
	{"AWS_KEY", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), 0},
	{"API_KEY", regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}`), 0},
	{"SLACK_TOKEN", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9\-]{10,}`), 0},
	{"JWT", regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{8,}\.eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`), 0},
	{"TOKEN", regexp.MustCompile(`(?i)\bbearer\s+([A-Za-z0-9._~+/\-]{24,}=*)`), 1},
	{"PASSWORD", regexp.MustCompile(`\b[a-z][a-z0-9+.\-]*://[^\s:/@]+:([^\s@/]{3,})@`), 1},
}

var emailRule = rule{"EMAIL", regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`), 0}

// placeholderRe matches a whole placeholder.
var placeholderRe = regexp.MustCompile(`\{\{[A-Z_]+_[a-z2-7]{8}\}\}`)

// Masker masks requests and restores answers.
type Masker struct {
	key   []byte
	rules []rule

	mu     sync.Mutex
	values map[string]string // placeholder -> value
	rec    Record
}

// Record is what masking did, for display. It never holds a value.
type Record struct {
	Requests int64            `json:"requests"` // requests that had something masked
	Found    map[string]int64 `json:"found"`    // places masked, by kind
	Restored int64            `json:"restored"` // placeholders put back in answers
	Recent   []Entry          `json:"recent,omitempty"`
}

// Entry is one masked request.
type Entry struct {
	At    time.Time      `json:"at"`
	Kinds map[string]int `json:"kinds"`
}

const recentMax = 50

// New returns a masker keyed by key (32 random bytes when nil).
func New(key []byte, o Options) *Masker {
	if len(key) == 0 {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
	}
	m := &Masker{key: key, values: map[string]string{}, rec: Record{Found: map[string]int64{}}}
	m.rules = append(m.rules, secretRules...)
	if o.Emails {
		m.rules = append(m.rules, emailRule)
	}
	words := append([]string(nil), o.Words...)
	sort.Slice(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	var quoted []string
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			quoted = append(quoted, regexp.QuoteMeta(w))
		}
	}
	if len(quoted) > 0 {
		m.rules = append(m.rules, rule{"WORD", regexp.MustCompile(strings.Join(quoted, "|")), 0})
	}
	return m
}

// LoadKey reads the masking key at path, creating it when missing, so
// placeholders stay the same across restarts.
func LoadKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil && len(b) >= 32 {
		return b, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return key, err
	}
	return key, os.WriteFile(path, key, 0o600)
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func (m *Masker) placeholder(kind, value string) string {
	h := hmac.New(sha256.New, m.key)
	h.Write([]byte(value))
	return "{{" + kind + "_" + strings.ToLower(b32.EncodeToString(h.Sum(nil))[:8]) + "}}"
}

// maskString masks one text, counting what it found into kinds.
func (m *Masker) maskString(s string, kinds map[string]int) string {
	for _, r := range m.rules {
		if !r.re.MatchString(s) {
			continue
		}
		s = outsidePlaceholders(s, func(seg string) string {
			return replaceGroup(r, seg, func(v string) string {
				ph := m.placeholder(r.kind, v)
				m.values[ph] = v
				kinds[r.kind]++
				return ph
			})
		})
	}
	return s
}

// outsidePlaceholders applies f to the parts of s between placeholders, so
// a later rule never rewrites what an earlier one put in.
func outsidePlaceholders(s string, f func(string) string) string {
	locs := placeholderRe.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return f(s)
	}
	var b strings.Builder
	last := 0
	for _, l := range locs {
		b.WriteString(f(s[last:l[0]]))
		b.WriteString(s[l[0]:l[1]])
		last = l[1]
	}
	b.WriteString(f(s[last:]))
	return b.String()
}

func replaceGroup(r rule, s string, f func(string) string) string {
	if r.group == 0 {
		return r.re.ReplaceAllStringFunc(s, f)
	}
	var b strings.Builder
	last := 0
	for _, loc := range r.re.FindAllStringSubmatchIndex(s, -1) {
		gs, ge := loc[2*r.group], loc[2*r.group+1]
		if gs < 0 {
			continue
		}
		b.WriteString(s[last:gs])
		b.WriteString(f(s[gs:ge]))
		last = ge
	}
	b.WriteString(s[last:])
	return b.String()
}

// skipKeys hold opaque data a vendor needs byte for byte.
var skipKeys = map[string]bool{"signature": true, "encrypted_content": true, "thoughtSignature": true,
	"model": true, "data": true, "id": true, "tool_use_id": true, "call_id": true}

// opaque reports whether a string is a blob (a data: URL, base64) rather
// than text, which masking leaves alone.
func opaque(s string) bool {
	if strings.HasPrefix(s, "data:") {
		return true
	}
	if len(s) < 512 || strings.ContainsAny(s, " \n\t") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=') {
			return false
		}
	}
	return true
}

// MaskJSON masks every text in a JSON body, leaving keys, blobs and
// opaque fields alone. It returns the body unchanged when nothing matched.
func (m *Masker) MaskJSON(body []byte) ([]byte, map[string]int, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return body, nil, err
	}
	kinds := map[string]int{}
	m.mu.Lock()
	v = m.walk(v, "", kinds)
	m.mu.Unlock()
	if len(kinds) == 0 {
		return body, nil, nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return body, nil, err
	}
	m.note(kinds)
	return bytes.TrimRight(buf.Bytes(), "\n"), kinds, nil
}

func (m *Masker) walk(v any, key string, kinds map[string]int) any {
	switch x := v.(type) {
	case string:
		if skipKeys[key] || opaque(x) {
			return x
		}
		return m.maskString(x, kinds)
	case map[string]any:
		for k, e := range x {
			x[k] = m.walk(e, k, kinds)
		}
	case []any:
		for i, e := range x {
			x[i] = m.walk(e, key, kinds)
		}
	}
	return v
}

func (m *Masker) note(kinds map[string]int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rec.Requests++
	for k, n := range kinds {
		m.rec.Found[k] += int64(n)
	}
	m.rec.Recent = append(m.rec.Recent, Entry{At: time.Now(), Kinds: kinds})
	if len(m.rec.Recent) > recentMax {
		m.rec.Recent = m.rec.Recent[len(m.rec.Recent)-recentMax:]
	}
}

// Record returns a copy of the record.
func (m *Masker) Record() Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.rec
	r.Found = map[string]int64{}
	for k, v := range m.rec.Found {
		r.Found[k] = v
	}
	r.Recent = append([]Entry(nil), m.rec.Recent...)
	return r
}

// Restore puts values back for the placeholders in s. jsonText says s is
// itself JSON text (a tool call's arguments), where a value is escaped.
func (m *Masker) Restore(s string, jsonText bool) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	n := 0
	m.mu.Lock()
	out := placeholderRe.ReplaceAllStringFunc(s, func(ph string) string {
		v, ok := m.values[ph]
		if !ok {
			return ph
		}
		n++
		if jsonText {
			b, _ := json.Marshal(v)
			return string(b[1 : len(b)-1])
		}
		return v
	})
	m.rec.Restored += int64(n)
	m.mu.Unlock()
	return out
}

// Stream restores the deltas of one streamed answer. A placeholder the
// vendor splits across deltas is held until it is whole; key is the
// content block the delta belongs to.
type Stream struct {
	m       *Masker
	pending map[int]string
}

// NewStream starts restoring one answer.
func (m *Masker) NewStream() *Stream { return &Stream{m: m, pending: map[int]string{}} }

// Delta returns what of chunk can go out now, restored.
func (s *Stream) Delta(key int, chunk string, jsonText bool) string {
	text := s.pending[key] + chunk
	cut := heldFrom(text)
	s.pending[key] = text[cut:]
	return s.m.Restore(text[:cut], jsonText)
}

// Flush returns what is still held for key, at the end of its block.
func (s *Stream) Flush(key int, jsonText bool) string {
	text := s.pending[key]
	delete(s.pending, key)
	return s.m.Restore(text, jsonText)
}

// partialRe matches what could still grow into a placeholder.
var partialRe = regexp.MustCompile(`^\{(?:\{(?:[A-Z_]+(?:[a-z2-7]{0,8}\}?)?)?)?$`)

// heldFrom is where a trailing partial placeholder starts in text, or
// len(text) when none does.
func heldFrom(text string) int {
	i := strings.LastIndexByte(text, '{')
	if i < 0 || len(text)-i > 40 {
		return len(text)
	}
	if i > 0 && text[i-1] == '{' {
		i--
	}
	if partialRe.MatchString(text[i:]) {
		return i
	}
	return len(text)
}
