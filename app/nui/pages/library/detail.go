package library

// An item's detail, before and after it is installed: where it comes
// from, its stars, last update and licence in plain words, what it needs,
// which programs here it reaches, and exactly what installing does (a
// skill's SKILL.md at the pinned commit, fetched through the Hub and shown
// as plain text, and the folders each program links; a server's command
// or URL, the values it asks for and the config each program gets; a
// collection's skills to pick; an update's changes; a risk note or a
// caveat above the buttons). A sheet from the right side, from the bottom
// on a phone.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// sheetW is the detail's width.
const sheetW = 480

func detail(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) {
	k := nui.Tok(c)
	open := true
	nui.GuardDialog(c, &open, []nui.DialogOpt{nui.Busy(st.busy[it.ID])}, func(backdrop, panel ui.Element, closed *bool) {
		ww, wh := c.Size()
		panel.Clip().Background(k.FrostBG.Over(k.SheetBG)).Border(1, k.FrostBorder).Shadow(0, 18, 50, 0, ui.RGBA(0, 0, 0, .25)).Label(it.Name)
		switch {
		case ww <= 500:
			backdrop.Background(k.Scrim)
			nui.PhoneSheet(c, backdrop, panel)
			panel.MaxHeight(wh * .9)
		default:
			backdrop.Background(k.ScrimSoft).AlignItems(ui.End).Padding(nui.InsetPx)
			panel.Width(min(sheetW, ww-2*nui.InsetPx)).Height(wh - 2*nui.InsetPx).Radius(nui.RPanel)
		}
		ui.Row(c).Padding(16, 14, 10, 20).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				nameLine(c, it, nui.FSH2+3)
				repoLink(c, it)
			})
			if nui.IconBtn(c, "xmark", nui.T("Close"), 12).Clicked() {
				*closed = true
			}
		})
		nui.Scroll(c).Shrink(1).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(4, 20-nui.ScrollGutter, 12, 20).Gap(16).Children(func() {
				detailBody(c, p, st, w, it)
			})
		})
		// Above the buttons, where it is read before installing.
		for _, note := range []client.Words{it.Risk, it.Caveat} {
			if note.En == "" {
				continue
			}
			kit.Panel(c.Key(note.En), k.OrangeBG).Row().Gap(8).Margin(0, 20, 12, 20).Shrink(0).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "bolt", 14).TextColor(k.OrangeFG)
				ui.Text(c, note.In(nui.Lang())).FontSize(nui.FSSm).FontWeight(550).TextColor(k.OrangeFG).Grow(1).MinWidth(0)
			})
		}
		if e := st.errs[it.ID]; e != "" {
			kit.Panel(c, k.RedBG).Row().Gap(8).Margin(0, 20, 12, 20).Shrink(0).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "xmark", 12).TextColor(k.RedFG).Margin(2, 0, 0, 0)
				ui.Text(c, e).FontSize(nui.FSSm).FontWeight(550).TextColor(k.RedFG).Grow(1).MinWidth(0)
			})
		}
		ui.Row(c).Padding(12, 20, 14, 20).Gap(8).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).AlignItems(ui.Center).Children(func() {
			detailFoot(c, p, st, w, it, closed)
		})
	})
	if !open {
		st.open = ""
	}
}

// repoLink is the item's source, opening in the browser.
func repoLink(c *ui.Context, it client.CatalogItem) {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Gap(4).AlignItems(ui.Center).AlignSelf(ui.Start).TextColor(k.AccentInk).Label(nui.T("Open {0} in the browser", repoText(it))).Tooltip(it.URL)
	b.Children(func() {
		t := ui.Text(c, repoText(it)).FontSize(nui.FSSm).SingleLine()
		if b.Hovered() {
			t.Underline()
		}
		nui.Icon(c, "open", 11)
	})
	if b.Clicked() && it.URL != "" {
		c.OpenURL(it.URL)
	}
}

func detailBody(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) {
	k := nui.Tok(c)
	ui.Text(c, it.Summary.In(nui.Lang())).TextColor(k.Text)
	// The facts.
	ui.Column(c).Gap(7).Children(func() {
		if it.Stars > 0 {
			fact(c, nui.T("Stars"), func() { ui.Text(c, thousands(it.Stars)).FontSize(nui.FSSm).TextColor(k.Text) })
		}
		if t := pushedTime(it); !t.IsZero() {
			fact(c, nui.T("Updated"), func() { ui.Text(c, dayText(t)).FontSize(nui.FSSm).TextColor(k.Text) })
		}
		fact(c, nui.T("Licence"), func() {
			t := ui.Text(c, licenseWords(it)).FontSize(nui.FSSm).TextColor(k.Text)
			if it.NonCommercial() {
				t.TextColor(k.OrangeFG).FontWeight(550)
			}
		})
		if len(it.Skills) > 1 {
			fact(c, nui.T("Contains"), func() { ui.Text(c, nui.T("{0} skills", len(it.Skills))).FontSize(nui.FSSm).TextColor(k.Text) })
		}
		if len(it.When.En) > 0 {
			fact(c, nui.T("When used"), func() { ui.Text(c, it.When.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text) })
		}
		if len(it.Needs) > 0 {
			fact(c, nui.T("Needs"), func() {
				ui.Column(c).Gap(3).MinWidth(0).Children(func() {
					key := it.ID + " needs"
					for _, n := range it.Needs[:folded(p, st, key, len(it.Needs))] {
						ui.Text(c.Key(n.En), n.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text)
					}
					foldButton(c, p, st, key, len(it.Needs))
				})
			})
		}
		if it.Install.Commit != "" {
			fact(c, nui.T("Version"), func() {
				v := it.Install.Commit[:7]
				if it.Update() {
					v = nui.T("{0} installed, {1} in the catalog", it.Installed[:min(7, len(it.Installed))], v)
				}
				ui.Text(c, v).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).Tooltip(nui.T("Installed at this commit; an update is offered when the catalog moves on"))
			})
		}
	})
	if it.Manual() {
		manualBlock(c, it)
		return
	}
	reachBlock(c, w, it)
	if it.Update() {
		changesBlock(c, p, st, it)
	}
	if len(it.Skills) > 1 {
		pickBlock(c, p, st, it)
	}
	if it.Kind == "skill" && len(it.Skills) > 1 {
		placesBlock(c, p, st, w, it, nui.T("Linked into"))
	} else if it.Kind == "skill" {
		skillPlan(c, p, st, w, it)
	} else {
		serverPlan(c, p, st, w, it)
	}
	kit.Panel(c, k.Well).Row().Gap(8).Shrink(0).AlignItems(ui.Start).Children(func() {
		nui.Icon(c, "checkmark.shield", 14).TextColor(k.Text2)
		ui.Text(c, nui.T("A skill is instructions the agent reads; an MCP server is a program that runs on your machine. Install only from sources you trust.")).
			FontSize(nui.FSSm).TextColor(k.Text2).Grow(1).MinWidth(0)
	})
	ui.Text(c, nui.T("Paddock links to the author's repository and does not redistribute it; the licence and the notes are the author's.")).
		FontSize(nui.FSXs).TextColor(k.Text3)
}

// manualBlock is a server the catalog has no command for: set up by hand.
func manualBlock(c *ui.Context, it client.CatalogItem) {
	ui.Column(c).Children(func() {
		heading(c, nui.T("Set up by hand"))
		nui.Faint(c, nui.T("The catalog has no pinned command for it. Its repository says how to run it; add it under Installed with Import."))
		notesBlock(c, it)
	})
}

// pickBlock lists a collection's skills with a box each, all picked at
// first, with All and None; each one's SKILL.md opens under the list.
func pickBlock(c *ui.Context, p *nui.Page, st *state, it client.CatalogItem) {
	k := nui.Tok(c)
	off := st.unpicked[it.ID]
	if off == nil {
		off = map[string]bool{}
		st.unpicked[it.ID] = off
	}
	ui.Column(c).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(0, 0, 6, 0).Children(func() {
			ui.Text(c, nui.T("Skills in this collection")).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text)
			nui.Faint(c, nui.T("{0} of {1} picked", len(it.Skills)-len(off), len(it.Skills)))
			ui.Box(c).Grow(1)
			if nui.Btn(c, nui.T("Select all"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				clear(off)
			}
			if nui.Btn(c, nui.T("Select none"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				for _, s := range it.Skills {
					off[s.Name] = true
				}
			}
		})
		key := it.ID + " skills"
		kit.Card(c).Padding(0).Gap(0).Dividers(1, k.Hairline).Children(func() {
			for _, s := range it.Skills[:folded(p, st, key, len(it.Skills))] {
				on := !off[s.Name]
				row := ui.Row(c.Key(s.Name)).Gap(10).Padding(8, 10).AlignItems(ui.Start)
				row.Children(func() {
					if nui.SquareCheck(c, &on, s.Name).Margin(1, 0, 0, 0).Changed() {
						if on {
							delete(off, s.Name)
						} else {
							off[s.Name] = true
						}
					}
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, s.Name).Font(nui.Mono).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text).SingleLine()
							if s.Risk.En != "" {
								nui.Pill(c, nui.T("Risk"), nui.ToneWarn).Tooltip(s.Risk.In(nui.Lang()))
							}
							if slices.Contains(it.InstalledSkills, s.Name) {
								nui.Pill(c, nui.T("Installed"), nui.ToneOK)
							}
						})
						ui.Text(c, s.Summary.In(nui.Lang())).FontSize(nui.FSXs).TextColor(k.Text2).MaxLines(2)
					})
					label := "SKILL.md"
					if st.peek[it.ID] == s.Name {
						label = nui.T("Hide")
					}
					if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnXs).Label(nui.T("Show {0}'s SKILL.md", s.Name)).Clicked() {
						if st.peek[it.ID] == s.Name {
							delete(st.peek, it.ID)
						} else {
							st.peek[it.ID] = s.Name
						}
					}
				})
			}
		})
		if len(it.Skills) > phoneFold+1 && p.Phone {
			ui.Box(c).Margin(4, 0, 0, 0).Children(func() { foldButton(c, p, st, key, len(it.Skills)) })
		}
		if n := st.peek[it.ID]; n != "" {
			ui.Column(c).Margin(10, 0, 0, 0).Children(func() {
				heading(c, n+" · SKILL.md")
				skillMDBox(c, p, it, n)
			})
		}
	})
}

// phoneFold is how many lines of a long list a phone's detail shows until
// it is opened.
const phoneFold = 3

// folded is how many of n lines a list shows: on a phone the first
// phoneFold until opened (key names the list), all on a desktop.
func folded(p *nui.Page, st *state, key string, n int) int {
	if !p.Phone || n <= phoneFold+1 || st.unfolded[key] {
		return n
	}
	return phoneFold
}

// foldButton opens or closes a list folded by folded: "Show 5 more",
// "Show fewer".
func foldButton(c *ui.Context, p *nui.Page, st *state, key string, n int) {
	if !p.Phone || n <= phoneFold+1 {
		return
	}
	label := nui.T("Show {0} more", n-phoneFold)
	if st.unfolded[key] {
		label = nui.T("Show fewer")
	}
	// its text at the list's left edge (a ghost button's padding outside it)
	if nui.Btn(c.Key("fold "+key), label, "", nui.BtnGhost, nui.BtnXs).AlignSelf(ui.Start).MarginLeft(-8).TextColor(nui.Tok(c).AccentInk).Clicked() {
		if st.unfolded == nil {
			st.unfolded = map[string]bool{}
		}
		st.unfolded[key] = !st.unfolded[key]
	}
}

// fact is a row of the facts: a faint label, then its value.
func fact(c *ui.Context, label string, value func()) {
	ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(nui.FSSm).TextColor(nui.Tok(c).Text3).Width(76).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Children(value)
	})
}

// heading is a block's title in the detail.
func heading(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(nui.FSSm).FontWeight(650).TextColor(nui.Tok(c).Text).Margin(0, 0, 6, 0)
}

// reachBlock says which programs here it reaches, and which it does not
// and why.
func reachBlock(c *ui.Context, w *client.Workspace, it client.CatalogItem) {
	k := nui.Tok(c)
	reach := it.Reach(w)
	ui.Column(c).Children(func() {
		heading(c, nui.T("Goes to"))
		if len(reach) == 0 {
			ui.Text(c, nui.T("No agent program here takes it.")).FontSize(nui.FSSm).TextColor(k.OrangeFG)
			if len(it.Supports) > 0 {
				nui.Faint(c, nui.T("It is made for {0}.", supportNames(w, it.Supports))).Margin(2, 0, 0, 0)
			}
			return
		}
		ui.Row(c).Gap(6).Wrap().Children(func() {
			for _, pr := range reach {
				ui.Row(c.Key(pr.ID)).Gap(5).Height(24).Padding(0, 8, 0, 5).Radius(nui.RTag).Background(k.Well).AlignItems(ui.Center).Children(func() {
					nui.Logo(c, pr.Icon, pr.Name, 14)
					ui.Text(c, pr.Name).FontSize(nui.FSXs).FontWeight(550).TextColor(k.Text2).SingleLine()
				})
			}
		})
		if miss := missed(w, it, reach); miss != "" {
			nui.Faint(c, miss).Margin(6, 0, 0, 0)
		}
	})
}

// missed says which installed programs it does not reach, and why.
func missed(w *client.Workspace, it client.CatalogItem, reach []client.Program) string {
	var no, other []string
	for _, pr := range w.Programs {
		if !pr.Installed || slices.ContainsFunc(reach, func(r client.Program) bool { return r.ID == pr.ID }) ||
			slices.Contains(no, pr.Name) || slices.Contains(other, pr.Name) {
			continue
		}
		takes := pr.Can != nil && pr.Can.Skills
		if it.Kind == "mcp" {
			takes = pr.Can != nil && pr.Can.LibraryMCP && !pr.NoMCP
		}
		if takes {
			other = append(other, pr.Name)
		} else if pr.Can != nil {
			no = append(no, pr.Name)
		}
	}
	var parts []string
	if len(no) > 0 {
		if it.Kind == "mcp" {
			parts = append(parts, nui.T("{0}: no MCP", strings.Join(no, nui.T(", "))))
		} else {
			parts = append(parts, nui.T("{0}: no skills", strings.Join(no, nui.T(", "))))
		}
	}
	if len(other) > 0 {
		parts = append(parts, nui.T("{0}: not made for it", strings.Join(other, nui.T(", "))))
	}
	return strings.Join(parts, nui.T("; "))
}

// supportNames are the programs an item is made for, by name where the
// Hub knows them.
func supportNames(w *client.Workspace, ids []string) string {
	known := map[string]string{"cursor": "Cursor"}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = programName(w, id)
		if out[i] == id && known[id] != "" {
			out[i] = known[id]
		}
	}
	return strings.Join(out, nui.T(", "))
}

// planKey names the plan of it with the skills picked.
func planKey(st *state, it client.CatalogItem) string {
	return "catalog-plan:" + it.ID + "|" + strings.Join(pickedSkills(st, it), ",")
}

// loadPlan is the Hub's plan for installing it: a dry run of the sync,
// and an update's changes.
func loadPlan(p *nui.Page, st *state, it client.CatalogItem) nui.Data[*client.CatalogPlan] {
	skills := pickedSkills(st, it)
	return nui.Load(p.App, planKey(st, it), func(ctx context.Context, s client.Source) (*client.CatalogPlan, error) {
		ci, ok := s.(client.LibraryAPI)
		if !ok {
			return nil, nil
		}
		return ci.PlanCatalog(ctx, it.ID, skills)
	})
}

// skillMDBox is a skill's SKILL.md at the pinned commit, fetched through
// the Hub on demand, as plain text.
func skillMDBox(c *ui.Context, p *nui.Page, it client.CatalogItem, skill string) {
	k := nui.Tok(c)
	d := nui.Load(p.App, "skillmd:"+it.ID+"|"+skill, func(ctx context.Context, s client.Source) (string, error) {
		ci, ok := s.(client.LibraryAPI)
		if !ok {
			return "", nil
		}
		return ci.SkillMD(ctx, it.ID, skill)
	})
	switch {
	case !d.Ready:
		kit.Panel(c, k.Well).Row().Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(12, 12)
			ui.Text(c, nui.T("Reading SKILL.md from its repository…")).FontSize(nui.FSSm).TextColor(k.Text3)
		})
	case d.Err != nil:
		nui.ErrorText(c, errWords(d.Err, it))
	default:
		box := ui.Scroll(c).MaxHeight(260).Radius(nui.RTile).Background(k.Well)
		box.Children(func() {
			ui.Text(c, strings.TrimRight(d.Value, "\n")).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Padding(10, 12).Selectable()
		})
		if it.Install.Commit != "" {
			nui.Faint(c, nui.T("As it is at {0}, the commit the catalog pins.", it.Install.Commit[:7])).Margin(4, 0, 0, 0)
		}
	}
}

// skillPlan is what installing a skill does: its SKILL.md, its files, and
// the folder each program gets linked.
func skillPlan(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) {
	k := nui.Tok(c)
	ui.Column(c).Children(func() {
		heading(c, "SKILL.md")
		skillMDBox(c, p, it, "")
	})
	ui.Column(c).Children(func() {
		heading(c, nui.T("Files"))
		files := it.Files
		if len(files) == 0 {
			files = []client.CatalogFile{{Path: "SKILL.md"}}
		}
		ui.Column(c).Gap(3).Children(func() {
			for _, f := range files {
				ui.Row(c.Key(f.Path)).Gap(8).Children(func() {
					ui.Text(c, f.Path).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine().Tooltip(f.Path)
					if f.Bytes > 0 {
						nui.Faint(c, nui.SizeText(f.Bytes)).Shrink(0)
					}
				})
			}
		})
	})
	placesBlock(c, p, st, w, it, nui.T("Linked into"))
}

// valueFields are text boxes for the values an item asks for, by name,
// into vals; secret ones hide what is typed.
func valueFields(c *ui.Context, title, tip string, fields []client.CatalogSecret, vals map[string]string, secret bool) {
	k := nui.Tok(c)
	ui.Column(c).Children(func() {
		if h := heading(c, title); tip != "" {
			h.Tooltip(tip)
		}
		ui.Column(c).Gap(10).Children(func() {
			for _, s := range fields {
				ui.Column(c.Key(s.Name)).Gap(4).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, s.Name).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text)
						if s.Optional {
							nui.Faint(c, nui.T("optional"))
						}
					})
					hint := s.Hint.In(nui.Lang())
					if hint == "" {
						hint = nui.T("Value of {0}", s.Name)
					}
					v := vals[s.Name]
					tb := nui.TextBox(c, &v, hint).Tooltip(hint)
					if secret {
						tb.Password()
					}
					vals[s.Name] = v
				})
			}
		})
	})
}

// serverPlan is what installing an MCP server does: the command it runs
// or the URL it reaches, the sign-in or values it asks for, and the
// config each program gets it in.
func serverPlan(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) {
	ui.Column(c).Children(func() {
		if it.Install.URL != "" {
			heading(c, nui.T("Connects to"))
		} else {
			// What running means is the heading's hover tip (SPEC §11.3).
			h := heading(c, nui.T("Runs on this machine"))
			if it.Install.Command != "" {
				h.Tooltip(nui.T("Nothing runs now: each program starts it when an agent first uses it."))
			}
		}
		nui.CodeBox(c, it.Command())
		switch it.Auth {
		case "oauth":
			nui.Faint(c, nui.T("The first time a program uses it, the program asks you to sign in to the vendor in the browser. Paddock does not sign in for you.")).Margin(6, 0, 0, 0)
		case "header":
			nui.Faint(c, nui.T("It wants a key from the vendor: add it in each program's own MCP settings after installing.")).Margin(6, 0, 0, 0)
		case "none":
			if it.Install.URL != "" {
				nui.Faint(c, nui.T("No sign-in needed.")).Margin(6, 0, 0, 0)
			}
		}
		if it.AuthNote.En != "" {
			nui.Faint(c, it.AuthNote.In(nui.Lang())).Margin(4, 0, 0, 0)
		}
	})
	if len(it.Params) > 0 {
		vals := st.params[it.ID]
		if vals == nil {
			vals = map[string]string{}
			st.params[it.ID] = vals
		}
		valueFields(c, nui.T("Values it needs"), "", it.Params, vals, false)
	}
	if len(it.Secrets) > 0 {
		vals := st.secrets[it.ID]
		if vals == nil {
			vals = map[string]string{}
			st.secrets[it.ID] = vals
		}
		// Where the secrets are kept is the heading's hover tip (SPEC §11.3).
		valueFields(c, nui.T("Secrets it asks for"), nui.T("Kept in the library's MCP config on the Hub and written into each program's own config, which starts the server with them."), it.Secrets, vals, true)
	}
	notesBlock(c, it)
	placesBlock(c, p, st, w, it, nui.T("Written into"))
}

// notesBlock is a server's notes from the catalog.
func notesBlock(c *ui.Context, it client.CatalogItem) {
	if len(it.Notes) == 0 {
		return
	}
	k := nui.Tok(c)
	ui.Column(c).Children(func() {
		heading(c, nui.T("Notes"))
		ui.Column(c).Gap(3).Children(func() {
			for _, n := range it.Notes {
				ui.Row(c.Key(n.En)).Gap(6).AlignItems(ui.Start).Children(func() {
					ui.Text(c, "•").FontSize(nui.FSSm).TextColor(k.Text3)
					ui.Text(c, n.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text2).Grow(1).MinWidth(0)
				})
			}
		})
	})
}

// changesBlock is what an update changes: a skill's files, a server's
// command, from the Hub (which fetches the new commit to compare).
func changesBlock(c *ui.Context, p *nui.Page, st *state, it client.CatalogItem) {
	k := nui.Tok(c)
	d := loadPlan(p, st, it)
	ui.Column(c).Children(func() {
		heading(c, nui.T("What the update changes"))
		switch {
		case !d.Ready:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(12, 12)
				nui.Faint(c, nui.T("Comparing with the new version…"))
			})
			return
		case d.Err != nil:
			nui.ErrorText(c, errWords(d.Err, it))
			return
		case d.Value == nil:
			return
		}
		pl := d.Value
		if pl.Was != "" {
			nui.Faint(c, nui.T("Before"))
			nui.CodeBox(c, pl.Was)
			nui.Faint(c, nui.T("After")).Margin(6, 0, 0, 0)
			nui.CodeBox(c, pl.Now)
		}
		if len(pl.Changes) == 0 && pl.Was == "" {
			nui.Faint(c, nui.T("Its files are the same; only the pinned commit moves on."))
		}
		for _, ch := range pl.Changes {
			ui.Column(c.Key(ch.Skill)).Gap(3).Margin(0, 0, 6, 0).Children(func() {
				if len(pl.Changes) > 1 || len(it.Skills) > 1 {
					ui.Text(c, ch.Skill).Font(nui.Mono).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text)
				}
				for _, g := range []struct {
					sign  string
					files []string
					fg    ui.Color
				}{{"+", ch.Added, k.GreenFG}, {"−", ch.Removed, k.RedFG}, {"~", ch.Changed, k.Text2}} {
					for _, f := range g.files {
						ui.Row(c.Key(g.sign + f)).Gap(6).Children(func() {
							ui.Text(c, g.sign).Font(nui.Mono).FontSize(nui.FSXs).TextColor(g.fg).Width(10)
							ui.Text(c, f).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine().Tooltip(f)
						})
					}
				}
			})
		}
	})
}

// placesBlock lists where each program gets the item, from the Hub's
// dry run of the sync.
func placesBlock(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, title string) {
	k := nui.Tok(c)
	d := loadPlan(p, st, it)
	if !d.Ready || d.Value == nil {
		return
	}
	pl := d.Value
	ui.Column(c).Children(func() {
		heading(c, title)
		if len(pl.Links) == 0 {
			nui.Faint(c, nui.T("No program here gets it."))
		}
		ui.Column(c).Gap(5).Children(func() {
			for _, l := range pl.Links {
				ui.Row(c.Key(l.Program)).Gap(8).AlignItems(ui.Center).Children(func() {
					icon, name := l.Program, programName(w, l.Program)
					for _, pr := range w.Programs {
						if pr.ID == l.Program {
							icon = pr.Icon
						}
					}
					nui.Logo(c, icon, name, 14)
					ui.Text(c, name).FontSize(nui.FSXs).TextColor(k.Text2).Width(118).Shrink(0).SingleLine()
					ui.Text(c, l.Path).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine().Tooltip(l.Path)
				})
			}
		})
		for _, pr := range pl.Problems {
			nui.Faint(c.Key(pr), pr).Margin(4, 0, 0, 0)
		}
		if it.Kind == "skill" && pl.Keep != "" {
			nui.Faint(c, nui.T("The library keeps it in {0}; each program gets a link to it.", pl.Keep)).Margin(6, 0, 0, 0)
		}
	})
}

// missingValue says a value it needs is not filled in.
func missingValue(st *state, it client.CatalogItem) bool {
	for _, s := range it.Secrets {
		if !s.Optional && strings.TrimSpace(st.secrets[it.ID][s.Name]) == "" {
			return true
		}
	}
	for _, s := range it.Params {
		if strings.TrimSpace(st.params[it.ID][s.Name]) == "" {
			return true
		}
	}
	return false
}

func detailFoot(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, closed *bool) {
	k := nui.Tok(c)
	busy := st.busy[it.ID]
	if it.Manual() {
		ui.Box(c).Grow(1)
		if it.URL != "" && nui.Btn(c, nui.T("Open its repository"), "open", nui.BtnDefault, nui.BtnMd).Clicked() {
			c.OpenURL(it.URL)
		}
		if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
			*closed = true
		}
		return
	}
	if busy {
		ui.Spinner(c).Size(12, 12)
		ui.Text(c, busyWords(it, st.removing[it.ID])).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1)
	} else if it.Installed != "" {
		if nui.Btn(c, nui.T("Remove"), "", nui.BtnDanger, nui.BtnMd).Clicked() {
			remove(p, st, it)
		}
	} else if missingValue(st, it) && len(it.Reach(w)) > 0 {
		nui.Faint(c, nui.T("Fill in the values it needs to install it."))
	}
	ui.Box(c).Grow(1)
	if it.Installed != "" && !it.Update() {
		if nui.Btn(c, nui.T("Done"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			*closed = true
		}
		return
	}
	if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
		*closed = true
	}
	label, n := nui.T("Install"), 1
	if len(it.Skills) > 1 {
		n = len(it.Skills) - len(st.unpicked[it.ID])
		label = nui.T("Install {0}", n)
	}
	if it.Update() {
		label = nui.T("Update to {0}", it.Install.Commit[:7])
	}
	ok := !busy && n > 0 && len(it.Reach(w)) > 0 && (it.Update() || !missingValue(st, it))
	if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
		install(p, st, it, false)
	}
}

// busyWords says what the detail's install or removal is doing (it
// said "Downloading from …" while a removal ran).
func busyWords(it client.CatalogItem, removing bool) string {
	switch {
	case removing:
		return nui.T("Removing…")
	case it.Kind == "skill":
		return nui.T("Downloading from {0}…", repoText(it))
	}
	return nui.T("Installing…")
}

// licenseWords is a licence in plain words.
func licenseWords(it client.CatalogItem) string {
	if it.LicenseNote.En != "" {
		return it.LicenseNote.In(nui.Lang())
	}
	l := it.License
	switch {
	case it.NonCommercial():
		return nui.T("{0}: non-commercial use only", l)
	case it.LicenseClass == "none" || l == "":
		return nui.T("No licence: the author keeps all rights")
	case it.LicenseClass == "custom":
		return nui.T("Terms of its own: read the licence in the repository")
	case it.LicenseClass == "copyleft":
		return nui.T("{0}: free to use; changes you pass on stay open source", l)
	}
	return nui.T("{0}: free to use, commercial use too", l)
}

// thousands is a number with its thousands marked: 12,984.
func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
