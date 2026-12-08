package nui

// The Chinese of the strings for working against a remote Hub (agent
// programs across machines, forwarded ports, the Hub's browser, folders
// on the Hub): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"This Hub's Paddock is older than this app and cannot do this yet. Update Paddock on the Hub.": "这个 Hub 上的 Paddock 比本应用旧，暂时做不了这件事。请在 Hub 上更新 Paddock。",
		// Agent programs › the machine picked.
		"connecting…":                          "连接中…",
		"Installed":                            "已安装",
		"Also on:":                             "也在：",
		"It has not reported its programs yet": "它还没有报告装了哪些程序",
		// A localhost link of a conversation that runs on another machine.
		"This address is on {0}": "这个地址在 {0} 上",
		"{0} is a port on {1}, where this conversation runs. This machine cannot reach it directly.":     "{0} 是 {1} 上的端口，这台机器无法直接访问。",
		"Opened through the Hub, it stays forwarded here until you close it in Devices or quit Paddock.": "经 Hub 转发到这里，直到在“设备”里关闭或退出 Paddock。",
		"Open here anyway":     "仍在这里打开",
		"Open through the Hub": "通过 Hub 打开",
		// Devices › Forwarded ports.
		"Forwarded ports":           "已转发的端口",
		"on {0}":                    "位于 {0}",
		"Opens here as {0}":         "在这里打开为 {0}",
		"{0} open":                  "{0} 个连接",
		"Close port":                "关闭端口",
		"Stop forwarding this port": "停止转发这个端口",
		// New task › the folder picker.
		"the Hub": "Hub",
		"Browse…": "浏览…",
		"Choose a folder on the machine the agents run on": "在运行 Agent 的机器上选文件夹",
		"Folders on {0}":   "{0} 上的文件夹",
		"Up":               "上一级",
		"No folders here.": "这里没有文件夹。",
		"Use this folder":  "使用这个文件夹",
		// Import: whose conversations are listed.
		"Conversations found on {0}": "在 {0} 上找到的对话",
		// Devices › this computer as one of the Hub's machines.
		"Also run agents on this machine":           "也在这台机器上运行 Agent",
		"Run agents here":                           "在这里运行 Agent",
		"Stopping…":                                 "正在停止…",
		"{0} can start agents here too":             "{0} 也能在这里启动 Agent",
		"Online as \"{0}\"":                         "已上线，名为「{0}」",
		"Stop running agents here?":                 "停止在这里运行 Agent？",
		"{0} conversations running here will stop.": "这里正在运行的 {0} 个对话会停止。",
	} {
		zhNative[en] = zh
	}
}
