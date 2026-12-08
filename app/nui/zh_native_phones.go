package nui

// The Chinese of Devices › Phones and the ways to it (pairphone.go, the
// top bar, the Board, onboarding): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Phones":                                   "手机",
		"Paired phones":                            "已配对的手机",
		"Other clients":                            "其他客户端",
		"Pair your phone":                          "配对手机",
		"Install Paddock on your phone":            "在手机上安装 Paddock",
		"Open it and tap Scan code":                "打开它，点“扫码”",
		"Point it at this code":                    "对准这个二维码",
		"Can do everything":                        "可以做任何操作",
		"Can answer approvals":                     "可以处理审批",
		"Can only look":                            "只能查看",
		"New code":                                 "换一个二维码",
		"Pair your phone to approve from anywhere": "配对手机，随时随地审批",
		"Hide the phone button in the top bar":     "隐藏顶栏的手机按钮",
		"In Paddock on your machine, open Devices › Phones":                                        "在机器上的 Paddock 里打开 设备 › 手机",
		"Approve and follow your agents from anywhere. You can do this later in Devices › Phones.": "随时随地审批、查看你的 Agent。也可以以后在 设备 › 手机 里配对。",
		"Scan to pair with {0}":              "扫码与 {0} 配对",
		"Copy the link":                      "复制链接",
		"How to pair":                        "怎么配对",
		"The phone must be on {0}'s network": "手机必须和 {0} 在同一网络",
		"Turn on the relay":                  "打开中继",
		"The phone must be on {0}'s network · Turn on the relay on {0} to pair from anywhere": "手机必须和 {0} 在同一网络 · 在 {0} 上打开中继即可随处配对",
		"Could not reach {0}. Is the phone on its network, or is its relay on?":               "连不上 {0}。手机和它在同一网络吗？或者它的中继开了吗？",
		// A device's quiet line.
		"local network":      "局域网",
		"relay":              "中继",
		"this machine":       "本机",
		"Offline · seen {0}": "离线 · {0}在线",
		"Revoke…":            "撤销…",
		"It also follows the Hub as a paired client": "它也作为已配对的客户端连着 Hub",
	} {
		zhNative[en] = zh
	}
}
