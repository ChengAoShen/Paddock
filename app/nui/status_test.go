package nui

import (
	"testing"

	"paddock/app/client"
)

// One colour table: a status's tone, and a machine's, agree with the rule
// green = running/online, orange = waits/connecting, red = error, grey =
// stopped/offline. A plainly offline machine is grey in the sidebar as on
// its card (it was orange in the sidebar).
func TestStatusTones(t *testing.T) {
	for s, want := range map[client.Status]Tone{
		client.StatusRunning: ToneOK, client.StatusStarting: ToneOK,
		client.StatusWaiting: ToneWarn, client.StatusError: ToneError,
		client.StatusStopped: ToneGray, client.StatusDone: ToneGray, client.StatusIdle: ToneGray,
	} {
		if got := StatusTone(s); got != want {
			t.Errorf("StatusTone(%s) = %v, want %v", s, got, want)
		}
	}
	for name, c := range map[string]struct {
		d    client.Device
		want Tone
	}{
		"online":     {client.Device{Online: true}, ToneOK},
		"connecting": {client.Device{Status: "connecting"}, ToneWarn},
		"error":      {client.Device{Error: "refused"}, ToneError},
		"offline":    {client.Device{}, ToneGray},
	} {
		if got := DeviceTone(c.d); got != c.want {
			t.Errorf("DeviceTone(%s) = %v, want %v", name, got, c.want)
		}
	}
}
