package nui

// The Chinese of what the Agent programs page says a program cannot do
// under Paddock: added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Wired to the pool; use it from its own app, not as a session here": "已接入额度池；请在它自己的应用里用，这里不能开对话",
		"Needs {0}":                                      "需要 {0}",
		"No team tools: it refuses MCP servers":          "没有团队工具：它不接受 MCP 服务器",
		"a Factory account (run droid once and sign in)": "Factory 账号（先运行一次 droid 并登录）",
		"a Qoder account (run qodercli and use /login)":  "Qoder 账号（运行 qodercli 并用 /login 登录）",
	} {
		zhNative[en] = zh
	}
}
