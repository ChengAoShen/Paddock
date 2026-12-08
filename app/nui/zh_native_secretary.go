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
		"Open the conversation with Secretary Bot":                                                              "打开与秘书 Bot 的对话",
		"Ask it what is going on, or what needs you. It keeps an eye on every team and tells you what matters.": "问问它现在什么情况、有什么等你处理。它替你盯着每个团队，只告诉你要紧的事。",
		"Secretary Bot proposes a rule":                                                                         "秘书 Bot 建议加一条规则",
		"Always allow {0}":                                                                                      "始终允许 {0}",
		"Always deny {0}":                                                                                       "始终拒绝 {0}",
		"Add the rule":                                                                                          "添加规则",
		"Secretary Bot suggests: {0}":                                                                           "秘书 Bot 建议：{0}",
		"allow":                                                                                                 "允许",
		"deny":                                                                                                  "拒绝",
		"Take it":                                                                                               "照办",
		"Answer as Secretary Bot suggests":                                                                      "按秘书 Bot 的建议回答",
		"Paddock: settings changed":                                                                             "Paddock：设置已更改",
		"Paddock: what newly needs you":                                                                         "Paddock：新的待你处理事项",
		"Secretary Bot settings":                                                                                "秘书 Bot 设置",
		"Reset Secretary Bot's conversation":                                                                    "重置秘书 Bot 的对话",
		"A fresh conversation; its notes stay":                                                                  "开始新的对话，笔记保留",
		"Start a fresh conversation with Secretary Bot? It keeps its notes (NOTES.md).": "和秘书 Bot 开始新的对话？它的笔记（NOTES.md）会保留。",
		"Reset": "重置",
		"Secretary Bot is one standing conversation that keeps an eye on every team on this Hub for you: what needs you, suggestions on approvals. Off, nothing runs and no quota is used.": "秘书 Bot 是一个常驻对话，替你盯着这台 Hub 上的所有团队：告诉你哪些事等你处理，对审批给出建议。关闭时不运行，也不消耗额度。",
		"Turn Secretary Bot on": "开启秘书 Bot",
		"Agent program":         "Agent 程序",
		"Another program starts a new conversation; its notes stay.":                     "换程序会开始新的对话，笔记保留。",
		"A mid-tier model is plenty; the model pill in its conversation changes it too.": "中档模型就够用；在它的对话里也可以切换模型。",
		"What it may do": "它可以做什么",
		"Never a dangerous operation, a permission mode or a rule: those stay yours.": "危险操作、权限模式和规则永远由你决定。",
		"Advise only":                            "只给建议",
		"Answer routine approvals and questions": "代答例行审批和提问",
		"Stop and resume agents":                 "停止和恢复 Agent",
		"Brief me":                               "向我简报",
		"New approvals, messages to you and agents that fail reach it, at most once a minute, so it can tell you what matters.": "新的审批、发给你的消息和出错的 Agent 会转给它（最多每分钟一次），由它告诉你要紧的事。",
		"Briefings an hour, at most": "每小时最多简报次数",
		"{0} this hour":              "本小时 {0} 次",
		"Its conversation":           "它的对话",
		"It answers in the app's language and keeps what you prefer in NOTES.md, which a fresh conversation keeps.": "它用应用的语言回答，把你的偏好记在 NOTES.md 里，重置对话也会保留。",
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
