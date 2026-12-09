package nui

// The Chinese of the phone's pairing card, rows and scanner: added to
// zhNative.
func init() {
	for en, zh := range map[string]string{
		"Pair with your Hub": "和你的 Hub 配对",
		"On the Hub's machine open Devices › Phones, then scan the code": "在 Hub 所在的机器上打开 设备 › 手机，然后扫码",
		"Paste a link instead":    "改为粘贴链接",
		"Pair":                    "配对",
		"Scan another Hub's code": "扫码连接另一个 Hub",
		"Paired with {0}":         "已和 {0} 配对",
		"Camera is off for Paddock. Turn it on in Settings to scan.": "Paddock 没有相机权限。请在设置里打开后再扫码。",
		"The camera did not start. Paste the pairing link instead.":  "相机没有启动。请改为粘贴配对链接。",
		"Open Settings": "打开设置",
		"Hub":           "Hub",
		"Refresh":       "刷新",
	} {
		zhNative[en] = zh
	}
}
