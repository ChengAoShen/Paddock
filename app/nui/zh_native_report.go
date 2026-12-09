package nui

// The Chinese of Report a problem (pages/settings/report.go, ⌘K): added
// to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Feedback": "反馈",
		"Report a problem on GitHub. You see everything in it first.": "在 GitHub 上报告问题；提交前你能看到全部内容。",
		"Report a problem…": "报告问题…",
		"Report a problem":  "报告问题",
		"Paddock sends nothing itself: GitHub opens in your browser with this filled in, for you to read and submit.": "Paddock 自己不会发送任何内容：浏览器会打开 GitHub，已填好下面这些，由你查看后提交。",
		"Attach the recent log": "附上最近的日志",
		"Email":                 "发邮件",
		"Copy diagnostics":      "复制诊断信息",
		"Open on GitHub":        "在 GitHub 上提交",
		"Problem: ":             "问题：",
		"Paddock problem":       "Paddock 问题",
	} {
		zhNative[en] = zh
	}
}
