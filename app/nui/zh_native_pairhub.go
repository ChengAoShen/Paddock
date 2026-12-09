package nui

// The Chinese of Devices' pairing through the Hub this computer joined
// (and who paired a device): added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Pairing a phone needs full permission on the Hub, {0}":                                 "配对手机需要 Hub「{0}」的完全权限",
		"The phone pairs with the Hub, {0}":                                                     "手机会与 Hub「{0}」配对",
		"The Hub's relay is off, so the phone must be on the same or a private network.":        "Hub 的中继已关闭，手机需在同一局域网或私有网络中。",
		"This Hub's Paddock is too old to pair from here; pair on the Hub itself or update it.": "这个 Hub 的 Paddock 版本太旧，无法从这里配对：请在 Hub 上配对，或更新 Hub。",
		"Paired from {0}":  "由 {0} 配对",
		"Lower permission": "降低权限",
		"Lower":            "降低",
		"Lower {0} to {1}? It can no longer start teams or manage devices.": "把 {0} 降为「{1}」？它将不能再启动团队或管理设备。",
	} {
		zhNative[en] = zh
	}
}
