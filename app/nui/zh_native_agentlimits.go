package nui

// The Chinese of what the Agent programs page says a program cannot do
// under Paddock: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Wired to the pool; use it from its own app, not as a session here": "已接入额度池；请在它自己的应用里用，这里不能开对话",
		"Needs {0}":                             "需要 {0}",
		"No team tools: it refuses MCP servers": "没有团队工具：它不接受 MCP 服务器",
		"Changes files without asking: it has no ask-first mode":           "不会先询问就改文件：它没有“改动前询问”的模式",
		"{0} does not ask before changes. Use it only where that is fine.": "{0} 不会在改动前询问。只在可以接受的地方用它。",
		"a Factory account (run droid once and sign in)":                   "Factory 账号（先运行一次 droid 并登录）",
		"a Qoder account (run qodercli and use /login)":                    "Qoder 账号（运行 qodercli 并用 /login 登录）",
		// what a program does under Paddock (Program.Can)
		"Diffs":                  "差异",
		"Model switch":           "原地换模型",
		"Team tools":             "团队工具",
		"no {0}":                 "没有{0}",
		"All of it: {0}":         "全部可用：{0}",
		"{0}; {1}":               "{0}；{1}",
		"{0} (checked with {1})": "{0}（在 {1} 上验证）",
	} {
		zhNative[en] = zh
	}
}
