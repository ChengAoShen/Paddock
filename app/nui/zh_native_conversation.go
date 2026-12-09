package nui

// The Chinese of the conversation while an agent works (session page:
// strips.go, turns.go): the working line, the strips above the composer,
// a finished turn folded, a message's send state: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"{0} s":                            "{0} 秒",
		"{0} min":                          "{0} 分钟",
		"{0} min {1} s":                    "{0} 分 {1} 秒",
		"{0} h {1} min":                    "{0} 小时 {1} 分",
		"Working for {0}":                  "已工作 {0}",
		"Running {0}":                      "正在运行 {0}",
		"Thinking…":                        "正在思考",
		"Writing…":                         "正在回复",
		"{0} · retrying in {1} ({2})":      "{0} · {1}后重试（{2}）",
		"{0} · retrying ({1})":             "{0} · 正在重试（{1}）",
		"Waiting for your approval":        "等你审批",
		"Answer":                           "去回答",
		"Work":                             "工作",
		"+{0} more waiting":                "另有 {0} 个待审批",
		"Their cards are in the conversation": "其余的卡片在对话里",
		"Sending…":                         "发送中…",
		"Not sent: {0}":                    "未发送：{0}",
		"Put it back in the composer":      "放回输入框",
		"Worked for {0}":                   "工作了 {0}",
		"Show the work":                    "查看过程",
		"Fold finished turns":              "折叠已完成的轮次",
		"A finished turn shows its answer; its work opens with a click": "已完成的轮次只显示回答，点一下展开过程",
		"Changed 1 file":                   "改动了 1 个文件",
		"Changed {0} files":                "改动了 {0} 个文件",
		"+{0} more files":                  "另有 {0} 个",
		"Copy message":                     "复制消息",
		"Changes in {0}":                   "{0} 的改动",
	} {
		zhNative[en] = zh
	}
}
