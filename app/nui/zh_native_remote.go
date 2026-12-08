package nui

// The Chinese of the strings for working against a remote Hub (agent
// programs across machines, forwarded ports, the Hub's browser, folders
// on the Hub): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"This Hub's Paddock is older than this app and cannot do this yet. Update Paddock on the Hub.": "这个 Hub 上的 Paddock 比本应用旧，暂时做不了这件事。请在 Hub 上更新 Paddock。",
		// Agent programs › Devices.
		"Programs":    "程序",
		"connecting…": "连接中…",
		"Unknown":     "未知",
		"Installed":   "已安装",
		"Offline: what it has installed is unknown.": "离线：不清楚它装了什么。",
		// A localhost link of a conversation that runs on another machine.
		"This address is on {0}": "这个地址在 {0} 上",
		"{0} is a port of {1}, where this conversation runs. This computer's browser cannot reach it as it is.":                                     "{0} 是 {1} 上的端口，这个对话就运行在那里。这台电脑的浏览器无法直接访问它。",
		"Opened through the Hub, the port is forwarded to this computer over the encrypted link, until you close it under Devices or quit Paddock.": "通过 Hub 打开时，这个端口会经加密连接转发到这台电脑，直到你在「设备」里关闭它或退出 Paddock。",
		"Open here anyway":     "仍在本机打开",
		"Open through the Hub": "通过 Hub 打开",
		// Devices › Forwarded ports.
		"Forwarded ports":           "已转发的端口",
		"on {0}":                    "位于 {0}",
		"Opens here as {0}":         "在本机打开为 {0}",
		"{0} open":                  "{0} 个连接",
		"Close port":                "关闭端口",
		"Stop forwarding this port": "停止转发这个端口",
		// New task › the folder picker.
		"the Hub": "Hub",
		"Browse…": "浏览…",
		"Choose a folder on the machine the agents run on": "在运行智能体的机器上选择文件夹",
		"Folders on {0}":   "{0} 上的文件夹",
		"Up":               "上一级",
		"No folders here.": "这里没有文件夹。",
		"Use this folder":  "使用这个文件夹",
		// Import: whose conversations are listed.
		"Conversations found on {0}": "在 {0} 上找到的对话",
	} {
		zhNative[en] = zh
	}
}
