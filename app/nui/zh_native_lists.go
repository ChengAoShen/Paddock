package nui

// The Chinese of strings only the native lists' views have (the
// conversations, deliverables, onboarding and Me pages, the sidebar's
// footer, the palette): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Paddock {0} available": "Paddock {0} 可更新",
		"Update":                "更新",
		"Stopped. Resume it, or send a message, to continue.": "已停止。点“恢复”或发一条消息即可继续。",
		"Start its agent again, with the conversation so far": "重新启动它的 Agent,接着已有的对话",
		"Send a message to resume this conversation":          "发一条消息即可恢复这个对话",
		"Open Shell":      "打开终端",
		"Open in the app": "在应用中打开",
		"Prototypes and PDFs show in the Paddock app on a computer.": "原型和 PDF 在电脑上的 Paddock 应用中显示。",
		"No Hub": "没有 Hub",
		"Starts with the lead alone; it starts the workers below, of any vendor, itself when it hands out work.": "先只启动主控;它分派工作时,会自行启动下面任意厂商的工作 Agent。",
		"Planned":                  "已计划",
		"Planned: not started yet": "已计划:尚未启动",
		"Not started yet: the lead starts it when it hands out work":   "尚未启动:主控分派工作时才会启动它",
		"It is a team's lead: the team's members are deleted with it.": "它是团队的主控:团队成员会一并删除。",
		"{0} running now will be stopped first.":                       "其中 {0} 个正在运行,会先停止。",
	} {
		zhNative[en] = zh
	}
}
