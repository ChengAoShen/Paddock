package applog

import (
	"os"
	"regexp"
	"strings"
	"unicode"

	"paddock/internal/netproxy"
)

// Redact is s with what must not leave this machine hidden: keys and
// tokens (by their shape, and by the name they are given), Authorization,
// x-api-key and cookie headers, refresh and access tokens, a proxy's
// password, pairing secrets and relay tokens, long opaque strings that
// look like either, private keys; emails shortened to a…@domain; the home
// folder shown as ~. A masked value keeps its first characters when they
// say what it was (sk-…, gho_…, Bearer …).
func Redact(s string) string {
	for _, r := range rules {
		s = r(s)
	}
	return netproxy.Mask(s)
}

type rule func(string) string

// re replaces what expr matches by repl, except where it is masked
// already (followed by …), so Redact twice is Redact once.
func re(expr, repl string) rule {
	x := regexp.MustCompile(expr)
	return func(s string) string {
		ms := x.FindAllStringSubmatchIndex(s, -1)
		if ms == nil {
			return s
		}
		var b strings.Builder
		last := 0
		for _, m := range ms {
			if strings.HasPrefix(s[m[1]:], "…") {
				continue
			}
			b.WriteString(s[last:m[0]])
			b.Write(x.ExpandString(nil, repl, s, m))
			last = m[1]
		}
		b.WriteString(s[last:])
		return b.String()
	}
}

// secretWords name a value that is a secret, in key=value, "key": "value"
// and key: value.
const secretWords = `[A-Za-z0-9_.-]*(?:token|secret|password|passwd|passphrase|api[_-]?key|apikey|cookie|credential|private[_-]?key|session[_-]?key|auth[_-]?code)s?`

var rules = []rule{
	re(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`, "[private key]"),
	// headers, as a line or a map prints them: the whole value
	re(`(?i)\b((?:proxy-)?authorization|x-api-key|x-goog-api-key|api-key|set-cookie|cookie)(["']?\s*[:=]\s*\[?["']?)([^"'\]}\n]+)`, "${1}${2}…"),
	re(`(?i)\b(bearer|basic)(\s+)[A-Za-z0-9._~+/=-]{6,}`, "${1}${2}…"),
	// a URL's user:password (a proxy's)
	re(`([A-Za-z][A-Za-z0-9+.-]*://[^\s:/@"']+:)[^\s@/"']+@`, "${1}****@"),
	// a query parameter naming a secret; o= is a pairing link's offer
	re(`(?i)([?&](?:key|api[_-]?key|apikey|access[_-]?token|refresh[_-]?token|id[_-]?token|token|auth|sig|signature|code|secret|password|pw|o|state|client[_-]?secret)=)[^&\s"'<>]+`, "${1}…"),
	named,
	// vendors' shapes
	re(`\b(sk-(?:ant-(?:[a-z]{3}\d\d-)?|proj-|or-v1-|live-|test-|sp-)?)[A-Za-z0-9_-]{3,}`, "${1}…"),
	re(`\b(AIza)[0-9A-Za-z_-]{20,}`, "${1}…"),
	re(`\b(gh[opsur]_|github_pat_|glpat-|xox[abprs]-|hf_)[A-Za-z0-9_-]{3,}`, "${1}…"),
	re(`\b((?:AKIA|ASIA))[0-9A-Z]{16}\b`, "${1}…"),
	re(`\b(ya29\.)[A-Za-z0-9_-]{10,}`, "${1}…"),
	re(`\b(1//0)[A-Za-z0-9_-]{20,}`, "${1}…"),
	// a JWT, a relay token (base64 JSON, a dot, a signature), a pairing
	// offer's payload
	re(`\b(eyJ)[A-Za-z0-9_-]{6,}(?:\.[A-Za-z0-9_-]{4,}){0,2}`, "${1}…"),
	opaque,
	re(`\b([A-Za-z0-9])[A-Za-z0-9._%+-]*@([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,})\b`, "${1}…@${2}"),
	home,
}

var namedRE = regexp.MustCompile(`(?i)\b(` + secretWords + `)("?\s*[:=]\s*"?)([A-Za-z0-9._~+/=:-]{6,})`)

// named masks the value of a key that names a secret: a value with a
// letter in it, or a long one (a count like input_tokens=1234 stays).
func named(s string) string {
	return namedRE.ReplaceAllStringFunc(s, func(m string) string {
		p := namedRE.FindStringSubmatch(m)
		v := p[3]
		if strings.HasPrefix(v, "…") || (!strings.ContainsFunc(v, unicode.IsLetter) && len(v) < 16) {
			return m
		}
		return p[1] + p[2] + "…"
	})
}

var opaqueRE = regexp.MustCompile(`[A-Za-z0-9_+-]{32,}={0,2}`)

// opaque masks a long run of letters and digits mixed as random bytes
// are (base64): a pairing secret, a key of no known shape. Hex (hashes,
// commits) and words keep.
func opaque(s string) string {
	return opaqueRE.ReplaceAllStringFunc(s, func(m string) string {
		var up, low, dig int
		for _, r := range m {
			switch {
			case r >= 'A' && r <= 'Z':
				up++
			case r >= 'a' && r <= 'z':
				low++
			case r >= '0' && r <= '9':
				dig++
			}
		}
		if up >= 3 && low >= 3 && dig >= 3 {
			return "…"
		}
		return m
	})
}

var (
	homeDir   = func() string { h, _ := os.UserHomeDir(); return h }()
	usersPath = regexp.MustCompile(`(/Users|/home)/[^/\s"'=:]+|[A-Za-z]:(\\{1,2})Users(\\{1,2})[^\\\s"'=:]+`)
)

// home shows a home folder, this user's or another's, as ~.
func home(s string) string {
	if homeDir != "" && len(homeDir) > 1 {
		s = strings.ReplaceAll(s, homeDir, "~")
		if strings.Contains(homeDir, `\`) {
			s = strings.ReplaceAll(s, strings.ReplaceAll(homeDir, `\`, `\\`), "~")
		}
	}
	return usersPath.ReplaceAllString(s, "~")
}
