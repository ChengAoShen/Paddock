package client

import (
	"strings"

	"paddock/internal/hubtext"
)

// The words Paddock itself writes into a team's messages (internal/team,
// with internal/hubtext: a report's head, its review mark, its branch; a
// file shared with no note), in the app's language, known by the
// message's kind. What the agents wrote stays as they wrote it.

var reportStatusZh = map[string]string{"done": "完成", "failed": "没做成", "working": "进行中", "blocked": "卡住"}

var busMarkZh = map[string]string{
	"(" + hubtext.OverruledAdvisor + ")":  "（顾问反对，仍按完成汇报）",
	"(" + hubtext.OverruledReviewer + ")": "（审查者反对，仍按完成汇报）",
}

// reportOf is a report's status (done, failed, blocked…), "" for any
// other message.
func reportOf(kind, text string) string {
	if kind != "report" {
		return ""
	}
	st, _, _ := hubtext.ReportStatus(text)
	return st
}

// busText is a team message's text as the app shows it.
func busText(kind, text string) string {
	if Lang() != "zh" {
		return text
	}
	switch kind {
	case "report":
		if status, rest, ok := hubtext.ReportStatus(text); ok {
			st := reportStatusZh[status]
			if st == "" {
				st = status
			}
			text = "汇报（" + st + "）：" + rest
		}
		for en, zh := range busMarkZh {
			text = strings.ReplaceAll(text, en, zh)
		}
		text = hubtext.BranchLineRe.ReplaceAllString(text, "（分支 $1，工作区 $2）")
	case "share":
		if name, ok := strings.CutPrefix(text, "Shared "); ok && !strings.ContainsAny(name, " \n") {
			text = "分享了 " + name
		}
	}
	return text
}
