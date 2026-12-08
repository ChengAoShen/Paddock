package nui

// The Chinese of strings only the native lists' views have (the
// conversations, deliverables, onboarding and Me pages, the sidebar's
// footer, the palette): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Paddock {0} available": "Paddock {0} 可更新",
		"Update":                "更新",
		"Stopped. Resume or send a message to go on.": "已停止，恢复或发消息即可继续。",
		"Start its agent again where it left off":     "重新启动 Agent，接着之前的对话",
		"Send a message to resume this conversation":  "发一条消息即可恢复这个对话",
		"Open Shell":      "打开终端",
		"Open in the app": "在应用中打开",
		"Open prototypes and PDFs in the desktop app":                                 "原型和 PDF 请在桌面端查看",
		"Not shown on the phone":                                                      "手机上不显示",
		"Open prototypes and PDFs in Paddock on the Hub's machine, or save the file.": "原型和 PDF 请在 Hub 所在机器上的 Paddock 里查看，也可以先保存文件。",
		"No Hub": "没有 Hub",
		"A lead hands out work to workers of any vendor": "主控把工作分给任意厂商的 Agent",
		"Planned":                  "已计划",
		"Planned: not started yet": "已计划:尚未启动",
		"Not started yet. The lead starts it when needed.":  "尚未启动，主控需要时会启动它",
		"It is a team's lead: its members are deleted too.": "它是团队主控，成员会一并删除。",
		"{0} running now will be stopped first.":            "其中 {0} 个正在运行，会先停止。",
	} {
		zhNative[en] = zh
	}
}
