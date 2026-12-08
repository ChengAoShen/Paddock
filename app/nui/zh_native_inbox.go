package nui

// The Chinese of the attention inbox and the next-session shortcut: added
// to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Inbox":                               "收件箱",
		"Needs your attention · {0}":          "需要你处理 · {0}",
		"Nothing needs your attention":        "没有需要你处理的对话",
		"Next conversation needing attention": "下一个需要处理的对话",
		"Waiting for your approval":           "等待你审批",
		"Waiting for {0} approvals":           "等待 {0} 项审批",
		"Asked you a question":                "向你提了问题",
		"Stopped with an error":               "因错误停止",
		"Messaged you":                        "给你发了消息",
		"Finished, unread":                    "已完成，未读",
		"Mark as read":                        "标为已读",
		"Snooze until something new happens":  "有新动态再提醒",
		"Show all":                            "显示全部",
		"Show fewer":                          "收起",
	} {
		zhNative[en] = zh
	}
}
