package nui

// The Overview's widget grid (widgetgrid.go, pages/home).
func init() {
	for en, zh := range map[string]string{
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
		"The General Bot is off. Turn it on in Settings to have it watch every team.": "综合 Bot 没有开启。在设置里开启后，它会盯着所有团队。",
		"Tell it what you want done, such as \"finish the login page by Friday\".":    "告诉它你要做成什么，比如“周五前把登录页做完”。",
	} {
		zhNative[en] = zh
	}
}
