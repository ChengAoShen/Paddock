package nui

// The Chinese of a team's advisor (顾问) on the Team board: its card, its
// menu, the lead's "Add an advisor…" and the question asked from the
// graph: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Advisor":                                      "顾问",
		"Ask the advisor":                              "问问顾问",
		"Ask the advisor…":                             "问问顾问…",
		"Add an advisor…":                              "添加顾问…",
		"Remove the advisor":                           "移除顾问",
		"Review the plan before starting":              "开工前评审计划",
		"Review the work before it is reported done":   "报告完成前评审成果",
		"The answer shows in the lead's conversation.": "回答会出现在主控的对话里。",
		"What should the advisor look at?":             "想让顾问看什么？",
		"Question":                                     "问题",
		"Ask":                                          "提问",
		"Consulted once":                               "咨询过 1 次",
		"Consulted {0} times":                          "咨询过 {0} 次",
	} {
		zhNative[en] = zh
	}
}
