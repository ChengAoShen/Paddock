package nui

// The ＋ New menu's More options (newmenu/more.go) and its saved
// templates' ⋯.
func init() {
	for en, zh := range map[string]string{
		"More options":       "更多选项",
		"About {0}":          "{0}：说明",
		"Branch (optional)":  "分支（可选）",
		"Work toward a goal": "目标",
		"Delete template":    "删除模板",
		"Template deleted":   "模板已删除",
		"No template":        "不用模板",
		"Template":           "模板",
		"{0} workers":        "{0} 个工作 Agent",
		"A pipeline takes pictures, not files: add the files in a conversation.":                         "流水线只带图片，不带文件：文件请在对话里添加。",
		"A goal takes pictures, not files: add the files in its conversation.":                           "目标只带图片，不带文件：文件请在它的对话里添加。",
		"The branch its work starts from; empty: the project's current one.":                             "从哪个分支开始干活；不填就用项目当前的分支。",
		"The prompt is the goal: it keeps at it, round after round, until the goal is met.":              "输入的内容就是目标：它会一轮接一轮地做，直到达成。",
		"One agent; a lead that hands work to workers; or stages in order, each handing over by itself.": "一个 Agent；或主控把活分给工作 Agent；或按顺序的几个阶段，做完自动交接。",
		"A strong model the team consults; it only reads, and changes nothing.":                          "团队可以请教的强模型；它只读，不改任何东西。",
		"The reviewer looks when an agent reports done; its findings go back by themselves.":             "Agent 报告完成时审查者来看，发现的问题会自动发回去。",
		"Versions and pipelines need the task: write it in the prompt.":                                  "多版本和流水线需要任务：请写在输入框里。",
		"Say what should be true when it is done.":                                                       "说清楚做完时应该是什么样。",
		"Choose a project first.":      "先选一个项目。",
		"Say what the team should do.": "说说团队要做什么。",
		"The files for this task.":     "这个任务的文件。",
	} {
		zhNative[en] = zh
	}
}
