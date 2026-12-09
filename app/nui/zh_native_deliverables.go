package nui

// The Chinese of the Deliverables page's kinds, the Hub's own titles and
// a presented link: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Document":       "文档",
		"Code":           "代码",
		"Link":           "网址",
		"Web page":       "网页",
		"Screenshot":     "截图",
		"This is a link": "这是一个网址",
		"Paddock keeps no copy of a web page. Open it in the browser.": "Paddock 不保存网页的副本，请在浏览器中打开。",
		"Open in browser": "在浏览器中打开",
	} {
		zhNative[en] = zh
	}
}
