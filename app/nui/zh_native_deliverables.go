package nui

// Chinese translations: the deliverables' viewer, media and file links.
func init() {
	for en, zh := range map[string]string{
		"Send to an agent":             "发给某个 Agent",
		"Copy contents":                "复制内容",
		"Deliverable: {0}":             "交付物：{0}",
		"This file is not text":        "这个文件不是文本",
		"This file can't be previewed": "这个文件无法预览",
		"Plays in the system's player": "用系统播放器播放",
		"Downloading…":                 "正在下载…",
		"No such page":                 "没有这个页面",
		"{0} is not on this device":    "{0} 不在这台设备上",
		"No such file: {0}":            "没有这个文件：{0}",
	} {
		zhNative[en] = zh
	}
}
