package nui

// The Chinese of the sidebar's tree, adding an agent under another and
// the conversation's member cards: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Member": "成员",
	} {
		zhNative[en] = zh
	}
}
