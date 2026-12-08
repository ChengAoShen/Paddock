package nui

// The Chinese of the strings for working against a remote Hub (agent
// programs across machines, forwarded ports, the Hub's browser, folders
// on the Hub): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"This Hub's Paddock is older than this app and cannot do this yet. Update Paddock on the Hub.": "这个 Hub 上的 Paddock 比本应用旧，暂时做不了这件事。请在 Hub 上更新 Paddock。",
		// Agent programs › Devices.
		"Programs":    "程序",
		"connecting…": "连接中…",
		"Unknown":     "未知",
		"Installed":   "已安装",
		"Offline: what it has installed is unknown.": "离线：不清楚它装了什么。",
	} {
		zhNative[en] = zh
	}
}
