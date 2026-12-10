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
		// 0.0.8: the control row, the card's menu, rename and remove.
		"Documents":                            "文档",
		"Code and patches":                     "代码与补丁",
		"Images":                               "图片",
		"Spreadsheets and data":                "数据表格",
		"Web pages":                            "网页",
		"All types":                            "全部类型",
		"All conversations":                    "全部对话",
		"Search by name":                       "搜索名称",
		"Other files":                          "其他文件",
		"Files tools wrote, images from tools": "工具写的文件、工具产生的图片",
		"File gone":                            "原文件已不在",
		"{0} versions":                         "{0} 个版本",
		"Nothing matches these filters":        "没有符合筛选的交付物",
		"No agent has presented a file yet":    "还没有 Agent 正式交付文件",
		"Files tools wrote are under Other files":            "工具写的文件在“其他文件”里",
		"The original file is gone; this is the saved copy.": "原文件已不在，显示的是保存的副本",
		"Web pages open in the browser.":                     "网页在浏览器中打开。",
		"Show in Finder":                                     "在 Finder 中显示",
		"Show in folder":                                     "在文件夹中显示",
		"Copy path":                                          "复制路径",
		"Open its conversation":                              "打开产生它的对话",
		"Download":                                           "下载",
		"Remove from list":                                   "从列表移除",
		"The file is not deleted":                            "文件不会被删除",
		"Removed from the list. The file is not deleted.":    "已从列表移除，文件没有删除。",
		"Undo": "撤销",
		"Only changes the name shown here, not the file.": "只改这里显示的名字，不改文件。",
	} {
		zhNative[en] = zh
	}
}
