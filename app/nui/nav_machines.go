package nui

import (
	"paddock/app/client"
)

// machines are the Hub's machines (not phones, not paired devices).
func machines(w *client.Workspace) []client.Device {
	var ms []client.Device
	for _, d := range w.Devices {
		if d.Perm == "" && d.Kind != "phone" {
			ms = append(ms, d)
		}
	}
	return ms
}

func machineWarnings(w *client.Workspace) int {
	n := 0
	for _, d := range machines(w) {
		if !d.Online || d.Error != "" {
			n++
		}
	}
	return n
}
