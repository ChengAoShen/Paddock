package nui

// The Chinese of a team's advisor (顾问) in the conversation page: the
// consultations, its notes, its review, "Ask the advisor…" and the tree's
// row: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Advisor":                                             "顾问",
		"Advisor · {0}":                                       "顾问 · {0}",
		"Consulted the advisor":                               "咨询了顾问",
		"Consulted the advisor · {0}":                         "咨询了顾问 · {0}",
		"Consulting the advisor…":                             "正在咨询顾问…",
		"The advisor's answer":                                "顾问的回答",
		"Advisor's review":                                    "顾问的评审",
		"A consultation":                                      "一次咨询",
		"The advisor asked for changes":                       "顾问要求修改",
		"The advisor objected":                                "顾问提出了异议",
		"Reported over the advisor's objection":               "不顾顾问的异议完成了汇报",
		"The advisor answered":                                "顾问回答了",
		"Ask the advisor":                                     "问问顾问",
		"Ask the advisor…":                                    "问问顾问…",
		"Add an advisor…":                                     "添加顾问…",
		"Its answer shows in this conversation":               "它的回答会出现在这段对话里",
		"The answer shows in this conversation.":              "回答会出现在这段对话里。",
		"It reads this conversation's work and answers here.": "它会看这段对话的工作，并在这里回答。",
		"What should the advisor look at?":                    "想让顾问看看什么？",
		"A strong model the team's agents can consult":        "团队的 Agent 可以咨询的一个强模型",
	} {
		zhNative[en] = zh
	}
}
