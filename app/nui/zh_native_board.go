package nui

// The Chinese of strings only the native board has (its toolbar folded
// for a narrow window, the right panel's grip): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Attention": "需关注",
		"Recent":    "最近",
		"Resize":    "调整宽度",
		"Filters":   "筛选",
	} {
		zhNative[en] = zh
	}
}
