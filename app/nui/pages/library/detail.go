package library

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// An item's detail, before and after it is installed: where it comes
// from, its stars, last update and licence in plain words, what it needs,
// which programs here it reaches, and exactly what installing does
// (plan.go); a collection's skills to pick; a risk note or a caveat above
// the buttons. A drawer at the right, a sheet on a phone.

// sheetW is the detail's width: it shows paths and commands.
const sheetW = 480

// detail is an item's detail while it is open.
type detail struct {
	*page
	it       client.CatalogItem // what the catalog says of it
	at       *ui.Memo[client.CatalogItem]
	form     *form
	peek     *ui.Signal[string]          // the skill of the collection whose SKILL.md shows
	unfolded *ui.Signal[map[string]bool] // a phone's long lists opened whole
	plan     *nui.Loaded[*client.CatalogPlan]
	close    func()
}

func (p *page) openDetail(id string) {
	it := p.now(id)
	if it.ID == "" {
		return
	}
	busy := func() bool { return p.work.Get()[id] != 0 }
	p.OpenDialog(func(open *ui.Signal[bool]) {
		d := &detail{page: p, it: it, at: p.item(id), form: p.form(it), peek: ui.NewSignal(""), unfolded: ui.NewSignalFunc(map[string]bool{}, nil), close: func() { open.Set(false) }}
		d.plan = d.loadPlan()
		title := nui.T("Skill")
		if it.Kind == "mcp" {
			title = nui.T("MCP server")
		}
		kit.Drawer(open, title, func(func()) { ui.Column().Style(s.Gap(16)).Children(d.body) }, func(func()) { d.foot() }, nui.Wide(sheetW), nui.Busy(busy))
	})
}

func (d *detail) update() bool { x := d.at.Get(); return x.Update() }

func (d *detail) body() {
	k, it := nui.Tok(), d.it
	small := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text))
	ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
		itemIcon(it, 40)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			nameLine(it, nui.FSH2+3)
			repoLink(it)
		})
	})
	ui.Text(it.Summary.In(nui.Lang())).Style(s.TextColor(k.Text))
	ui.Column().Style(s.Gap(7)).Children(func() {
		say := func(label, text string, look ...s.Attr) {
			if text != "" {
				fact(label, func() { ui.Text(text).Style(small, s.Of(look...)) })
			}
		}
		if it.Stars > 0 {
			say(nui.T("Stars"), thousands(it.Stars))
		}
		say(nui.T("Updated"), dayText(pushedTime(it)))
		var warn []s.Attr
		if it.NonCommercial() {
			warn = []s.Attr{s.TextColor(k.OrangeFG), s.FontWeight(550)}
		}
		say(nui.T("Licence"), licenseWords(it), warn...)
		if n := len(it.Skills); n > 1 {
			say(nui.T("Contains"), nui.T("{0} skills", n))
		}
		say(nui.T("When used"), it.When.In(nui.Lang()))
		if len(it.Needs) > 0 {
			fact(nui.T("Needs"), func() {
				ui.Column().Style(s.Gap(3), s.MinWidth(0)).Children(func() {
					folding(d, "needs", it.Needs, func(n client.Words) { ui.Text(n.In(nui.Lang())).Style(small) })
				})
			})
		}
		if c := it.Install.Commit; c != "" {
			fact(nui.T("Version"), func() {
				ui.Text(func() string {
					if d.update() {
						was := d.at.Get().Installed
						return nui.T("{0} installed, {1} in the catalog", was[:min(7, len(was))], c[:7])
					}
					return c[:7]
				}).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text2)).Tooltip(nui.T("Installed at this commit; an update is offered when the catalog moves on"))
			})
		}
	})
	if it.Manual() {
		block(nui.T("Set up by hand"), "", func() {
			nui.Faint(nui.T("The catalog has no pinned command for it. Its repository says how to run it; add it with Import."))
		})
		d.notes()
		return
	}
	d.reach()
	ui.Show(d.update, d.changes)
	switch {
	case it.Kind != "skill":
		d.server()
	case len(it.Skills) > 1:
		d.pick()
		d.places(nui.T("Linked into"))
	default:
		d.skill()
	}
	note(k.Well, "checkmark.shield", k.Text2, func() {
		ui.Text(nui.T("A skill is instructions the agent reads; an MCP server is a program that runs on your machine. Install only from sources you trust.")).
			Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
	})
	ui.Text(nui.T("Paddock links to the author's repository and does not redistribute it; the licence and the notes are the author's.")).
		Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3))
}

// note is a colored line with an icon.
func note(bg s.Color, icon string, fg s.Color, text func()) {
	kit.Panel(bg).Style(s.Direction(s.Horizontal), s.Gap(8), s.NoShrink(true), s.Align(s.Start)).Children(func() {
		nui.Icon(icon, 14).Style(s.TextColor(fg), s.AlignSelf(s.Start), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(text)
	})
}

// repoLink is the item's source, opening in the browser.
func repoLink(it client.CatalogItem) {
	ui.ButtonBase().Style(s.Gap(4), s.Align(s.Center), s.AlignSelf(s.Start), s.MaxWidth(s.Percent(100)), s.TextColor(nui.Tok().AccentInk), s.Hover(s.Underline(true))).
		Label(nui.T("Open {0} in the browser", repoText(it))).Tooltip(it.URL).OnClick(func() { openURL(it.URL) }).Children(func() {
		ui.Text(repoText(it)).Style(s.FontSize(nui.FSSm), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		nui.Icon("open", 11)
	})
}

func openURL(u string) {
	if u != "" {
		ui.Current().OpenURL(u)
	}
}

// pick lists a collection's skills with a box each, all picked at first,
// with All and None; each one's SKILL.md opens under the list.
func (d *detail) pick() {
	k, all := nui.Tok(), d.it.Skills
	off := d.form.unpicked
	ui.Column().Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Margin(0, 0, 6, 0)).Children(func() {
			ui.Text(nui.T("Skills in this collection")).Style(s.FontSize(nui.FSSm), s.FontWeight(650), s.TextColor(k.Text))
			nui.Faint(func() string { return nui.T("{0} of {1} picked", len(all)-len(off.Get()), len(all)) })
			ui.Spacer()
			nui.Btn(nui.T("Select all"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() { off.Set(map[string]bool{}) })
			nui.Btn(nui.T("Select none"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() {
				none := map[string]bool{}
				for _, x := range all {
					none[x.Name] = true
				}
				off.Set(none)
			})
		})
		kit.Card().Style(s.Padding(0), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: k.Hairline}).Children(func() {
			folding(d, "skills", all, d.skillRow)
		})
		ui.DynamicOn(d.peek.Get, func(name string) {
			if name != "" {
				ui.Column().Style(s.Margin(10, 0, 0, 0)).Children(func() { block(name+" · SKILL.md", "", func() { d.skillMD(name) }) })
			}
		})
	})
}

func (d *detail) skillRow(x client.CatalogSkill) {
	k := nui.Tok()
	ui.Row().Style(s.Gap(10), s.Padding(8, 10), s.Align(s.Start)).Children(func() {
		nui.CheckBox(func() bool { return !d.form.unpicked.Get()[x.Name] }, x.Name, func(on bool) { put(d.form.unpicked, x.Name, !on) }).Style(s.Margin(1, 0, 0, 0))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(x.Name).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				if x.Risk.En != "" {
					nui.Pill(nui.T("Risk"), nui.ToneWarn).Tooltip(x.Risk.In(nui.Lang()))
				}
				ui.Show(func() bool { return slices.Contains(d.at.Get().InstalledSkills, x.Name) }, func() { nui.Pill(nui.T("Installed"), nui.ToneOK) })
			})
			ui.Text(x.Summary.In(nui.Lang())).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.MaxLines(2))
		})
		shows := func() bool { return d.peek.Get() == x.Name }
		nui.Btn(func() string {
			if shows() {
				return nui.T("Hide")
			}
			return "SKILL.md"
		}, "", nui.BtnGhost, nui.BtnXs).Style(s.NoShrink(true)).Label(nui.T("Show {0}'s SKILL.md", x.Name)).OnClick(func() {
			if shows() {
				d.peek.Set("")
			} else {
				d.peek.Set(x.Name)
			}
		})
	})
}

// phoneFold is how many lines of a long list a phone's detail shows until
// it is opened.
const phoneFold = 3

// folding draws list's lines, on a phone the first phoneFold and a button
// for the rest (key names the list): "Show 5 more", "Show fewer".
func folding[T any](d *detail, key string, list []T, line func(T)) {
	n := len(list)
	if !d.Phone || n <= phoneFold+1 {
		for _, x := range list {
			line(x)
		}
		return
	}
	open := func() bool { return d.unfolded.Get()[key] }
	for _, x := range list[:phoneFold] {
		line(x)
	}
	ui.Show(open, func() {
		for _, x := range list[phoneFold:] {
			line(x)
		}
	})
	nui.Btn(func() string {
		if open() {
			return nui.T("Show fewer")
		}
		return nui.T("Show {0} more", n-phoneFold)
	}, "", nui.BtnGhost, nui.BtnXs).Style(s.AlignSelf(s.Start), s.TextColor(nui.Tok().AccentInk)).OnClick(func() { put(d.unfolded, key, !d.unfolded.Peek()[key]) })
}

// fact is a row of the facts: a faint label, then its value.
func fact(label string, value func()) {
	ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
		ui.Text(label).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text3), s.Width(76), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(value)
	})
}

// block is a part of the detail under its title; tip ("" for none) is the
// title's hover tip.
func block(title, tip string, body func()) {
	ui.Column().Children(func() {
		h := ui.Text(title).Style(s.FontSize(nui.FSSm), s.FontWeight(650), s.TextColor(nui.Tok().Text), s.Margin(0, 0, 6, 0), s.AlignSelf(s.Start))
		if tip != "" {
			h.Tooltip(tip)
		}
		body()
	})
}

// reach says which programs here it reaches, and which it does not and
// why.
func (d *detail) reach() {
	k, it := nui.Tok(), d.it
	type reached struct {
		programs   [][2]string // icon, name
		miss, made string
	}
	at := nui.PickList(d.Page, func(w *client.Workspace) reached {
		reach := it.Reach(w)
		var x reached
		for _, pr := range reach {
			x.programs = append(x.programs, [2]string{pr.Icon, pr.Name})
		}
		if x.miss = missed(w, it, reach); len(it.Supports) > 0 {
			x.made = nui.T("It is made for {0}.", supportNames(w, it.Supports))
		}
		return x
	})
	block(nui.T("Goes to"), "", func() {
		ui.DynamicOnFunc(at.Get, func(x reached) {
			if len(x.programs) == 0 {
				ui.Text(nui.T("No agent program here takes it.")).Style(s.FontSize(nui.FSSm), s.TextColor(k.OrangeFG))
				if x.made != "" {
					nui.Faint(x.made).Style(s.Margin(2, 0, 0, 0))
				}
				return
			}
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for _, pr := range x.programs {
					kit.Well(ui.Row(), nui.RTag).Style(s.Gap(5), s.Height(24), s.Padding(0, 8, 0, 5), s.Align(s.Center)).Children(func() {
						nui.Logo(pr[0], pr[1], 14)
						ui.Text(pr[1]).Style(s.FontSize(nui.FSXs), s.FontWeight(550), s.TextColor(k.Text2), s.SingleLine(true))
					})
				}
			})
			if x.miss != "" {
				nui.Faint(x.miss).Style(s.Margin(6, 0, 0, 0))
			}
		}, nil)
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
			parts = append(parts, nui.T("{0}: no MCP", joined(no)))
		} else {
			parts = append(parts, nui.T("{0}: no skills", joined(no)))
		}
	}
	if len(other) > 0 {
		parts = append(parts, nui.T("{0}: not made for it", joined(other)))
	}
	return strings.Join(parts, nui.T("; "))
}

// supportNames are the programs an item is made for, by name where the
// Hub knows them.
func supportNames(w *client.Workspace, ids []string) string {
	known := map[string]string{"cursor": "Cursor"}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = programOf(w, id).Name
		if out[i] == id && known[id] != "" {
			out[i] = known[id]
		}
	}
	return joined(out)
}

// foot is what is read before installing (the risk, the caveat, why the
// last try failed), and the buttons.
func (d *detail) foot() {
	k, it, p := nui.Tok(), d.it, d.page
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(func() {
		for _, x := range []client.Words{it.Risk, it.Caveat} {
			if x.En != "" {
				note(k.OrangeBG, "bolt", k.OrangeFG, func() {
					ui.Text(x.In(nui.Lang())).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.OrangeFG))
				})
			}
		}
		failed := func() string { return p.errs.Get()[it.ID] }
		ui.Show(func() bool { return failed() != "" }, func() {
			note(k.RedBG, "xmark", k.RedFG, func() { ui.Text(failed).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.RedFG)) })
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(d.buttons)
	})
}

func (d *detail) buttons() {
	it, p := d.it, d.page
	if it.Manual() {
		ui.Spacer()
		if it.URL != "" {
			nui.Btn(nui.T("Open its repository"), "open", nui.BtnDefault, nui.BtnMd).OnClick(func() { openURL(it.URL) })
		}
		nui.Btn(nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).OnClick(d.close)
		return
	}
	in := func() bool { return d.at.Get().Installed != "" }
	doing := func() work { return p.work.Get()[it.ID] }
	picked := func() int { return max(1, len(it.Skills)) - len(d.form.unpicked.Get()) }
	reach := nui.Pick(d.Page, func(w *client.Workspace) bool { return len(it.Reach(w)) > 0 })
	ui.Show(func() bool { return doing() != 0 }, func() {
		ui.Spinner().Style(s.Width(12), s.Height(12))
		ui.Text(func() string { return busyWords(it, doing() == removing) }).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	}, func() {
		ui.Show(in, func() {
			nui.Btn(nui.T("Remove"), "", nui.BtnDanger, nui.BtnMd).OnClick(func() { p.remove(it) })
		}, func() {
			ui.Show(func() bool { return reach.Get() && d.form.missing(it) }, func() {
				nui.Faint(nui.T("Fill in the values it needs to install it.")).Style(s.Shrink(1), s.MinWidth(0))
			})
		})
	})
	ui.Spacer()
	ui.Show(func() bool { return in() && !d.update() }, func() {
		nui.Btn(nui.T("Done"), "", nui.BtnDefault, nui.BtnMd).OnClick(d.close)
	}, func() {
		nui.DialogFoot(func() string {
			switch {
			case d.update():
				return nui.T("Update to {0}", it.Install.Commit[:7])
			case len(it.Skills) > 1:
				return nui.T("Install {0}", picked())
			}
			return nui.T("Install")
		}, nui.BtnPrimary, func() bool {
			return doing() != 0 || picked() == 0 || !reach.Get() || !d.update() && d.form.missing(it)
		}, func() { p.install(d.at.Peek(), false) })(d.close)
	})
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
	t := strconv.Itoa(n)
	for i := len(t) - 3; i > 0; i -= 3 {
		t = t[:i] + "," + t[i:]
	}
	return t
}
