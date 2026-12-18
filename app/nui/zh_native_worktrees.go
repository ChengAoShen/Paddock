package nui

// Chinese translations: a project's worktrees sheet and a versions team's
// compare sheet (Orca comparison, 0.0.20); the project's switch for
// messages from other teams (0.0.22).
func init() {
	for en, zh := range map[string]string{
		"Worktrees…":                   "工作目录…",
		"Project worktrees":            "工作目录",
		"All worktrees":                "全部工作目录",
		"Setup command":                "初始化命令",
		"e.g. npm install":             "例如 npm install",
		"Succeeded":                    "成功",
		"No worktrees yet":             "还没有工作目录",
		"Unpin worktree":               "取消钉住",
		"Compared with {0}":            "与 {0} 比较",
		"{0} uncommitted":              "{0} 个未提交",
		"{0} commits":                  "{0} 个提交",
		"{0} archived":                 "已归档 {0} 个",
		"{0} left: uncommitted work":   "{0} 个未归档：有未提交的改动",
		"Folder and branch deleted":    "目录和分支已删除",
		"Pinned: no rule cleans it up": "已钉住：自动清理不会动它",
		"A worktree Claude Code made for its own sub-agents":                              "Claude Code 为自己的子 Agent 开的工作目录",
		"Every worktree of the project, its setup command, and messages from other teams": "这个项目的全部工作目录、初始化命令，以及和其他团队的消息往来",
		"Other teams": "其他团队",
		"Messages between this project's agents and other teams": "这个项目的 Agent 和其他团队互相发消息",
		"Agents of other teams and projects can send messages to this project's agents, and its agents to them. Only messages: they cannot give each other tasks or answer each other's approvals.":                                                         "其他团队、其他项目的 Agent 可以给这个项目的 Agent 发消息，这个项目的 Agent 也可以发给它们。只能发消息：不能互相派活，也不能互相审批。",
		"Runs once in each new worktree of this project, after the files .worktreeinclude names are copied in. At most 10 minutes; a failure is only logged.":                                                                                               "每个新工作目录建好、复制完 .worktreeinclude 列出的文件后运行一次。最长 10 分钟；没成功也只记进日志，不影响工作。",
		"Each conversation that edits the project works in its own folder on its own branch. Archive removes the folder and keeps the branch; opening the conversation makes it again. Delete removes folder and branch. A pinned one is never cleaned up.": "每个改代码的对话都在自己的目录和分支里工作。归档：删目录、留分支，再打开对话时重建；删除：目录和分支都删；钉住的不会被自动清理。",
		"Compare versions":               "比较版本",
		"Compare versions…":              "比较版本…",
		"Keep this one":                  "保留这个",
		"Kept {0}":                       "已保留 {0}",
		"Keeping one merges it into {0}": "保留的版本会合并到 {0}",
		"Keep one: it is merged, the others are archived":                                  "保留一个：合并它，其余归档",
		"The other versions' folders are archived; their branches and conversations stay.": "其他版本的目录会归档，分支和对话都保留。",
	} {
		zhNative[en] = zh
	}
}
