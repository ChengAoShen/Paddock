package library

// An item's detail, before and after it is installed: where it comes
// from, its stars, last update and licence in plain words, what it needs,
// which programs here it reaches, and exactly what installing does (a
// skill's SKILL.md and the files linked where; a server's command or URL
// and the secrets it asks for; a collection's skills to pick; a risk
// note above the buttons). A sheet from the right side, from the bottom
// on a phone.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
			_, _, sb, _ := c.SafeArea()
			backdrop.Background(k.Scrim).Justify(ui.End).AlignItems(ui.Stretch)
			panel.Width(ww).MaxHeight(wh*.9).Radius(18, 18, 0, 0).PaddingBottom(sb)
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
		if it.Risk.En != "" {
			// Above the buttons, where it is read before installing.
			ui.Row(c).Gap(8).Margin(0, 20, 12, 20).Padding(10, 12).Radius(nui.RTile).Background(k.OrangeBG).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "bolt", 14).TextColor(k.OrangeFG)
				ui.Text(c, it.Risk.In(nui.Lang())).FontSize(nui.FSSm).FontWeight(550).TextColor(k.OrangeFG).Grow(1).MinWidth(0)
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
	if b.Clicked() {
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
		// The catalog says what it needs in English only, so far.
		if len(it.Needs) > 0 && nui.Lang() != "zh" {
			fact(c, nui.T("Needs"), func() {
				ui.Column(c).Gap(3).MinWidth(0).Children(func() {
					for _, n := range it.Needs {
						ui.Text(c.Key(n.En), n.In(nui.Lang())).FontSize(nui.FSSm).TextColor(k.Text)
					}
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
	reachBlock(c, w, it)
	if len(it.Skills) > 1 {
		pickBlock(c, st, it)
	}
	if it.Kind == "skill" && len(it.Skills) > 1 {
		placesBlock(c, p, w, it, nui.T("Linked into"))
	} else if it.Kind == "skill" {
		skillPlan(c, p, w, it)
	} else {
		serverPlan(c, p, st, w, it)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Start).Padding(10, 12).Radius(nui.RTile).Background(k.Well).Children(func() {
		nui.Icon(c, "checkmark.shield", 14).TextColor(k.Text2)
		ui.Text(c, nui.T("A skill is instructions the agent reads; an MCP server is a program that runs on your machine. Install only from sources you trust.")).
			FontSize(nui.FSSm).TextColor(k.Text2).Grow(1).MinWidth(0)
	})
	if e := st.errs[it.ID]; e != "" {
		nui.ErrorText(c, e)
	}
}

// pickBlock lists a collection's skills with a box each, all picked at
// first, with All and None.
func pickBlock(c *ui.Context, st *state, it client.CatalogItem) {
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
		nui.CardList(c, func() {
			for _, s := range it.Skills {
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
						})
						ui.Text(c, s.Summary.In(nui.Lang())).FontSize(nui.FSXs).TextColor(k.Text2).MaxLines(2)
					})
				})
			}
		})
	})
}

// fact is a row of the facts: a faint label, then its value.
func fact(c *ui.Context, label string, value func()) {
	ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(nui.FSSm).TextColor(nui.Tok(c).Text3).Width(76).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Children(value)
	})
}

// heading is a block's title in the detail.
func heading(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(nui.FSSm).FontWeight(650).TextColor(nui.Tok(c).Text).Margin(0, 0, 6, 0)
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

func loadPlan(p *nui.Page, id string) nui.Data[*client.CatalogPlan] {
	return nui.Load(p.App, "catalog-plan:"+id, func(ctx context.Context, s client.Source) (*client.CatalogPlan, error) {
		ci, ok := s.(client.CatalogInstaller)
		if !ok {
			return nil, nil
		}
		return ci.PlanCatalog(ctx, id)
	})
}

// skillPlan is what installing a skill does: its SKILL.md, its files, and
// the folder each program gets linked.
func skillPlan(c *ui.Context, p *nui.Page, w *client.Workspace, it client.CatalogItem) {
	k := nui.Tok(c)
	ui.Column(c).Children(func() {
		heading(c, "SKILL.md")
		text := it.SkillMD
		if text == "" {
			text = fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n", it.Name, it.Summary.En, it.Name)
		}
		box := ui.Scroll(c).MaxHeight(220).Radius(nui.RTile).Background(k.Well)
		box.Children(func() {
			ui.Text(c, strings.TrimRight(text, "\n")).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Padding(10, 12).Selectable()
		})
		if it.SkillMD == "" {
			nui.Faint(c, nui.T("Sample: the catalog will show the whole file at the pinned commit.")).Margin(4, 0, 0, 0)
		}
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
					ui.Text(c, f.Path).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
					if f.Bytes > 0 {
						nui.Faint(c, nui.SizeText(f.Bytes)).Shrink(0)
					}
				})
			}
		})
	})
	placesBlock(c, p, w, it, nui.T("Linked into"))
}

// serverPlan is what installing an MCP server does: the command it runs
// or the URL it reaches, the sign-in or secrets it asks for, and the
// config each program gets it in.
func serverPlan(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem) {
	k := nui.Tok(c)
	ui.Column(c).Children(func() {
		if it.Install.URL != "" {
			heading(c, nui.T("Connects to"))
		} else {
			heading(c, nui.T("Runs on this machine"))
		}
		nui.CodeBox(c, it.Command())
		switch it.Auth {
		case "oauth":
			nui.Faint(c, nui.T("Signs in through the browser (OAuth) the first time an agent uses it.")).Margin(6, 0, 0, 0)
		case "none":
			if it.Install.URL != "" {
				nui.Faint(c, nui.T("No sign-in needed.")).Margin(6, 0, 0, 0)
			}
		}
	})
	if len(it.Secrets) > 0 {
		ui.Column(c).Children(func() {
			heading(c, nui.T("Secrets it asks for"))
			vals := st.secrets[it.ID]
			if vals == nil {
				vals = map[string]string{}
				st.secrets[it.ID] = vals
			}
			ui.Column(c).Gap(10).Children(func() {
				for _, s := range it.Secrets {
					ui.Column(c.Key(s.Name)).Gap(4).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, s.Name).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text)
							if s.Optional {
								nui.Faint(c, nui.T("optional"))
							}
						})
						v := vals[s.Name]
						hint := s.Hint.En
						if nui.Lang() == "zh" {
							hint = s.Hint.Zh // "" until the catalog has the words
						}
						if hint == "" {
							hint = nui.T("Value of {0}", s.Name)
						}
						nui.TextBox(c, &v, hint).Password()
						vals[s.Name] = v
					})
				}
			})
			nui.Faint(c, nui.T("Kept in the Hub's secret store; the programs' configs name them as variables, never the values.")).Margin(8, 0, 0, 0)
		})
	}
	placesBlock(c, p, w, it, nui.T("Written into"))
}

// placesBlock lists where each program gets the item, from the source's
// plan.
func placesBlock(c *ui.Context, p *nui.Page, w *client.Workspace, it client.CatalogItem, title string) {
	k := nui.Tok(c)
	d := loadPlan(p, it.ID)
	if !d.Ready || d.Value == nil || len(d.Value.Links) == 0 {
		return
	}
	ui.Column(c).Children(func() {
		heading(c, title)
		ui.Column(c).Gap(5).Children(func() {
			for _, l := range d.Value.Links {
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
		if it.Kind == "skill" {
			nui.Faint(c, nui.T("The library keeps it in {0}; each program gets a link to it.", d.Value.Keep)).Margin(6, 0, 0, 0)
		}
	})
}

// missingSecret says a secret it needs is not filled in.
func missingSecret(st *state, it client.CatalogItem) bool {
	for _, s := range it.Secrets {
		if !s.Optional && strings.TrimSpace(st.secrets[it.ID][s.Name]) == "" {
			return true
		}
	}
	return false
}

func detailFoot(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it client.CatalogItem, closed *bool) {
	k := nui.Tok(c)
	busy := st.busy[it.ID]
	if busy {
		ui.Spinner(c).Size(12, 12)
		ui.Text(c, nui.T("Installing…")).FontSize(nui.FSSm).TextColor(k.Text2)
	} else if it.Installed != "" {
		if nui.Btn(c, nui.T("Remove"), "", nui.BtnDanger, nui.BtnMd).Clicked() {
			remove(p, st, it)
		}
	} else if missingSecret(st, it) && len(it.Reach(w)) > 0 {
		nui.Faint(c, nui.T("Fill in the secrets it needs to install it."))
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
	ok := !busy && n > 0 && len(it.Reach(w)) > 0 && !missingSecret(st, it)
	if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
		install(p, st, it, false)
	}
}

// licenseWords is a licence in plain words.
func licenseWords(it client.CatalogItem) string {
	if it.LicenseNote.En != "" {
		return it.LicenseNote.In(nui.Lang())
	}
	l := it.License
	switch {
	case it.NonCommercial():
		if l == "" {
			l = "CC BY-NC"
		}
		if strings.HasPrefix(l, "CC-BY-NC") {
			l = "CC BY-NC" + strings.TrimPrefix(strings.ReplaceAll(strings.TrimPrefix(l, "CC-BY-NC"), "-", " "), "")
		}
		return nui.T("{0}: non-commercial use only", l)
	case it.LicenseClass == "none" || l == "":
		return nui.T("No licence: the author keeps all rights")
	case it.LicenseClass == "custom" || l == "other" || l == "mixed" || l == "custom":
		return nui.T("Terms of its own: read the licence in the repository")
	case it.LicenseClass == "copyleft":
		return nui.T("{0}: free to use; changes you pass on stay open source", l)
	case strings.HasPrefix(l, "CC-BY"):
		return nui.T("{0}: free to use with credit to the author", l)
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
