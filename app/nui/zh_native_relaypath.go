package nui

// The Chinese of how a device reaches its Hub, and of the relay's daily
// limit: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Direct (LAN)":              "直连（局域网）",
		"Through the relay":         "经由中继",
		"relay limit reached today": "今日中继额度已用完",
	} {
		zhNative[en] = zh
	}
}
