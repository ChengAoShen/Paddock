package modelinfo

import "strings"

// Model strength: a simple ranking by name, used to suggest the strongest
// model on offer (an advisor's default). It is not a benchmark: a model's
// family word sets its tier, and within a tier the higher version wins.
//
//	fable/mythos 100 · opus 95 · astra 92 · pro/ultra/carbon 90 · max 88 ·
//	neon 82 · sol 80 · terra 78 · sonnet 75 · large 70 · gemini/gpt/o-series 60 ·
//	(unknown) 50 · flash/mini/luna/haiku/nano/lite/small/tiny 20
//
// The first tier word found in the name counts, the strong ones first, so
// "gpt-6.2-sol" is sol (80) and "claude-haiku-5-5" haiku (20). Pool refs
// (claude/claude-opus-5-5) and group refs rank by their model's own name.
var strengthTiers = []struct {
	word string
	tier int
}{
	{"fable", 100}, {"mythos", 100}, {"opus", 95}, {"astra", 92}, {"ultra", 90}, {"carbon", 90}, {"pro", 90}, {"max", 88},
	{"haiku", 20}, {"mini", 20}, {"nano", 20}, {"luna", 20}, {"flash", 20}, {"lite", 20}, {"small", 20}, {"tiny", 20},
	{"neon", 82}, {"sol", 80}, {"terra", 78}, {"sonnet", 75}, {"large", 70},
	{"gemini", 60}, {"gpt", 60},
}

// scarceWords are ultra-scarce flagship models with tight independent weekly
// caps (e.g. Claude Fable, OpenAI Astra, Mythos). They are isolated from
// automatic/balanced first choice by default unless explicitly requested via
// group/best, direct model selection, or a group's allow_scarce opt-in.
var scarceWords = []string{"fable", "mythos", "astra"}

// IsScarce reports whether model belongs to an ultra-scarce top-tier family
// that should not be silently picked by automatic routing.
func IsScarce(model string) bool {
	m := strings.ToLower(model)
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	for _, w := range scarceWords {
		if containsWord(m, w) {
			return true
		}
	}
	return false
}

// Band groups model strength into coarse bands so equal-band main coding
// models (sol, neon, sonnet, terra) can compete by cost tier and harness
// affinity inside group/balanced rather than rigid micro-rankings.
//
//   - 3: flagship (>= 88)
//   - 2: main coding (70..87)
//   - 1: general (21..69)
//   - 0: light (<= 20)
func Band(model string) int {
	t := Tier(model)
	switch {
	case t >= 88:
		return 3
	case t >= 70:
		return 2
	case t > 20:
		return 1
	default:
		return 0
	}
}

// Tier is the tier of a model's name (50 when no word is known).
func Tier(model string) int {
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

// Stronger says whether model a ranks above b.
func Stronger(a, b string) bool {
	ta, tb := Tier(a), Tier(b)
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

// Strongest is the strongest of models by the ranking ("" for none).
// Placeholders ("default", "") are skipped.
func Strongest(models []string) string {
	best := ""
	for _, m := range models {
		if m == "" || strings.HasPrefix(m, "default") {
			continue
		}
		if best == "" || Stronger(m, best) {
			best = m
		}
	}
	return best
}
