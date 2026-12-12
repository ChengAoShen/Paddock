package nui

// The sidebar's page entries and More (nav_pages.go).
func init() {
	for en, zh := range map[string]string{
		"Restore default":                 "恢复默认",
		"Pin to sidebar":                  "放到外面",
		"Tuck into More":                  "收进更多",
		"{0} machines offline or failing": "{0} 台机器离线或出错",
	} {
		zhNative[en] = zh
	}
}
