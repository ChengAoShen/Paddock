package nui

// The Chinese of the 0.0.8 pages pass (settings' idle row and plain error
// words, the session page's small things): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Default (recommended)":               "默认（推荐）",
		"At API prices":                       "按 API 价折算",
		"Never":                               "从不",
		"{0} hours":                           "{0} 小时",
		"Sleep a member after it is idle for": "成员空闲多久后休眠",
		"A finished member sleeps and wakes when it gets a message.": "做完的成员会休眠，收到消息时再醒来。",
		"Shown once the Hub answers.":                                "Hub 有回应后显示。",
		"The rules show once the Hub answers.":                       "Hub 有回应后显示规则。",
	} {
		zhNative[en] = zh
	}
}
