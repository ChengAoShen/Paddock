package nui

// The Chinese of the strings for Paddock's versions across machines and
// updating the Hub from a machine that joined it: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Development build":       "开发版",
		"a development build":     "开发版",
		"Older than this machine": "比本机旧",
		"Newer than this machine": "比本机新",
		// The joined Hub's version, wherever something needs a newer one.
		"{0} runs {1}; this machine runs {2}":                                     "{0} 运行 {1}，本机运行 {2}",
		"{0} runs an older Paddock; this machine runs {1}":                        "{0} 的 Paddock 较旧，本机运行 {1}",
		"{0} runs an older Paddock":                                               "{0} 的 Paddock 较旧",
		"{0}. Update Paddock there to do this.":                                   "{0}。请先在那里更新 Paddock。",
		"{0}. Below is this machine's browser, which the Hub's agents don't use.": "{0}。下面是本机的浏览器，Hub 上的 Agent 不用它。",
		// Devices › Machines › the Hub's card: updating it from here.
		"Update {0}":                    "更新 {0}",
		"{0} is available":              "{0} 可用",
		"{0} goes to {1} and restarts.": "{0} 将更新到 {1} 并重启。",
		"1 agent running on {0} will be stopped; its conversation can be resumed.": "{0} 上正在运行的 1 个 Agent 会停止，对话之后可以继续。",
		"{0} agents running on {1} will be stopped; conversations can be resumed.": "{1} 上正在运行的 {0} 个 Agent 会停止，对话之后可以继续。",
		"Checking for updates":   "正在检查更新",
		"Downloading":            "正在下载",
		"Downloading {0}%":       "正在下载 {0}%",
		"Verifying":              "正在校验",
		"Installing":             "正在安装",
		"{0} is restarting":      "{0} 正在重启",
		"Reconnecting to {0}":    "正在重新连接 {0}",
		"{0} now runs {1}":       "{0} 现在运行 {1}",
		"{0} stayed on {1}: {2}": "{0} 仍是 {1}：{2}",
		"No newer release is available to {0} yet":                          "{0} 还看不到更新的版本",
		"{0} cannot check for updates now":                                  "{0} 现在无法检查更新",
		"{0} is too old to update from here; update Paddock on it directly": "{0} 太旧，无法从这里更新，请直接在那台机器上更新 Paddock",
		// The Set as Hub and add-a-machine dialogs' folded explanations.
		"How it works":                   "工作原理",
		"Run this on the machine to add": "在要添加的机器上运行这条命令",
		"Paddock connects over SSH, puts itself there and starts its agent service.": "Paddock 通过 SSH 连接，把自己放到那台机器上并启动 Agent 服务。",
		"That machine then reaches the Hub by itself and runs agents for it.":        "之后那台机器会自己连到 Hub，并为它运行 Agent。",
	} {
		zhNative[en] = zh
	}
}
