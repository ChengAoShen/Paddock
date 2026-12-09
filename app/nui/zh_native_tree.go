package nui

// The Chinese of the sidebar's tree, adding an agent under another and
// the conversation's member cards: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Member":                               "成员",
		"Add an agent under it…":               "在它下面添加 Agent…",
		"It works under {0} and reports to it": "它在 {0} 下面工作，并向它汇报",
		"{0} under it":                         "下面有 {0} 个",
		// The tree's filter box, the top bar's path lists, ⌘K's scopes.
		"Filter the projects":          "筛选项目",
		"Nothing matches “{0}”":        "没有与“{0}”匹配的",
		"Teams":                        "团队",
		"Show who is around {0}":       "查看 {0} 周围的 Agent",
		"Show on the team board":       "在团队看板中查看",
		"Beside it":                    "同级",
		"Under it":                     "下级",
		"No other agents in this team": "这个团队里没有别的 Agent",
		"Search · @ Agent · # Project · > Action": "搜索 · @ Agent · # 项目 · > 操作",
	} {
		zhNative[en] = zh
	}
}
