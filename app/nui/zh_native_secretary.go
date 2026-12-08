package nui

// The Chinese of the Secretary Bot (秘书 Bot): its tab and row, its
// suggestions on approvals, its proposals, its conversation and Settings ›
// Secretary Bot: added to zhNative. 秘书 and Bot keep a space between them.
func init() {
	for en, zh := range map[string]string{
		"Secretary Bot":            "秘书 Bot",
		"Secretary Bot: set it up": "秘书 Bot：去设置",
		"Not set up":               "未设置",
		"Unread":                   "未读",
		"Ask it what is going on":  "问问它现在什么情况",
		"Message Secretary Bot":    "给秘书 Bot 发消息",
		"Open the conversation with Secretary Bot":  "打开与秘书 Bot 的对话",
		"Ask it what is going on or what needs you": "问它进展如何、有什么要你处理",
		"Secretary Bot proposes a rule":             "秘书 Bot 建议加一条规则",
		"Always allow {0}":                          "始终允许 {0}",
		"Always deny {0}":                           "始终拒绝 {0}",
		"Add the rule":                              "添加规则",
		"Secretary Bot suggests: {0}":               "秘书 Bot 建议：{0}",
		"allow":                                     "允许",
		"deny":                                      "拒绝",
		"Take it":                                   "照办",
		"Answer as Secretary Bot suggests":          "按秘书 Bot 的建议回答",
		"Paddock: what newly needs you":             "Paddock：新的待你处理事项",
		"Secretary Bot settings":                    "秘书 Bot 设置",
		"Reset Secretary Bot's conversation":        "重置秘书 Bot 的对话",
		"A fresh conversation, notes kept":          "开始新对话，笔记保留",
		"Start a fresh conversation with Secretary Bot? Its notes stay.": "和秘书 Bot 重新开始对话？笔记会保留。",
		"Settings changed": "设置已更改",
		"Reset":            "重置",
		"Watches every team and tells you what needs you. Off, it uses no quota.": "替你盯着所有团队，告诉你要紧的事。关闭时不耗额度。",
		"Turn Secretary Bot on": "开启秘书 Bot",
		"Agent program":         "Agent 程序",
		"Changing it starts a new conversation. Notes stay.":      "更换会开始新对话，笔记保留",
		"A mid-tier model is plenty":                              "中档模型就够用",
		"What it may do":                                          "它可以做什么",
		"Dangerous operations, modes and rules always stay yours": "危险操作、权限模式和规则始终由你决定",
		"Advise only":                            "只给建议",
		"Answer routine approvals and questions": "代答例行审批和提问",
		"Stop and resume agents":                 "停止和恢复 Agent",
		"Brief me":                               "向我简报",
		"Approvals, messages and failures reach it, and it tells you what matters": "审批、消息和出错会转给它，由它告诉你要紧的事",
		"Briefings an hour, at most": "每小时最多简报次数",
		"{0} this hour":              "本小时 {0} 次",
		"Its conversation":           "它的对话",
		"It answers in the app's language and remembers your preferences": "用应用的语言回答，并记住你的偏好",
		"Open notes":                     "打开笔记",
		"Let it stop and resume agents":  "允许它停止和恢复 Agent",
		"Turn briefings on":              "开启简报",
		"Reset conversation":             "重置对话",
		"Its notes":                      "它的笔记",
		"Always allow {0} in this repo?": "在这个仓库里始终允许 {0}？",
		"Always deny {0} in this repo?":  "在这个仓库里始终拒绝 {0}？",
	} {
		zhNative[en] = zh
	}
}
