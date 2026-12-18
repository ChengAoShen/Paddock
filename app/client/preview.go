package client

import (
	"regexp"
	"strings"
)

// A conversation's preview (the inbox's detail, a notice, a search's
// match) is the last thing the person or the agent said. Paddock's own
// stream is not: its notes ("[Paddock team] You have a new message …",
// briefs, reviews) and the raw envelope of a report. A report that is
// for the person is said short, in the app's language.

var (
	// reportAnyRe is a report's head as written (English) or as busText
	// put it (Chinese): "Report (done): " or "汇报（完成）：".
	reportAnyRe = regexp.MustCompile(`^(?:Report \((\w+)\):\s*|汇报（([^）]+)）：\s*)`)
	// noteMarkRe is Paddock's mark anywhere in a text (a search's match
	// can start in the middle of a note).
	noteMarkRe = regexp.MustCompile(`\[Paddock(?: [a-z][a-z ]*?| workflow [^\]\n]*)?\]\s*`)
	// busEnvelopeRe are the lines a delivery of team messages wraps them
	// in (internal/team bus.go render).
	busEnvelopeRe = regexp.MustCompile(`(?m)^(?:You have (?:a new message|\d+ new messages)\.|--- \w+ from .+? ---|Reply with the paddock send_message tool .*)$`)
	spacesRe      = regexp.MustCompile(`\s+`)
)

var reportStatusLong = map[string][2]string{ // en, zh
	"done": {"done", "已完成"}, "完成": {"done", "已完成"},
	"failed": {"failed", "没做成"}, "没做成": {"failed", "没做成"}, "失败": {"failed", "没做成"},
	"blocked": {"blocked", "卡住"}, "卡住": {"blocked", "卡住"}, "受阻": {"blocked", "卡住"},
	"working": {"in progress", "进行中"}, "进行中": {"in progress", "进行中"},
}

// IsPaddockNote says whether text is a note of Paddock's own, never a
// conversation's preview.
func IsPaddockNote(text string) bool {
	_, ok := ReadPaddockNote(strings.TrimSpace(text))
	return ok
}

// Preview is text as a one-line preview: "" for a note of Paddock's; a
// report as "汇报：已完成 · <its first line>" ("Report: done · …").
func Preview(text string) string {
	t := strings.TrimSpace(text)
	if t == "" || IsPaddockNote(t) {
		return ""
	}
	if m := reportAnyRe.FindStringSubmatch(t); m != nil {
		st := m[1] + m[2]
		word, zh := st, Lang() == "zh"
		if w, ok := reportStatusLong[st]; ok {
			word = w[0]
			if zh {
				word = w[1]
			}
		}
		head := "Report: " + word
		if zh {
			head = "汇报：" + word
		}
		if first := firstLineOf(t[len(m[0]):]); first != "" {
			return head + " · " + first
		}
		return head
	}
	return firstLineOf(t)
}

// SnippetText is a search's match without Paddock's marks and the
// envelope of a team delivery around the words that matched.
func SnippetText(s string) string {
	if !strings.Contains(s, "[Paddock") && !strings.Contains(s, "--- ") {
		return s
	}
	s = noteMarkRe.ReplaceAllString(s, "")
	s = busEnvelopeRe.ReplaceAllString(s, "")
	return strings.TrimSpace(spacesRe.ReplaceAllString(s, " "))
}

// firstLineOf is the first line with words of s.
func firstLineOf(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// IsReportPreview: p is a report as Preview says it ("汇报：已完成 · …"),
// which follows its sender's name without a dot ("主控 汇报：…").
func IsReportPreview(p string) bool {
	return strings.HasPrefix(p, "汇报：") || strings.HasPrefix(p, "Report: ")
}
