package nui

// The Chinese of why a goal paused or failed (GoalReasonText): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Its rounds ran out":                                "轮数已用完",
		"Its turn was stopped":                              "这一轮被停止了",
		"The agent says it cannot go on":                    "Agent 说无法继续",
		"Its turn failed":                                   "这一轮出错了",
		"Paddock or the agent restarted":                    "Paddock 或 Agent 重启了",
		"The program's usage limit was reached":             "程序的用量已到上限",
		"The agent stopped without saying the goal was met": "Agent 停下了，但没有说目标已达成",
		"The check failed after the agent said it was done": "Agent 说已完成，但检查没有通过",
		"{0}: {1}": "{0}：{1}",
		// The check command (the goal dialog, the new-task goal card, the strip)
		"Check command (optional)":                                  "检查命令（可选）",
		"Run in this folder; the goal is met only when it exits 0.": "在这个文件夹里运行，退出码为 0 才算达成。",
		"Checking…": "检查中…",
		"The check failed {0} times; the agent goes on": "检查没有通过（{0} 次），Agent 继续做",
	} {
		zhNative[en] = zh
	}
}
