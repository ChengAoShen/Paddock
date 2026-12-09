package nui

// The Chinese of the conversation columns (Open beside, Close this column)
// and of what moved there from the session page's agent tree (the plan's
// line over the composer, the approval's line of record): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Open beside":                      "在旁边打开",
		"In a column of its own · ⌘-click": "在单独一栏打开 · ⌘-点击",
		"Close this column":                "关闭这一列",
		"Conversation columns":             "对话列",
		"The conversation goes on · ⌘W":    "对话照常进行 · ⌘W",
		"Plan {0}/{1}":                     "计划 {0}/{1}",
		"Waiting for approval: {0}":        "等待批准：{0}",
		"Show the diff":                    "查看改动",
		"Hide the diff":                    "收起改动",
		"More choices":                     "更多选项",
		"Fewer choices":                    "收起选项",
		"Split the selection into lines of work · ⌘⇧S": "把选中的内容拆成几条工作线 · ⌘⇧S",
	} {
		zhNative[en] = zh
	}
}
