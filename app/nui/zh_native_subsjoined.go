package nui

// The Chinese of the Subscriptions page's usage note (a card the Hub has
// no usage for says why; windows kept from before a restart say their
// age): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"{0} cannot read this account's usage: {1}": "{0} 读不到这个账号的用量：{1}",
		"{0} is reading this account's usage.":      "{0} 正在读取这个账号的用量。",
		"Last read {0}":                             "上次读取：{0}",
		"Read every account's usage again now":      "现在重新读取每个账号的用量",
		"Reading usage…":                            "正在读取用量…",
	} {
		zhNative[en] = zh
	}
}
