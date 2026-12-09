package nui

// The Chinese of Settings › Privacy (masking secrets, sharing the pool on
// the local network), the conversation's "N masked" and a borrowed pool's
// card in Subscriptions: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Mask secrets": "遮盖密钥",
		"Keys and tokens go to vendors as placeholders and come back before a tool runs; logs and exports are always masked.": "密钥和令牌以占位符发给厂商，工具运行前换回；日志和导出始终遮盖。",
		"{0} masked": "已遮盖 {0} 处",
		"{0} secrets went to the vendor as placeholders (Settings › Privacy)": "{0} 个密钥以占位符发给了厂商（设置 › 隐私）",

		"Paddock on machines you add here uses this pool through this machine; the keys never leave it.": "在这里添加的机器上的 Paddock 经本机使用这个额度池，密钥不离开本机。",
		"Waiting for this machine's Hub to listen":                                                       "等待本机的 Hub 开始监听",
		"Listening on {0}": "正在 {0} 上监听",
		"Port {0} is used by another program; sharing did not start": "端口 {0} 被别的程序占用，没有开始共享",
		"Sharing stopped: {0}": "共享已停止：{0}",
		"Sharing a subscription beyond its owner may be against the provider's terms.": "把订阅给本人以外的人使用，可能违反厂商的条款。",
		"On the other machine, paste the code in Settings › Privacy.":                  "在另一台机器的 设置 › 隐私 里粘贴这个代码。",
		"Show a code":                    "显示代码",
		"No machine uses this pool yet.": "还没有机器使用这个额度池。",
		"Today {0} requests, {1} tokens · {2} requests in all": "今天 {0} 次请求、{1} token · 共 {2} 次请求",
		"A day at most":              "每天最多",
		"No request limit":           "请求不限",
		"No token limit":             "token 不限",
		"Use another machine's pool": "使用另一台机器的额度池",
		"Its subscriptions are used after this machine's own.": "先用本机的订阅，再用它的。",
		"Paste the code the other machine shows":               "粘贴另一台机器显示的代码",
		"From {0}":                                             "来自 {0}",
		"{0} models":                                           "{0} 个模型",
		"Before this machine's own":                            "先于本机订阅",
		"Another machine's pool, on the local network":         "局域网内另一台机器的额度池",
		"Its subscriptions' usage shows on {0}.":               "它的订阅用量显示在 {0} 上。",
	} {
		zhNative[en] = zh
	}
}
