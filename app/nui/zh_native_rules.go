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
		"A deploy check fails":                "部署检查没通过",
		"An agent finishes":                   "某个 Agent 做完",
		"Quota is about to expire":            "额度快过期",
		"Quota is about to expire unused":     "额度快过期且没用完",
		"{0} quota is about to expire unused": "{0} 的额度快过期且没用完",
		// the trigger's fields
		"minute hour day month weekday":              "分 时 日 月 星期",
		"Schedule event":                             "计划事件",
		"A deleted event":                            "已删除的事件",
		"Its schedule event was deleted":             "它的计划事件已删除",
		"minutes before, start":                      "分钟前开始",
		"Give the deadline as a date and time: {0}.": "请按日期和时间填写截止时间：{0}。",
		"Keep at it until it is merged":              "一直盯到合并为止",
		"Keep at it until it passes":                 "一直盯到通过为止",
		"When a subscription resets within a few hours with much of its quota unused": "某个订阅几小时内重置、还有大量额度没用时",
		// the list
		"No rules yet":                           "还没有自动规则",
		"Ended":                                  "已结束",
		"{0} (copy)":                             "{0}（副本）",
		"Other runs":                             "其他运行",
		"Pipelines, and rules that were deleted": "流水线，以及已删除的自动规则",
		// the examples
		"Quota that would go unused is about to reset. Take the next unfinished item from the project's plan or TODO and work on it.": "有额度快要重置、用不完了。从项目的计划或 TODO 里取下一件没做完的事来做。",
	} {
		zhNative[en] = zh
	}
}

// Chinese translations: Extensions' official extensions and the browser
// inside them (整修 2.5).
func init() {
	for en, zh := range map[string]string{
		"Official extensions":                         "官方扩展",
		"Connected to Chrome":                         "已连接 Chrome",
		"Install the Chrome extension":                "安装 Chrome 扩展",
		"Pair an extension from the Chrome Web Store": "配对从 Chrome 应用商店装的扩展",
		"Pair the extension":                          "配对扩展",
		"For the extension installed from the Chrome Web Store: click its icon in Chrome's toolbar and enter this code.": "给从 Chrome 应用商店装的扩展用：点 Chrome 工具栏里它的图标，填入这个配对码。",
		"Making a code…":         "正在生成配对码…",
		"Pairing code":           "配对码",
		"Works once, until {0}.": "只能用一次，{0} 前有效。",
		"Make a new code":        "重新生成",
		"Extension folder":       "扩展文件夹",
		"Back to Extensions":     "返回扩展",
		"A Chrome your agents use; sign in once and they reuse it": "Agent 用的 Chrome，登录一次就能一直用",
	} {
		zhNative[en] = zh
	}
}
