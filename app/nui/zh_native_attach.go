package nui

// The Chinese of putting an agent under another on the board's graph (a
// line dragged from a card's handle, or Move under… in its menu): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Put under another agent":                               "挂到另一个 Agent 下面",
		"Drag onto another agent to put it under that one":      "拖到另一个 Agent 上，挂到它下面",
		"Move under…":                                           "移到…下面",
		"Put {0} under {1}?":                                    "把 {0} 挂到 {1} 下面？",
		"Choose the agent {0} works under from now on.":         "选择 {0} 今后在哪个 Agent 之下工作。",
		"Choose an agent":                                       "选择 Agent",
		"Move here":                                             "移到这里",
		"Its whole team moves with it. Both agents are told.":   "整个团队一起移动，两个 Agent 都会收到通知。",
		"{0} becomes the lead of a team. Both agents are told.": "{0} 将成为团队主控，两个 Agent 都会收到通知。",
		"Its agents move with it. Both agents are told.":        "它下面的 Agent 一起移动，两个 Agent 都会收到通知。",
		"Detach from team":                                      "移出团队",
	} {
		zhNative[en] = zh
	}
}
