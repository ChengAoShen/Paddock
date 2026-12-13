package library

// The Installed tab: the library as it was (instructions, MCP servers,
// skills and sub-agents, written once and installed into every agent's
// own format), with its sync state per program.

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// kinds are the sections, in order, with their English names.
var kinds = [][2]string{{"instructions", "Instructions"}, {"mcp", "MCP servers"}, {"skill", "Skills"}, {"subagent", "Sub-agents"}}

// installedButtons are the Installed tab's Sync now and Import, at the
// end of the page's toolbar.
func installedButtons(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	if !can(w, "full") {
		return
	}
	li, ok := p.App.Backend().Source().(client.LibraryAPI)
	if !ok {
		return
	}
	// The Hub syncs by itself on every change; this is for a file edited
	// by hand.
	if nui.Btn(c, nui.T("Sync now"), "loop", nui.BtnDefault, nui.BtnSm).Disabled(st.syncing).Clicked() && !st.syncing {
		st.syncing = true
		go func() {
			_, _ = li.SyncLibrary(context.Background(), false, nil)
			p.App.Update(func() { st.syncing = false; p.App.Refresh() })
		}()
	}
	if nui.Btn(c, nui.T("Import"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
		st.imp = newImportSheet()
	}
}

func installedView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	// the catalog's entries, for where each came from and its updates
	entries := map[string]client.CatalogItem{}
	if _, ok := p.App.Backend().Source().(client.LibraryAPI); ok {
		if d := loadCatalog(p); d.Ready && d.Value != nil {
			for _, it := range d.Value.Items {
				entries[it.ID] = it
			}
		}
	}
	if len(w.Library) == 0 {
		nui.Empty(c, nui.T("Nothing is installed yet"), func() {
			ui.Text(c, nui.T("Install from Skills or MCP, or import with {0}.", "paddock library import")).TextAlign(ui.Center)
		})
	}
	for _, kd := range kinds {
		var items []client.LibraryItem
		for _, l := range w.Library {
			if l.Kind == kd[0] {
				items = append(items, l)
			}
		}
		if len(items) == 0 {
			continue
		}
		ui.Column(c.Key(kd[0])).Margin(0, 0, 18, 0).Children(func() {
			nui.SectLabel(c, nui.T(kd[1])).Margin(4, 0, 8, 0)
			kit.Card(c).Padding(0).Gap(0).Dividers(1, nui.Tok(c).Hairline).Children(func() {
				for _, l := range items {
					ui.Row(c.Key(l.ID)).MinHeight(50).Padding(7, 12).Gap(10).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, l.Name).FontWeight(600).TextColor(k.Text).SingleLine()
							sum := itemSummary(l, entries)
							ui.Text(c, sum).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Tooltip(sum)
							if l.From != nil {
								f := fromLine(l.From, entries[l.From.Catalog])
								nui.Faint(c, f).SingleLine().Tooltip(f)
							}
							if r := reachLine(w, l); r != "" {
								nui.Faint(c, r).SingleLine().Tooltip(r)
							}
						})
						if l.From != nil {
							if it, ok := entries[l.From.Catalog]; ok {
								label, kind := nui.T("Details"), nui.BtnGhost
								if it.Update() {
									label, kind = nui.T("Update available"), nui.BtnDefault
								}
								if nui.Btn(c, label, "", kind, nui.BtnSm).Clicked() {
									st.open = it.ID
								}
							}
						}
						ui.Row(c).Gap(4).Shrink(0).Children(func() {
							for _, id := range l.Targets {
								icon, name := id, id
								for _, pr := range w.Programs {
									if pr.ID == id {
										icon, name = pr.Icon, pr.Name
									}
								}
								nui.Logo(c.Key(id), icon, name, 15).Tooltip(name)
							}
						})
						nui.Faint(c, nui.AgoText(l.Updated)).Width(54).TextAlign(ui.End).Shrink(0).SingleLine()
					})
				}
			})
		})
	}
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
	by := map[string][]string{}
	for _, m := range l.Missed {
		by[m.Why] = append(by[m.Why], m.Agent)
	}
	if ids := by["unsupported"]; len(ids) > 0 {
		if l.Kind == "mcp" {
			parts = append(parts, nui.T("{0}: no MCP", programNames(w, ids)))
		} else {
			parts = append(parts, nui.T("{0}: no skills", programNames(w, ids)))
		}
	}
	if ids := by["own"]; len(ids) > 0 {
		parts = append(parts, nui.T("{0} keeps its own by this name", programNames(w, ids)))
	}
	if ids := by["pending"]; len(ids) > 0 {
		parts = append(parts, nui.T("not yet synced to {0}", programNames(w, ids)))
	}
	if len(parts) == 0 {
		return nui.T("Not synced to any program yet")
	}
	return strings.Join(parts, nui.T("; "))
}

// fromLine says where a library item came from in the catalog: its
// repository, the commit installed and its licence.
func fromLine(f *client.LibrarySource, it client.CatalogItem) string {
	lic := f.License
	if it.LicenseNote.En != "" {
		lic = it.LicenseNote.In(nui.Lang()) // in the page's language
	}
	parts := []string{}
	if f.Repo != "" {
		parts = append(parts, f.Repo)
	}
	if f.Commit != "" {
		parts = append(parts, f.Commit[:min(7, len(f.Commit))])
	}
	if lic != "" {
		parts = append(parts, lic)
	}
	return nui.T("From the catalog: {0}", strings.Join(parts, " · "))
}

// programName is a program's name by its id.
func programName(w *client.Workspace, id string) string {
	for _, pr := range w.Programs {
		if pr.ID == id {
			return pr.Name
		}
	}
	return id
}

// programNames lists programs by name: "Claude Code, Codex".
func programNames(w *client.Workspace, ids []string) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = programName(w, id)
	}
	return strings.Join(out, nui.T(", "))
}

// can is lib.ts's can: what this device may do on the Hub.
func can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}
