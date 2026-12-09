package nui

import "regexp"

// agentd refusing a program the pool would not reach (agentd's unwired).
func init() {
	agentdPatterns = append(agentdPatterns, struct {
		re *regexp.Regexp
		zh string
	}{regexp.MustCompile(`^(.+) is not wired to the quota pool yet: wire it on the Agent programs page, or choose its own sign-in$`),
		"${1} 还没有接入额度池：在 Agent 程序页接入，或选择用它自己的登录"})
}
