package nui

// The sidebar's page entries and their groups (nav_pages.go); "Work",
// "Plan", "Show all" and "Hub offline" are translated elsewhere.
func init() {
	for en, zh := range map[string]string{
		"Resources":                       "资源",
		"Quotas":                          "额度",
		"Routing":                         "路由",
		"Restore default":                 "恢复默认",
		"Hide from sidebar":               "从侧栏隐藏",
		"Show hidden ({0})":               "显示隐藏的项（{0}）",
		"{0} machines offline or failing": "{0} 台机器离线或有问题",
		"Pinned to the top":               "固定在最上面",
		"{0} ×{1}":                        "{0} ×{1}",
	} {
		zhNative[en] = zh
	}
}
