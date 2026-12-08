package nui

// The Chinese of the Browser page's strings (pages/browser): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Browser": "浏览器",
		"A browser just for your agents. Sign in to sites here once; agents reuse the logins.": "专供智能体使用的浏览器。在这里登录一次网站，智能体就能沿用这些登录。",
		"Only on a computer": "仅限电脑",
		"Agents' browser runs on the computer that hosts the Hub.": "智能体的浏览器运行在托管 Hub 的电脑上。",
		"Open tabs":                             "打开的标签页",
		"Click a tab to show it in the browser": "点击标签页即可在浏览器中显示",
		"The browser is closed":                 "浏览器已关闭",
		"It opens by itself when an agent needs it, or click Open browser.": "智能体需要时会自动打开，也可以点击“打开浏览器”。",
		"No open tabs":     "没有打开的标签页",
		"No browser found": "未找到浏览器",
		"Running":          "运行中",
		"Not running":      "未运行",
		"Install Google Chrome, Microsoft Edge, Chromium or Brave, then come back here.": "请安装 Google Chrome、Microsoft Edge、Chromium 或 Brave，然后回到这里。",
		"Profile": "配置文件",
		"Its own profile, apart from your everyday browser. Logins stay after it closes.": "使用独立的配置文件，与你平时用的浏览器分开。关闭后登录状态仍会保留。",
		"Open browser":                "打开浏览器",
		"Bring to front":              "切换到前台",
		"Let agents use this browser": "允许智能体使用这个浏览器",
		"New conversations on this computer get browser tools. Needs Node.js.": "这台电脑上新建的对话会获得浏览器工具。需要安装 Node.js。",
	} {
		zhNative[en] = zh
	}
}
