package nui

// The Chinese of the machine cards on Devices › Machines (0.0.9): added
// to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Update available": "可更新",
		"It runs {0}; the Hub runs {1}. Update Paddock on it.": "它运行 {0}，Hub 运行 {1}。请在它上面更新 Paddock。",
		"{0} conversation running":                             "{0} 段对话在运行",
		"{0} conversations running":                            "{0} 段对话在运行",
		"CPU load {0}%":                                        "CPU 负载 {0}%",
		"Show details":                                         "展开详情",
		"{0} in all":                                           "共 {0} 个",
		"Background service {0}":                               "后台服务 {0}",
		"Remove…":                                              "移除…",
	} {
		zhNative[en] = zh
	}
}
