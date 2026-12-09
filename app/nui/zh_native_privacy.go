package nui

// The Chinese of Settings › Privacy (masking secrets, sharing the pool on
// the local network) and the conversation's "N masked": added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Mask secrets": "遮盖密钥",
		"Keys and tokens go to vendors as placeholders and come back before a tool runs; logs and exports are always masked.": "密钥和令牌以占位符发给厂商，工具运行前换回；日志和导出始终遮盖。",
		"{0} masked": "已遮盖 {0} 处",
		"{0} secrets went to the vendor as placeholders (Settings › Privacy)": "{0} 个密钥以占位符发给了厂商（设置 › 隐私）",
	} {
		zhNative[en] = zh
	}
}
