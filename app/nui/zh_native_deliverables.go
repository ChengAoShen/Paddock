package nui

// Chinese translations: the deliverables' viewer, media and file links.
func init() {
	for en, zh := range map[string]string{
		"Send to an agent":      "发给某个 Agent",
		"Copy contents":         "复制内容",
		"Deliverable: {0}":      "交付物：{0}",
		"This file is not text": "这个文件不是文本",
	} {
		zhNative[en] = zh
	}
}
