package nui

// Chinese translations: the Rules page's one-sentence editor and row list
// (整修 2.6).
func init() {
	for en, zh := range map[string]string{
		// the sentence
		"Whenever":               "当",
		", have":                 "时，让",
		"When {0}, have {1} {2}": "当 {0} 时，让 {1} {2}",
		"start a task":           "开始任务",
		"work towards the goal":  "朝目标做",
		"take over the result":   "接手结果",
		"review the changes":     "审查改动",
		"Kind of trigger":        "触发类型",
		"Trigger":                "触发",
		// the trigger kinds and their triggers
		"At a time":                           "时间",
		"In the code":                         "代码",
		"From an agent":                       "Agent",
		"From outside":                        "外部",
		"Custom (cron)":                       "自定义（cron）",
		"Before a deadline":                   "截止时间前",
		"Before the deadline {0}":             "截止时间 {0} 前",
		"New commits":                         "有新提交",
		"A deploy check fails":                "部署检查失败",
		"An agent finishes":                   "某个 Agent 做完",
		"Quota is about to expire":            "额度快过期",
		"Quota is about to expire unused":     "额度快过期且没用完",
		"{0} quota is about to expire unused": "{0} 的额度快过期且没用完",
		// the trigger's fields
		"minute hour day month weekday":              "分 时 日 月 星期",
		"Schedule event":                             "日程事件",
		"A deleted event":                            "已删除的事件",
		"Its schedule event was deleted":             "它的日程事件已删除",
		"minutes before, start":                      "分钟前开始",
		"Give the deadline as a date and time: {0}.": "请按日期和时间填写截止时间：{0}。",
		"Keep at it until it is merged":              "一直盯到合并为止",
		"Keep at it until it passes":                 "一直盯到通过为止",
		"When a subscription resets within a few hours with much of its quota unused": "某个订阅几小时内重置、还有大量额度没用时",
		// the list
		"No rules yet":                           "还没有规则",
		"Ended":                                  "已结束",
		"Last run failed":                        "上次失败",
		"Last run succeeded":                     "上次成功",
		"Last run succeeded {0}":                 "上次成功：{0}",
		"{0} (copy)":                             "{0}（副本）",
		"Other runs":                             "其他运行",
		"Pipelines, and rules that were deleted": "流水线，以及已删除的规则",
		// the examples
		"Every morning, run the tests and fix what fails":                                                                             "每天早上跑测试并修好失败的",
		"When CI fails, have an agent fix it":                                                                                         "CI 失败时让 Agent 去修",
		"When a PR is opened, have a reviewer look at it":                                                                             "有新 PR 时让审查人看",
		"When an agent finishes, hand its work to a reviewer":                                                                         "某 Agent 做完后交给审查人",
		"When quota is about to expire, start the queued work":                                                                        "额度快过期时开始排队的任务",
		"Run the tests. Fix whatever fails, run them again, and open a PR when they pass.":                                            "跑测试。修好失败的，再跑一遍，全部通过后开一个 PR。",
		"CI failed. Find the cause in the log, fix it, and open a PR.":                                                                "CI 失败了。从日志里找出原因，修好，开一个 PR。",
		"Review the new pull request: read the change, run it, and leave comments on what should change.":                             "审查这个新 PR：读改动、跑一遍，在需要改的地方留评论。",
		"Review the change before it is merged.":                                                                                      "合并前审查这次改动。",
		"Quota that would go unused is about to reset. Take the next unfinished item from the project's plan or TODO and work on it.": "有额度快要重置、用不完了。从项目的计划或 TODO 里取下一件没做完的事来做。",
	} {
		zhNative[en] = zh
	}
}

// Chinese translations: Extensions' official extensions and the browser
// inside them (整修 2.5).
func init() {
	for en, zh := range map[string]string{
		"Official extensions":          "官方扩展",
		"Connected to Chrome":          "已连接 Chrome",
		"Install the Chrome extension": "安装 Chrome 插件",
		"Extension folder":             "插件文件夹",
		"Back to Extensions":           "返回扩展",
		"A Chrome your agents use; sign in once and they reuse it": "Agent 用的 Chrome，登录一次就能一直用",
	} {
		zhNative[en] = zh
	}
}
