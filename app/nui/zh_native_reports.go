package nui

// Chinese translations: the report page (汇报, pages/reports) and its
// Overview widget, and the Secretary Bot's cards on it.
func init() {
	for en, zh := range map[string]string{
		"Reports":                    "汇报",
		"To handle":                  "待处理",
		"{0} to read · {1} need you": "{0} 份待看 · {1} 件需要你",
		"What your agents did, newest first. Accept the work or send it back without opening a conversation.": "Agent 做了什么，最新的在前。不用打开对话，就能验收或退回。",
		"No reports yet": "还没有汇报",
		"When an agent finishes, fails or gets stuck, its report shows here.": "Agent 做完、失败或卡住时，它的汇报会出现在这里。",
		"to read":               "份待看",
		"Stuck":                 "卡住",
		"to {0}":                "给 {0}",
		"Accepted {0}":          "{0}验收",
		"You answered {0}: {1}": "你{0}回复：{1}",
		"An earlier report: {0} reported again since": "较早的汇报：{0} 之后又汇报过",
		"Send back…":                         "退回…",
		"Reply…":                             "回复…",
		"What should change?":                "要改什么？",
		"Your answer, or what to do instead": "你的回答，或者改做什么",
		"Handled":                            "已处理",
		"For you to confirm":                 "待你确认",
		"Nothing":                            "无",
		"Last handled {0}: {1} ({2})":        "上次处理（{0}）：{1}（{2}）",
		"Proposed retry":                     "秘书提议重试",
		"Proposed review":                    "秘书提议审查",
		"Proposed rule":                      "提议的「总是允许」",
		"Proposed steps":                     "秘书提议的几步",
		"Retry {0}":                          "重试 {0}",
		"Review {0}'s changes, by {1}":       "审查 {0} 的改动，由 {1} 审查",
		"Message {0}":                        "给 {0} 发消息",
		"Resume {0}":                         "恢复 {0}",
		"Allow {0}":                          "允许 {0}",
		"Reject {0}":                         "拒绝 {0}",
		"Always reject":                      "总是拒绝",
		"Secretary Bot: {0} · {1}":           "秘书 Bot：{0} · {1}",
		"Snoozed until {0}: {1}":             "暂缓到 {0}：{1}",
		"Bring back":                         "恢复显示",
	} {
		zhNative[en] = zh
	}
}
