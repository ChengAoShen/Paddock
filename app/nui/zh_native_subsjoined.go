package nui

// The Chinese of the Subscriptions page's usage note (a card the Hub has
// no usage for says why): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"{0} cannot read this account's usage: {1}":                               "{0} 读不到这个账号的用量：{1}",
		"{0} has not read this account's usage yet; it reads it every 5 minutes.": "{0} 还没读到这个账号的用量，每 5 分钟读一次。",
	} {
		zhNative[en] = zh
	}
}
