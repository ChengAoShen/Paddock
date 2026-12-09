package nui

// The Chinese of the lines about the tools a conversation has: the team's
// tools given to a program started again for them, the browser attached.
func init() {
	for en, zh := range map[string]string{
		"Team tools connected": "已为它接上团队工具",
	} {
		zhNative[en] = zh
	}
}
