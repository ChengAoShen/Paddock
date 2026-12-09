package nui

// The Chinese of the review (审查) in the conversation page and the new
// team page: the sheet, the card, the rule, the Fork dialog: added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Have the changes reviewed":      "请人审查这些改动",
		"Review the changes":             "审查改动",
		"Review when done":               "完成后审查",
		"Review when done…":              "完成后审查…",
		"Reviewed by {0} when done":      "完成后由 {0} 审查",
		"Review…":                        "审查…",
		"By itself or another agent":     "由它自己或另一个 Agent",
		"What":                           "审查什么",
		"Who":                            "由谁审查",
		"Against a branch":               "与分支比较",
		"A commit":                       "某个提交",
		"Itself":                         "它自己",
		"The review did not finish: {0}": "审查没有完成：{0}",
		"Did not finish":                 "没有完成",
		"Ask the same reviewer again":    "再请同一个审查者看一次",
		"Its own {0}":                    "用它自己的 {0}",
		"Paddock's review brief":         "Paddock 发审查说明",
		"Another vendor":                 "另一家厂商",
		"A new reviewer agent…":          "新开一个审查 Agent…",
		"Choose a reviewer":              "选择审查者",
		"It joins the team, reads the folder and changes nothing.":                                    "它加入团队，只读文件夹，不做改动。",
		"Its program has no review command: Paddock sends it the diff to review.":                     "它的程序没有审查命令：Paddock 把改动发给它审查。",
		"When this agent reports done, the reviewer looks first; its findings go back by themselves.": "这个 Agent 报告完成时先由审查者看；发现的问题自动发回。",
		"At most":                           "最多",
		"rounds, then it stops and says so": "轮，之后停下并说明",
		"The rule is on":                    "规则已打开",
		"The rule is off":                   "规则已关闭",
		"Review by {0}":                     "{0} 的审查",
		"Approved":                          "通过",
		"Changes asked":                     "要求修改",
		"Round {0} of {1}":                  "第 {0} 轮，共 {1} 轮",
		"Its findings went back to the agent by themselves.": "发现的问题已自动发回给 Agent。",
		"Sent back": "已发回",
		"Send back": "发回给作者",
		"Give the findings to this agent as its next message": "把发现的问题作为下一条消息发给这个 Agent",
		"Fork…":                     "分叉…",
		"Start review":              "开始审查",
		"Its done report":           "它的完成报告",
		"Against {0}":               "与 {0} 比较",
		"Commit {0}":                "提交 {0}",
		"Fork the conversation":     "分叉对话",
		"Review the work when done": "完成后审查",
		"The reviewer looks when an agent reports done; its findings go back by themselves.": "Agent 报告完成时由审查者先看，发现的问题自动发回。",
		"rounds at most": "轮为限",
	} {
		zhNative[en] = zh
	}
}
