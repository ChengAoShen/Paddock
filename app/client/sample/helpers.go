package sample

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func capRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	if len(ks) == 0 {
		return nil
	}
	return ks
}

var (
	secretRe  = regexp.MustCompile(`(?i)(token|secret|passw|pwd|api[_-]?key|apikey|auth|credential|private[_-]?key|access[_-]?key|session|cookie|bearer|\bpat\b|_pat$)`)
	urlRe     = regexp.MustCompile(`(?i)\b(?:https?|wss?|postgres(?:ql)?|mysql|mongodb(?:\+srv)?|redis|amqp)://[^\s"'<>()\[\]{}` + "`" + `]+`)
	envRefRe  = regexp.MustCompile(`^\$\{?[A-Za-z_][A-Za-z0-9_]*\}?$|^\$\{(env|input):[^}]+\}$|^<[^>]+>$|^your[-_ ]|^YOUR_|^xxx+$|^\.\.\.$`)
	flagValRe = regexp.MustCompile(`^(--?[A-Za-z0-9][A-Za-z0-9_.-]*)=(.+)$`)
)

func nonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func firstLine(s string, n int) string {
	return capRunes(strings.TrimSpace(strings.SplitN(s, "\n", 2)[0]), n)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// oneLine is s's first line, clipped to n runes.
func oneLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if utf8.RuneCountInString(s) > n {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

// gwError is the gateway's answer to a refused change, as it says it.
type gwError struct{ s string }

func (e *gwError) Error() string { return e.s }

// gatewayError is what the gateway said when it refused.
type gatewayError struct{ s string }

func (e *gatewayError) Error() string { return e.s }
