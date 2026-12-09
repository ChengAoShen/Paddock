package nui

// The Chinese of the strings for working against a remote Hub (agent
// programs across machines, forwarded ports, the Hub's browser, folders
// on the Hub): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		// Subscriptions on a joined machine: the Hub's pool.
		"These are {0}'s subscriptions":                                                                  "这些是 {0} 上的订阅",
		"Managing subscriptions needs full permission on {0}":                                            "管理订阅需要 {0} 上的完全权限",
		"You sign in here and the account is kept on {0}":                                                "在这里登录，账号保存在 {0} 上",
		"When the page shows a code, or ends on a page that does not load, paste it or its address here": "页面显示代码，或最后停在打不开的页面时，把代码或那个地址粘贴到这里",
		"Signing in needs full permission on {0}":                                                        "登录需要 {0} 上的完全权限",
		"The last page will not load: copy its address here":                                             "最后一页会打不开：把它的地址复制到这里",
		"Signed in. Go back to Paddock.":                                                                 "已登录，请回到 Paddock。",
		"The sign-in did not finish. Go back to Paddock.":                                                "登录没有完成，请回到 Paddock。",
		"Changing routing needs full permission on {0}":                                                  "修改路由需要 {0} 上的完全权限",
		"Update Paddock on {0} to manage routing from here":                                              "请先更新 {0} 上的 Paddock 才能在这里管理路由",
		// The Hub refusing a request of this machine.
		"{0} does not allow this from another machine":                                                 "{0} 不允许从其他机器执行此操作",
		"Update Paddock on {0} to manage subscriptions from here; until then add them on that machine": "请先更新 {0} 上的 Paddock 才能在这里管理订阅，在那之前请在那台机器上添加",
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
		"Disks":            "磁盘",
		"Recent projects":  "最近的项目",
		"Home":             "主目录",
		"{0} has not let Paddock open this folder: allow it on that machine (System Settings › Privacy & Security › Files and Folders), or pick another.": "{0} 还没有允许 Paddock 打开这个文件夹：请在那台机器上允许（系统设置 › 隐私与安全性 › 文件和文件夹），或换一个文件夹。",
		"This folder is not offered here. Pick another, or type its path.":                                                                                "这里不提供这个文件夹。请换一个，或直接输入路径。",
		"{0} has no such folder.": "{0} 上没有这个文件夹。",
		"{0} did not answer in time. Pick another folder, or type the path.": "{0} 没有及时回应。请换一个文件夹，或直接输入路径。",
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
