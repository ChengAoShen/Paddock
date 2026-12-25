package nui

// Chinese translations: the image viewer (kit/imageviewer.go, SPEC §11.1).
func init() {
	for en, zh := range map[string]string{
		"Only {0}":                 "只看：{0}",
		"Not archived":             "未归档",
		"Show all conversations":   "显示所有对话",
		"Image viewer":             "图片查看器",
		"Image preview":            "图片预览",
		"Image {0} of {1}":         "第 {0} 张，共 {1} 张",
		"Previous image":           "上一张图片",
		"Next image":               "下一张图片",
		"Thumbnails":               "缩略图",
		"Fit image":                "适应",
		"100%":                     "100%",
		"Open in Deliverables":     "在交付物中打开",
		"Could not copy the image": "没能复制这张图片",
		"Could not load the image": "这张图片没加载出来",
	} {
		zhNative[en] = zh
	}
}
