package nui

// zhNativeAllowance are the Chinese of the strings that say a session
// waits for allowance (pages/session/allowance.go).
var zhNativeAllowance = map[string]string{
	"Out of allowance":                             "额度已用完",
	"Out of allowance, back at {0}":                "额度已用完，{0} 恢复",
	"Allowance is back; continuing":                "额度已恢复，继续对话",
	"Allowance is back; carrying on with the work": "额度已恢复，继续之前的工作",
	"Stopped waiting for allowance":                "已停止等待额度",
	"Waiting for allowance":                        "等待额度恢复",
	"until {0}":                                    "到 {0}",
	"sign-in refused":                              "登录被拒",
	"machine busy":                                 "本机进程已满",
	"failing":                                      "出错",
	"Paddock continues this conversation by itself then.": "到时 Paddock 会自动继续这个对话。",
	"Stop waiting": "停止等待",
}

func init() {
	for k, v := range zhNativeAllowance {
		zhNative[k] = v
	}
}
