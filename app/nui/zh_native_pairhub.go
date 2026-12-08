package nui

// The Chinese of Devices' pairing through the Hub this computer joined
// (and who paired a device): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Pairing a phone needs full permission on this network's Hub ({0}): pair it there, or ask for full permission.": "配对手机需要在这个网络的 Hub（{0}）上有完全权限：请在 Hub 上配对，或申请完全权限。",
		"The phone pairs with {0}, the Hub of this network, not with this computer.":                                    "手机配对的是这个网络的 Hub「{0}」，不是这台电脑。",
		"The Hub's relay is off: the phone reaches it on the same or a private network.":                                "Hub 的中继已关闭：手机需要在同一网络或私有网络中连接它。",
		"This Hub's Paddock is too old to pair from here; pair on the Hub itself or update it.":                         "这个 Hub 的 Paddock 版本太旧，无法从这里配对：请在 Hub 上配对，或更新 Hub。",
		"Paired from {0}":  "由 {0} 配对",
		"Lower permission": "降低权限",
		"Lower":            "降低",
		"Lower {0} to {1}? It can no longer start tasks, pair devices or manage them.": "把 {0} 降为「{1}」？它将不能再启动任务、配对或管理设备。",
	} {
		zhNative[en] = zh
	}
}
