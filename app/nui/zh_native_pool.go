package nui

// zhNativePool are the Chinese of the strings of the one pool, on the
// Hub, and the sign-ins on other machines it offers to add
// (pages/quotas/pool.go).
var zhNativePool = map[string]string{
	"{0}'s pool, shared by every machine":                    "{0} 上的额度池，所有机器共用",
	"On other machines, not in the pool":                     "其他机器上的登录，尚未加入",
	"Sign in on {0}":                                         "在 {0} 上登录",
	"{0} has a {1} sign-in that is not in the pool. Add it?": "{0} 上有一个 {1} 登录尚未加入额度池，要加入吗？",
	"Not now": "暂不",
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
