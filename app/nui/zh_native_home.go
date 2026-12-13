package nui

// The Overview's widget grid (widgetgrid.go, pages/home).
func init() {
	for en, zh := range map[string]string{
		"Project memory…":         "项目记忆…",
		"+1 project":              "+1 个项目",
		"+{0} projects":           "+{0} 个项目",
		"Presets":                 "预设",
		"Use the layout \"{0}\"?": "套用“{0}”布局？",
		"It replaces the widgets arranged here. The other device keeps its own.": "会替换这里已经排好的组件。另一种设备的布局不变。",
		"Use this layout":               "套用",
		"Agent organization":            "Agent 组织结构",
		"Project overview":              "项目概况",
		"Quiet":                         "空闲",
		"Bot first":                     "Bot 优先",
		"Team first":                    "团队优先",
		"Quota first":                   "额度优先",
		"{0} of {1} projects running":   "{1} 个项目里 {0} 个在跑",
		"Due {0}":                       "{0} 截止",
		"Delivered: {0}":                "已交付：{0}",
		"Edit overview":                 "编辑总览",
		"Add widget":                    "添加组件",
		"Reset to default":              "恢复默认",
		"Drop here":                     "放到这里",
		"Drag to move":                  "拖动换位置",
		"Open full page":                "打开整页",
		"Full column":                   "占满整列",
		"Move to column {0}":            "移到第 {0} 列",
		"Planned tasks":                 "计划中的任务",
		"Nothing planned yet.":          "还没有计划中的任务。",
		"No accounts with a quota yet.": "还没有带额度的账号。",
		"No devices yet.":               "还没有设备。",
		"All {0} online":                "{0} 台全部在线",
		"{0} online · {1} offline":      "{0} 台在线 · {1} 台离线",
		"The Secretary Bot is off. Turn it on in Settings to have it watch every team.": "秘书 Bot 没有开启。在设置里开启后，它会盯着所有团队。",
		"Tell it what you want done, such as \"finish the login page by Friday\".":    "告诉它你要做成什么，比如“周五前把登录页做完”。",
	} {
		zhNative[en] = zh
	}
}
