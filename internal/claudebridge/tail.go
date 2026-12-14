package claudebridge

import (
	"regexp"
	"strings"

	"paddock/internal/translate"
)

var (
	tailReminder = regexp.MustCompile(`(?s)<system-reminder(?:\s[^>]*)?>.*?</system-reminder>`)
	midTurnHead  = regexp.MustCompile(`The user sent (?:a new message while you were working|the following message):[ \t]*\n`)
	midTurnEnd   = regexp.MustCompile(`\n\n(?:This is how Claude Code surfaces messages the user sends mid-turn|IMPORTANT: After completing your current task, you MUST address the user's message above|Please address this message and continue with your tasks|<total_tokens>|[A-Z][A-Za-z]+(?::\S+)? hook )|</system-reminder>`)
	tailNotice   = regexp.MustCompile(`(?s)(?:\[SYSTEM NOTIFICATION - NOT USER INPUT\][^<]*)?<task-notification>.*?</task-notification>|<agent-message\b[^>]*>.*?</agent-message>`)
)

// appendTailBlock keeps client text and extracts the content Claude Code
// delivers inside reminders. Result notices keep their own attribution.
func appendTailBlock(out []translate.Block, role string, blk translate.Block) []translate.Block {
	if role == "user" && blk.Type == "image" {
		return append(out, blk)
	}
	if blk.Type != "text" {
		return out
	}
	for _, notice := range tailNotice.FindAllString(blk.Text, -1) {
		if strings.HasPrefix(notice, "<agent-message") {
			notice = "A report from another agent:\n" + notice
		}
		out = append(out, translate.Block{Type: "text", Text: "<system-reminder>\n" + notice + "\n</system-reminder>"})
	}
	text := tailNotice.ReplaceAllString(blk.Text, "")
	heads := midTurnHead.FindAllStringIndex(text, -1)
	for i, head := range heads {
		words := text[head[1]:]
		if i+1 < len(heads) {
			words = text[head[1]:heads[i+1][0]]
		}
		if end := midTurnEnd.FindStringIndex(words); end != nil {
			words = words[:end[0]]
		}
		if words = strings.TrimSpace(words); words != "" {
			out = append(out, translate.Block{Type: "text", Text: words})
		}
	}
	if role == "user" && len(heads) == 0 {
		words := tailReminder.ReplaceAllStringFunc(text, func(reminder string) string {
			_, body, _ := strings.Cut(reminder, ">")
			if dropTailNotice(strings.TrimSuffix(body, "</system-reminder>")) {
				return ""
			}
			return reminder
		})
		if strings.TrimSpace(words) != "" && !dropTailNotice(words) {
			blk.Text = words
			out = append(out, blk)
		}
	}
	return out
}

// dropTailNotice recognizes client environment updates and the idle nudge.
func dropTailNotice(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(text, "# environment update") ||
		strings.HasPrefix(text, "the user hasn't heard from you") ||
		strings.HasPrefix(text, "the user hasn’t heard from you")
}

// retireWaiting releases a superseded run before starting its replacement.
// Mark it dead while holding the same locks used to claim a waiting run.
func (b *Bridge) retireWaiting(t Turn) (why string) {
	_, tail := afterAssistant(t.Req.Messages)
	ids := make(map[string]bool)
	for _, m := range tail {
		for _, blk := range m.Content {
			if isTailResult(m, blk) {
				ids[blk.ToolUseID] = true
			}
		}
	}
	if len(ids) == 0 {
		return ""
	}
	b.mu.Lock()
	var retired []*run
	var kept []*suspended
	for r := range b.runs {
		r.mu.Lock()
		if r.state == stWaiting {
			for id := range ids {
				if r.lastIDs[id] {
					switch {
					case r.dir != t.ConfigDir:
						why = "account changed"
					case !r.offers(t.Req.Tools) || r.web != webSearchTool(t.Req.Tools):
						why = "tools differ"
					default:
						why = "waiting run superseded"
					}
					kept = append(kept, r.endedLocked())
					r.state = stDead
					r.stopTimer()
					retired = append(retired, r)
					break
				}
			}
		}
		r.mu.Unlock()
	}
	b.mu.Unlock()
	for _, s := range kept {
		b.keepEnded(s)
	}
	for _, r := range retired {
		r.kill()
	}
	return why
}

func isTailResult(m translate.Message, blk translate.Block) bool {
	return m.Role == "user" && blk.Type == "tool_result"
}
