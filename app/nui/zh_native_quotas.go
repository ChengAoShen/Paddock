package nui

// Chinese translations: the Quotas page as one page (accounts, how one is
// chosen, borrowing, where requests go), direct conversations' accounts,
// and the model picker's two parts (0.0.22).
func init() {
	for en, zh := range map[string]string{
		// the Quotas page
		"{0}'s pool, shared by every machine": "{0} 上的额度池，所有机器共用",
		"Own login":                           "本机登录",
		// the flow
		// how a conversation reaches its models
		// the model picker
		"Its own models":                     "自家模型",
		"Other vendors' models (quota pool)": "别家模型（额度池）",
		// the account chip and the lines in a conversation
		"week":                  "周",
		"pinned":                "固定",
		"allowance":             "额度",
		"5-hour allowance":      "5 小时额度",
		"weekly allowance":      "周额度",
		"Moved from {0} to {1}": "已从 {0} 换到 {1}",
		"Moved from {0} to {1} ({0}'s {2} is used up)":                                                               "已从 {0} 换到 {1}（{0} 的{2}用完）",
		"Moved from {0} to {1} ({0}'s {2} is used up, back at {3})":                                                  "已从 {0} 换到 {1}（{0} 的{2}用完，{3} 恢复）",
		"Allowance is back: moved to {0}":                                                                            "额度恢复了，已换到 {0}",
		"{0} could not go on with this conversation: going on through the quota pool, on the same vendor's accounts": "{0} 接不上这个对话：改走额度池，用同一家的账号接着做",
		"Moved to {0} (quota pool)":                                                                                  "已换到 {0}（额度池）",
		"Moved to {0} (on {1})":                                                                                      "已换到 {0}（用 {1}）",
		"Found on this machine":                                                                                      "本机识别到的",
		"Added through Paddock":                                                                                      "通过 Paddock 加入的",
		"All your subscriptions and keys in one pool. When one runs out, the next takes over.":                       "所有订阅和密钥合成一个额度池，一个用完自动换下一个",
		"Account order":                         "账号顺序",
		"{0}: {1} accounts take turns":          "{0}：{1} 个账号轮换",
		"5h average left":                       "5 小时平均剩余",
		"Week average left":                     "本周平均剩余",
		"Tightest":                              "最紧",
		"{0} · {1} {2}%":                        "{0} · {1} {2}%",
		"new work goes to other accounts first": "新任务会先走别的账号",
		"Next renewal":                          "下一次续费",
		"Uses the pool's accounts, usage counted per conversation": "使用额度池的账号，按对话统计用量",
		"Uses your own {0} sign-in, not the pool":                  "用你自己的 {0} 登录，不走额度池",
		// a Claude sign-in that ran out: the account still serves
		"Usage not read": "暂时读不到用量",
		"Usage can't be read for now · it picks up again the next time the account is used": "暂时读不到用量 · 下次用它时会自动续上",
		"Unverified: not yet run in Paddock":                                                "未验证：还没在 Paddock 里跑过对话",
	} {
		zhNative[en] = zh
	}

}
