package nui

// The Chinese of the Library page's sync line, its Sync now button and
// the import preview's server check: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Sync now":                       "立即同步",
		"Synced to {0}":                  "已同步到 {0}",
		"{0}: no MCP":                    "{0} 不支持 MCP",
		"{0}: no skills":                 "{0} 不支持技能",
		"{0} keeps its own by this name": "{0} 里已有同名的，保留了它自己的",
		"not yet synced to {0}":          "还没同步到 {0}",
		"Not synced to any program yet":  "还没同步到任何 Agent",
		"; ":                             "；",
		"{0} tool":                       "{0} 个工具",
		"{0} tools":                      "{0} 个工具",
		"Did not start":                  "没能启动",
		"Started":                        "启动",
	} {
		zhNative[en] = zh
	}
}
