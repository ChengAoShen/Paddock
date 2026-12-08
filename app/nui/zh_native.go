package nui

// zhNative are the Chinese of strings added since the web pages (whose
// strings are in zh_gen.go).
var zhNative = map[string]string{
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
}
