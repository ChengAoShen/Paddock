package nui

// The Chinese of the lines about the tools a conversation has: the team's
// tools given to a program started again for them, the browser attached.
func init() {
	for en, zh := range map[string]string{
		"Team tools connected":                               "已为它接上团队工具",
		"Browser tools added":                                "已接上浏览器工具",
		"The browser's tools are added to this conversation": "这个对话已接上浏览器工具",
		"Use the browser":                                    "使用浏览器",
		"Adds the browser's tools to this conversation":      "为这个对话接上浏览器工具",
		"Its tools are added":                                "已接上浏览器工具",
		"This Hub cannot add the browser to a conversation":  "这个 Hub 不能为对话接上浏览器",
	} {
		zhNative[en] = zh
	}
}
