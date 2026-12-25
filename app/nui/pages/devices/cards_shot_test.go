package devices

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// everyState is the sample with a machine in each state a card shows:
// the Hub, a node online, one offline, one connecting, one that failed,
// one older than the Hub.
type everyState struct{ *sample.Mock }

func (e everyState) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := e.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	now := time.Now()
	cp.Devices = append([]client.Device(nil), w.Devices...)
	for i := range cp.Devices {
		if cp.Devices[i].ID == "gpu" { // as the Hub names a node
			cp.Devices[i].ID = "node:gpu-workstation"
		}
	}
	cp.Devices = append(cp.Devices,
		client.Device{ID: "node:lab-box", Name: "lab-box", Kind: "ssh", OS: "linux/amd64", Address: "10.0.4.12", Status: "connecting"},
		client.Device{ID: "node:old-mini", Name: "old-mini", Kind: "ssh", OS: "darwin/arm64", Address: "mini.local", Error: "ssh: handshake failed: unable to authenticate, attempted methods [none publickey], no supported methods remain", LastSeen: now.Add(-2 * 24 * time.Hour)},
		client.Device{ID: "node:render", Name: "render", Kind: "node", OS: "linux/amd64", Online: true, Agentd: "0.2.9", Release: "0.0.4", Outdated: true, Load: 0.08, Address: "relay",
			LastSeen: now, Programs: []string{"claude"}, Installs: []client.DeviceProgram{{ID: "claude", Name: "Claude Code", Installed: true, Version: "2.0.12"}}})
	return &cp, err
}

// Pictures of the machine cards in every state, zh and en, light and dark,
// wide, narrow and on a phone: DEVICES_SHOTS=dir.
func TestMachineCardShots(t *testing.T) {
	dir := os.Getenv("DEVICES_SHOTS")
	if dir == "" {
		t.Skip("DEVICES_SHOTS not set")
	}
	for _, c := range []struct {
		lang string
		dark bool
		w, h float32
	}{{"zh", false, 1440, 1100}, {"zh", true, 1440, 1100}, {"zh", false, 1000, 1100}, {"zh", false, 402, 2000}, {"en", false, 1440, 1100}} {
		phone := c.w == 402
		a, _ := nuitest.App(t, everyState{sample.New(false)}, c.lang, "/devices", nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
		view := a.View
		if phone {
			view = a.PhoneView("/devices")
		}
		tt := nuitest.Window(t, view, c.w, c.h, ui.TesterOptions{Dark: c.dark})
		name := "machines-" + c.lang + "-" + strconv.Itoa(int(c.w))
		if c.dark {
			nuitest.Shot(t, tt, dir, name+"-dark")
			continue
		}
		nuitest.Shot(t, tt, dir, name)
		// The Hub's card unfolded: its programs and versions.
		nuitest.Click(t, tt, nui.T("{0} in all", 12))
		nuitest.Shot(t, tt, dir, name+"-open")
	}
}
