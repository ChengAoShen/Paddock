package session

import (
	"os"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Agents work in long runs of small steps: a command, a read, a search,
// another command. Shown one card each they push the conversation away,
// so a run of minRun or more finished steps is one quiet line in plain
// words ("Ran 5 commands · Read 3 files") that opens to the cards. What
// needs a look stays a card of its own: an edit, a failure, a result with
// images, an approval, a step still running, and an item something is
// anchored to (a split, a fork). A finished thought between the steps
// joins the run rather than cutting it in two; it does not count toward
// minRun.

const minRun = 3

// runMember tells whether items[i] may be part of a run: a step that may
// fold, or a thought that is over (something came after it, or the turn
// ended).
func runMember(items []client.Item, i int, anchored map[string]bool, busy bool) bool {
	it := &items[i]
	if it.Kind == "thought" {
		return !anchored[it.ID] && (!busy || i < len(items)-1)
	}
	return foldableStep(it, anchored)
}

// stepRunAt is where a run starting at items[i] ends (exclusive) and
// whether it folds: minRun steps or more, its thoughts not counted.
func stepRunAt(items []client.Item, i int, anchored map[string]bool, busy bool) (int, bool) {
	j, n := i, 0
	for ; j < len(items) && runMember(items, j, anchored, busy); j++ {
		if items[j].Kind != "thought" {
			n++
		}
	}
	return j, n >= minRun
}

// foldableStep tells whether an item may fold into a run. A teammate
// started by a delegate call folds as a step: the call is done, whatever
// the teammate does next is in its own conversation.
func foldableStep(it *client.Item, anchored map[string]bool) bool {
	if teammate(it) {
		return !anchored[it.ID]
	}
	if it.Kind != "tool" || it.Tool == nil || anchored[it.ID] || it.Approval != "" {
		return false
	}
	tc := it.Tool
	// a failed step folds too (a grep that matched nothing exits 1): a
	// run cut at each one read as two runs with a stray card between;
	// the run's line says how many failed (stepWords)
	if (tc.Status != "completed" && tc.Status != "failed") || len(tc.Images) > 0 || edits(tc) {
		return false
	}
	return true
}

// anchoredItems are the items something hangs from: what split off after
// them, a suggestion there, a branch forked there.
func anchoredItems(ss *client.SplitState, w *client.Workspace) map[string]bool {
	m := map[string]bool{}
	if ss != nil {
		for _, o := range ss.Outs {
			m[o.Anchor] = true
		}
		if ss.Hint != nil {
			m[ss.Hint.Anchor] = true
		}
	}
	if w != nil {
		for _, a := range w.Agents {
			if a.OriginItem != "" {
				m[a.OriginItem] = true
			}
		}
	}
	return m
}

// teammate tells whether an item is a teammate a delegate call started
// (a session of its own), or the call itself.
func teammate(it *client.Item) bool {
	if it.Kind == "subagent" && it.Sub != nil && it.Sub.SessionID != "" {
		return true
	}
	return it.Kind == "tool" && it.Tool != nil && client.IsDelegate(it.Tool.Title)
}

// stepWords is the plain line for a run of steps.
func stepWords(run []*client.Item) string {
	n := map[string]int{}
	for _, it := range run {
		if teammate(it) {
			n["team"]++
			continue
		}
		if it.Tool == nil {
			continue // a thought
		}
		switch it.Tool.Kind {
		case "execute", "read", "search", "fetch":
			n[it.Tool.Kind]++
		default:
			n["other"]++
		}
	}
	var out []string
	add := func(kind, one, many string) {
		switch n[kind] {
		case 0:
		case 1:
			out = append(out, nui.T(one))
		default:
			out = append(out, nui.T(many, n[kind]))
		}
	}
	add("team", "Started a teammate", "Started {0} teammates")
	add("execute", "Ran a command", "Ran {0} commands")
	add("read", "Read a file", "Read {0} files")
	add("search", "Searched once", "Searched {0} times")
	add("fetch", "Opened a page", "Opened {0} pages")
	add("other", "One more step", "{0} more steps")
	if f := failedSteps(run); f > 0 {
		n["failed"] = f
		add("failed", "One failed", "{0} failed")
	}
	return strings.Join(out, " · ")
}

// failedSteps counts the steps of a run that failed.
func failedSteps(run []*client.Item) int {
	n := 0
	for _, it := range run {
		if it.Tool != nil && it.Tool.Status == "failed" {
			n++
		}
	}
	return n
}

// stepRun is the quiet line of a run; open, the steps follow it as rows of
// their own.
func stepRun(c *ui.Context, st *state, key string, run []*client.Item) {
	if failedSteps(run) > 0 {
		quietToggle(c, st, key, "terminal", stepWords(run), st.open[key], nui.Tok(c).RedFG) // advisor.go
		return
	}
	quietToggle(c, st, key, "terminal", stepWords(run), st.open[key]) // advisor.go
}

// cdRe is a leading "cd <dir> &&" (or ";"): where a command runs, which
// the card's place already says.
var cdRe = regexp.MustCompile(`^\s*cd\s+("[^"]*"|'[^']*'|\S+)\s*(&&|;)\s*`)

// toolTitle is a call's title as the card shows it: a command without its
// leading cd's, on one line, with the session's folder and the home folder
// left out of its paths. The card's tooltip keeps the whole title.
func toolTitle(dir string, tc *client.ToolCall) string {
	t := strings.TrimSpace(tc.Title)
	if tc.Kind != "execute" {
		return t
	}
	quoted := len(t) > 1 && t[0] == '`' && t[len(t)-1] == '`'
	if quoted {
		t = t[1 : len(t)-1]
	}
	if i := strings.IndexByte(t, '\n'); i >= 0 {
		t = strings.TrimSpace(t[:i]) + " …"
	}
	for {
		loc := cdRe.FindStringIndex(t)
		if loc == nil || loc[1] >= len(t) {
			break
		}
		t = t[loc[1]:]
	}
	if d := strings.TrimRight(dir, "/"); d != "" {
		t = strings.ReplaceAll(t, d+"/", "")
		t = strings.ReplaceAll(t, d, ".")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		t = strings.ReplaceAll(t, home, "~")
	}
	if quoted {
		t = "`" + t + "`"
	}
	return t
}
