package library

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The Installed tab: the library's MCP servers and skills (and, when it
// has them, instructions and sub-agents), written once and installed into
// every agent's own format, with each server's switch per program.

// kinds are the sections, in order, with their English names.
var kinds = [][2]string{{"mcp", "MCP servers"}, {"skill", "Skills"}, {"instructions", "Instructions"}, {"subagent", "Sub-agents"}}

// entries are the catalog's items by id, for where each installed one came
// from and its updates.
func (p *page) entries() map[string]client.CatalogItem {
	out := map[string]client.CatalogItem{}
	if cat := p.d.Value(); cat != nil {
		for _, it := range cat.Items {
			out[it.ID] = it
		}
	}
	return out
}

// installed is the library in groups, MCP servers and skills first, each
// with its count: an item a row, with its state in plain words, and under
// it the programs it goes to, a server's as switches.
func (p *page) installed() {
	entries := ui.NewMemoFunc(p.entries, nil)
	ui.Show(nui.Pick(p.Page, func(w *client.Workspace) bool { return len(w.Library) == 0 }), func() {
		nui.Empty(nui.T("Nothing is installed yet"), func() {
			centered(nui.T("Install from Skills or MCP, or import with {0}.", "paddock library import"))
		})
	})
	for _, kd := range kinds {
		rows := nui.PickList(p.Page, func(w *client.Workspace) []string {
			var out []string
			for _, l := range w.Library {
				if l.Kind == kd[0] {
					out = append(out, l.ID)
				}
			}
			return out
		})
		ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
			ui.Column().Style(s.Margin(0, 0, 22, 0)).Children(func() {
				title := nui.T(kd[1])
				rowHead(func() string { return title }, func() int { return len(rows.Get()) }, func() bool { return false }, nil)
				if kd[0] == "mcp" {
					nui.Faint(nui.T("Choose the programs each server goes to. A change reaches open conversations with their next message.")).Style(s.Margin(-2, 2, 8, 2))
				}
				kit.Card().Style(s.Padding(0), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: nui.Tok().Hairline}).Children(func() {
					ui.For(rows, func(id string) string { return id }, func(id string) { p.installedRow(id, entries) })
				})
			})
		})
	}
}

// inLibrary follows the library's item id, its last known once it is gone.
func (p *page) inLibrary(id string) *ui.Memo[client.LibraryItem] {
	var last client.LibraryItem
	return nui.PickList(p.Page, func(w *client.Workspace) client.LibraryItem {
		for _, l := range w.Library {
			if l.ID == id {
				last = l
			}
		}
		return last
	})
}

func (p *page) installedRow(id string, entries *ui.Memo[map[string]client.CatalogItem]) {
	k := nui.Tok()
	l := p.inLibrary(id)
	kind := ui.Untrack(l.Get).Kind
	it := nui.PickList(p.Page, func(*client.Workspace) client.CatalogItem { // the catalog's, zero for none
		if from := l.Get().From; from != nil {
			return entries.Get()[from.Catalog]
		}
		return client.CatalogItem{}
	})
	sum := func() string { return itemSummary(l.Get(), entries.Get()) }
	details := func() {
		if x := it.Peek(); x.ID != "" {
			p.openDetail(x.ID)
		} else {
			p.openAbout(id, entries)
		}
	}
	ui.Row().Style(s.Padding(12, 14), s.Gap(12), s.Align(s.Start)).Children(func() {
		switch kind {
		case "instructions":
			kit.WidgetTile("description", k.Gray, 34)
		case "subagent":
			kit.WidgetTile("group", k.Gray, 34)
		default:
			ui.DynamicOn(func() [2]string {
				owner := ownerOf(it.Get())
				if from := l.Get().From; from != nil && owner == "" {
					owner, _, _ = strings.Cut(from.Repo, "/")
				}
				return [2]string{owner, l.Get().Name}
			}, func(x [2]string) { iconTile(x[0], x[1], 34) })
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(34)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					name := func() string { return l.Get().Name }
					ui.Text(name).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true)).Tooltip(name)
					ui.Text(sum).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.SingleLine(true)).Tooltip(sum)
				})
				type state struct {
					text string
					tone nui.Tone
					tip  string
				}
				ui.DynamicOn(func() state { a, b, c := itemState(l.Get(), it.Get()); return state{a, b, c} }, func(x state) {
					if x.text != "" {
						nui.Pill(x.text, x.tone).Style(s.NoShrink(true)).Tooltip(x.tip)
					}
				})
				ui.Show(func() bool { x := it.Get(); return x.Update() }, func() {
					nui.Btn(nui.T("Update available"), "", nui.BtnDefault, nui.BtnSm).Style(s.NoShrink(true)).OnClick(details)
				}, func() {
					if p.Phone {
						nui.IconBtn("chevron.right", nui.T("Details"), 12).OnClick(details)
					} else {
						nui.Btn(nui.T("Details"), "", nui.BtnGhost, nui.BtnSm).Style(s.NoShrink(true)).OnClick(details)
					}
				})
			})
			p.programs(l)
		})
	})
}

// target is a program an item goes to, or may.
type target struct {
	id, name, icon string
	on             bool
}

// targetsOf are the programs an item goes to, by name; a server's in the
// order of the programs' page, so a switch stays in its place, with those
// it is off for. A program that keeps one of its own by the name has no
// switch and is said in words (missNotes).
func targetsOf(w *client.Workspace, l client.LibraryItem) []target {
	why := map[string]string{}
	for _, m := range l.Missed {
		why[m.Agent] = m.Why
	}
	var order []string
	if l.Kind == "mcp" {
		for _, pr := range w.Programs {
			order = append(order, pr.ID)
		}
	}
	order = append(order, l.Targets...)
	if l.Kind == "mcp" {
		for _, m := range l.Missed {
			order = append(order, m.Agent)
		}
	}
	var out []target
	for _, id := range order {
		off, missed := why[id]
		if slices.ContainsFunc(out, func(x target) bool { return x.id == id }) ||
			!slices.Contains(l.Targets, id) && (!missed || off == "unsupported" || off == "own") {
			continue
		}
		pr := programOf(w, id)
		out = append(out, target{id, pr.Name, pr.Icon, off != "off"})
	}
	return out
}

// missNotes say the programs a server or skill did not reach.
func missNotes(w *client.Workspace, l client.LibraryItem) string {
	var notes []string
	if own := missedFor(l, "own"); len(own) > 0 {
		notes = append(notes, nui.T("{0} keeps its own by this name", programNames(w, own)))
	}
	if pending := missedFor(l, "pending"); len(pending) > 0 {
		notes = append(notes, nui.T("not yet synced to {0}", programNames(w, pending)))
	}
	return strings.Join(notes, nui.T("; "))
}

func missedFor(l client.LibraryItem, why string) []string {
	var out []string
	for _, m := range l.Missed {
		if m.Why == why {
			out = append(out, m.Agent)
		}
	}
	return out
}

// programs is a row's programs: a server's each with a switch, others as
// they are.
func (p *page) programs(l *ui.Memo[client.LibraryItem]) {
	k := nui.Tok()
	list := nui.PickList(p.Page, func(w *client.Workspace) []target { return targetsOf(w, l.Get()) })
	switches := ui.Untrack(l.Get).Kind == "mcp"
	at := func(id string) target {
		for _, x := range list.Get() {
			if x.id == id {
				return x
			}
		}
		return target{}
	}
	ids := func() []string {
		var out []string
		for _, x := range list.Get() {
			out = append(out, x.id)
		}
		return out
	}
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		ui.Row().Style(s.Wrap(true), s.Gap(14), s.Align(s.Center), s.Margin(8, 0, 0, 0)).Children(func() {
			ui.For(ids, func(id string) string { return id }, func(id string) {
				x := ui.Untrack(func() target { return at(id) })
				if !switches {
					programLabel(x.icon, x.name)
					return
				}
				server := l.Peek().Name
				// what was asked shows until the Hub has answered
				key := "mcp-on:" + server + "\x00" + id
				on := func() bool { return nui.Chosen(p.App, key, at(id).on) }
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					nui.Logo(x.icon, x.name, 15)
					ui.Text(x.name).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text3), s.SingleLine(true), s.When(on, s.TextColor(k.Text)))
					nui.Toggle(on, func(on bool) {
						p.App.DoErr(func(ctx context.Context, src client.Source) error {
							li, ok := src.(client.LibraryAPI)
							if !ok {
								return client.ErrUnsupported
							}
							return li.SwitchServer(ctx, server, id, on)
						}, nui.Choose(p.App, key, !on, on))
					}).Label(nui.T("{0} in {1}", server, x.name)).Disabled(func() bool { return !p.full() })
				})
			})
		})
	})
	nui.ShownLine(nui.Pick(p.Page, func(w *client.Workspace) string { return missNotes(w, l.Get()) }).Get, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.Margin(6, 0, 0, 0))
}

// itemState is an installed item's state in plain words, with what is
// behind it for its tip. It says what the Hub knows and no more: nothing
// starts a server to see whether it works, so none is said to.
func itemState(l client.LibraryItem, it client.CatalogItem) (text string, tone nui.Tone, tip string) {
	off, pending := 0, 0
	for _, m := range l.Missed {
		switch m.Why {
		case "off":
			off++
		case "pending":
			pending++
		}
	}
	switch {
	case l.Kind != "mcp" && l.Kind != "skill":
		return "", nui.ToneGray, ""
	case len(l.Targets) == 0 && off > 0 && pending == 0:
		return nui.T("Switched off"), nui.ToneGray, nui.T("Installed, and switched off for every program")
	case len(l.NeedsKey) > 0:
		return nui.T("Needs a key"), nui.ToneWarn, nui.T("No value on the Hub for {0}", joined(l.NeedsKey))
	case l.Kind == "mcp" && it.Auth == "header":
		return nui.T("Needs a key"), nui.ToneWarn, nui.T("It wants a key from the vendor: add it in each program's own MCP settings after installing.")
	case len(l.Targets) == 0 && pending > 0:
		return nui.T("Not synced yet"), nui.ToneGray, ""
	case len(l.Targets) == 0:
		return nui.T("In no program"), nui.ToneGray, ""
	case l.Kind == "mcp" && it.Auth == "oauth":
		return nui.T("Signs in on first use"), nui.ToneGray, nui.T("The first time a program uses it, the program asks you to sign in to the vendor in the browser. Paddock does not sign in for you.")
	case l.Kind == "mcp":
		return nui.T("Configured"), nui.ToneGray, nui.T("In the programs' settings. Paddock has not checked that it starts.")
	}
	return nui.T("Ready"), nui.ToneOK, nui.T("In the skills folder of each program below")
}

// openAbout shows the details of an installed item the catalog has none for
// (imported, written by hand, or gone from the catalog): what it does,
// where it came from and which programs it reached.
func (p *page) openAbout(id string, entries *ui.Memo[map[string]client.CatalogItem]) {
	w, known := p.App.Workspace(), entries.Peek()
	i := slices.IndexFunc(w.Library, func(l client.LibraryItem) bool { return l.ID == id })
	if i < 0 {
		return
	}
	at := w.Library[i]
	p.OpenDialog(func(open *ui.Signal[bool]) {
		l := p.inLibrary(id)
		k := nui.Tok()
		text := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text))
		nui.Modal(open, at.Name, 460, func(func()) {
			ui.Column().Style(s.Gap(10)).Children(func() {
				nui.ShownLine(func() string { return itemSummary(l.Get(), known) }, nil, s.TextColor(k.Text))
				fact(nui.T("Came from"), func() {
					src := nui.T("Imported or written by hand")
					if at.From != nil {
						src = fromLine(at.From)
					}
					ui.Text(src).Style(text).Selectable()
				})
				reach := nui.Pick(p.Page, func(w *client.Workspace) string { return reachLine(w, l.Get()) })
				ui.Show(func() bool { return reach.Get() != "" }, func() { fact(nui.T("Agent programs"), func() { ui.Text(reach).Style(text) }) })
				if !at.Updated.IsZero() {
					fact(nui.T("Installed"), func() { ui.Text(p.AgoText(at.Updated)).Style(text) })
				}
			})
		}, func(done func()) { nui.Btn(nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).OnClick(done) })
	})
}

// itemSummary is what an installed item does, in the interface's
// language: the catalog's words for one installed from it (a collection's
// skill by its own line there), else the item's own description (a
// SKILL.md's, in the language its author wrote).
func itemSummary(l client.LibraryItem, entries map[string]client.CatalogItem) string {
	if l.From == nil {
		return l.Description
	}
	it, ok := entries[l.From.Catalog]
	if !ok {
		return l.Description
	}
	words := it.Summary
	if len(it.Skills) > 0 {
		words = client.Words{}
		for _, s := range it.Skills {
			if s.Name == l.Name {
				words = s.Summary
			}
		}
	}
	if s := words.In(nui.Lang()); s != "" {
		return s
	}
	return l.Description
}

// reachLine says in one line which programs an item reached and why the
// others here did not, from the Hub's last sync: "Synced to Claude Code,
// Codex; Pi: no MCP; Claude Code keeps its own by this name".
func reachLine(w *client.Workspace, l client.LibraryItem) string {
	if l.Kind != "mcp" && l.Kind != "skill" {
		return ""
	}
	var parts []string
	if len(l.Targets) > 0 {
		parts = append(parts, nui.T("Synced to {0}", programNames(w, l.Targets)))
	}
	if ids := missedFor(l, "unsupported"); len(ids) > 0 {
		words := "{0}: no skills"
		if l.Kind == "mcp" {
			words = "{0}: no MCP"
		}
		parts = append(parts, nui.T(words, programNames(w, ids)))
	}
	if notes := missNotes(w, l); notes != "" {
		parts = append(parts, notes)
	}
	if ids := missedFor(l, "off"); len(ids) > 0 {
		parts = append(parts, nui.T("switched off for {0}", programNames(w, ids)))
	}
	if len(parts) == 0 {
		return nui.T("Not synced to any program yet")
	}
	return strings.Join(parts, nui.T("; "))
}

// fromLine says where a library item came from in the catalog: its
// repository, the commit installed and its licence.
func fromLine(f *client.LibrarySource) string {
	var parts []string
	for _, x := range []string{f.Repo, f.Commit[:min(7, len(f.Commit))], f.License} {
		if x != "" {
			parts = append(parts, x)
		}
	}
	return nui.T("From the catalog: {0}", strings.Join(parts, " · "))
}

// programOf is a program by its id; one the workspace does not have goes
// by its id.
func programOf(w *client.Workspace, id string) client.Program {
	for _, pr := range w.Programs {
		if pr.ID == id {
			return pr
		}
	}
	return client.Program{ID: id, Name: id, Icon: id}
}

// programNames lists programs by name: "Claude Code, Codex".
func programNames(w *client.Workspace, ids []string) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = programOf(w, id).Name
	}
	return joined(out)
}
