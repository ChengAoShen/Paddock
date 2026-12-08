package agentcfg

import "strings"

// Model strength: a simple ranking by name, used to suggest the strongest
// model on offer (an advisor's default). It is not a benchmark: a model's
// family word sets its tier, and within a tier the higher version wins.
//
//	fable 100 · opus 95 · astra 92 · pro/ultra 90 · max 88 · sol 80 ·
//	terra 78 · sonnet 75 · large 70 · gemini/gpt/o-series 60 · (unknown) 50 ·
//	flash/mini/luna/haiku/nano/lite/small/tiny 20
//
// The first tier word found in the name counts, the strong ones first, so
// "gpt-6.2-sol" is sol (80) and "claude-haiku-5-5" haiku (20). Pool refs
// (claude/claude-opus-5-5) and group refs rank by their model's own name.
var strengthTiers = []struct {
	word string
	tier int
}{
	{"fable", 100}, {"opus", 95}, {"astra", 92}, {"ultra", 90}, {"pro", 90}, {"max", 88},
	{"haiku", 20}, {"mini", 20}, {"nano", 20}, {"luna", 20}, {"flash", 20}, {"lite", 20}, {"small", 20}, {"tiny", 20},
	{"sol", 80}, {"terra", 78}, {"sonnet", 75}, {"large", 70},
	{"gemini", 60}, {"gpt", 60},
}

// ModelTier is the tier of a model's name (50 when no word is known).
func ModelTier(model string) int {
	m := strings.ToLower(model)
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	for _, t := range strengthTiers {
		if containsWord(m, t.word) {
			return t.tier
		}
	}
	return 50
}

// containsWord: w is in s as a word of its own (between non-letters), so
// "max" is not found in "maximal" nor "pro" in "prompt".
func containsWord(s, w string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], w)
		if j < 0 {
			return false
		}
		j += i
		before := j == 0 || !isLetter(s[j-1])
		after := j+len(w) == len(s) || !isLetter(s[j+len(w)])
		if before && after {
			return true
		}
		i = j + 1
	}
}

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' }

// modelVersion is the numbers in a model's name, in order (gpt-6.2-sol:
// 6, 2; claude-opus-5-5: 5, 5).
func modelVersion(model string) []int {
	var out []int
	cur := -1
	for _, r := range model {
		if r >= '0' && r <= '9' {
			if cur < 0 {
				cur = 0
			}
			cur = cur*10 + int(r-'0')
			continue
		}
		if cur >= 0 {
			out = append(out, cur)
			cur = -1
		}
	}
	if cur >= 0 {
		out = append(out, cur)
	}
	return out
}

// StrongerModel says whether model a ranks above b.
func StrongerModel(a, b string) bool {
	ta, tb := ModelTier(a), ModelTier(b)
	if ta != tb {
		return ta > tb
	}
	va, vb := modelVersion(a), modelVersion(b)
	for i := 0; i < len(va) && i < len(vb); i++ {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	if len(va) != len(vb) {
		return len(va) > len(vb)
	}
	return a < b // a stable order
}

// StrongestModel is the strongest of models by the ranking ("" for none).
// Placeholders ("default", "") are skipped.
func StrongestModel(models []string) string {
	best := ""
	for _, m := range models {
		if m == "" || strings.HasPrefix(m, "default") {
			continue
		}
		if best == "" || StrongerModel(m, best) {
			best = m
		}
	}
	return best
}
