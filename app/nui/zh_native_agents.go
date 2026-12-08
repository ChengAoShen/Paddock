package nui

// The Chinese of strings only the Agent programs page's working settings
// have: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"extra high":                        "超高",
		"max":                               "最高",
		"Workspace access":                  "工作区访问",
		"Auto review":                       "自动审查",
		"Web search":                        "网页搜索",
		"Cached":                            "缓存",
		"Live":                              "实时",
		"Auto-compact":                      "自动压缩",
		"Compact threshold":                 "压缩阈值",
		"Set where it compacts":             "设置压缩位置",
		"The agent's own threshold":         "Agent 自己的阈值",
		"Compact at {0}% of the window":     "上下文用到 {0}% 时压缩",
		"Compact at {0} of the window":      "上下文用到 {0} 时压缩",
		"Compact at (tokens)":               "压缩位置（token 数）",
		"Compact at (tokens or %)":          "压缩位置（token 数或百分比）",
		"Set in {0}'s own settings.":        "在 {0} 自己的设置里调整。",
		"Max turns":                         "最多轮数",
		"Budget (USD)":                      "预算（美元）",
		"No limit":                          "不限",
		"Extra directories":                 "额外目录",
		"Remove {0}":                        "移除 {0}",
		"Custom instructions":               "自定义指令",
		"Advanced":                          "高级",
		"Extra environment":                 "额外环境变量",
		"Extra arguments":                   "额外参数",
		"One argument per line":             "每行一个参数",
		"Save settings":                     "保存设置",
		"Revert":                            "还原",
		"Max turns must be a whole number.": "最多轮数必须是整数。",
		"{0} is not an absolute path.":      "{0} 不是绝对路径。",
		"{0} takes a token count, not a share of the window.":                       "{0} 按 token 数压缩，不按上下文比例。",
		"A token count such as 700000, or a share of the window such as 80%.":       "token 数（如 700000），或上下文比例（如 80%）。",
		"An absolute path on the machine the agent runs on":                         "Agent 所在机器上的绝对路径",
		"Added to the agent's own system prompt":                                    "追加到 Agent 自己的系统提示词",
		"New sessions start with these; running ones keep theirs.":                  "新会话按此启动；运行中的会话保持原样。",
		"The token count must be a number, such as 150000 or 150k.":                 "token 数必须是数字，如 150000 或 150k。",
		"The share must be between 1% and 100%.":                                    "比例必须在 1% 到 100% 之间。",
		"The budget must be an amount in dollars.":                                  "预算必须是美元金额。",
		"Environment lines are KEY=value: {0}":                                      "环境变量每行写成 KEY=value：{0}",
		"Applies when Claude Code next starts: a new session, or this one resumed.": "Claude Code 下次启动时生效：新会话，或恢复这个会话。",
		"Compact now": "立即压缩",
		"Summarize the conversation so far to free up context": "总结目前的对话以腾出上下文",
		"This agent has no compact command":                    "这个 Agent 没有压缩命令",
		"Wait for the turn to end to compact":                  "等这一轮结束后再压缩",
	} {
		zhNative[en] = zh
	}
}
