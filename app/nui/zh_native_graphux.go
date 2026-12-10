package nui

// The Chinese of the Graph's "＋ New" menu, side card, bubbles, legend,
// keys and undo (pages/board/graph newmenu.go, card.go, legend.go,
// undo.go), and the four close items every agent menu has
// (closeitems.go). Added to zhNative where not there yet.
func init() {
	for en, zh := range map[string]string{
		// The close items.
		"Stop this turn": "停下这一轮",
		"The turn ends; its program keeps running": "这一轮停下，程序还在运行",
		"Put to sleep": "休眠",
		"Its program stops; the conversation and branch stay. A message wakes it.": "程序停下，对话和分支都留着。发条消息就会唤醒它。",
		"Wake": "唤醒",
		"Start its program again where it left off": "从停下的地方重新启动它的程序",
		"Put all idle to sleep":                     "让所有空闲的休眠",
		"Put {0} to sleep?":                         "让 {0} 休眠？",

		// The "＋ New" menu.
		"Add a {0} agent":                                 "添加一个 {0} Agent",
		"A draft of it, its editor open":                  "先做成待启动的 Agent，打开编辑",
		"New conversation":                                "新对话",
		"Pick a project and a program; it starts at once": "选项目和程序，马上开始",
		"Blank Agent":                                     "空白 Agent",
		"A draft you set up, then launch":                 "先设置好，再启动",
		"From template":                                   "从模板",
		"Single":                                          "单个 Agent",
		"One agent":                                       "一个 Agent",
		"A lead that hands work to two workers":           "一个主控，把活派给两个成员",
		"An agent and an advisor it consults":             "一个 Agent，加一个它可以请教的顾问",
		"Versions":                                        "多版本",
		"Two agents try the task; a lead keeps the best":  "两个 Agent 各做一版，主控留下最好的",
		"Add a lead":                                      "添加主控",
		"Add a member":                                    "添加成员",
		"Add a reviewer":                                  "添加审查人",
		"Add an advisor":                                  "添加顾问",
		"Open a folder…":                                  "打开文件夹…",
		"A folder on the Hub's machine":                   "Hub 所在机器上的文件夹",
		"New empty folder…":                               "新建空文件夹…",
		"Optionally a git repository":                     "可以同时初始化 git 仓库",
		"Clone a git URL…":                                "克隆 git 地址…",
		"A copy of a repository":                          "复制一个仓库到本机",
		"Search, or type a program or a role":             "搜索，或输入程序名、身份",
		"Repository URL":                                  "仓库地址",
		"Into the folder":                                 "放到文件夹",
		"Initialize a git repository":                     "初始化 git 仓库",
		"It shows as a project with a draft agent in it; launch it when it is set up.": "它会作为一个项目出现，里面有一个待启动的 Agent；设置好再启动。",
		"Create": "创建",
		"Clone":  "克隆",
		"Reviews the changes before the work is reported done.": "在汇报完成之前审查改动。",
		"Splits the work, hands it out and merges it.":          "拆分工作、派活、合并结果。",
		"Worker 1": "成员 1",
		"Worker 2": "成员 2",
		"Compares the versions and keeps the best.": "比较各个版本，留下最好的。",
		"Version A":                          "版本 A",
		"Version B":                          "版本 B",
		"Tries its own version of the task.": "按自己的思路做一版。",
		"New in {0}":                         "在 {0} 里新建",
		"Add under {0}":                      "在 {0} 下面添加",

		// The legend.
		"Legend":              "图例",
		"Cards":               "节点",
		"The agent's program": "Agent 的程序",
		"Needs you: an approval, a question, a block":                      "等你处理：审批、提问、受阻",
		"Asleep: its program is stopped; a message or Wake brings it back": "休眠：程序已停下，发消息或点“唤醒”就回来",
		"Draft: set up, not launched":                                      "待启动：设置好了，还没启动",
		"Roles":                                                            "身份",
		"Lead: hands out the work":                                         "主控：派活",
		"Advisor: reads and advises":                                       "顾问：只读，给建议",
		"Reviewer: reviews before the work is done":                        "审查人：完成前审查",
		"Small cards":                                                      "小节点",
		"A command running in the background":                              "在后台运行的命令",
		"A sub-agent its program runs":                                     "程序自己的子 Agent",
		"Finished ones, folded":                                            "已结束的，折叠起来",
		"Lines and marks":                                                  "连线和标记",
		"Works under: reports to the card it comes from":                   "上下级：向连线另一端的节点汇报",
		"Its last report: done, or blocked and failed":                     "最近一次汇报：完成，或受阻、失败",
		"Its branch: merged, or waiting to be merged":                      "它的分支：已合并，或等待合并",
		"Keys: N new · Enter open · Space side card · Delete · Esc · ⌘Z undo": "快捷键：N 新建 · Enter 打开 · 空格 侧边卡片 · Delete · Esc · ⌘Z 撤销",

		// The side card and the bubbles.
		"Approve?":                         "批准？",
		"Blocked":                          "受阻",
		"Open its side card":               "打开它的侧边卡片",
		"Merge conflict":                   "合并冲突",
		"{0} does not merge into {1}: {2}": "{0} 合并到 {1} 时有冲突：{2}",
		"Now":                              "现在",
		"Last report":                      "最近一次汇报",
		"Waiting to merge into {0}":        "等待合并到 {0}",
		"Double click · Enter":             "双击 · Enter",
		"Answer…":                          "回答…",
		"Reject":                           "拒绝",
		"Send it a line":                   "给它发一句话",
		"Sent":                             "已发送",

		// Undo.
		"Undone: {0}": "已撤销：{0}",

		// A tree's heading: when its lead started.
		"started {0}": "{0} 开始",
	} {
		if _, ok := zhNative[en]; !ok {
			zhNative[en] = zh
		}
	}
}
