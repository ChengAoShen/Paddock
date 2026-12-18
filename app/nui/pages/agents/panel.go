package agents

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The panel: one program's own things, in a fixed order (PLAN-0.0.23 E1):
// Install (version, update, the other machines that have it) → Model (the
// model or group new conversations start with; another program's way to
// its models) → For new conversations (permissions, reasoning effort) →
// Tools (allowed without asking, never used, team tools and MCP) → More,
// folded: everything used rarely. What is changed is saved; there is no
// Save button.

// part is one part of the panel: its name on the left (above it on a
// phone), what it holds on the right. unverified names the program when
// only its documentation vouches for the setting.
func part(c *ui.Context, p *nui.Page, key, label, sub, unverified string, body func()) {
	partPad(c, p, key, label, sub, unverified, 14, body)
}

// partPad is part with pad above and below it.
func partPad(c *ui.Context, p *nui.Page, key, label, sub, unverified string, pad float32, body func()) {
	k := nui.Tok(c)
	head := func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, label).FontWeight(650).TextColor(k.Text)
			if unverified != "" {
				unverifiedTag(c, unverified)
			}
		})
		if sub != "" {
			nui.Faint(c, sub)
		}
	}
	if p.Phone {
		ui.Column(c.Key(key)).Gap(8).Padding(pad, 0).MinWidth(0).Children(func() {
			ui.Column(c).Gap(2).Children(head)
			body()
		})
		return
	}
	ui.Row(c.Key(key)).AlignItems(ui.Start).Gap(16).Padding(pad, 0).MinWidth(0).Children(func() {
		ui.Column(c).Width(150).Shrink(0).Gap(2).PaddingTop(5).Children(head)
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(body)
	})
}

// fields is a row of labelled controls in a part: wrapping on a desktop,
// one under another on a phone.
func fields(c *ui.Context, p *nui.Page, build func()) {
	if p.Phone {
		ui.Column(c).Gap(12).Children(build)
		return
	}
	ui.Row(c).Wrap().Gap(16).AlignItems(ui.End).Children(build)
}

// panel is program pr's panel on machine m. Another machine's programs
// are only installed or updated there: their settings are the Hub's.
func panel(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program, m onMachine) {
	k := nui.Tok(c)
	if w == nil || pr.ID == "" {
		return
	}
	full := can(w, "full")
	ui.Column(c.Key("panel-"+pr.ID)).Gap(0).Dividers(1, k.Hairline).MinWidth(0).Children(func() {
		// The head: what it is, and what it misses under Paddock.
		l, tip := limitLine(pr)
		if !p.Phone || pr.Installed && l != "" {
			ui.Column(c).Gap(2).Padding(12, 0).MinWidth(0).Children(func() {
				if !p.Phone {
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						nui.Logo(c, pr.Icon, pr.Name, 26)
						name := ui.Text(c, pr.Name).FontSize(17).FontWeight(700).TextColor(k.Text).SingleLine()
						if pr.Installed && l == "" && tip != "" {
							name.Tooltip(tip)
						}
					})
				}
				if pr.Installed && l != "" {
					nui.Faint(c, l).Tooltip(tip)
				}
			})
		}
		installPart(c, p, st, w, pr, m, full)
		if !pr.Installed || !m.here || !full {
			return
		}
		cur := w.Defaults[pr.ID]
		save := func(change func(d *client.AgentDefault)) { saveDefault(p, st, pr.ID, cur, change, nil) }
		modelPart(c, p, st, w, pr, cur, save)
		newPart(c, p, pr, cur, save)
		d := draftOf(st, pr, cur)
		toolsPart(c, p, st, w, pr, d)
		morePart(c, p, st, w, pr, cur, d, save)
		autosave(c, p, st, pr, cur, d)
		for _, e := range []string{d.err, st.errs[pr.ID]} {
			if e != "" {
				ui.Row(c).Padding(10, 0).Children(func() { nui.ErrorText(c, e) })
			}
		}
	})
}

// saveDefault saves agent id's defaults as change makes them, from cur.
func saveDefault(p *nui.Page, st *state, id string, cur client.AgentDefault, change func(d *client.AgentDefault), done func(error)) {
	d := cur
	change(&d)
	delete(st.errs, id)
	p.App.DoErr(func(ctx context.Context, s client.Source) error {
		ops, ok := s.(client.SettingsAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return ops.SetDefault(ctx, id, d)
	}, func(err error) {
		if err != nil {
			st.errs[id] = nui.ErrText(err)
		}
		if done != nil {
			done(err)
		}
	})
}

// installPart is the version, an update or install, and the other
// machines that have it (one click shows them).
func installPart(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program, m onMachine, full bool) {
	k := nui.Tok(c)
	part(c, p, "install", nui.T("Install"), "", "", func() {
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if !pr.Installed {
				ui.Text(c, nui.T("Not installed")).TextColor(k.Text3).SingleLine()
			} else {
				v := pr.Version
				if v == "" {
					v = "—"
				}
				ui.Text(c, v).Font(nui.Mono).TextColor(k.Text).SingleLine()
				if pr.OutOfDate() {
					nui.GoldChip(c, nui.T("Update to {0} or later", pr.MinVersion))
				} else if pr.Latest != "" && pr.Version != "" && pr.Latest != pr.Version {
					nui.GoldChip(c, nui.T("{0} available", pr.Latest))
				}
			}
			// A newer version than this machine has, and an installer.
			update := pr.Installed && pr.Latest != "" && pr.Version != "" && pr.Latest != pr.Version && pr.Install != ""
			if (!pr.Installed || update) && pr.Install != "" {
				installButton(c, p, st, pr, m.dev(), update, !full)
			}
		})
		if others := alsoOn(m.ms, m.cur, pr.ID); len(others) > 0 {
			ui.Row(c.Key("also")).Gap(2).AlignItems(ui.Center).MinWidth(0).Wrap().Children(func() {
				nui.Faint(c, nui.T("Also on:")).SingleLine().Shrink(0)
				for _, o := range others {
					if nui.Btn(c.Key(o.ID), o.Name, "", nui.BtnGhost, nui.BtnXs).Clicked() {
						machineChoiceOf(p.App).id = o.ID
					}
				}
			})
		}
	})
}

// modelPart is the model or group new conversations start with. Claude
// Code and Codex go through the quota pool always; another program has
// its way first, its own sign-in or the pool, and how it is wired.
func modelPart(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program, cur client.AgentDefault, save func(func(*client.AgentDefault))) {
	id := pr.ID
	sub := ""
	if client.RoutesByModel(id) {
		sub = nui.T("Through the quota pool")
	}
	part(c, p, "model", nui.T("Model"), sub, "", func() {
		if !client.RoutesByModel(id) {
			routeChoice(c, p, w, id, cur, save)
		}
		v := cur.Model
		if fit(p, nui.ModelPicker(c, &v, defaultModels(w, id, cur), "", 280)).Changed() {
			save(func(d *client.AgentDefault) { d.Model = v })
		}
		if client.RoutesByModel(id) {
			nui.Faint(c, nui.T("New conversations start with this model or group. When an account runs out the pool moves to the next; accounts and groups are on the Quotas page."))
			return
		}
		wiringLine(c, p, st, pr, wayOf(cur, id))
	})
}

// wiring is how a program is set up (AgentSetup), read when its panel
// shows.
type wiring struct {
	busy, loaded bool
	v            *client.AgentSetup
}

func wiringOf(p *nui.Page, st *state, id string) *wiring {
	wr := st.wiring[id]
	if wr == nil {
		wr = &wiring{}
		st.wiring[id] = wr
	}
	if wr.loaded || wr.busy {
		return wr
	}
	ops, ok := p.App.Backend().Source().(client.LocalAgents)
	if !ok {
		wr.loaded = true
		return wr
	}
	wr.busy = true
	p.App.Background(func() {
		v, err := ops.AgentSetup(context.Background(), id)
		p.App.Update(func() {
			wr.busy, wr.loaded = false, true
			if err == nil {
				wr.v = v
			}
		})
	})
	return wr
}

// wiringLine says how a program other than Claude Code and Codex is
// wired: not yet to the pool it is to use, or still to the pool it left
// (the 恢复 of PLAN-0.0.23 A5, with what putting it back does); and Set up,
// the sheet that wires it.
func wiringLine(c *ui.Context, p *nui.Page, st *state, pr client.Program, way string) {
	id := pr.ID
	wr := wiringOf(p, st, id)
	v := wr.v
	ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		switch {
		case v == nil:
		case way == wayPool && v.Wireable && !v.Gateway:
			nui.Faint(c, nui.T("Not wired to the pool yet"))
		case way == wayPool && !v.Wireable && v.Note != "":
			nui.Faint(c, v.Note)
		case way == wayDirect && v.Wired:
			nui.Faint(c, restoreLine(v.Restore))
			if fit(p, nui.Btn(c, nui.T("Put back"), "", nui.BtnDefault, nui.BtnSm)).Disabled(wr.busy).Clicked() && !wr.busy {
				putBack(p, st, wr, id)
			}
		}
		if fit(p, nui.Btn(c, nui.T("Set up"), "", nui.BtnDefault, nui.BtnSm)).Clicked() {
			openSetup(st, id)
		}
	})
}

// restoreLine is what putting a wiring back does, by AgentSetup.Restore.
func restoreLine(state string) string {
	switch state {
	case "safe":
		return nui.T("Its settings still point at the pool; putting them back restores them as they were")
	case "changed":
		return nui.T("Its settings still point at the pool and were changed since; only Paddock's part goes back")
	case "incomplete":
		return nui.T("Its settings still point at the pool; Paddock's record is incomplete, so only its part goes back")
	}
	return nui.T("Its settings still point at the pool")
}

// putBack is 恢复: Paddock's wiring of the program's settings put back.
func putBack(p *nui.Page, st *state, wr *wiring, id string) {
	ops, ok := p.App.Backend().Source().(client.LocalAgents)
	if !ok {
		st.errs[id] = nui.ErrText(client.ErrUnsupported)
		return
	}
	wr.busy = true
	p.App.Background(func() {
		v, err := ops.SetUpAgent(context.Background(), id, "restore", "")
		p.App.Update(func() {
			wr.busy = false
			if err != nil {
				st.errs[id] = nui.ErrText(err)
				return
			}
			wr.v = v
			p.App.Refresh()
		})
	})
}

// newPart is what a new conversation starts with besides its model: its
// permissions and reasoning effort, from the lists the program reported.
func newPart(c *ui.Context, p *nui.Page, pr client.Program, cur client.AgentDefault, save func(func(*client.AgentDefault))) {
	modes, efforts := modesOf(pr), effortsOf(pr)
	offer := pr.UserDefaultMode == "bypassPermissions" && cur.Mode == ""
	if len(modes) == 0 && len(efforts) == 0 && !offer {
		return
	}
	note := ""
	if pr.Tunable.Unverified {
		note = pr.Name
	}
	part(c, p, "new", nui.T("For new conversations"), nui.T("Each conversation can change them"), note, func() {
		if offer {
			// Not inherited: offered once; either answer is kept as the
			// default mode, which hides this.
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.T("Your Claude Code defaults to bypass. Paddock asks before changes.")).FontSize(nui.FSSm).TextColor(nui.Tok(c).Text2)
				if nui.Btn(c, nui.T("Use bypass here too"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					save(func(d *client.AgentDefault) { d.Mode = "bypassPermissions" })
				}
				if nui.Btn(c, nui.T("Dismiss"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					save(func(d *client.AgentDefault) { d.Mode = "default" })
				}
			})
		}
		fields(c, p, func() {
			if len(modes) > 0 {
				editorField(c, p, nui.T("Permissions"), "", func() {
					opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}}
					for _, m := range modes {
						opts = append(opts, nui.Option{Value: m[0], Label: nui.AgentChoice(m[0], m[1])})
					}
					v := cur.Mode
					if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Changed() {
						save(func(d *client.AgentDefault) { d.Mode = v })
					}
				})
			}
			if len(efforts) > 0 {
				editorField(c, p, nui.T("Reasoning effort"), "", func() {
					opts := []nui.Option{{Value: "", Label: nui.T("Default")}}
					for _, e := range efforts {
						opts = append(opts, nui.Option{Value: e[0], Label: nui.AgentChoice(e[0], e[1])})
					}
					v := cur.Effort
					if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Changed() {
						save(func(d *client.AgentDefault) { d.Effort = v })
					}
				})
			}
		})
	})
}

// toolsPart is the program's tools, one line each with Change: the tools
// it runs without asking and those it never uses (edited in place), and
// the team tools and MCP servers it is given from Extensions.
func toolsPart(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program, d *draft) {
	k := nui.Tok(c)
	note := ""
	if pr.Tunable.Unverified && pr.Tunable.Tools {
		note = pr.Name
	}
	line := func(key, label, value string, open bool, change func()) {
		r := ui.Row(c.Key(key)).Gap(10).MinWidth(0).AlignItems(ui.Center)
		if p.Phone {
			r.MinHeight(44)
		}
		r.Children(func() {
			ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text2).Width(110).Shrink(0).SingleLine()
			ui.Text(c, value).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(value)
			label := nui.T("Change")
			if open {
				label = nui.T("Done")
			}
			b := nui.Btn(c, label, "", nui.BtnDefault, nui.BtnXs).Shrink(0)
			if p.Phone {
				b.Height(44)
			}
			if b.Clicked() {
				change()
			}
		})
	}
	list := func(xs []string) string {
		if len(xs) == 0 {
			return nui.T("None set")
		}
		return strings.Join(xs, " · ")
	}
	part(c, p, "tools", nui.T("Tools"), "", note, func() {
		if pr.Tunable.Tools {
			for _, t := range []struct {
				key, label, hint string
				list             *[]string
				typed            *string
			}{
				{"allow", nui.T("Allowed without asking"), nui.T("A tool or rule, such as Bash(git diff:*) or WebSearch"), &d.allow, &d.allowIn},
				{"deny", nui.T("Never used"), nui.T("A tool or rule, such as Edit or Bash(rm *)"), &d.deny, &d.denyIn},
			} {
				ek := pr.ID + "/" + t.key
				open := st.edit[ek]
				line(t.key, t.label, list(*t.list), open, func() { st.edit[ek] = !open })
				if open {
					ui.Column(c.Key(t.key + "-edit")).Children(func() { chipList(c, p, t.list, t.typed, t.hint) })
				}
			}
		}
		n := 0
		for _, it := range w.Library {
			if it.Kind == "mcp" && slices.Contains(it.Targets, pr.ID) {
				n++
			}
		}
		line("mcp", nui.T("Team tools & MCP"), nui.T("{0} from Extensions", n), false, func() { p.Go("/library") })
	})
}
