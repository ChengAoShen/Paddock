package nui

import (
	"github.com/egoist/mygo/ui"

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

// gatewayDot is the Hub's gateway as a dot beside Settings, or, on the
// rail (corner), over the top right corner of its icon.
func (a *App) gatewayDot(c *ui.Context, k *Tokens, w *client.Workspace, corner bool) {
	gw := w.Hub
	label, tone := T("Hub offline"), ToneGray
	switch {
	case gw.Gateway:
		label, tone = T("Hub running"), ToneOK
	case gw.Online:
		label, tone = T("Hub online, pool not answering"), ToneWarn
	}
	color := ToneDot(c, tone)
	tip := label
	if gw.Address != "" {
		tip += " · " + gw.Address
	}
	if corner {
		// Over the gear's top right corner (the rail's item is 52 wide,
		// its 16-wide icon centered).
		Dot(c, color, 9).Absolute().Top(6).Left(30).Border(1.5, k.SheetBG).PassThrough().Label(label)
		return
	}
	b := ui.ButtonBase(c).Size(34, 34).Radius(RBtn).Center().Shrink(0).Label(label).Tooltip(tip)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() { Dot(c, color, 8) })
	if b.Clicked() {
		a.Go("/devices")
	}
}
