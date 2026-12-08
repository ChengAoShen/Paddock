package nui

// The Chinese of strings only the native lists' views have (the
// conversations, deliverables, onboarding and Me pages, the sidebar's
// footer, the palette): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Paddock {0} available": "Paddock {0} 可更新",
		"Update":                "更新",
		"Open Shell":            "打开终端",
		"Open in the app":       "在应用中打开",
		"Prototypes and PDFs show in the Paddock app on a computer.": "原型和 PDF 在电脑上的 Paddock 应用中显示。",
		"No Hub": "没有 Hub",
		"It is a team's lead: the team's members are deleted with it.": "它是团队的主控:团队成员会一并删除。",
		"{0} running now will be stopped first.":                       "其中 {0} 个正在运行,会先停止。",
	} {
		zhNative[en] = zh
	}
}
