package nui

// Chinese translations: the report page (汇报, pages/reports) and its
// Overview widget, and the Secretary Bot's cards on it.
func init() {
	for en, zh := range map[string]string{
		"Reports":        "汇报",
		"No reports yet": "还没有汇报",
		"What each piece of work came to, by project. A blue dot is one you have not read. Reply and the agent goes on.": "每件事做成了什么，按项目分组。蓝点表示你还没看。回复后，Agent 就接着做。",
		"Report":          "汇报详情",
		"Back to Reports": "返回汇报",
		"Result":          "结果",
		"How it was done": "做法",
		"For you":         "要你做",
		"For you: {0}":    "要你做：{0}",
		"Replied":         "已回复",
		"The agent stopped with this reply; it did not say the task is done": "Agent 停在了这条回复，没有说任务已经完成",
		"No new reports": "没有新汇报",
		"When an agent finishes, fails or gets stuck, its report shows here.": "Agent 做完、没做成或卡住时，它的汇报会出现在这里。",
		"Stuck":                 "卡住",
		"to {0}":                "给 {0}",
		"You answered {0}: {1}": "你{0}回复：{1}",
		"An earlier report: {0} reported again since": "较早的汇报：{0} 之后又汇报过",
		"Reply…":                             "回复…",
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
	} {
		zhNative[en] = zh
	}
}
