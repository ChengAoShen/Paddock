package nui

// The Chinese of the strings for one network of computers: the Hub, the
// computers that run agents for it, joining another computer's network
// and making another computer the Hub (Devices, onboarding, Settings ›
// Data): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		// Devices › Computers.
		"Machines":                   "机器",
		"Rename machine":             "重命名机器",
		"Invite a machine":           "邀请机器",
		"Hub":                        "Hub",
		"This machine":               "这台机器",
		"Over SSH":                   "经 SSH",
		"Joined with an invite":      "用邀请码加入",
		"Add a machine":              "添加机器",
		"Make this the Hub…":         "把这台设为 Hub…",
		"Cannot reach it from here?": "从这里连不到它？",
		"Invite it with a code":      "用邀请码邀请它",
		"It joins this network and runs agents for the Hub": "它加入网络，为 Hub 运行 Agent",
		// Make this the Hub.
		"Make {0} the Hub":               "把 {0} 设为 Hub",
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
		"This machine · connected only":      "这台机器 · 仅连接",
		"This machine · runs agents for {0}": "这台机器 · 为 {0} 运行 Agent",
		"Make this machine the Hub again":    "重新把这台机器设为 Hub",
		"Make this machine the Hub again?":   "重新把这台机器设为 Hub？",
		"Use this machine":                   "使用这台机器",
		"This machine leaves {0}'s network. Conversations and subscriptions on {0} stay there.": "这台机器会离开 {0} 的网络，{0} 上的对话和订阅留在那里。",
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
