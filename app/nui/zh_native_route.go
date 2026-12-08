package nui

// zhNativeRoute are the Chinese of the strings that say how a session
// reaches its models (route.go), how an agent is set up to, and whose
// sign-in a Claude Code session began on.
var zhNativeRoute = map[string]string{
	"{0} accounts only":    "仅 {0} 账号",
	"Direct ({0} sign-in)": "直连（{0} 登录）",
	"Quota pool":           "额度池",
	"Uses your own {0} sign-in, not the pool":                                             "用你自己的 {0} 登录，不走额度池",
	"Uses the pool's accounts, usage counted per conversation":                            "使用额度池的账号，按对话统计用量",
	"The same sign-in you use outside Paddock":                                            "和你在 Paddock 之外用的是同一个登录",
	"This is {0}'s own sign-in on {1}. Using {0} outside Paddock uses up the same quota.": "这是 {1} 上 {0} 自己的登录。在 Paddock 之外使用 {0}，消耗的是同一份额度。",
	"{0} conversations on it now":                                                         "现有 {0} 段对话在用",
	"1 conversation on it now":                                                            "现有 1 段对话在用",
	"1M context":                                                                          "1M 上下文",
	"Fast mode":                                                                           "快速模式",
	"Included for {0}":                                                                    "{0} 已包含在套餐内",
	"Usage credits only for {0}, so the pool uses the standard window":                    "{0} 需额外用量额度，池子用标准窗口",
	"Fast mode for {0}":                                                                   "{0} 可用快速模式",
	"usage credits":                                                                       "使用额外用量额度",
	"usage credits, once an owner turns it on":                                            "使用额外用量额度，需所有者先开启",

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
	"Only your own {0} accounts, the next when one runs out":           "只用你的 {0} 账号，用完换下一个",
	"Uses its own sign-in, not the pool":                               "用它自己的登录，不走额度池",
	"Uses the pool, switching when an account runs out":                "使用额度池，账号用完自动切换",
	"Quota pool · {0}":                                                 "额度池 · {0}",
	"Pick the model it starts with.":                                   "选一个它启动时用的模型。",
	"Add more accounts under Subscriptions.":                           "可在“订阅”中添加更多账号。",
}

func init() {
	for k, v := range zhNativeRoute {
		zhNative[k] = v
	}
}
