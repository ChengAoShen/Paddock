package nui

// The Chinese of the board's right column folded to its edge.
func init() {
	for en, zh := range map[string]string{
		"Fold approvals and team messages": "收起审批和团队消息",
		"Show approvals and team messages": "展开审批和团队消息",
	} {
		zhNative[en] = zh
	}
}
