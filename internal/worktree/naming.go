package worktree

import (
	"strings"
	"unicode"
)

// Branch names from the task (as Orca names a workspace from its prompt):
// a new worktree's branch is paddock/<slug>-<short id>, the slug made of
// the ASCII words of the conversation's title or first message. A title
// with no ASCII word (Chinese, emoji) gives paddock/<short id>. The
// worktree's folder keeps the session id; branches made before keep their
// names.

// slugMax bounds a branch slug (Orca: 48 for the whole workspace name).
const slugMax = 40

// shortID is how much of a session id a branch name carries.
const shortID = 6

// BranchSlug is s as a branch name part: lower-case ASCII letters and
// digits, words joined by '-', at most slugMax long and cut at a word;
// "" when s has no ASCII letter or digit.
func BranchSlug(s string) string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == '\'' || r == '’':
			// "don't" is one word
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			cur.WriteRune(unicode.ToLower(r))
		default:
			flush()
		}
	}
	flush()
	var b strings.Builder
	for _, w := range words {
		if len(w) > slugMax {
			w = w[:slugMax]
		}
		if b.Len() > 0 && b.Len()+1+len(w) > slugMax {
			break
		}
		if b.Len() > 0 {
			b.WriteByte('-')
		}
		b.WriteString(w)
	}
	return b.String()
}

// BranchFor is the branch of a new worktree for session id with the task
// or name hint: paddock/<slug>-<short id>, or paddock/<short id> when the
// hint gives no slug.
func BranchFor(hint, id string) string {
	short := id
	if len(short) > shortID {
		short = short[:shortID]
	}
	if s := BranchSlug(hint); s != "" {
		return "paddock/" + s + "-" + short
	}
	return "paddock/" + short
}

// freeBranch is BranchFor(hint, id) unless the repository has that branch
// already (another session whose id starts the same): then the same with
// the whole id, and then paddock/<id>.
func freeBranch(top, hint, id string) string {
	cands := []string{BranchFor(hint, id)}
	if s := BranchSlug(hint); s != "" {
		cands = append(cands, "paddock/"+s+"-"+id)
	}
	cands = append(cands, "paddock/"+id)
	for _, b := range cands {
		if !BranchExists(top, b) {
			return b
		}
	}
	return cands[len(cands)-1] // git says why it cannot
}
