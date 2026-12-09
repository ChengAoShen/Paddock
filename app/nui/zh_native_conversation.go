package nui

// The Chinese of the conversation while an agent works (session page:
// strips.go, turns.go): the working line, the strips above the composer,
// a finished turn folded, a message's send state: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"{0} s":                       "{0} 秒",
		"{0} min":                     "{0} 分钟",
		"{0} min {1} s":               "{0} 分 {1} 秒",
		"{0} h {1} min":               "{0} 小时 {1} 分",
		"Working for {0}":             "已工作 {0}",
		"Running {0}":                 "正在运行 {0}",
		"Thinking…":                   "正在思考",
		"Writing…":                    "正在回复",
		"{0} · retrying in {1} ({2})": "{0} · {1}后重试（{2}）",
		"{0} · retrying ({1})":        "{0} · 正在重试（{1}）",
		"Waiting for your approval":   "等你审批",
		"Answer":                      "去回答",
		"Work":                        "工作",
		"+{0} more waiting":           "另有 {0} 个待审批",
		"Sending…":                    "发送中…",
		"Not sent: {0}":               "未发送：{0}",
		"Put it back in the composer": "放回输入框",
		"Worked for {0}":              "工作了 {0}",
		"Show the work":               "查看过程",
		"Fold finished turns":         "折叠已完成的轮次",
		"A finished turn shows its answer; its work opens with a click": "已完成的轮次只显示回答，点一下展开过程",
		"Changed 1 file":                        "改动了 1 个文件",
		"Changed {0} files":                     "改动了 {0} 个文件",
		"+{0} more files":                       "另有 {0} 个",
		"Copy message":                          "复制消息",
		"Changes in {0}":                        "{0} 的改动",
		"Goal: {0}":                             "目标：{0}",
		"Round {0} of {1}":                      "第 {0}/{1} 轮",
		"Run by the program itself":             "由程序自己执行",
		"Run by Paddock":                        "由 Paddock 执行",
		"Stop the goal":                         "停止目标",
		"Remove the goal":                       "移除目标",
		"Its turn was stopped":                  "它的这一轮被停止了",
		"The agent cannot go on":                "Agent 无法继续",
		"Its turn failed":                       "它的这一轮出错了",
		"Paddock or the agent restarted":        "Paddock 或 Agent 重启了",
		"The program's usage limit was reached": "程序的用量已到上限",
		"The agent keeps working toward it until it is done, paused or stopped.": "Agent 会一直朝它努力，直到完成、暂停或停止。",
		"What should be true when the agent is done?":                            "Agent 做完时，什么应该成立？",
		"The agent keeps working toward it":                                      "Agent 会一直朝它努力",
		"Handed over from {0}":                                                   "由 {0} 交接而来",
		"Open the earlier conversation":                                          "打开之前的对话",
	} {
		zhNative[en] = zh
	}
}
