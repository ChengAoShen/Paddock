package nui

// The Chinese of the strings for one network of computers: the Hub, the
// computers that run agents for it, joining another computer's network
// and making another computer the Hub (Devices, onboarding, Settings ›
// Data): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		// Every page, while the Hub cannot be reached (hubnotice.go).
		"Cannot reach {0}":   "连不上 {0}",
		"this machine's Hub": "本机的 Hub",
		"Is it on, and on the same network or relay as this device? Paddock keeps trying.": "它开着吗？和本设备在同一局域网，或开了中继吗？Paddock 会一直重试。",
		"Paddock's services on this machine are not answering. Paddock keeps trying.":      "本机的 Paddock 服务没有回应。Paddock 会一直重试。",
		"What you see is from {0}. Paddock keeps trying.":                                  "页面停在 {0} 的内容。Paddock 会一直重试。",
		"Machines can be added or changed once {0} answers.":                               "连上 {0} 后才能添加或更改机器。",
		"A phone can be paired once {0} answers.":                                          "连上 {0} 后才能配对手机。",
		// Devices › Computers.
		"Machines":                   "机器",
		"Rename machine":             "重命名机器",
		"Invite a machine":           "邀请机器",
		"Hub":                        "Hub",
		"This machine":               "本机",
		"Over SSH":                   "经 SSH",
		"Joined with an invite":      "用邀请码加入",
		"Add a machine":              "添加机器",
		"Set as Hub…":                "设置为 Hub…",
		"Cannot reach it from here?": "从这里连不到它？",
		"Invite it with a code":      "用邀请码邀请它",
		"It joins this network and runs agents for the Hub": "它加入网络，为 Hub 运行 Agent",
		// Set as Hub.
		"Set {0} as the Hub":             "把 {0} 设置为 Hub",
		"Put Paddock on {0}":             "在 {0} 上安装 Paddock",
		"Start the Hub's services there": "在那里启动 Hub 的服务",
		"Get a pairing code from it":     "从它获取配对码",
		"Pair this machine with it":      "让这台机器与它配对",
		"{0} becomes the Hub, where new agents, conversations and subscriptions live. This machine runs agents for it too.": "{0} 成为 Hub，新的 Agent、对话和订阅都在那里。这台机器也为它运行 Agent。",
		"What is on the current Hub stays there.":                                       "当前 Hub 上已有的内容留在原处。",
		"Its services run until {0} restarts. After that, run {1} and {2} there again.": "服务会运行到 {0} 重启。重启后请在那里再次运行 {1} 和 {2}。",
		"This machine is paired with {0}. Nothing has switched yet.":                    "这台机器已与 {0} 配对，还没有切换。",
		"To switch back: Settings › Data › Source › This machine.":                      "切换回来：设置 › 数据 › 数据源 › 这台机器。",
		"Later":              "稍后",
		"Switch to it now":   "现在切换过去",
		"Setting up…":        "正在设置…",
		"Set it up":          "开始设置",
		"Trust and continue": "信任并继续",
		"Failed":             "失败",
		// This computer in another computer's network.
		"Connected only":               "仅连接",
		"Runs agents for {0}":          "为 {0} 运行 Agent",
		"Not connected":                "未连接",
		"Set as Hub":                   "设置为 Hub",
		"Set this machine as the Hub?": "把这台机器设置为 Hub？",
		"Use this machine":             "使用这台机器",
		"This machine leaves {0}'s network. Conversations and subscriptions on {0} stay there.": "这台机器会离开 {0} 的网络，{0} 上的对话和订阅留在那里。",
		// Onboarding.
		"Agents run here. Add other machines later.":           "Agent 在这里运行，之后可添加其他机器",
		"Paddock already runs here. Add other machines later.": "Paddock 已在这里运行，之后可添加其他机器",
		"Join a network": "加入网络",
		"Paste the pairing link from another machine's Devices page": "粘贴另一台机器“设备”页上的配对链接",
		"paddock://pair?o=…":                                   "paddock://pair?o=…",
		"Look around a sample workspace first":                 "先看看示例工作区",
		"Paste the pairing link from the other machine first.": "请先粘贴另一台机器的配对链接。",
		// Settings › Data › Source.
		"This machine is in another machine's network": "这台机器属于另一台机器的网络",
		"This machine is the Hub":                      "这台机器就是 Hub",
		"Another machine's network":                    "另一台机器的网络",
		"{0} · another machine's network":              "{0} · 另一台机器的网络",
	} {
		zhNative[en] = zh
	}
}
