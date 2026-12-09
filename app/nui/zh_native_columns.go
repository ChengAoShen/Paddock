package nui

// The Chinese of the conversation columns (Open beside, Close this column)
// and of what moved there from the session page's agent tree (the plan's
// line over the composer, the line pointing to an approval): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Open beside":                      "在旁边打开",
		"In a column of its own · ⌘-click": "在单独一栏打开 · ⌘-点击",
		"Close this column":                "关闭这一列",
		"Conversation columns":             "对话列",
		"The conversation goes on · ⌘W":    "对话照常进行 · ⌘W",
		"Plan {0}/{1}":                     "计划 {0}/{1}",
		"Waiting for your approval: {0}":   "等你批准：{0}",
		"{0} more":                         "另有 {0} 个",
		"Show it":                          "查看",
		"Go to its card":                   "转到它的卡片",
		"Split the selection into lines of work · ⌘⇧S": "把选中的内容拆成几条工作线 · ⌘⇧S",
	} {
		zhNative[en] = zh
	}
}
