// Package library is the native Library page (frontend/src/pages/
// resources.tsx, Library): instructions, MCP servers, skills and
// sub-agents, written once and installed into every agent's own format;
// and importing MCP servers and skills (libimport.go).
package library

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "library", Title: "Library", MaxWidth: 100000, View: view})
}

// kinds are the sections, in order, with their English names.
var kinds = [][2]string{{"instructions", "Instructions"}, {"mcp", "MCP servers"}, {"skill", "Skills"}, {"subagent", "Sub-agents"}}

type state struct {
	imp     *importSheet // the import sheet while open
	syncing bool
}

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	root := ui.Column(c)
	st := ui.Local(root, "library", func() state { return state{} })
	w := p.Workspace()
	root.Children(func() {
		var importBtn func()
		if w != nil && can(w, "full") {
			if li, ok := p.App.Backend().Source().(client.LibraryImporter); ok {
				importBtn = func() {
					ui.Row(c).Gap(6).Children(func() {
						// The Hub syncs by itself on every change; this is
						// for a file edited by hand.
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
					})
				}
			}
		}
		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Library"))
		} else {
			nui.PageHead(c, nui.T("Library"), nui.T("Instructions, skills and MCP servers, written once for every agent"), importBtn)
		}
		if w == nil {
			nui.Loading(c)
			return
		}
		if len(w.Library) == 0 {
			nui.Empty(c, nui.T("The library is empty"), func() {
				ui.Text(c, nui.T("Add items with {0}.", "paddock library import")).TextAlign(ui.Center)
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
				nui.CardList(c, func() {
					for _, l := range items {
						ui.Row(c.Key(l.ID)).MinHeight(50).Padding(7, 12).Gap(10).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, l.Name).FontWeight(600).TextColor(k.Text).SingleLine()
								ui.Text(c, l.Description).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine()
								if r := reachLine(w, l); r != "" {
									nui.Faint(c, r).SingleLine().Tooltip(r)
								}
							})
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
		if st.imp != nil {
			if !importDialog(c, p, st.imp) {
				st.imp = nil
			}
		}
	})
}

// reachLine says in one line which programs an item reached and why the
// others here did not, from the Hub's last sync: "Synced to Claude Code,
// Codex; Pi: no MCP; Claude Code keeps its own by this name".
func reachLine(w *client.Workspace, l client.LibraryItem) string {
	if l.Kind != "mcp" && l.Kind != "skill" {
		return ""
	}
	name := func(id string) string {
		for _, pr := range w.Programs {
			if pr.ID == id {
				return pr.Name
			}
		}
		return id
	}
	names := func(ids []string) string {
		out := make([]string, len(ids))
		for i, id := range ids {
			out[i] = name(id)
		}
		return strings.Join(out, nui.T(", "))
	}
	var parts []string
	if len(l.Targets) > 0 {
		parts = append(parts, nui.T("Synced to {0}", names(l.Targets)))
	}
	by := map[string][]string{}
	for _, m := range l.Missed {
		by[m.Why] = append(by[m.Why], m.Agent)
	}
	if ids := by["unsupported"]; len(ids) > 0 {
		if l.Kind == "mcp" {
			parts = append(parts, nui.T("{0}: no MCP", names(ids)))
		} else {
			parts = append(parts, nui.T("{0}: no skills", names(ids)))
		}
	}
	if ids := by["own"]; len(ids) > 0 {
		parts = append(parts, nui.T("{0} keeps its own by this name", names(ids)))
	}
	if ids := by["pending"]; len(ids) > 0 {
		parts = append(parts, nui.T("not yet synced to {0}", names(ids)))
	}
	if len(parts) == 0 {
		return nui.T("Not synced to any program yet")
	}
	return strings.Join(parts, nui.T("; "))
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
