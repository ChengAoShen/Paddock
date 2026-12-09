package nui

// The Chinese of the conversation columns (Open beside) and the agent
// tree folded to a rail: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Open beside":                      "在旁边打开",
		"In a column of its own · ⌘-click": "在单独一栏打开 · ⌘-点击",
		"Fold the agent tree · ⌥⌘T":        "收起 Agent 树 · ⌥⌘T",
		"Unfold the agent tree · ⌥⌘T":      "展开 Agent 树 · ⌥⌘T",
	} {
		zhNative[en] = zh
	}
}
