package nui

import "time"

// RelayBusy is what a page says when the Hub's relay room passed its
// daily share of messages (HubInfo.RelayLimit): the relay keeps
// forwarding, a direct link is better, and the count starts over at
// midnight UTC, said in this device's time.
func RelayBusy() string {
	reset := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour).Local().Format("15:04")
	return T("relay busy today: still working, a direct link is better (resets at {0})", reset)
}
