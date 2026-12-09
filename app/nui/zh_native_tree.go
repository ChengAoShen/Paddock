package nui

// The Chinese of the sidebar's tree, adding an agent under another and
// the conversation's member cards: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Member":                               "成员",
		"Add an agent under it…":               "在它下面添加 Agent…",
		"It works under {0} and reports to it": "它在 {0} 下面工作，并向它汇报",
		"{0} under it":                         "下面有 {0} 个",
	} {
		zhNative[en] = zh
	}
}
