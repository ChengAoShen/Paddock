package nui

// The Chinese of the Browser page's strings (pages/browser): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Browser": "浏览器",
		"A browser for your agents. Sign in once and they reuse it.": "Agent 专用浏览器，登录一次即可沿用",
		"Only on a desktop":                     "仅限桌面端",
		"It runs on the Hub's machine":          "它运行在 Hub 所在的机器上",
		"Open tabs":                             "打开的标签页",
		"Click a tab to show it in the browser": "点击标签页即可在浏览器中显示",
		"The browser is closed":                 "浏览器已关闭",
		"It opens when an agent needs it":       "Agent 需要时会自动打开",
		"No open tabs":                          "没有打开的标签页",
		"No browser found":                      "未找到浏览器",
		"Running":                               "运行中",
		"Not running":                           "未运行",
		"Install Chrome, Edge, Chromium or Brave, then come back": "请安装 Chrome、Edge、Chromium 或 Brave 后再回来",
		"Profile": "配置文件",
		"Its own profile, apart from your everyday browser": "独立配置，与日常浏览器分开",
		"Open browser":                "打开浏览器",
		"Bring to front":              "切换到前台",
		"Let agents use this browser": "允许 Agent 使用这个浏览器",
		"New conversations on this machine get browser tools. Needs Node.js.": "这台机器上的新对话可用浏览器工具，需要 Node.js",
		// The browser of a remote Hub's machine, and the viewer of one tab.
		"The agents' browser on {0}. Sign in once and they reuse it.":                                   "{0} 上的 Agent 专用浏览器，登录一次即可沿用",
		"The browser on {0} cannot be reached":                                                          "无法连接 {0} 上的浏览器",
		"{0} runs an older Paddock. Below is this machine's browser, which the Hub's agents don't use.": "{0} 的 Paddock 较旧。下面是这台机器的浏览器，Hub 上的 Agent 不用它。",
		"{0} has no Chrome, Edge, Chromium or Brave. Install one there.":                                "{0} 上没有 Chrome、Edge、Chromium 或 Brave，请装一个。",
		"{0} has no screen. Open a tab below to see it here.":                                           "{0} 没有屏幕，打开下面的标签页即可在这里查看。",
		"Its own profile on {0}. Logins stay there.":                                                    "{0} 上的独立配置，登录留在那里",
		"New conversations on {0} get browser tools. Needs Node.js there.":                              "{0} 上的新对话可用浏览器工具，需要 Node.js",
		"Click a tab to see and use it from here":                                                       "点击标签页，即可在这里查看并操作",
		"All tabs":              "所有标签页",
		"Press {0} in the page": "在页面中按下 {0}",
		"A tab on {0}. Click and type here as in the page.": "{0} 上的标签页，可直接点击和输入。",
		"The tab, shown from {0}":                           "来自 {0} 的标签页画面",
	} {
		zhNative[en] = zh
	}
}
