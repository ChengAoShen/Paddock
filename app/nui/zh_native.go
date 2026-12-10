package nui

// zhNative are the Chinese of strings added since the web pages (whose
// strings are in zh_gen.go).
var zhNative = map[string]string{
	"{0}h":            "{0} 小时",
	"{0} · {1}% left": "{0} · 剩余 {1}%",
	// Approval rules: what a Hub's rule says beyond the form.
	"Tool kind": "工具类型",
	// Subscriptions & quotas: more accounts, and how they take turns.
	"Sign in with an account":                    "登录账号",
	"Sign in":                                    "登录",
	"Enter this code on GitHub:":                 "在 GitHub 上输入这个代码：",
	"Open the sign-in page":                      "打开登录页面",
	"Waiting for the sign-in…":                   "正在等待登录…",
	"If the page shows a code, paste it here":    "页面显示代码时，粘贴到这里",
	"Code or address":                            "代码或地址",
	"{0} is in the pool already":                 "{0} 已经在额度池里了",
	"Signed in: {0}. Restart Paddock to use it.": "已登录：{0}。重启 Paddock 后即可使用。",
	"Signed in: {0}":                             "已登录：{0}",
	"Smart: the one that resets soonest first":   "智能：最先重置的优先",
	"In order: the next only when one runs out":  "按顺序：用完一个再换下一个",
	"Take turns":                                 "轮流使用",
	"Least used first":                           "用得最少的优先",
	"Even pace: each lasts until it renews":      "匀速：每个都撑到重置",
	"{0}: {1} accounts take turns":               "{0}：{1} 个账号轮换",
	"Account order":                              "账号顺序",
	// Devices › Add an SSH host, simpler.
	"From your SSH config":                 "来自你的 SSH 配置",
	"Password, if no SSH key":              "密码，没有 SSH 密钥时填",
	"Used once to set up a key, not saved": "只用一次来装密钥，不保存",
	"End-to-end encrypted":                 "端到端加密",
	// Quota windows that limit one part of a plan.
	"Extra usage":                            "额外用量",
	"Apps":                                   "应用",
	"Subscriptions":                          "订阅",
	"Add subscription":                       "添加订阅",
	"Import conversations from other agents": "导入其他 Agent 的对话",
	"Choose a vendor":                        "选择服务商",
	"Choose a provider":                      "选择服务商",
	"API key":                                "API Key",
	"Get a key: {0}":                         "获取 Key：{0}",
	"Add to the pool":                        "加入额度池",
	"Added to the pool":                      "已加入额度池",
	"No host in your SSH config matches.":    "SSH 配置里没有匹配的主机。",
	"{0} hosts · type in Host to filter":     "{0} 台主机 · 输入可筛选",
	"Change key…":                            "更换 Key…",
	"Remove from the pool":                   "从额度池移除",
	"Sign out and remove":                    "退出登录并移除",
	"Change the key of {0}":                  "更换 {0} 的 Key",
	// The terminal panel under the page.
	"New shell":                 "新终端",
	"Resize the terminal panel": "调整终端面板高度",
	"In its own window":         "在独立窗口中",
	"Open in its own window":    "在独立窗口中打开",
	"Minimize":                  "最小化",
	"Show terminals":            "显示终端",
	// Devices › Pair a device: another computer.
	"Copy link": "复制链接",
	// Devices › rename a machine.
	"Only the name shown in Paddock. Empty for the default.": "只改显示的名字，留空恢复默认",
	// Devices › Add an SSH host / invite code.
	"First time connecting to {0}. Check that the host shows this fingerprint:":                    "首次连接 {0}，请核对它显示的指纹：",
	"To see it, run on the host: {0}":                                                              "在那台主机上运行：{0}",
	"{0} did not accept your SSH keys. Enter its password once to install a key. It is not saved.": "{0} 没有接受你的 SSH 密钥。输入一次密码来装好密钥，密码不会保存。",
	"Wrong password, try again.":                                                                   "密码不对，请再试一次。",
	"Password":                                                                                     "密码",
	"Connecting and installing… up to a minute the first time":                                     "正在连接并安装…首次约需一分钟",
	"For a machine this one cannot reach. Install Paddock there and run this command.":             "用于连不到的机器。在那台装好 Paddock，运行下面的命令。",
	"Works once, expires {0}":                                                                      "只能用一次，{0} 过期",
	"Not native yet":                                                                               "尚未原生化",
	"Not supported by this data source":                                                            "当前数据源不支持",
	// The board's team messages.
	"Message the team, @ to mention an agent": "给团队发消息，@ 提及 Agent",
	"Image": "图片",
	// Settings › Phones & remote: the relay.
	"Phones & remote": "手机与远程",
	"Use the relay when the phone is not on the same network":                "手机不在同一局域网时使用中继",
	"End-to-end encrypted. On the same network the phone connects directly.": "端到端加密；同一局域网内直连。",
	// The phone's Me tab: the sample before pairing.
	"Try the sample":   "看看示例",
	"Leave the sample": "退出示例",
	// The session page: rewind to a message; context use in the header.
	"Rewind to here": "回退到这里",
	"Undo this message and everything after it":                                      "撤销这条消息及之后的一切",
	"Rewind to this message? Files go back too. The later part is kept as a branch.": "回退到这条消息？文件一并回退，之后的部分保留为分支。",
	"Context":                           "上下文",
	"{0} of {1} tokens of context used": "上下文已用 {0} / {1} tokens",
}
