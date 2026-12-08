package nui

// The Chinese of the strings for one network of computers: the Hub, the
// computers that run agents for it, joining another computer's network
// and making another computer the Hub (Devices, onboarding, Settings ›
// Data): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		// Devices › Computers.
		"Computers":                  "电脑",
		"Rename computer":            "重命名电脑",
		"Invite a computer":          "邀请电脑",
		"Hub":                        "Hub",
		"This computer":              "这台电脑",
		"Over SSH":                   "经 SSH",
		"Joined with an invite":      "用邀请码加入",
		"Add a computer":             "添加电脑",
		"Make this the Hub…":         "设为 Hub…",
		"Cannot reach it from here?": "从这里连不到它？",
		"Invite it with a code":      "用邀请码邀请它",
		"It joins this network and runs agents for the Hub. Paddock reaches it over SSH and installs itself there.": "它加入这个网络，为 Hub 运行 Agent。Paddock 经 SSH 连接它，并在那里安装自己。",
		// Make this the Hub.
		"Make {0} the Hub":               "把 {0} 设为 Hub",
		"Put Paddock on {0}":             "在 {0} 上安装 Paddock",
		"Start the Hub's services there": "在那里启动 Hub 的服务",
		"Get a pairing code from it":     "从它获取配对码",
		"Pair this computer with it":     "让这台电脑与它配对",
		"{0} becomes the Hub: new agents, conversations and subscriptions live there. This computer becomes one of its computers and runs agents for it too (you can turn that off).": "{0} 成为 Hub：新的 Agent、对话和订阅都在那里。这台电脑成为它的一台电脑，也为它运行 Agent（可以关掉）。",
		"Conversations and subscriptions already on the current Hub stay there and are not moved.":                                                                                    "当前 Hub 上已有的对话和订阅留在原处，不会被移动。",
		"Its services run until {0} restarts; after a restart, run {1} and {2} there again.":                                                                                          "它的服务会一直运行到 {0} 重启；重启后请在那里再次运行 {1} 和 {2}。",
		"This computer is paired with {0}. Nothing has switched yet.":                                                                                                                 "这台电脑已与 {0} 配对，还没有切换。",
		"To switch back: Settings › Data › Source › This computer.":                                                                                                                   "要切换回来：设置 › 数据 › 数据源 › 这台电脑。",
		"Later":              "稍后",
		"Switch to it now":   "现在切换过去",
		"Setting up…":        "正在设置…",
		"Set it up":          "开始设置",
		"Trust and continue": "信任并继续",
		"Failed":             "失败",
		// This computer in another computer's network.
		"This computer · connected only":                          "这台电脑 · 仅连接",
		"This computer · runs agents for {0}":                     "这台电脑 · 为 {0} 运行 Agent",
		"Use this computer as the Hub again":                      "重新把这台电脑设为 Hub",
		"Use this computer as the Hub again?":                     "重新把这台电脑设为 Hub？",
		"Use this computer":                                       "使用这台电脑",
		"{0} can start agents here too, as one of its computers.": "{0} 也可以在这里启动 Agent，把它当作自己的一台电脑。",
		"This computer leaves {0}'s network and is the Hub again. Conversations and subscriptions on {0} stay there.": "这台电脑离开 {0} 的网络，重新成为 Hub。{0} 上的对话和订阅留在那里。",
		// Onboarding.
		"Agents run here. You can add your other computers later.":                                    "Agent 在这里运行。之后可以添加你的其他电脑。",
		"Agents run here (Paddock is already running on it). You can add your other computers later.": "Agent 在这里运行（Paddock 已在这台电脑上运行）。之后可以添加你的其他电脑。",
		"Join a network": "加入网络",
		"Connect to another computer's Paddock: paste the pairing link its Devices › Pair a device shows.": "连接另一台电脑上的 Paddock：粘贴它在「设备 › 配对设备」里显示的配对链接。",
		"paddock://pair?o=…":                                    "paddock://pair?o=…",
		"Look around a sample workspace first":                  "先看看示例工作区",
		"Paste the pairing link from the other computer first.": "请先粘贴另一台电脑的配对链接。",
		// Settings › Data › Source.
		"This computer is part of another computer's network: its Hub keeps the agents, conversations and subscriptions.": "这台电脑属于另一台电脑的网络：那里的 Hub 保存 Agent、对话和订阅。",
		"This computer is the Hub: agents run here, the computers you add run agents for it, phones pair with it.":        "这台电脑是 Hub：Agent 在这里运行，你添加的电脑为它运行 Agent，手机与它配对。",
		"Another computer's network":       "另一台电脑的网络",
		"{0} (another computer's network)": "{0}（另一台电脑的网络）",
	} {
		zhNative[en] = zh
	}
}
