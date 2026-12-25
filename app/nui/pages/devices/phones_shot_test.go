package devices

import (
	"context"
	"os"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// repeatPhones is the sample with the owner's list: one iPhone paired
// three times and one of them revoked, as an older Hub sends it; with
// folded set, as the Hub sends it now (revoked left out, repeats folded).
type repeatPhones struct {
	*sample.Mock
	folded bool
}

func (r repeatPhones) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := r.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	now := time.Now()
	cp.Devices = nil
	for _, d := range w.Devices {
		if d.Kind != "phone" {
			cp.Devices = append(cp.Devices, d)
		}
	}
	if !r.folded {
		cp.Devices = append(cp.Devices,
			client.Device{ID: "dev:old1", Name: "iPhone", Kind: "phone", OS: "ios", Perm: "approve", Revoked: true, LastSeen: now.Add(-24 * time.Hour)},
			client.Device{ID: "dev:old2", Name: "iPhone", Kind: "phone", OS: "ios", Perm: "approve", LastSeen: now.Add(-20 * time.Hour)})
	}
	cp.Devices = append(cp.Devices,
		client.Device{ID: "dev:new", Name: "iPhone", Kind: "phone", OS: "ios", Perm: "approve", Online: true, LastSeen: now, Route: "relay"})
	return &cp, err
}

// Pictures of Devices › Phones: DEVICES_SHOTS=dir.
func TestPhonesShots(t *testing.T) {
	dir := os.Getenv("DEVICES_SHOTS")
	for name, src := range map[string]client.Source{"list": repeatPhones{Mock: sample.New(false)}, "folded": repeatPhones{Mock: sample.New(false), folded: true},
		"joined": joinedSample{hubSample{Mock: sample.New(false)}}} {
		_, tt := pairApp(t, src)
		nuitest.Want(t, tt, "iPhone")
		nuitest.Shot(t, tt, dir, "phones-"+name)
	}
}
