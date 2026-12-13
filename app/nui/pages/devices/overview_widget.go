package devices

import (
	"cmp"
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The devices widget on the Overview (SPEC §2.1): at 1×1 how many are
// online of how many, naming one offline; wider, a line per machine.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "devices", Name: func() string { return nui.T("Devices") },
		Icon: "devices", Color: ui.Hex("#636366"), Page: "/devices",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 2}},
		Extra: func(c *ui.Context, _ *nui.Page, w *client.Workspace, _, _ int) {
			on, _ := ovOnline(w)
			kit.Faint(c, nui.T("{0} online", on))
		},
		Draw: ovDevicesWidget,
	})
}

// ovOnline is how many machines are online, and the first offline one.
func ovOnline(w *client.Workspace) (int, *client.Device) {
	on := 0
	var off *client.Device
	for i, d := range w.Devices {
		if nui.DeviceOnline(w, d) {
			on++
		} else if off == nil {
			off = &w.Devices[i]
		}
	}
	return on, off
}

func ovDevicesWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	k := nui.Tok(c)
	if len(w.Devices) == 0 {
		nui.Note(c, nui.T("No devices yet."))
		return
	}
	on, off := ovOnline(w)
	if ww == 1 && hh == 1 {
		ui.Row(c).AlignItems(ui.End).Children(func() {
			kit.BigNumber(c, fmt.Sprint(on), ui.Color{})
			ui.Text(c, fmt.Sprintf("/%d", len(w.Devices))).FontSize(16).TextColor(k.Text3).MarginBottom(4)
		})
		if off != nil {
			kit.Muted(c, nui.T("{0} offline", nui.MachineName(cmp.Or(off.Name, off.ID))))
		} else {
			kit.Muted(c, nui.T("All online"))
		}
		return
	}
	capN := max(1, int((float32(hh)*86+float32(hh-1)*14-54)/26))
	for _, d := range w.Devices[:min(capN, len(w.Devices))] {
		kit.Row(c.Key(d.ID)).Children(func() {
			nui.Dot(c, nui.ToneDot(c, nui.DeviceTone(d)), 7)
			ui.Text(c, nui.MachineName(cmp.Or(d.Name, d.ID))).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if nui.DeviceOnline(w, d) {
				kit.Faint(c, nui.T("{0} agents", d.Agents)).Shrink(0)
			} else {
				kit.Faint(c, nui.T("Offline")).Shrink(0)
			}
		})
	}
}
