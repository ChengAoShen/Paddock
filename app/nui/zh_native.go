package nui

// zhNative are the Chinese of strings added since the web pages (whose
// strings are in zh_gen.go).
var zhNative = map[string]string{
	// Approval rules: what a Hub's rule says beyond the form.
	"Tool kind": "工具类型",
	// Subscriptions & quotas: more accounts, and how they take turns.
	"Sign in with an account":    "登录账号",
	"Sign in":                    "登录",
	"Enter this code on GitHub:": "在 GitHub 上输入这个代码：",
	"Open the sign-in page":      "打开登录页面",
	"Waiting for the sign-in…":   "正在等待登录…",
	"If the page shows a code or the browser couldn't come back, paste it here": "如果页面显示了代码，或浏览器没能跳回来，请粘贴到这里",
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
	// Agent programs › set up: switching between a vendor's own accounts.
	"Its own subscription, switching accounts when one runs out":        "用自己的订阅，额度用完自动换账号",
	"When an account runs out, switch to my next {0} account":           "一个账号额度用完时，自动换到下一个 {0} 账号",
	"Stays on {0}'s own models. Add more accounts under Subscriptions.": "仍只用 {0} 自己的模型。在「订阅」里添加更多账号。",
	// Devices › Add an SSH host, simpler.
	"Add another computer to the network.": "添加另一台设备，加入网络。",
	"From your SSH config":                 "来自你的 SSH 配置",
	"Password (only without an SSH key)":   "密码（没有 SSH 密钥时才需要）",
	"Used once to set up a key; not saved": "只用一次来配好密钥，不会保存",
	"End-to-end encrypted, nothing leaks.": "端到端加密，无泄漏",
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
	"{0} hosts · type in Host to filter":     "共 {0} 台主机 · 在「主机」里输入即可筛选",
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
	"Another computer: copy the link, then paste it there under Devices › Hubs this device can reach.": "另一台电脑：复制链接，到那台电脑的「设备 › 本设备可连接的 Hub」里粘贴。",
	"Copy link": "复制链接",
	// Devices › rename a machine.
	"Rename computer": "重命名电脑",
	"Only how it is shown in Paddock; leave empty for the default.": "只改它在 Paddock 里显示的名字；留空则恢复默认。",
	// Devices › Add an SSH host / invite code.
	"Add with invite code": "用邀请码添加",
	"First time connecting to {0}. To be sure it is really that computer, compare this fingerprint with the one the host shows:": "第一次连接 {0}。为确认连上的确实是那台电脑，请把下面的指纹和它自己显示的对比一下：",
	"To see it, run on the host: {0}": "在那台主机上运行此命令即可看到：{0}",
	"{0} did not accept any of your SSH keys. Enter its login password once: Paddock uses it only to install its own key there, and does not save it.": "{0} 没有接受你的任何 SSH 密钥。请输入一次它的登录密码：Paddock 只用它把自己的密钥装上去，不会保存密码，以后自动用密钥连接。",
	"Wrong password, try again.": "密码不对，请再试一次。",
	"Password":                   "密码",
	"Run agents on another computer you can reach over SSH, such as a server or a workstation. Paddock signs in, installs its small background service there and starts it; nothing else on that computer changes.": "让另一台能用 SSH 登录的电脑（服务器、工作站等）也能跑 Agent。Paddock 会登录上去，装好并启动它的后台小服务，不会改动那台电脑上的其他东西。",
	"What you would type after ssh: user@address, or a Host name from ~/.ssh/config. Keys and settings from ~/.ssh are used; if none works you will be asked for a password.":                                       "就是你平时 ssh 后面写的部分：用户名@地址，或 ~/.ssh/config 里的主机名。会使用 ~/.ssh 里的密钥和配置；都不行时会请你输入密码。",
	"How the computer is shown in Paddock. Defaults to the host name.":  "这台电脑在 Paddock 里显示的名字，默认用主机名。",
	"Connecting and installing… this can take a minute the first time.": "正在连接并安装……第一次可能需要一分钟左右。",
	"For a computer this one cannot reach directly, such as a home PC behind a router or a laptop that changes networks. Install Paddock on it and run the command below there: it then connects to this computer by itself.": "用于这台电脑连不到的电脑，比如路由器后面的家用电脑、经常换网络的笔记本。在那台电脑上装好 Paddock，运行下面这条命令，它就会主动连到这台电脑。",
	"Works once, expires {0}":           "只能用一次，{0} 过期",
	"Not native yet":                    "尚未原生化",
	"Not supported by this data source": "当前数据源不支持",
	// The board's team messages.
	"Message the team, @ to mention an agent": "给团队发消息，@ 提及 Agent",
	"Image": "图片",
	// Settings › Data › Source: the two roles.
	"This computer":          "这台电脑",
	"Another computer's Hub": "另一台电脑的 Hub",
	"This computer is the Hub: agents run here, other computers join it as nodes, phones pair with it.": "这台电脑就是 Hub：Agent 在这里运行，其他电脑作为节点加入，手机与它配对。",
	"This device only remote-controls another computer's Hub, which runs the agents.":                   "这台设备只远程控制另一台电脑的 Hub，Agent 在那里运行。",
	// Settings › Phones & remote: the relay.
	"Phones & remote":                 "手机与远程",
	"Relay for phones away from home": "手机不在家时经中继连接",
	"End-to-end encrypted: the relay only forwards what it cannot read. Off: phones connect over the local network or Tailscale only, and get no push notifications.": "端到端加密：中继只转发它读不懂的内容。关闭后，手机只能通过局域网或 Tailscale 连接，也收不到推送通知。",
	// Devices › Pair a device: this app hosts the Hub.
	"The relay is off: the phone reaches this Hub on the same or a private network (Settings › Phones & remote).": "中继已关闭：手机需要在同一网络或私有网络中连接这个 Hub（设置 › 手机与远程）。",
	"Keep Paddock open until the device has paired.":                                                              "设备完成配对前，请保持 Paddock 打开。",
	// The phone's Me tab: the sample before pairing.
	"Try the sample":   "看看示例",
	"Leave the sample": "退出示例",
	// The session page: rewind to a message; context use in the header.
	"Rewind to here": "回退到这里",
	"Undo this message and everything after it":                                                                "撤销这条消息及之后的一切",
	"Rewind the conversation to this message? Files go back to before it; the later part is kept as a branch.": "把对话回退到这条消息？文件回到这条消息之前；之后的部分会作为分支保留。",
	"Context":                           "上下文",
	"{0} of {1} tokens of context used": "上下文已用 {0} / {1} tokens",
}
