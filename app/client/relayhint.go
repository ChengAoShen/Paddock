package client

import "errors"

// unreachableNotice is the line shown for a Hub that cannot be reached:
// what the device is to do, when the failure says (remote.UnreachableError
// carries a hint), else the plain notice.
func unreachableNotice(name string, err error) string {
	var h interface{ RelayHint() string }
	if !errors.As(err, &h) {
		return unreachableHub(name)
	}
	zh := Lang() == "zh"
	switch h.RelayHint() {
	case "offline":
		if zh {
			return "连不上 " + name + "，中继也没有回应：本设备可能没联网。Paddock 会一直重试。"
		}
		return "Cannot reach " + name + ", nor its relay: this device may be offline. Paddock keeps trying."
	case "hub-away":
		if zh {
			return "中继在，但 " + name + " 没有接入：它可能关机或休眠了，也可能换了中继。回到它所在的网络即可自动找到它并更新中继；否则请重新配对。"
		}
		return "The relay answers but " + name + " is not on it: it may be off or asleep, or it moved to another relay. On its network this device finds it and learns the new relay; else pair again."
	case "repair":
		if zh {
			return name + " 拒绝了本设备或已无法联系：请在 " + name + " 上重新配对本设备。"
		}
		return name + " turned this device away or cannot be reached any more: pair this device with " + name + " again."
	}
	return unreachableHub(name)
}
