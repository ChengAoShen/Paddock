package agents

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Devices view: which machine has which agent program, when agents
// run on more than one (the Hub and its nodes). A matrix of programs by
// machines on a computer, a list per machine on a phone (read-only).

// machines are the workspace's machines that run agents: the Hub and its
// nodes, not the phones and computers paired to look at them.
func machines(w *client.Workspace) []client.Device {
	var out []client.Device
	for _, d := range w.Devices {
		if d.Perm == "" && d.Kind != "phone" && d.Kind != "desktop" {
			out = append(out, d)
		}
	}
	return out
}

// has is an agent program on one machine.
type has struct {
	known     bool // false: the machine is offline or never said
	installed bool
	version   string
}

func hasOf(d client.Device, id string) has {
	if !d.Online {
		return has{}
	}
	for _, x := range d.Installs {
		if x.ID == id {
			return has{known: true, installed: x.Installed, version: x.Version}
		}
	}
	if slices.Contains(d.Programs, id) {
		return has{known: true, installed: true}
	}
	// A machine that reported its programs lacks the ones it did not name.
	return has{known: len(d.Installs)+len(d.Programs) > 0}
}

// matrixRows are the programs any machine names, the Hub's (which know
// their icon and installer) first in the usual order; installed anywhere
// before installed nowhere.
func matrixRows(w *client.Workspace, ms []client.Device) []client.Program {
	rows := slices.Clone(w.Programs)
	seen := map[string]bool{}
	for _, pr := range rows {
		seen[pr.ID] = true
	}
	for _, d := range ms {
		for _, x := range d.Installs {
			if !seen[x.ID] && x.Installed {
				seen[x.ID] = true
				rows = append(rows, client.Program{ID: x.ID, Name: nonEmpty(x.Name, x.ID)})
			}
		}
	}
	anywhere := func(id string) bool {
		for _, d := range ms {
			if hasOf(d, id).installed {
				return true
			}
		}
		return false
	}
	slices.SortStableFunc(rows, func(a, b client.Program) int {
		if x, y := anywhere(a.ID), anywhere(b.ID); x != y {
			if x {
				return -1
			}
			return 1
		}
		if d := rank(a.ID) - rank(b.ID); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return rows
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// machineNote is the line under a machine's name.
func machineNote(d client.Device) string {
	switch {
	case d.Status == "connecting":
		return nui.T("connecting…")
	case !d.Online:
		return nui.T("offline")
	case d.Kind == "hub":
		return nui.T("The Hub")
	}
	return d.OS
}

// deviceMatrix is programs × machines: the version where a program is
// installed, Install where it is not and has an installer, and "Unknown"
// for a machine that is offline.
func deviceMatrix(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, ms []client.Device) {
	k := nui.Tok(c)
	rows := matrixRows(w, ms)
	full := can(w, "full")
	if p.Phone {
		for _, d := range ms {
			ui.Column(c.Key("m:" + d.ID)).Children(func() {
				head := nui.MachineName(d.Name)
				if d.This {
					head += " · " + nui.T("This machine")
				}
				nui.GroupHead(c, head+" · "+machineNote(d))
				nui.CardList(c, func() {
					if !d.Online {
						ui.Text(c, nui.T("Offline: what it has installed is unknown.")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(12)
						return
					}
					for _, pr := range rows {
						h := hasOf(d, pr.ID)
						ui.Row(c.Key(pr.ID)).Gap(10).AlignItems(ui.Center).MinHeight(44).Padding(0, 12).Children(func() {
							nui.Logo(c, pr.Icon, pr.Name, 20)
							ui.Text(c, pr.Name).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
							hasText(c, h)
						})
					}
				})
			})
		}
		return
	}
	tracks := []ui.Track{ui.Fixed(20), ui.Fixed(190)}
	for range ms {
		tracks = append(tracks, ui.Fr(1).Min(0))
	}
	nui.CardList(c, func() {
		ui.Grid(c.Key("head")).ColumnTracks(tracks...).GapX(10).AlignItems(ui.Center).MinHeight(46).Padding(0, 12).Children(func() {
			ui.Row(c)
			nui.SectLabel(c, nui.T("Program"))
			for _, d := range ms {
				ui.Column(c.Key(d.ID)).MinWidth(0).Children(func() {
					ui.Row(c).Gap(6).MinWidth(0).Children(func() {
						ui.Text(c, nui.MachineName(d.Name)).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
						if d.This {
							nui.ThisMachineTag(c)
						}
					})
					nui.Faint(c, machineNote(d)).SingleLine()
				})
			}
		})
		for _, pr := range rows {
			ui.Grid(c.Key(pr.ID)).ColumnTracks(tracks...).GapX(10).AlignItems(ui.Center).MinHeight(46).Padding(0, 12).Children(func() {
				nui.Logo(c, pr.Icon, pr.Name, 20)
				ui.Text(c, pr.Name).FontWeight(600).TextColor(k.Text).SingleLine()
				for _, d := range ms {
					h := hasOf(d, pr.ID)
					ui.Row(c.Key(d.ID)).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
						if h.known && !h.installed && pr.Install != "" {
							// Its installer is known: one click, on that machine.
							dev := ""
							if d.Kind != "hub" {
								dev = d.ID
							}
							installButton(c, p, st, pr, dev, !full)
							return
						}
						hasText(c, h)
					})
				}
			})
		}
	})
}

// hasText says what a machine has of a program.
func hasText(c *ui.Context, h has) {
	k := nui.Tok(c)
	switch {
	case !h.known:
		ui.Text(c, nui.T("Unknown")).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine()
	case !h.installed:
		ui.Text(c, nui.T("Not installed")).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine()
	case h.version == "":
		ui.Text(c, nui.T("Installed")).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
	default:
		ui.Text(c, h.version).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
	}
}
