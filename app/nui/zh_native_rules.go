package nui

// Chinese translations: the Rules page's one-sentence editor and row list
// (整修 2.6).
func init() {
	for en, zh := range map[string]string{
		// the sentence
		"When {0}, have {1} {2}": "当 {0} 时，让 {1} {2}",
		"start a task":           "开始任务",
		"work towards the goal":  "朝目标做",
		"take over the result":   "接手结果",
		"review the changes":     "审查改动",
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
		"A Chrome your agents use; sign in once and they reuse it":                                       "Agent 用的 Chrome，登录一次就能一直用",
		"Lets agents work in your everyday Chrome with your sign-ins, only in tabs of the Paddock group": "让 Agent 在你平时用的 Chrome 里干活，沿用你的登录，只碰 Paddock 标签组里的标签页",
		"Paired · not in use":        "已配对 · 未启用",
		"Not paired":                 "未配对",
		"Built in":                   "内置",
		"No program here takes them": "这里没有能用它们的程序",
		"What lets your agents work as a team. Nothing to install: Paddock gives them to each conversation it starts.": "让 Agent 像团队一样协作。不用安装，Paddock 会给它开的每个对话带上。",
		"Delegate": "派活",
		"An agent hands part of its work to another agent and gets the result back.":               "Agent 把一部分工作交给另一个 Agent，做完把结果带回来。",
		"Agents ask and answer one another without going through you.":                             "Agent 之间直接问答，不用你来转达。",
		"An agent tells you what it did and what it needs, so you need not read the conversation.": "Agent 告诉你做了什么、需要什么，你不用翻对话。",
		"Programs here that get them:": "这里能用它们的程序：",
		"Choose the programs each server goes to. A change reaches open conversations with their next message.": "选择每个服务器给哪些程序用。改动会在已打开的对话发下一条消息时生效。",
		"Switched off": "已关闭",
		"Installed, and switched off for every program": "已安装，对所有程序都关闭",
		"Needs a key":                 "需要密钥",
		"No value on the Hub for {0}": "Hub 上没有 {0} 的值",
		"Not synced yet":              "还没同步",
		"In no program":               "没有程序在用",
		"Signs in on first use":       "首次使用时登录",
		"Configured":                  "已配置",
		"In the programs' settings. Paddock has not checked that it starts.": "已写进各程序的设置，Paddock 没有检查过它能否启动。",
		"Ready": "已就绪",
		"In the skills folder of each program below": "已放进下面各程序的技能文件夹",
		"switched off for {0}":                       "对 {0} 关闭",
		"Came from":                                  "来自",
		"Imported or written by hand":                "导入或手动添加",
		"{0} in {1}":                                 "{1} 里的 {0}",
	} {
		zhNative[en] = zh
	}
}
