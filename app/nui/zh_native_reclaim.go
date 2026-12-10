package nui

// The Chinese of asleep team members and the clean dialog (cleanwt.go):
// added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Close all idle":                     "关闭所有空闲",
		"Dismiss member":                     "收回",
		"Done · asleep":                      "已完成 · 已休眠",
		"Asleep":                             "休眠中",
		asleepTip:                            "它闲置了一段时间，程序已停下，好给机器腾出资源。对话还在，发条消息就会唤醒它。",
		"Clean up finished members' copies…": "清理已完成成员的副本…",
		"Clean up finished members' copies":  "清理已完成成员的副本",
		"Remove the git worktrees of members whose work is done":                                                     "删除已完成成员的 git 工作区",
		"Each member works in its own copy of the project (a git worktree). Removing a copy keeps its conversation.": "每个成员在项目的一份副本（git 工作区）里干活。删掉副本，对话还在。",
		"Checking the copies…":                             "正在检查副本…",
		"No member has a copy on this machine.":            "本机上没有成员的副本。",
		"Still working":                                    "还在工作",
		"Cannot check it: {0}":                             "无法检查：{0}",
		"Has uncommitted changes":                          "有未提交的改动",
		"{0} commits not merged":                           "有 {0} 个提交未合并",
		"Clean and merged":                                 "没有改动，已全部合并",
		"Its branch and commits stay; only the copy goes.": "只删副本，它的分支和提交都留着。",
		"The uncommitted changes will be lost.":            "未提交的改动会丢失。",
		"Remove 1 copy":                                    "删除 1 个副本",
		"Removed 1 copy":                                   "已删除 1 个副本",
		"Remove copies":                                    "删除副本",
		"Remove {0} copies":                                "删除 {0} 个副本",
		"Removed {0} copies":                               "已删除 {0} 个副本",
		"{0} finished":                                     "{0} 个已完成",
		"Remove the copy of {0}":                           "删除 {0} 的副本",
	} {
		zhNative[en] = zh
	}
}
