package nui

// The Chinese of the conversation while an agent works (session page:
// strips.go, turns.go): the working line, the strips above the composer,
// a finished turn folded, a message's send state: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"{0} s":                            "{0} 秒",
		"{0} min":                          "{0} 分钟",
		"{0} min {1} s":                    "{0} 分 {1} 秒",
		"{0} h {1} min":                    "{0} 小时 {1} 分",
		"Working for {0}":                  "已工作 {0}",
		"Running {0}":                      "正在运行 {0}",
		"Thinking…":                        "正在思考",
		"Writing…":                         "正在回复",
		"{0} · retrying in {1} ({2})":      "{0} · {1}后重试（{2}）",
		"{0} · retrying ({1})":             "{0} · 正在重试（{1}）",
	} {
		zhNative[en] = zh
	}
}
