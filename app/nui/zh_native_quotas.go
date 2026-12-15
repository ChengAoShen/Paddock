package nui

// Chinese translations: the Quotas page as one page (accounts, how one is
// chosen, borrowing, where requests go), direct conversations' accounts,
// and the model picker's two parts (0.0.22).
func init() {
	for en, zh := range map[string]string{
		// the Quotas page
		"Accounts and usage":       "账号和用量",
		"How accounts are chosen":  "怎么挑账号",
		"Borrowing across vendors": "跨厂商借用",
		"For your own conversations, direct, and for those through the gateway alike":                                               "直连的对话和经网关的对话都按它挑",
		"A conversation that picks another vendor's model, or an automatic group, goes through the gateway, on the same accounts":   "对话选了别家的模型或自动分组时，经过网关，用的还是这些账号",
		"Conversation → model → account; direct conversations go straight to their account":                                         "对话 → 模型 → 账号；直连的对话直接连到它的账号",
		"Every account in one list: your own conversations use them direct, and the gateway borrows them for other vendors' models": "所有账号在一个列表里：对话直连时用它们，网关借用别家模型时也用它们",
		"API keys, coding plans and local models":                                                                                   "API Key、Coding Plan 和本地模型",
		"One sign-in per machine":        "一台机器只有一个登录",
		"New conversations take turns":   "新对话轮流用",
		"{0}, the program's own sign-in": "{0}（程序自己的登录）",
		"Each new conversation starts on the next account; one that runs out waits for its own account, as this program cannot move a conversation": "每个新对话从下一个账号开始；用完的对话等它自己的账号恢复，因为这个程序不能把对话换到别的账号",
		"Paddock makes a new folder for this account and runs {0} in a terminal with it. Sign in there.":                                            "Paddock 为这个账号建一个新目录，在终端里用它运行 {0}。在终端里登录。",
		"Sign in in the terminal that opened":                          "在打开的终端里登录",
		"Open the terminal again":                                      "再次打开终端",
		"On the Hub's computer, run this in a terminal and sign in:":   "在 Hub 所在的电脑上，在终端里运行这一行并登录：",
		"When {0} opens, type {1}":                                     "{0} 打开后，输入 {1}",
		"This closes by itself once the program has saved the sign-in": "程序保存登录后，这里会自己关上",
		"Antigravity keeps one sign-in on a machine: its direct conversations use this machine's own login": "Antigravity 一台机器只有一个登录：直连的对话用本机登录",
		"Move to the next when one runs out": "用完自动换下一个",
		"When an account runs out, its conversations move to the next one at the end of the turn and go on": "一个账号用完后，它上面的对话在这一轮结束时换到下一个账号，接着做",
		"{0}'s pool, shared by every machine": "{0} 上的额度池，所有机器共用",
		"Own login":                           "本机登录",
		"Next conversation uses: {0}":         "下一个对话会用：{0}",
		"Next conversation uses: {0} ({1})":   "下一个对话会用：{0}（{1}）",
		"All {0} accounts are used up":        "所有 {0} 账号都用完了",
		"All {0} accounts are used up; back at {1}, then conversations go on by themselves": "所有 {0} 账号都用完了，{1} 恢复，到点自动继续",
		"resets {0}": "{0} 重置",
		"Accounts close to their reset and with much left go first; a week over 85% is kept for heavy work": "快到重置、又剩得多的先用；周额度用了 85% 以上的留给重活",
		"Even pace":                          "均匀续航",
		"Each account lasts until it renews": "每个账号都撑到重置",
		"In my order":                        "按我排的顺序",
		"Use first, then normal, then use last; the next only when one runs out": "先用、正常、最后用依次来；用完一个才换下一个",
		"Each new conversation starts on the next account":                       "每个新对话从下一个账号开始",
		"Next: {0}": "下一个：{0}",
		// the flow
		"Direct: the conversation talks to the vendor itself on this account, not through the gateway. Its usage shows on the account.": "直连：对话用这个账号直接连厂商，不经过网关。用量显示在账号上。",
		// how a conversation reaches its models
		"Via gateway": "经网关",
		"via gateway": "经网关",
		"Talks to {0} itself on one of your accounts, the next when one runs out":                                      "用你的一个 {0} 账号直接连厂商，用完换下一个",
		"Another vendor's model or a group: through the gateway, on the same accounts, usage counted per conversation": "别家的模型或分组：经过网关，用的还是这些账号，用量按对话记",
		"By model":         "按模型",
		"Direct, by model": "直连，按模型",
		"Its own models direct, on your {0} accounts, the next when one runs out; other vendors' models through the gateway": "自家的模型直连，用你的 {0} 账号，用完换下一个；别家的模型经网关",
		"Its own models direct, on this machine's sign-in; other vendors' models through the gateway":                        "自家的模型直连，用本机登录；别家的模型经网关",
		// the model picker
		"Own (direct)":                "自家（直连）",
		"Other vendors (via gateway)": "别家（经网关）",
		// the account chip and the lines in a conversation
		"{0} {1}% left":         "{0} 剩 {1}%",
		"week":                  "周",
		"pinned":                "固定",
		"Next turn: {0}":        "下一轮换到 {0}",
		"Keep {0}":              "固定用 {0}",
		"allowance":             "额度",
		"5-hour allowance":      "5 小时额度",
		"weekly allowance":      "周额度",
		"Moved from {0} to {1}": "已从 {0} 换到 {1}",
		"Moved from {0} to {1} ({0}'s {2} is used up)":                                                            "已从 {0} 换到 {1}（{0} 的{2}用完）",
		"Moved from {0} to {1} ({0}'s {2} is used up, back at {3})":                                               "已从 {0} 换到 {1}（{0} 的{2}用完，{3} 恢复）",
		"Allowance is back: moved to {0}":                                                                         "额度恢复了，已换到 {0}",
		"{0} could not go on with this conversation: going on through the gateway, on the same vendor's accounts": "{0} 接不上这个对话：改成经网关，用同一家的账号接着做",
		"Moved to {0} (via gateway)":                                                                              "已换到 {0}（经网关）",
		"Moved to {0} (direct, on {1})":                                                                           "已换到 {0}（直连，用 {1}）",
	} {
		zhNative[en] = zh
	}
}
