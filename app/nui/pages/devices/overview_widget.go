package devices

import (
	"cmp"
	"fmt"

	s "github.com/egoist/mygo/style"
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
		Icon: "devices", Color: s.Hex("#636366"), Page: "/devices",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 2}},
		Extra: func(p *nui.Page, _ *client.Workspace, _, _ int) {
			kit.Faint(nui.Pick(p, func(w *client.Workspace) string { on, _ := online(w); return nui.T("{0} online", on) }))
		},
		Draw: func(p *nui.Page, _ *client.Workspace, w, h int) { widget(p, w, h) },
	})
}

// online is how many machines are online, and the name of the first
// offline one.
func online(w *client.Workspace) (on int, off string) {
	for _, d := range w.Devices {
		if nui.DeviceOnline(w, d) {
			on++
		} else if off == "" {
			off = nui.MachineName(cmp.Or(d.Name, d.ID))
		}
	}
	return on, off
}

func widget(p *nui.Page, w, h int) {
	type line struct {
		id, name string
		tone     nui.Tone
		say      string
	}
	lines := nui.PickList(p, func(ws *client.Workspace) []line {
		rows := max(1, (h*86+(h-1)*14-54)/26)
		var out []line
		for _, d := range ws.Devices[:min(rows, len(ws.Devices))] {
			say := nui.T("Offline")
			if nui.DeviceOnline(ws, d) {
				say = nui.T("{0} agents", d.Agents)
			}
			out = append(out, line{d.ID, nui.MachineName(cmp.Or(d.Name, d.ID)), nui.DeviceTone(d), say})
		}
		return out
	})
	ui.Show(func() bool { return len(lines.Get()) == 0 }, func() { kit.WidgetEmpty(p.Phone, nui.T("No devices yet.")) }, func() {
		if w == 1 && h == 1 {
			kit.Stat(nui.Pick(p, func(w *client.Workspace) string { on, _ := online(w); return fmt.Sprintf("%d/%d", on, len(w.Devices)) }), s.Color{},
				func() string { return nui.T("online") },
				nui.Pick(p, func(w *client.Workspace) string {
					if _, off := online(w); off != "" {
						return nui.T("{0} offline", off)
					}
					return nui.T("All online")
				}).Get)
			return
		}
		ui.For(lines, func(l line) string { return l.id }, func(l line) {
			kit.Row().Children(func() {
				nui.Dot(nui.ToneDot(l.tone), 7)
				ui.Text(l.name).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				kit.Faint(l.say).Style(s.NoShrink(true))
			})
		})
	})
}
