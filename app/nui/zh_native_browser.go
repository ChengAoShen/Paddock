package nui

// The Chinese of the Browser page's strings (pages/browser): added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Browser": "浏览器",
		"A browser just for your agents. Sign in to sites here once; agents reuse the logins.": "专供 Agent 使用的浏览器。在这里登录一次网站，Agent 就能沿用这些登录。",
		"Only on a computer": "仅限电脑",
		"Agents' browser runs on the computer that hosts the Hub.": "Agent 的浏览器运行在托管 Hub 的电脑上。",
		"Open tabs":                             "打开的标签页",
		"Click a tab to show it in the browser": "点击标签页即可在浏览器中显示",
		"The browser is closed":                 "浏览器已关闭",
		"It opens by itself when an agent needs it, or click Open browser.": "Agent 需要时会自动打开，也可以点击“打开浏览器”。",
		"No open tabs":     "没有打开的标签页",
		"No browser found": "未找到浏览器",
		"Running":          "运行中",
		"Not running":      "未运行",
		"Install Google Chrome, Microsoft Edge, Chromium or Brave, then come back here.": "请安装 Google Chrome、Microsoft Edge、Chromium 或 Brave，然后回到这里。",
		"Profile": "配置文件",
		"Its own profile, apart from your everyday browser. Logins stay after it closes.": "使用独立的配置文件，与你平时用的浏览器分开。关闭后登录状态仍会保留。",
		"Open browser":                "打开浏览器",
		"Bring to front":              "切换到前台",
		"Let agents use this browser": "允许 Agent 使用这个浏览器",
		"New conversations on this computer get browser tools. Needs Node.js.": "这台电脑上新建的对话会获得浏览器工具。需要安装 Node.js。",
		// The browser of a remote Hub's machine, and the viewer of one tab.
		"The agents' browser on {0}. Sign in to sites there once; agents reuse the logins.": "{0} 上专供 Agent 使用的浏览器。在那里登录一次网站，Agent 就能沿用这些登录。",
		"The browser on {0} cannot be reached":                                              "无法连接 {0} 上的浏览器",
		"{0} runs an older Paddock that does not show its browser to other devices. Below is this computer's browser, which the Hub's agents do not use.": "{0} 上的 Paddock 版本较旧，还不能把它的浏览器显示给其他设备。下面是这台电脑的浏览器，Hub 上的 Agent 并不使用它。",
		"No Chrome, Edge, Chromium or Brave is installed on {0}. Install one there to let agents use a browser.":                                          "{0} 上没有安装 Chrome、Edge、Chromium 或 Brave。请在那台机器上安装一个，Agent 才能使用浏览器。",
		"{0} has no screen, so the browser runs there without a window. Open a tab below to see it and sign in to sites from here.":                       "{0} 没有屏幕，浏览器在那里以无窗口方式运行。打开下面的标签页，就能在这里查看并登录网站。",
		"Its own profile on {0}. Logins stay there: only pictures of its tabs come to this device.":                                                       "使用 {0} 上独立的配置文件。登录状态留在那里：传到这台设备的只有标签页的画面。",
		"New conversations on {0} get browser tools. Needs Node.js there.":                                                                                "{0} 上新建的对话会获得浏览器工具。那台机器需要安装 Node.js。",
		"Click a tab to see and use it from here": "点击标签页，即可在这里查看并操作",
		"All tabs":              "所有标签页",
		"Press {0} in the page": "在页面中按下 {0}",
		"A tab of the agents' browser on {0}. Click and type here as in the page: only its picture comes to this computer, and what you type goes into the page there.": "这是 {0} 上 Agent 浏览器的一个标签页。像在页面里一样点击和输入即可：传到这台电脑的只有画面，你输入的内容会进入那边的页面。",
		"The tab, shown from {0}": "来自 {0} 的标签页画面",
	} {
		zhNative[en] = zh
	}
}
