package nui

// The Chinese of the housekeeping strings: auto-merge's state on a
// member (cleanwt.go) and Settings › Storage (pages/settings/storage.go).
func init() {
	for en, zh := range map[string]string{
		"merged":                             "已合并",
		"waiting to merge":                   "待合并",
		"Merged into {0}":                    "已合并到 {0}",
		"Waiting to merge":                   "等待合并",
		"Waiting to merge: conflicts in {0}": "等待合并：{0} 有冲突",
		"Storage":                            "存储",
		"Worktrees":                          "工作树",
		"{0} on this machine":                "本机上 {0} 个",
		"Conversation logs":                  "对话记录",
		"Deliverables and attachments":       "交付物和附件",
		"Temporary files":                    "临时文件",
		"Clean up now":                       "立即清理",
		"Removes finished members' worktrees that are clean, merged and asleep for a week (their branches stay), and temporary files older than a week. Paddock also does this daily.": "删除已完成成员的工作树（没有改动、已合并、休眠满一周；分支保留），以及一周前的临时文件。Paddock 每天也会自动清理。",
	} {
		zhNative[en] = zh
	}
}
