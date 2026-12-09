// Package masking keeps secrets on the machine. With it on (off by default, as in Magpie),
// the gateway swaps the secrets in what it sends a vendor for placeholders
// like {{GITHUB_TOKEN_k3v9x2mq}}, and swaps them back in what the vendor
// answers, streamed deltas and tool calls' arguments included, so the
// agent and the tools it runs see the real values and the vendor never
// does. Found by shape: vendors' keys and tokens (sk-…, ghp_…, AWS, Google,
// Slack, GitLab, Stripe, Hugging Face), JWTs, private key blocks, bearer
// headers, passwords in connection strings, and KEY=VALUE where the name
// says secret and the value looks like one; optionally emails and the
// user's own words. Blobs (base64, data: URLs) and fields a vendor needs
// byte for byte (ids, signatures, encrypted reasoning) are left alone.
// The design follows Magpie's internal/redact (MIT); the code is Paddock's.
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

// rule finds one kind of secret. group, when set, is the submatch to mask;
// keep, when set, is asked of each value found (with the byte after it, 0
// at the end) and keeps it out when false. A text is searched only when it
// holds one of hints (in lower case when fold): most texts hold none, and
// a substring test costs a fraction of a regular expression's.
type rule struct {
	kind  string
	re    *regexp.Regexp
	group int
	keep  func(v string, after byte) bool
	hints []string
	fold  bool
	// find, when set, finds the matches in place of re (as
	// FindAllStringSubmatchIndex does).
	find func(s string) [][]int
}

func (r rule) hinted(s string, lower func() string) bool {
	if len(r.hints) == 0 {
		return true
	}
	if r.fold {
		s = lower()
	}
	for _, h := range r.hints {
		if strings.Contains(s, h) {
			return true
		}
	}
	return false
}

func hint(h ...string) []string { return h }

var secretRules = []rule{
	{"PRIVATE_KEY", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), 0, nil, hint("PRIVATE KEY-----"), false, nil},
	{"API_KEY", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_\-]{20,}`), 0, nil, hint("sk-ant-"), false, nil},
	{"API_KEY", regexp.MustCompile(`\bsk-(?:proj-|or-v1-|sp-)?[A-Za-z0-9_\-]{20,}`), 0, nil, hint("sk-"), false, nil},
	{"GITHUB_TOKEN", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,})`), 0, nil, hint("ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"), false, nil},
	{"AWS_KEY", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), 0, nil, hint("AKIA", "ASIA"), false, nil},
	{"API_KEY", regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}`), 0, nil, hint("AIza"), false, nil},
	{"SLACK_TOKEN", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9\-]{10,}`), 0, nil, hint("xox"), false, nil},
	{"JWT", regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{8,}\.eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`), 0, nil, hint("eyJ"), false, nil},
	{"GITLAB_TOKEN", regexp.MustCompile(`\bglpat-[A-Za-z0-9_\-]{20,}`), 0, nil, hint("glpat-"), false, nil},
	{"STRIPE_KEY", regexp.MustCompile(`\b[sr]k_(?:live|test)_[A-Za-z0-9]{20,}`), 0, nil, hint("k_live_", "k_test_"), false, nil},
	{"HF_TOKEN", regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}`), 0, nil, hint("hf_"), false, nil},
	{"GOOGLE_TOKEN", regexp.MustCompile(`\bya29\.[A-Za-z0-9_\-]{20,}`), 0, nil, hint("ya29."), false, nil},
	{"TOKEN", regexp.MustCompile(`(?i)\bbearer\s+([A-Za-z0-9._~+/\-]{24,}=*)`), 1, nil, hint("bearer"), true, nil},
	{"PASSWORD", regexp.MustCompile(`\b[a-z][a-z0-9+.\-]*://[^\s:/@"'{}]+:([^\s@/"'{}]{3,})@`), 1, nil, hint("://"), false, nil},
	// KEY=VALUE (.env, shell, YAML, INI, JSON-ish) where the name says it
	// is a secret: only a value that looks like one (keepAssigned), so code
	// that merely names a token (token = getToken()) stays as it is.
	{"SECRET", assignRe, 1, keepAssigned,
		secretNames, true, findAssigned},
}

// secretNames are the words that make a name a secret's (lower case).
var secretNames = hint("secret", "token", "passw", "passphrase", "apikey", "api_key", "accesskey", "access_key",
	"privatekey", "private_key", "authkey", "auth_key", "credential")

// assignRe is what follows a secret's name in an assignment: the rest of
// the name, a closing quote, = or :, and the value.
var assignRe = regexp.MustCompile(`^[A-Za-z0-9_]*["']?[ \t]*[=:][ \t]*["']?([A-Za-z0-9][A-Za-z0-9_\-./+=~]{7,})`)

// findAssigned finds KEY=VALUE where KEY names a secret: each name word is
// found by a plain search and only what follows it is matched, which costs
// far less on code (that says "token" often) than one case-blind
// expression over the whole text.
func findAssigned(s string) [][]int {
	low := asciiLower(s)
	var at []int
	for _, w := range secretNames {
		for i := 0; ; {
			j := strings.Index(low[i:], w)
			if j < 0 {
				break
			}
			at = append(at, i+j+len(w))
			i += j + len(w)
		}
	}
	if len(at) == 0 {
		return nil
	}
	sort.Ints(at)
	var out [][]int
	next := 0
	for _, p := range at {
		if p < next {
			continue
		}
		end := min(len(s), p+512)
		loc := assignRe.FindStringSubmatchIndex(s[p:end])
		if loc == nil {
			continue
		}
		out = append(out, []int{p + loc[0], p + loc[1], p + loc[2], p + loc[3]})
		next = p + loc[1]
	}
	return out
}

// keepAssigned: an assigned value is a secret when one of its parts (split
// at - _ . / +) mixes letters and digits as random strings do, and it ends
// the value (not a call, a field, an index): code that merely names a
// token (token = getToken(), tokenDomain = "paddock-relay-v1.") stays.
func keepAssigned(v string, after byte) bool {
	switch after {
	case '(', '.', '[', '{', '<', '$':
		return false
	}
	if strings.HasPrefix(v, "http") || strings.HasSuffix(v, ".") || strings.HasSuffix(v, "-") {
		return false
	}
	if up, low, dig := classes(v); len(v) >= 20 && up >= 2 && low >= 2 && dig > 0 {
		return true // long and mixed as base64 is (an AWS secret key)
	}
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune("-_./+", r) }) {
		up, low, dig := classes(part)
		if (len(part) >= 8 && dig > 0 && up+low > 0) || (len(part) >= 6 && up > 0 && low > 0 && dig > 0) {
			return true
		}
	}
	return false
}

// classes counts the upper-case letters, lower-case letters and digits of s.
func classes(s string) (up, low, dig int) {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'A' && c <= 'Z':
			up++
		case c >= 'a' && c <= 'z':
			low++
		case c >= '0' && c <= '9':
			dig++
		}
	}
	return
}

var emailRule = rule{"EMAIL", regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`), 0, nil, hint("@"), false, nil}

// placeholderRe matches a whole placeholder.
var placeholderRe = regexp.MustCompile(`\{\{[A-Z_]+_[a-z2-7]{8}\}\}`)

// Masker masks requests and restores answers.
type Masker struct {
	key   []byte
	rules []rule

	mu     sync.Mutex
	values map[string]string // placeholder -> value
	known  []known           // values masked wherever they are (maskString)
	rec    Record
	// found collects the placeholders of one Mask call (under mu).
	found map[string]struct{}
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
		m.rules = append(m.rules, rule{"WORD", regexp.MustCompile(strings.Join(quoted, "|")), 0, nil, nil, false, nil})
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
	var low string
	lowered := false
	lower := func() string {
		if !lowered {
			low, lowered = asciiLower(s), true
		}
		return low
	}
	for _, r := range m.rules {
		if !r.hinted(s, lower) || (r.find == nil && !r.re.MatchString(s)) {
			continue
		}
		lowered = false // s may change below
		s = outsidePlaceholders(s, func(seg string) string {
			return replaceGroup(r, seg, func(v string) string {
				ph := m.placeholder(r.kind, v)
				if _, had := m.values[ph]; !had && (r.group > 0 || r.find != nil) && len(v) >= minKnown && keepAssigned(v, 0) && len(m.known) < maxKnown {
					m.known = append(m.known, known{v, ph, r.kind})
				}
				m.values[ph] = v
				m.mark(r.kind, ph, kinds)
				return ph
			})
		})
	}
	// A value a rule found by what was around it (DB_PASSWORD=…, a URL's
	// user:password@) is masked wherever it is later, as it is: the model
	// writes about it in words no rule knows, and the agent sends that
	// text back with the value in it (Magpie's known.go). Only a value that
	// looks random is: a password "password" would mask the word anywhere.
	for _, k := range m.known {
		if !strings.Contains(s, k.v) {
			continue
		}
		s = outsidePlaceholders(s, func(seg string) string {
			n := strings.Count(seg, k.v)
			if n == 0 {
				return seg
			}
			for range n {
				m.mark(k.kind, k.ph, kinds)
			}
			return strings.ReplaceAll(seg, k.v, k.ph)
		})
	}
	return s
}

// mark counts a placeholder put in.
func (m *Masker) mark(kind, ph string, kinds map[string]int) {
	kinds[kind]++
	if m.found != nil {
		m.found[ph] = struct{}{}
	}
}

// known is a value found by its context, masked anywhere after.
type known struct{ v, ph, kind string }

// minKnown is the shortest value masked anywhere (a three-letter password
// would turn up all over ordinary text); maxKnown bounds how many.
const (
	minKnown = 8
	maxKnown = 1000
)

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
	if r.group == 0 && r.keep == nil && r.find == nil {
		return r.re.ReplaceAllStringFunc(s, f)
	}
	var locs [][]int
	if r.find != nil {
		locs = r.find(s)
	} else {
		locs = r.re.FindAllStringSubmatchIndex(s, -1)
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		gs, ge := loc[2*r.group], loc[2*r.group+1]
		if gs < 0 {
			continue
		}
		if r.keep != nil {
			var after byte
			if ge < len(s) {
				after = s[ge]
			}
			if !r.keep(s[gs:ge], after) {
				continue
			}
		}
		b.WriteString(s[last:gs])
		b.WriteString(f(s[gs:ge]))
		last = ge
	}
	if last == 0 {
		return s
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
	out, kinds, _, err := m.Mask(body)
	return out, kinds, err
}

// Mask is MaskJSON that also says which placeholders the body holds, each
// once: what a conversation counts as masked.
func (m *Masker) Mask(body []byte) ([]byte, map[string]int, []string, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return body, nil, nil, err
	}
	kinds := map[string]int{}
	m.mu.Lock()
	m.found = map[string]struct{}{}
	v = m.walk(v, "", kinds)
	found := m.found
	m.found = nil
	m.mu.Unlock()
	if len(kinds) == 0 {
		return body, nil, nil, nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return body, nil, nil, err
	}
	m.note(kinds)
	phs := make([]string, 0, len(found))
	for ph := range found {
		phs = append(phs, ph)
	}
	sort.Strings(phs)
	return bytes.TrimRight(buf.Bytes(), "\n"), kinds, phs, nil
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

// asciiLower is s with A-Z in lower case and every other byte as it is, so
// an index in it is the same index in s (strings.ToLower may change the
// length of other letters).
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
