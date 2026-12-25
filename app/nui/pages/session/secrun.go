package session

import (
	"encoding/json"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Secretary Bot works through Paddock's own tools (overview,
// list_approvals, suggest…): in its conversation a run of such calls is
// one quiet line in plain words, which opens to the calls themselves. A
// failed call stays a card of its own; other tools are not touched.

// paddockTool is the name of a call of the `paddock` tool server, in the
// forms the drivers give it: "mcp__paddock__x", "paddock: x", "paddock · x".
func paddockTool(title string) (string, bool) {
	t := strings.TrimSpace(title)
	if r, ok := strings.CutPrefix(t, "mcp__paddock__"); ok {
		return firstWord(r), true
	}
	for _, p := range []string{"paddock · ", "paddock: ", "paddock:"} {
		if r, ok := strings.CutPrefix(t, p); ok {
			return firstWord(r), true
		}
	}
	return "", false
}

func firstWord(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " \t("); i > 0 {
		return s[:i]
	}
	return s
}

// quietTool tells whether a secretary's item is a call that folds into a run.
func quietTool(it *client.Item) bool {
	if it.Kind != "tool" || it.Tool == nil || it.Tool.Status == "failed" {
		return false
	}
	_, ok := paddockTool(it.Tool.Title)
	return ok
}

// secLooks are the calls that read: "Checked the overview, approvals…".
var secLooks = map[string]string{
	"overview":        "the overview",
	"attention":       "what needs you",
	"quotas":          "quotas",
	"list_approvals":  "approvals", // the tools before 0.0.24, in older conversations
	"read_messages":   "messages",
	"session_summary": "a conversation",
}

// toolTarget is who a call is about, from its own arguments.
func toolTarget(tc *client.ToolCall) string {
	var m map[string]any
	if json.Unmarshal([]byte(tc.Input), &m) != nil {
		return ""
	}
	for _, k := range []string{"to", "agent", "name", "session", "session_id"} {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func joinWords(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	s := parts[0]
	for i := 1; i < len(parts)-1; i++ {
		s += nui.T(", ") + parts[i]
	}
	return nui.T("{0} and {1}", s, parts[len(parts)-1])
}

func addOnce(l []string, s string) []string {
	for _, x := range l {
		if x == s {
			return l
		}
	}
	return append(l, s)
}

// runWords is the plain line for a run of the secretary's calls.
func runWords(run []*client.Item) string {
	var looks, sends []string
	var segs []string
	for _, it := range run {
		name, _ := paddockTool(it.Tool.Title)
		who := toolTarget(it.Tool)
		if w, ok := secLooks[name]; ok {
			looks = addOnce(looks, nui.T(w))
			continue
		}
		var seg string
		switch name {
		case "send_message":
			if who != "" {
				sends = addOnce(sends, who)
				continue
			}
			seg = nui.T("Sent a message")
		case "suggest", "suggest_action":
			seg = nui.T("Left a suggestion")
		case "answer_approval":
			seg = nui.T("Answered an approval")
		case "stop_session":
			seg = nui.T("Stopped an agent")
		case "resume_session":
			seg = nui.T("Resumed an agent")
		case "propose_rule":
			seg = nui.T("Proposed a rule")
		case "propose_work":
			seg = nui.T("Proposed work for you to confirm")
		case "propose_plan":
			seg = nui.T("Proposed a change to the plan")
		default:
			seg = name
		}
		segs = addOnce(segs, seg)
	}
	var out []string
	if len(looks) > 0 {
		out = append(out, nui.T("Checked {0}", joinWords(looks)))
	}
	out = append(out, segs...)
	if len(sends) > 0 {
		out = append(out, nui.T("Sent a message to {0}", joinWords(sends)))
	}
	return strings.Join(out, " · ")
}

// secRun is the quiet line for a run of the secretary's calls, and the
// calls under it once it is clicked open.
func (cv *convo) secRun(key string) {
	run := cv.runOf(key)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		cv.quietToggle(key, "wrench", func() string { return runWords(run.Get()) }, nil)
		ui.Show(cv.opened(key), func() {
			ui.For(run, func(it *client.Item) string { return it.ID }, func(it *client.Item) {
				call := cv.item(it.ID)
				card().Children(func() { cv.toolItem(call, rowHeight(cv.p, 36), false) })
			})
		})
	})
}
