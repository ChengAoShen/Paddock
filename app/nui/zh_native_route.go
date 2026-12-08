package nui

// zhNativeRoute are the Chinese of the strings that say how a session
// reaches its models (route.go), how an agent is set up to, and whose
// sign-in a Claude Code session began on.
var zhNativeRoute = map[string]string{
	"{0} accounts only":    "仅 {0} 账号",
	"Direct ({0} sign-in)": "直连（{0} 登录）",
	"Quota pool":           "额度池",
	"Through Paddock's gateway, on your own {0} accounts alone: when one runs out the next takes over. Its usage counts on those accounts in Subscriptions.":                             "经过 Paddock 网关，但只用你自己的 {0} 账号：一个用完就换下一个。用量计在订阅页的这些账号上。",
	"Talks to {0} itself on your own sign-in, not through Paddock's gateway: the pool does not route it and does not count its usage per session. It draws on that sign-in's own quota.": "用你自己的登录直接连 {0}，不经过 Paddock 网关：额度池不路由它，也不按会话统计它的用量。它消耗的是这个登录自己的额度。",
	"Through Paddock's gateway: routed to the pool's accounts, its usage counted per session.":                                                                                           "经过 Paddock 网关：路由到额度池的账号，按会话统计用量。",

	"Your own sign-in, also used outside the pool": "你自己的登录，池外也在用",
	"{0} conversations on it now":                  "现有 {0} 段对话在用",
	"1 conversation on it now":                     "现有 1 段对话在用",
	"1M context":                                   "1M 上下文",
	"Fast mode":                                    "快速模式",
	"Included for {0}":                             "{0} 已包含在套餐内",
	"Usage credits only for {0}, so the pool uses the standard window": "{0} 需额外用量额度，池子用标准窗口",
	"Fast mode for {0}": "{0} 可用快速模式",
	"usage credits":     "使用额外用量额度",
	"usage credits, once an owner turns it on": "使用额外用量额度，需所有者先开启",

	"another account":                                      "另一个账号",
	"Not sent: this conversation began as {0}":             "未发送：这段对话由 {0} 开始",
	"Signed in as {0}, but this conversation began as {1}": "当前登录 {0}，对话由 {1} 开始",
	"Started as {0}":                                       "开始时的账号：{0}",
	"Now signed in as {0}":                                 "当前登录：{0}",
	"This conversation began on another Claude account":    "这段对话是用另一个 Claude 账号开始的",
	"It began as {0}, but you are signed in as {1}. Your message is kept here, unsent.": "对话由 {0} 开始，你现在登录的是 {1}。消息已保留，未发出。",
	"It began as {0}, but you are signed in as {1}. Nothing is sent until you choose.":  "对话由 {0} 开始，你现在登录的是 {1}。选择前不会发送。",
	"Open in terminal to choose":                                       "在终端中打开并选择",
	"Claude Code asks which account to use":                            "Claude Code 会询问用哪个账号",
	"Continue in a copy":                                               "在副本中继续",
	"A new conversation on your current account, with this transcript": "用当前账号开新对话，带上这段记录",
	"Send the kept message again":                                      "重新发送保留的消息",
	"Or sign in to {0} again with claude /login, then press Retry.":    "或用 claude /login 重新登录 {0}，再点“重试”。",
	"Models through":                                                   "模型经由",
	"Direct sign-in":                                                   "直连登录",
	"Through the gateway, but only on your own {0} accounts: when one runs out the next takes over. No other vendor is used.":                    "经过网关，但只用你自己的 {0} 账号：一个用完就换下一个。不会用到别家厂商。",
	"Skips the gateway: the agent's own sign-in, as if Paddock weren't there. No routing, no switching accounts, usage not counted per session.": "不经过网关：用 Agent 自己的登录，就像没有 Paddock 一样。不路由，不切换账号，也不按会话统计用量。",
	"Through the gateway: routed to the pool's accounts and models, switching when one runs out.":                                                "经过网关：路由到额度池的账号和模型，一个用完就换下一个。",

	"Quota pool · {0}":                       "额度池 · {0}",
	"Pick the model it starts with.":         "选一个它启动时用的模型。",
	"Add more accounts under Subscriptions.": "可在“订阅”中添加更多账号。",
}

func init() {
	for k, v := range zhNativeRoute {
		zhNative[k] = v
	}
}
