package nui

// zhNativeRoute are the Chinese of the strings that say how a session
// reaches its models (route.go), how an agent is set up to, and whose
// sign-in a Claude Code session began on.
var zhNativeRoute = map[string]string{
	"{0} accounts only":    "仅 {0} 账号",
	"Direct ({0} sign-in)": "直连（{0} 登录）",
	"Quota pool":           "额度池",
	"Through Paddock's gateway, on your own {0} accounts alone: when one runs out the next takes over. Its usage counts on those accounts in Quotas.":                                    "经过 Paddock 网关，但只用你自己的 {0} 账号：一个用完就换下一个。用量计在额度页的这些账号上。",
	"Talks to {0} itself on your own sign-in, not through Paddock's gateway: the pool does not route it and does not count its usage per session. It draws on that sign-in's own quota.": "用你自己的登录直接连 {0}，不经过 Paddock 网关：额度池不路由它，也不按会话统计它的用量。它消耗的是这个登录自己的额度。",
	"Through Paddock's gateway: routed to the pool's accounts, its usage counted per session.":                                                                                           "经过 Paddock 网关：路由到额度池的账号，按会话统计用量。",

	"Your own sign-in: direct sessions and your own agents draw on it too, beside the pool.": "你自己的登录：直连会话和你自己运行的智能体也在用它，额度池之外。",

	"Models through": "模型经由",
	"Direct sign-in": "直连登录",
	"Through the gateway, but only on your own {0} accounts: when one runs out the next takes over. No other vendor is used.":                    "经过网关，但只用你自己的 {0} 账号：一个用完就换下一个。不会用到别家厂商。",
	"Skips the gateway: the agent's own sign-in, as if Paddock weren't there. No routing, no switching accounts, usage not counted per session.": "不经过网关：用智能体自己的登录，就像没有 Paddock 一样。不路由，不切换账号，也不按会话统计用量。",
	"Through the gateway: routed to the pool's accounts and models, switching when one runs out.":                                                "经过网关：路由到额度池的账号和模型，一个用完就换下一个。",
}

func init() {
	for k, v := range zhNativeRoute {
		zhNative[k] = v
	}
}
