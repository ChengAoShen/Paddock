package devices

import (
	"context"
	"os"
	"path/filepath"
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

// Pictures of the machine cards in every state, zh and en, light and
// dark, wide, narrow and on a phone:
// DEVICES_SHOTS=dir go test ./nui/pages/devices -run TestMachineCardShots.
func TestMachineCardShots(t *testing.T) {
	dir := os.Getenv("DEVICES_SHOTS")
	if dir == "" {
		t.Skip("DEVICES_SHOTS not set")
	}
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
	}()
	for _, lang := range []string{"zh", "en"} {
		for _, dark := range []bool{false, true} {
			for _, w := range []int{1440, 1000, 402} {
				if lang == "en" && (dark || w == 1000) {
					continue
				}
				nui.SetLang(lang)
				client.SetLanguage(lang, lang == "en")
				phone := w == 402
				b := nui.NewSourceBackend(everyState{sample.New(false)}, nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
				a := nui.New(b, nui.Options{Start: "/devices?area=machines", Sync: true})
				a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				view := a.View
				h := 1100
				if phone {
					view, h = a.PhoneView("/devices"), 1400
				}
				tt := ui.NewTesterWith(view, w, h, ui.TesterOptions{Dark: dark})
				for range 4 {
					tt.Frame()
				}
				name := "machines-" + lang + "-" + strconv.Itoa(w)
				if dark {
					name += "-dark"
				}
				tt.SetScale(2)
				tt.Frame()
				nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
				if !dark {
					// The Hub's card unfolded: its programs and versions.
					tt.SetScale(1)
					tt.Frame()
					if err := tt.Click(nui.T("{0} in all", 12)); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					tt.SetScale(2)
					tt.Frame()
					nuitest.SavePNG(t, filepath.Join(dir, name+"-open.png"), tt.Image())
				}
				a.Close()
				b.Close()
			}
		}
	}
}
