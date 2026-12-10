package nui

// The Chinese of the board's columns by task (需要你, 进行中, 待验收,
// 已结束) and of its timeline by state: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"In progress":                        "进行中",
		"To accept":                          "待验收",
		"Finished":                           "已结束",
		"Nothing waits for you":              "没有等你处理的事",
		"No team at work":                    "没有正在工作的团队",
		"Nothing to accept":                  "没有待验收的任务",
		"{0} finished today":                 "今天结束 {0} 个",
		"{0} in all":                         "共 {0} 个",
		"<1m":                                "<1 分钟",
		"{0}m":                               "{0} 分钟",
		"{0}h {1}m":                          "{0} 小时 {1} 分",
		"Approve {0}":                        "批准 {0}",
		"{0} asks: {1}":                      "{0} 问：{1}",
		"{0} is blocked: {1}":                "{0} 卡住了：{1}",
		"{0} failed: {1}":                    "{0} 失败了：{1}",
		"{0}'s branch has conflicts":         "{0} 的分支有冲突",
		"{0}'s branch waits to be merged":    "{0} 的分支等待合并",
		"{0} needs a sign-in":                "{0} 需要登录",
		"{0} is out of quota":                "{0} 额度用完了",
		"{0} stopped with an error":          "{0} 出错停止了",
		"Reject":                             "拒绝",
		"{0} of {1} working":                 "{1} 个成员中 {0} 个在工作",
		"{0} in the background":              "{0} 个在后台运行",
		"Its turn is over; no report":        "这一轮已结束，没有汇报",
		"Reported done":                      "已汇报完成",
		"{0} deliverables":                   "{0} 个交付物",
		"{0} merged":                         "已合并 {0} 个",
		"Accept":                             "验收",
		"Send back to its lead":              "退回",
		"What should the lead change?":       "要主控改什么？",
		"Send back to the lead":              "退回给主控",
		"Accepted":                           "已验收",
		"Undo accept":                        "撤销验收",
		"2 hours":                            "2 小时",
		"Today":                              "今天",
		"This week":                          "本周",
		"Last 2 hours":                       "最近 2 小时",
		"Worked {0}":                         "工作 {0}",
		"waited for you {0}":                 "等你 {0}",
		"{0} with no activity in this range": "{0}在此时段没有活动",
		"Fold the agents with no activity":   "收起没有活动的 Agent",
		"Delegated":                          "分派任务",
		"Blocked or failed":                  "卡住或失败",
		"Merged":                             "已合并",
		"Waiting for you":                    "等你处理",
	} {
		if _, ok := zhNative[en]; !ok {
			zhNative[en] = zh
		}
	}
}
