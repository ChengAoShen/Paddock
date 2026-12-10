package nui

// The Chinese of draft agents on the board's graph (pages/board/graph
// drafts.go): adding an Agent on the background, its editor, launching,
// and setting a node's role. Added to zhNative where not there yet.
func init() {
	for en, zh := range map[string]string{
		"Add Agent here":          "在这里添加 Agent",
		"Add an advisor for it…":  "为它添加顾问…",
		"Draft":                   "待启动",
		"Draft: not launched yet": "待启动：还没有启动",
		"Runs nothing and uses no quota until it is launched.": "启动前不运行任何进程，也不占用额度。",
		"Launch":                        "启动",
		"Start the drafts of this tree": "启动这棵树里所有待启动的 Agent",
		"Delete draft":                  "删除待启动的 Agent",
		"Running for {0}":               "已运行 {0}",
		"New team":                      "新团队",
		"Edit":                          "编辑",
		"Set as lead":                   "设为主控",
		"Set as member":                 "设为成员",
		"Set as reviewer":               "设为审查人",
		"Duty":                          "职责",
		"What it is there for, in a sentence or two": "一两句话说明它负责什么",
		"Change":                                 "更改",
		"May start teammates":                    "可以派人",
		"May merge branches":                     "可以合并",
		"Read only":                              "只读",
		"First task (optional)":                  "起始任务（选填）",
		"Empty: it waits for your first message": "留空：等你发第一条消息",
		"Project or folder":                      "项目或文件夹",
		"Choose a project":                       "选择项目",
		"Folder path":                            "文件夹路径",
		"It works in its own worktree of that agent's project.": "它在那个 Agent 所在项目的独立 worktree 里工作。",
		"When it is done": "完成后",
		"Sleep when idle": "空闲后休眠",
		"Sleep when done": "完成即休眠",
		"Keep running":    "保持运行",
		"Reads its work and advises; changes nothing.": "阅读它的工作并给出建议，不做任何修改。",
		"Make {0} a lead?":     "把 {0} 设为主控？",
		"Make {0} a member?":   "把 {0} 设为成员？",
		"Make {0} a reviewer?": "把 {0} 设为审查人？",
		"It leaves its team with the agents under it and leads them as a team of its own. Both agents are told.": "它带着下面的 Agent 离开原团队，作为主控带领一个新团队。两个 Agent 都会收到通知。",
		"When {0} reports done, {1} reviews its changes first.":                                                  "{0} 汇报完成时，先由 {1} 审查它的改动。",
		"It no longer reviews before the work is reported done.":                                                 "汇报完成前不再由它审查。",
		"Choose the agent it works under next.":                                                                  "接下来选择它在哪个 Agent 之下工作。",
	} {
		if _, ok := zhNative[en]; !ok {
			zhNative[en] = zh
		}
	}
}
