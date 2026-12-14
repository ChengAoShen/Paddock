package nui

// Chinese translations: the Plan page (计划, SPEC §5): its calendar,
// rule rows, drawer and templates.
func init() {
	for en, zh := range map[string]string{
		// the head and tabs
		"New plan…":                 "新建计划…",
		"New plan":                  "新建计划",
		"Today and the next 7 days": "今天 + 接下来 7 天",
		"Calendar":                  "日历",
		"What starts it":            "怎么触发",
		"What happens at a time · the rules' next runs are here too":                  "按时间发生的事 · 规则的下一次运行也在这里",
		"What starts when something happens · each run leaves a mark on the calendar": "按事件触发的事 · 每次运行都在日历上留一个点",
		// the calendar
		"Due: {0}":                       "截止：{0}",
		"Overdue since {0}":              "已过期，自 {0}",
		"Overdue":                        "已过期",
		"when quota is there":            "有额度时开始",
		"Start: {0}":                     "开始：{0}",
		"{0} and {1} more":               "{0} 等 {1} 个",
		"{0} waiting to start":           "{0} 个任务等着开工",
		"{0}: {1} quota resets":          "{0} {1}额度重置",
		"5-hour":                         "5 小时",
		"daily":                          "每日",
		"weekly":                         "周",
		"monthly":                        "月",
		"Today · {0}":                    "今天 · {0}",
		"Tomorrow · {0}":                 "明天 · {0}",
		"{0}: nothing planned":           "{0} 没有安排",
		"{0} – {1}: nothing planned":     "{0} – {1} 没有安排",
		"{0} more deadline(s) after {1}": "{1} 之后还有 {0} 个截止",
		"Nothing planned":                "没有安排",
		// the drawer
		"What should it do? Say it in a sentence":                                "想让它做什么？说一句话",
		"For example: finish the sign-in page by Friday, with the tests passing": "比如：周五前把登录页做完，测试要过",
		"When something happens":                                                 "当某件事发生",
		"Repeats":                                                                "重复",
		"One deadline":                                                           "一个截止时间",
		"Delete it?":                                                             "确定删除？",
		"Yes, delete":                                                            "确定删除",
		"Open quotas":                                                            "打开额度",
		"Friday 18:00":                                                           "周五 18:00",
		// the rule rows
		"When it happens":                     "事件发生时",
		"Last {0} · Next {1} · Ran once":      "上次 {0} · 下次 {1} · 运行过 1 次",
		"Last {0} · Next {1} · Ran {2} times": "上次 {0} · 下次 {1} · 运行过 {2} 次",
		// the templates and the empty page
		"Sum up how every team is doing: what got done, what is stuck, what needs me.": "汇总所有团队的进度：做完了什么、卡在哪里、哪些需要我。",
		"Morning summary":                                   "每天早上汇总",
		"Every morning, a summary":                          "每天早上汇总",
		"Every day at 9:00, sum up how every team is doing": "每天 9:00 汇总所有团队的进度",
		"Go on when quota resets":                           "额度重置时继续",
		"When quota resets, start the queued work":          "额度重置时开始排队中的任务",
		"Deliver by Friday":                                 "周五前交付",
		"Due Friday 18:00, started a day ahead":             "周五 18:00 截止，提前一天开始",
		"Nothing planned yet":                               "还没有计划",
		"Templates":                                         "常用模板",
		"Start from a template, or tell the Secretary Bot: “finish the sign-in page by Friday”.": "从模板开始，或者对秘书 Bot 说：“周五前把登录页做完”。",
	} {
		zhNative[en] = zh
	}
}
