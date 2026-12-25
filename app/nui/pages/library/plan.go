package library

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// What installing an item does, in its detail: a skill's SKILL.md at the
// pinned commit, fetched through the Hub and shown as plain text, and the
// folders each program links; a server's command or URL, the values it
// asks for and the config each program gets; an update's changes.

// loadPlan is the Hub's plan for installing it: a dry run of the sync,
// and an update's changes.
func (d *detail) loadPlan() *nui.Loaded[*client.CatalogPlan] {
	it := d.it
	return nui.LoadLatest(d.Page, func() (string, nui.Fetch[*client.CatalogPlan]) {
		skills := d.form.picked(it)
		return planKey(it, skills), func(ctx context.Context, src client.Source) (*client.CatalogPlan, error) {
			ci, ok := src.(client.LibraryAPI)
			if !ok {
				return nil, nil
			}
			return ci.PlanCatalog(ctx, it.ID, skills)
		}
	})
}

// reading is what shows while something is fetched.
func reading(text string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Spinner().Style(s.Width(12), s.Height(12))
		ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text3))
	})
}

func code(text string, look ...s.Attr) ui.Element {
	return ui.Text(text).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text)).Style(look...)
}

// oneLine is a path in code, cut at its end with the whole in its tip.
func oneLine(text string) { code(text, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(text) }

// skillMD is a skill's SKILL.md at the pinned commit, fetched through the
// Hub on demand, as plain text.
func (d *detail) skillMD(skill string) {
	k, it := nui.Tok(), d.it
	md := nui.Load(d.Page, "skillmd:"+it.ID+"|"+skill, func(ctx context.Context, src client.Source) (string, error) {
		ci, ok := src.(client.LibraryAPI)
		if !ok {
			return "", nil
		}
		return ci.SkillMD(ctx, it.ID, skill)
	})
	ui.DynamicOn(func() nui.Data[string] { return md.Get() }, func(x nui.Data[string]) {
		switch {
		case !x.Ready:
			kit.Panel(k.Well).Style(s.NoShrink(true)).Children(func() { reading(nui.T("Reading SKILL.md from its repository…")) })
		case x.Err != nil:
			nui.ErrorText(errWords(x.Err, it))
		default:
			kit.Well(nui.Scroll(), nui.RTile).Style(s.MaxHeight(260)).Children(func() {
				code(strings.TrimRight(x.Value, "\n"), s.Padding(10, 12)).Selectable()
			})
			if c := it.Install.Commit; c != "" {
				nui.Faint(nui.T("As it is at {0}, the commit the catalog pins.", c[:7])).Style(s.Margin(4, 0, 0, 0))
			}
		}
	})
}

// skill is what installing a skill does: its SKILL.md, its files, and the
// folder each program gets linked.
func (d *detail) skill() {
	block("SKILL.md", "", func() { d.skillMD("") })
	block(nui.T("Files"), "", func() {
		files := d.it.Files
		if len(files) == 0 {
			files = []client.CatalogFile{{Path: "SKILL.md"}}
		}
		ui.Column().Style(s.Gap(3)).Children(func() {
			for _, f := range files {
				ui.Row().Style(s.Gap(8)).Children(func() {
					oneLine(f.Path)
					if f.Bytes > 0 {
						nui.Faint(nui.SizeText(f.Bytes)).Style(s.NoShrink(true))
					}
				})
			}
		})
	})
	d.places(nui.T("Linked into"))
}

// values are text boxes for the values an item asks for, by name; secret
// ones hide what is typed.
func (d *detail) values(title, tip string, fields []client.CatalogSecret, secret bool) {
	if len(fields) == 0 {
		return
	}
	block(title, tip, func() {
		ui.Column().Style(s.Gap(10)).Children(func() {
			for _, x := range fields {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						code(x.Name)
						if x.Optional {
							nui.Faint(nui.T("optional"))
						}
					})
					hint := x.Hint.In(nui.Lang())
					if hint == "" {
						hint = nui.T("Value of {0}", x.Name)
					}
					nui.TextBox(d.form.values[x.Name], hint).Password(secret).Tooltip(hint)
				})
			}
		})
	})
}

// server is what installing an MCP server does: the command it runs or the
// URL it reaches, the sign-in or values it asks for, and the config each
// program gets it in.
func (d *detail) server() {
	it := d.it
	// What running means is the heading's hover tip (SPEC §11.3).
	title, tip := nui.T("Runs on this machine"), ""
	if it.Install.URL != "" {
		title = nui.T("Connects to")
	} else if it.Install.Command != "" {
		tip = nui.T("Nothing runs now: each program starts it when an agent first uses it.")
	}
	block(title, tip, func() {
		nui.CodeBox(it.Command())
		say := func(text string) {
			if text != "" {
				nui.Faint(text).Style(s.Margin(6, 0, 0, 0))
			}
		}
		switch {
		case it.Auth == "oauth":
			say(nui.T("The first time a program uses it, the program asks you to sign in to the vendor in the browser. Paddock does not sign in for you."))
		case it.Auth == "header":
			say(nui.T("It wants a key from the vendor: add it in each program's own MCP settings after installing."))
		case it.Auth == "none" && it.Install.URL != "":
			say(nui.T("No sign-in needed."))
		}
		say(it.AuthNote.In(nui.Lang()))
	})
	d.values(nui.T("Values it needs"), "", it.Params, false)
	// Where the secrets are kept is the heading's hover tip (SPEC §11.3).
	d.values(nui.T("Secrets it asks for"), nui.T("Kept in the library's MCP config on the Hub and written into each program's own config, which starts the server with them."), it.Secrets, true)
	d.notes()
	d.places(nui.T("Written into"))
}

// notes are a server's notes from the catalog.
func (d *detail) notes() {
	if len(d.it.Notes) == 0 {
		return
	}
	k := nui.Tok()
	block(nui.T("Notes"), "", func() {
		ui.Column().Style(s.Gap(3)).Children(func() {
			for _, n := range d.it.Notes {
				ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
					ui.Text("•").Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
					ui.Text(n.In(nui.Lang())).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.Grow(1), s.MinWidth(0))
				})
			}
		})
	})
}

// planned draws the plan once it is read, and anew as another comes.
func (d *detail) planned(draw func(x nui.Data[*client.CatalogPlan])) {
	ui.DynamicOnFunc(d.plan.Get, draw, func(a, b nui.Data[*client.CatalogPlan]) bool {
		return a.Ready == b.Ready && a.Value == b.Value && a.Err == b.Err
	})
}

// changes is what an update changes: a skill's files, a server's command,
// from the Hub (which fetches the new commit to compare).
func (d *detail) changes() {
	k := nui.Tok()
	block(nui.T("What the update changes"), "", func() {
		d.planned(func(x nui.Data[*client.CatalogPlan]) {
			pl := x.Value
			switch {
			case !x.Ready:
				reading(nui.T("Comparing with the new version…"))
				return
			case x.Err != nil:
				nui.ErrorText(errWords(x.Err, d.it))
				return
			case pl == nil:
				return
			}
			if pl.Was != "" {
				nui.Faint(nui.T("Before"))
				nui.CodeBox(pl.Was)
				nui.Faint(nui.T("After")).Style(s.Margin(6, 0, 0, 0))
				nui.CodeBox(pl.Now)
			} else if len(pl.Changes) == 0 {
				nui.Faint(nui.T("Its files are the same; only the pinned commit moves on."))
			}
			for _, ch := range pl.Changes {
				ui.Column().Style(s.Gap(3), s.Margin(0, 0, 6, 0)).Children(func() {
					if len(pl.Changes) > 1 || len(d.it.Skills) > 1 {
						code(ch.Skill, s.FontWeight(600))
					}
					lines := func(sign string, fg s.Color, files []string) {
						for _, f := range files {
							ui.Row().Style(s.Gap(6)).Children(func() {
								code(sign, s.TextColor(fg), s.Width(10), s.NoShrink(true))
								oneLine(f)
							})
						}
					}
					lines("+", k.GreenFG, ch.Added)
					lines("−", k.RedFG, ch.Removed)
					lines("~", k.Text2, ch.Changed)
				})
			}
		})
	})
}

// places lists where each program gets the item, from the Hub's dry run of
// the sync.
func (d *detail) places(title string) {
	d.planned(func(x nui.Data[*client.CatalogPlan]) {
		pl := x.Value
		if pl == nil {
			return
		}
		block(title, "", func() {
			if len(pl.Links) == 0 {
				nui.Faint(nui.T("No program here gets it."))
			}
			ui.Column().Style(s.Gap(5)).Children(func() {
				w := ui.Untrack(d.Workspace)
				for _, l := range pl.Links {
					pr := programOf(w, l.Program)
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						nui.Logo(pr.Icon, pr.Name, 14)
						ui.Text(pr.Name).Style(s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text2), s.Width(118), s.NoShrink(true), s.SingleLine(true))
						oneLine(l.Path)
					})
				}
			})
			for _, text := range pl.Problems {
				nui.Faint(text).Style(s.Margin(4, 0, 0, 0))
			}
			if d.it.Kind == "skill" && pl.Keep != "" {
				nui.Faint(nui.T("The library keeps it in {0}; each program gets a link to it.", pl.Keep)).Style(s.Margin(6, 0, 0, 0))
			}
		})
	})
}
