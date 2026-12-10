package client

import (
	"regexp"
	"strings"
)

// The words Paddock itself writes into a team's messages (internal/team
// bus.go: a report's head, its review mark, its branch; a file shared
// with no note), in the app's language, known by the message's kind.
// What the agents wrote stays as they wrote it.

var (
	reportHeadRe = regexp.MustCompile(`^Report \((\w+)\): `)
	branchLineRe = regexp.MustCompile(`(?m)^\(branch (\S+), worktree (.+)\)$`)
)

var reportStatusZh = map[string]string{"done": "完成", "failed": "失败", "working": "进行中", "blocked": "受阻"}

var busMarkZh = map[string]string{
	"(reported over the advisor's objection)":  "（顾问反对，仍按完成汇报）",
	"(reported over the reviewer's objection)": "（审查者反对，仍按完成汇报）",
}

// busText is a team message's text as the app shows it.
// reportOf is a report's status (done, failed, blocked…), "" for any
// other message.
func reportOf(kind, text string) string {
	if kind != "report" {
		return ""
	}
	if m := reportHeadRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

func busText(kind, text string) string {
	if Lang() != "zh" {
		return text
	}
	switch kind {
	case "report":
		if m := reportHeadRe.FindStringSubmatch(text); m != nil {
			st := reportStatusZh[m[1]]
			if st == "" {
				st = m[1]
			}
			text = "汇报（" + st + "）：" + text[len(m[0]):]
		}
		for en, zh := range busMarkZh {
			text = strings.ReplaceAll(text, en, zh)
		}
		text = branchLineRe.ReplaceAllString(text, "（分支 $1，工作区 $2）")
	case "share":
		if name, ok := strings.CutPrefix(text, "Shared "); ok && !strings.ContainsAny(name, " \n") {
			text = "分享了 " + name
		}
	}
	return text
}
