package nui

// The Chinese of Settings › Diagnostics (pages/settings/diagnose.go): the
// log on disk, its level, and the diagnostics copied into a report; and
// the conversation's "⋯" item that opens them: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Diagnostics": "诊断",
		"Keep a log":  "记录日志",
		"The log records operations and errors only: no conversations, file contents or keys.": "日志只记操作和错误，不含对话内容、文件内容和密钥。",
		"Level":    "级别",
		"Normal":   "普通",
		"Detailed": "详细",
		"Detailed also records each request's route and each agent's start and stop, and returns to Normal after 24 hours.": "详细还记每次请求的路由、每个 Agent 的启动和退出，24 小时后自动回到普通。",
		"On disk":                          "占用",
		"{0} · kept 7 days, at most 20 MB": "{0} · 保留 7 天，最多 20 MB",
		"Open the log folder":              "打开日志文件夹",
		"Diagnostic information":           "诊断信息",
		"Paste it into a problem report. You see all of it before it is copied.": "报告问题时附上。复制前会先给你看全部内容。",
		"Copy diagnostics…":                "复制诊断信息…",
		"Diagnostics of this conversation": "这段对话的诊断信息",
		"Gathering…":                       "正在收集…",
		"{0} characters. No conversation, file contents or keys are in it; emails are shortened.": "共 {0} 个字符。不含对话内容、文件内容和密钥，邮箱只留首字母和域名。",
		"The Hub is another machine: copy its diagnostics there too.":                             "Hub 在另一台机器上：也请在 Hub 上复制它的诊断信息。",
		"Get the Hub's diagnostics":                          "获取 Hub 的诊断信息",
		"It is long: exporting it to a file may be easier.":  "内容较长，导出成文件可能更方便。",
		"The Hub's diagnostics: {0}":                         "Hub 的诊断信息：{0}",
		"Copy this conversation's diagnostics…":              "复制这段对话的诊断信息…",
		"For a problem report: kinds and times, no contents": "报告问题用：只有类型和时间，不含内容",
	} {
		zhNative[en] = zh
	}
}
