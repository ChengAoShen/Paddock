package nui

// zhNativePool are the Chinese of the strings of the one pool, on the
// Hub, and the sign-ins on other machines it offers to add
// (pages/quotas/pool.go).
var zhNativePool = map[string]string{
	"Switching to the next account when one fails is off.":                           "一个账户出错时不会切换到下一个。",
	"The next account is used only when one is out of quota, not on other failures.": "只有额度用完时才切换到下一个账户，其他错误不切换。",
	"Switch on any failure":                          "出错就切换",
	"Sign-in canceled":                               "登录已取消",
	"Sign in opens the sign-in page in your browser": "点“登录”会在浏览器中打开登录页面",
	"Finish signing in in the browser; this closes by itself when you are done": "在浏览器中完成登录，完成后这里会自动关闭",
	"Stop the sign-in?":                                      "停止登录？",
	"The account is not added until it is done.":             "登录完成之前，账号不会加入。",
	"Keep waiting":                                           "继续等待",
	"Stop the sign-in":                                       "停止登录",
	"{0}'s pool, shared by every machine":                    "{0} 上的额度池，所有机器共用",
	"On other machines, not in the pool":                     "其他机器上的登录，尚未加入",
	"Sign in on {0}":                                         "在 {0} 上登录",
	"{0} has a {1} sign-in that is not in the pool. Add it?": "{0} 上有一个 {1} 登录尚未加入额度池，要加入吗？",
	"Not now":             "暂不",
	"Rate limited":        "请求太频繁",
	"Quota used up":       "额度已用尽",
	"Credits · unlimited": "点数 · 不限",
	"Credits · {0} left":  "点数 · 剩 {0}",
	"Credits · some left": "点数 · 有剩余",
	"Credits · none left": "点数 · 已用完",
	"Once a window is used up, ChatGPT spends these credits and Paddock keeps using the account.": "某个额度窗口用完后，ChatGPT 会扣这些点数，Paddock 会继续使用这个账号。",
	"With no credits left, a used-up window rests the account until it renews.":                   "点数用完后，额度窗口用完的账号会休息，直到窗口重置。",
	"On credits":               "在用点数",
	"Out of credit":            "余额不足",
	"Sign-in refused":          "登录被拒绝",
	"The provider is failing":  "服务商出错",
	"This machine's {0} login": "本机 {0} 的登录",
	"The sign-in {0} on this machine uses. In the pool, a /login there changes who the pool uses.": "本机 {0} 正在用的登录。加入额度池后，在那里重新登录会改变额度池用的账号。",
	"{0} left the pool. This machine's {1} login is now {2}.":                                      "{0} 离开了额度池，本机 {1} 的登录现在是 {2}。",
	"This machine's {0} login changed from {1} to {2}.":                                            "本机 {0} 的登录从 {1} 换成了 {2}。",
	"{0} left the pool: this machine's {1} login is signed out.":                                   "{0} 离开了额度池：本机 {1} 的登录已退出。",
	"This machine's {0} login is signed out.":                                                      "本机 {0} 的登录已退出。",
	"This machine's {0} login is now {1}.":                                                         "本机 {0} 的登录现在是 {1}。",
	"Found on this machine":                                                                        "本机识别到的",
	"Added through Paddock":                                                                        "通过 Paddock 加入的",
	"In the pool":                                                                                  "加入额度池",
	"Put this machine's {0} login in the pool":                                                     "把本机 {0} 的登录加入额度池",
	"Not in the pool":                                                                              "未加入",
	"Signed out":                                                                                   "已退出登录",
	"Paddock does not use it until it is in the pool.":                                             "加入额度池之前，Paddock 不会用它。",
	"Paddock cannot sign in to {0} itself: this login is the way to use it.":                       "Paddock 不能自己登录 {0}：加入这个登录就能使用它。",
	"This machine's own login for it is kept out of the pool: add it on the Subscriptions page.":                "本机程序自己的登录没有加入额度池：可在订阅页加入。",
	"Paddock copies {0}'s {1} sign-in to {2} over the encrypted link. Agents on every machine can then use it.": "Paddock 会通过加密连接把 {0} 上的 {1} 登录复制到 {2}。之后每台机器上的 Agent 都能使用它。",
	"Added {0} to the pool":            "已把 {0} 加入额度池",
	"Restart Paddock on {0} to use it": "在 {0} 上重启 Paddock 后即可使用",
	"Signed in on {0}":                 "在 {0} 上登录",
}

func init() {
	for k, v := range zhNativePool {
		zhNative[k] = v
	}
}
