package nui

import (
	"net/url"

	"strings"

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

func (a *App) machineRows(c *ui.Context, k *Tokens, w *client.Workspace, _ bool) {
	for _, d := range machines(w) {
		dot := k.Orange
		switch {
		case d.Status == "connecting":
		case d.Online:
			dot = k.Green
		case d.Error != "":
			dot = k.Red
		}
		name := MachineName(d.Name)
		sub := []string{}
		if d.Kind == "hub" {
			sub = append(sub, strings.Split(d.OS, "/")[0])
		} else {
			sub = append(sub, "SSH")
		}
		if !d.Online {
			sub = append(sub, T("disconnected, agents keep running"))
		}
		row := ui.ButtonBase(c.Key("m:"+d.ID)).Height(32).Padding(0, 10).Gap(10).Radius(RItem).Justify(ui.Start).
			Tooltip(strings.Join(append([]string{d.Name}, sub...), " · "))
		if w.Hub.Perm != "view" && w.Hub.Perm != "approve" && d.Kind != "phone" && d.Kind != "desktop" {
			id := strings.TrimPrefix(d.ID, "node:")
			if d.Kind == "hub" {
				id = "local"
			}
			row.PopoverMenu(func(m *ui.Menu) {
				if m.Item(T("Rename…")).Chosen() {
					a.Go("/devices?rename=" + url.QueryEscape(id))
				}
				if term, ok := a.b.(Terminals); ok && d.Online {
					if m.Item(T("Open a terminal on this machine")).Chosen() {
						node := id
						if d.This || id == "local" {
							node = ""
						}
						label := d.Name
						go func() { _ = term.OpenMachineShell(node, label) }()
					}
				}
			}, ContextLook(c))
		}
		if row.Hovered() {
			row.Background(k.Hover)
		}
		row.Children(func() {
			Dot(c, dot, 8)
			ui.Text(c, name).FontWeight(500).SingleLine().Shrink(1).MinWidth(0)
			if IsThisDevice(w, d) {
				ThisMachineTag(c)
			}
			ui.Spacer(c)
			if d.Agents > 0 {
				Count(c, d.Agents)
			}
			if term, ok := a.b.(Terminals); ok && d.Online && w.Hub.Perm != "view" && w.Hub.Perm != "approve" && row.Hovered() {
				tb := ui.ButtonBase(c).Size(20, 20).Radius(4).Center().TextColor(k.Text3).Label(T("Open a terminal on this machine")).
					Tooltip(T("Open a terminal on this machine"))
				tb.Children(func() { Icon(c, "terminal", 13) })
				if tb.Clicked() {
					node := strings.TrimPrefix(d.ID, "node:")
					if d.This {
						node = ""
					}
					label := d.Name
					go func() { _ = term.OpenMachineShell(node, label) }()
				}
			}
		})
		if row.Clicked() {
			a.Go("/devices")
		}
	}
}

// gatewayDot is the Hub's gateway as a dot beside Settings, or, on the
// rail (corner), over the top right corner of its icon.
func (a *App) gatewayDot(c *ui.Context, k *Tokens, w *client.Workspace, corner bool) {
	gw := w.Hub
	label, color := T("Hub offline"), k.Gray
	switch {
	case gw.Gateway:
		label, color = T("Hub running"), k.Green
	case gw.Online:
		label, color = T("Hub online, pool not answering"), k.Orange
	}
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
