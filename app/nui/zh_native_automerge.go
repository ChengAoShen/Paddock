package nui

// The Chinese of the auto-merge switches: Settings › Teams
// (pages/settings/automerge.go) and a lead's ⋯ (pages/session/automerge.go).
func init() {
	for en, zh := range map[string]string{
		"Merge members' branches into their lead's when done":                                               "自动合并成员的分支",
		"A member's finished work joins its lead's branch by itself; on a conflict the lead is told.":       "成员完成后，它的分支会自动并入主控的分支；有冲突时会通知主控。",
		"Remove merged worktrees after 7 days asleep":                                                       "自动清理已合并的工作树",
		"A finished member's clean, merged worktree is removed once it has slept a week; its branch stays.": "已完成成员的工作树，若干净且已合并，休眠满 7 天后自动删除；分支保留。",
		"Auto-merge: follow the Hub":                                                                        "自动合并：跟随 Hub 设置",
		"Auto-merge: on for this team":                                                                      "自动合并：本团队已开启",
		"Auto-merge: off for this team":                                                                     "自动合并：本团队已关闭",
		"Follow the Hub's setting":                                                                          "跟随 Hub 设置",
		"Merge members' branches into this lead's when done":                                                "成员完成后自动并入这位主控的分支",
	} {
		zhNative[en] = zh
	}
}
