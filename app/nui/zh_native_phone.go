package nui

// Chinese translations: the phone's own pages (SPEC §9).
func init() {
	for en, zh := range map[string]string{
		// What needs the person, and approvals
		"Item {0} of {1}":       "第 {0} 件，共 {1} 件",
		"{0} more to do":        "还有 {0} 件",
		"Next one":              "下一件",
		"Dealt with elsewhere":  "已在别处处理",
		"See all of it":         "看全部内容",
		"Always allow…":         "总是允许…",
		"Nothing needs you now": "现在没有要你处理的",
		// The board
		"{0} wait for you · {1}":     "{0} 件等你 · {1}",
		"Waits for you · {0}":        "等你：{0}",
		"Waits for you":              "等你",
		"Nobody worked in this time": "这段时间里没有 Agent 工作",
		"2 hours ago":                "2 小时前",
		"1 hour ago":                 "1 小时前",
		"Show all projects":          "显示全部项目",
		// A conversation
		"{0} in the team wait for you": "团队里有 {0} 件等你处理",
		"{0} more wait for you":        "还有 {0} 件等你",
		"Send this message":            "这条消息怎么发",
		"Model and permissions":        "模型和权限",
		// Conversations
		"Archived ones too": "含已归档",
		// An agent program
		"Also on":     "也装在",
		"{0} servers": "{0} 个",
		// Me
		"{0} connected":                    "{0} 已连接",
		"{0} not connected":                "{0} 未连接",
		"Leave the sample workspace":       "退出示例工作区",
		"Look around the sample workspace": "看看示例工作区",
	} {
		zhNative[en] = zh
	}
}
