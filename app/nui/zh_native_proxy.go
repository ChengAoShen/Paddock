package nui

// The Chinese of Settings › Network, this machine's network proxy
// (pages/settings/network.go): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Network proxy":                   "网络代理",
		"Follow the system":               "跟随系统",
		"None":                            "不使用",
		"Custom":                          "自定义",
		"Address":                         "地址",
		"No proxy for":                    "不走代理的地址",
		"Following the system: using {0}": "跟随系统：正在用 {0}",
		"Following the system: no proxy":  "跟随系统：没有代理",
		"Using {0}":                       "正在用 {0}",
		"No proxy":                        "没有代理",
		"PAC files are not supported":     "PAC 不支持",
		"Test the connection":             "测试连接",
		"{0}: reachable · {1} ms":         "{0}：连得上 · {1} 毫秒",
		"{0}: {1}":                        "{0}：{1}",
		"Not saved: {0}":                  "没有保存：{0}",
		"This sets this machine's proxy. The Hub's own is set on the Hub.":                      "这里设的是本机的代理；Hub 的代理在 Hub 上设置。",
		"Claude Code does not support SOCKS proxies: use an http:// address if you use Claude.": "Claude Code 不支持 SOCKS 代理：要用 Claude 请填 http:// 地址。",
		// netproxy.Why
		"The proxy refused the user name or password": "代理不接受这个用户名或密码",
		"The proxy's address was not found":           "找不到代理的地址",
		"Cannot connect to the proxy":                 "连不上代理",
		"The address was not found":                   "找不到这个地址",
		"No answer in time":                           "超时没有回应",
		"The connection was refused":                  "连接被拒绝",
		"The secure connection failed":                "安全连接失败",
		"The proxy failed":                            "代理出错",
		"The connection failed":                       "连接失败",
		"The request failed":                          "请求失败",
		"Not an address":                              "不是有效的地址",
	} {
		zhNative[en] = zh
	}
}
