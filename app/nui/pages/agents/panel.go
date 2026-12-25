package agents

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

// The panel: one program's own things, in a fixed order (PLAN-0.0.23 E1):
// Install (version, update, the other machines that have it) → Model (the
// model or group new conversations start with; another program's way to
// its models) → For new conversations (permissions, reasoning effort) →
// Tools (allowed without asking, never used, team tools and MCP) → More,
// folded: everything used rarely. What is changed is saved; there is no
// Save button.

// panel is program pr's panel while it shows.
type panel struct {
	p  *page
	pr client.Program // as the machine has it: another is another panel
	at place

	// saving is the defaults as just set, until the source says them.
	saving *ui.Signal[*client.AgentDefault]
	failed *ui.Signal[string]
	bad    *ui.Signal[bool] // what is typed cannot be saved
	form   *nui.Form[draft] // the settings edited as text
}

// panel is the chosen program's panel on the machine shown. Another
// machine's programs are only installed or updated there: their settings
// are the Hub's. It is made anew for another program, or as what this one
// can take changed; what was typed is saved as it goes.
func (p *page) panel() {
	type which struct {
		pr, dev    string
		here, full bool
		more       bool // a phone's page of the rest
	}
	ui.DynamicOn(func() which {
		pr, _ := p.chosen()
		return which{keyOf(pr), p.at.Get().dev.ID, p.at.Get().here, p.full(), p.Phone && p.Query("part") == "more"}
	}, func(x which) {
		pr := ui.Untrack(func() client.Program { pr, _ := p.chosen(); return pr })
		if pr.ID == "" {
			return
		}
		d := &panel{p: p, pr: pr, at: p.at.Peek(), saving: ui.NewSignal[*client.AgentDefault](nil), failed: ui.NewSignal(""), bad: ui.NewSignal(false)}
		if p.Phone {
			d.phone(x.here && x.full, x.more) // phone.go
			return
		}
		ui.Column().Style(s.Gap(0), s.MinWidth(0)).Dividers(s.Rule{Width: 1, Color: nui.Tok().Hairline}).Children(func() {
			d.head()
			d.install()
			if !pr.Installed || !x.here || !x.full {
				return
			}
			d.begin()
			d.model()
			d.fresh()
			d.tools()
			d.more() // more.go
			d.errors()
		})
	})
}

// errors say why what was typed or chosen is not saved.
func (d *panel) errors() {
	for _, wrong := range []func() string{d.wrong, d.failed.Get} {
		ui.Show(func() bool { return wrong() != "" }, func() { ui.Row().Style(s.Padding(10, 0)).Children(func() { nui.ErrorText(wrong) }) })
	}
}

// known is the program's defaults as the source has them.
func (d *panel) known() client.AgentDefault { return d.p.Workspace().Defaults[d.pr.ID] }

// cur is the program's defaults, as just set while that is saved.
func (d *panel) cur() client.AgentDefault {
	if x := d.saving.Get(); x != nil {
		return *x
	}
	return d.known()
}

// begin starts following the settings, and the form of those typed.
func (d *panel) begin() {
	// The source said something new: it has what was set.
	ui.Watch(func() string { return keyOf(d.known()) }, func(string, string) { d.saving.Set(nil) })
	d.form = nui.NewForm(nui.FormOpts[draft]{
		Remote: func() draft { return newDraft(d.cur(), d.pr.Tunable) },
		Same:   func(a, b draft) bool { return a.key(d.pr) == b.key(d.pr) },
		Save: func(v draft, done func(error)) {
			dirs, prompt := takes(d.pr)
			next, err := v.apply(d.cur(), d.pr.Tunable, dirs, prompt)
			if err != nil {
				d.bad.Set(true) // said, not saved
				done(err)
				return
			}
			d.bad.Set(false)
			d.put(func(x *client.AgentDefault) { copySettings(x, next) }, done)
		},
	})
}

// wrong is why what is typed cannot be saved, once it rested.
func (d *panel) wrong() string {
	if !d.bad.Get() {
		return ""
	}
	dirs, prompt := takes(d.pr)
	if _, err := d.form.Get().apply(client.AgentDefault{}, d.pr.Tunable, dirs, prompt); err != nil {
		return err.Error()
	}
	return ""
}

// save sets the defaults as change makes them.
func (d *panel) save(change func(x *client.AgentDefault)) { d.put(change, func(error) {}) }

func (d *panel) put(change func(x *client.AgentDefault), done func(error)) {
	next := d.cur()
	change(&next)
	d.saving.Set(&next)
	d.failed.Set("")
	d.p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.SettingsAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return api.SetDefault(ctx, d.pr.ID, next)
	}, func(err error) {
		if err != nil {
			d.failed.Set(nui.ErrText(err))
		}
		if err != nil && d.saving.Peek() == &next {
			d.saving.Set(nil)
		}
		done(err)
	})
}

// ── Its parts ───────────────────────────────────────────────

// part is one part of the panel: its name on the left (above it on a
// phone), what it holds on the right. unverified names the program when
// only its documentation vouches for the setting.
func (d *panel) part(label, sub string, unverified bool, body func()) {
	d.partPad(label, sub, unverified, 14, body)
}

// partPad is part with pad above and below it.
func (d *panel) partPad(label, sub string, unverified bool, pad float32, body func()) {
	head := func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(label).Style(s.FontWeight(650), s.TextColor(nui.Tok().Text))
			if unverified {
				// a setting taken from the program's documentation only
				kit.Chip(nui.T("not verified by Paddock")).
					Tooltip(nui.T("Taken from {0}'s documentation, not tested by Paddock", d.pr.Name))
			}
		})
		if sub != "" {
			nui.Faint(sub)
		}
	}
	if d.p.Phone {
		ui.Column().Style(s.Gap(8), s.Padding(pad, 0), s.MinWidth(0)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(head)
			body()
		})
		return
	}
	ui.Row().Style(s.Align(s.Start), s.Gap(16), s.Padding(pad, 0), s.MinWidth(0)).Children(func() {
		ui.Column().Style(s.Width(150), s.NoShrink(true), s.Gap(2), s.Padding(5, 0, 0, 0)).Children(head)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(body)
	})
}

// fit makes a control of the panel a phone's: the column's width and 44pt
// high (a dropdown there is a field's, DropdownOpts.Field). Elsewhere it is
// as built.
func fit(p *page, e ui.Element) ui.Element {
	if p.Phone {
		e.Style(s.Height(44), s.Width(s.Fill), s.MaxWidth(1e5))
	}
	return e
}

// tall makes what stands in a row of the panel a finger's on a phone.
func tall(p *page, e ui.Element) ui.Element {
	if p.Phone {
		e.Style(s.Height(44))
	}
	return e
}

// head is what the program is, and what it misses under Paddock.
func (d *panel) head() {
	pr := d.pr
	line, tip := limitLine(pr)
	ui.Column().Style(s.Gap(2), s.Padding(12, 0), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			nui.Logo(pr.Icon, pr.Name, 26)
			name := ui.Text(pr.Name).Style(s.FontSize(17), s.FontWeight(700), s.TextColor(nui.Tok().Text), s.SingleLine(true))
			if pr.Installed && line == "" && tip != "" {
				name.Tooltip(tip)
			}
		})
		if pr.Installed && line != "" {
			nui.Faint(line).Style(s.AlignSelf(s.Start)).Tooltip(tip)
		}
	})
}

// install is the version, an update or install, and the other machines
// that have it (one click shows them).
func (d *panel) install() {
	k, pr := nui.Tok(), d.pr
	d.part(nui.T("Install"), "", false, func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			if !pr.Installed {
				ui.Text(nui.T("Not installed")).Style(s.TextColor(k.Text3), s.SingleLine(true))
			} else {
				v := pr.Version
				if v == "" {
					v = "—"
				}
				ui.Text(v).Style(s.Font(nui.Mono), s.TextColor(k.Text), s.SingleLine(true))
				if pr.OutOfDate() {
					nui.GoldChip(nui.T("Update to {0} or later", pr.MinVersion))
				} else if newer(pr) {
					nui.GoldChip(nui.T("{0} available", pr.Latest))
				}
			}
			update := pr.Installed && newer(pr)
			if (!pr.Installed || update) && pr.Install != "" {
				d.installButton(update)
			}
		})
		others := d.others()
		ui.Show(func() bool { return len(others.Get()) > 0 }, func() {
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.MinWidth(0), s.Wrap(true)).Children(func() {
				nui.Faint(nui.T("Also on:")).Style(s.SingleLine(true), s.NoShrink(true))
				ui.For(others, func(o other) string { return o.id }, func(o other) {
					nui.Btn(o.name, "", nui.BtnGhost, nui.BtnXs).OnClick(func() { pickedMachine(d.p.App).Set(o.id) })
				})
			})
		})
	})
}

// other is another machine that has the program.
type other struct{ id, name string }

func (d *panel) others() *ui.Memo[[]other] {
	return nui.PickList(d.p.Page, func(w *client.Workspace) []other {
		var out []other
		for _, o := range alsoOn(machines(w), d.at.dev, d.pr.ID) {
			out = append(out, other{o.ID, o.Name})
		}
		return out
	})
}

// model is the model or group new conversations start with. Claude Code
// and Codex go through the quota pool always; another program has its way
// first, its own sign-in or the pool, and how it is wired.
func (d *panel) model() {
	pooled := client.RoutesByModel(d.pr.ID)
	sub := ""
	if pooled {
		sub = nui.T("Through the quota pool")
	}
	d.part(nui.T("Model"), sub, false, func() {
		if !pooled {
			d.routeChoice() // route.go
		}
		nui.ModelPicker(func() string { return d.cur().Model }, d.models(), "", 280, d.setModel)
		if pooled {
			nui.Faint(nui.T("New conversations start with this model or group. When an account runs out the pool moves to the next; accounts are on the Quotas page, groups on the Routing page."))
			return
		}
		d.wiring()
	})
}

// models are those the default can be; setModel makes one it.
func (d *panel) models() *ui.Memo[[]client.ModelInfo] {
	return nui.PickList(d.p.Page, func(w *client.Workspace) []client.ModelInfo { return defaultModels(w, d.pr.ID, d.cur()) })
}

func (d *panel) setModel(v string) { d.save(func(x *client.AgentDefault) { x.Model = v }) }
func (d *panel) setMode(v string)  { d.save(func(x *client.AgentDefault) { x.Mode = v }) }
func (d *panel) setEffort(v string) {
	d.save(func(x *client.AgentDefault) { x.Effort = v })
}

// drop is a dropdown of the panel, its first choice the agent's own.
func (d *panel) drop(value func() string, first string, choices [][2]string, set func(string)) ui.Element {
	opts := []nui.Option{{Value: "", Label: first}}
	for _, c := range choices {
		opts = append(opts, nui.Option{Value: c[0], Label: c[1]})
	}
	at := ui.Untrack(value) // one Paddock does not know shows as it is
	return fit(d.p, nui.Dropdown(value, opts, nui.DropdownOpts{Placeholder: at, Field: d.p.Phone}, set))
}

// named are the program's own choices, in the page's words.
func named(xs [][2]string) [][2]string {
	out := make([][2]string, 0, len(xs))
	for _, x := range xs {
		out = append(out, [2]string{x[0], nui.AgentChoice(x[0], x[1])})
	}
	return out
}

// fresh is what a new conversation starts with besides its model: its
// permissions and reasoning effort, from the lists the program reported.
func (d *panel) fresh() {
	pr := d.pr
	modes, efforts := modesOf(pr), effortsOf(pr)
	bypass := pr.UserDefaultMode == "bypassPermissions"
	if len(modes) == 0 && len(efforts) == 0 && !bypass {
		return
	}
	d.part(nui.T("For new conversations"), nui.T("Each conversation can change them"), pr.Tunable.Unverified, func() {
		if bypass {
			// Not inherited: offered once; either answer is kept as the
			// default mode, which hides this.
			ui.Show(func() bool { return d.cur().Mode == "" }, func() {
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Text(nui.T("Your Claude Code defaults to bypass. Paddock asks before changes.")).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2))
					nui.Btn(nui.T("Use bypass here too"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { d.setMode("bypassPermissions") })
					nui.Btn(nui.T("Dismiss"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { d.setMode("default") })
				})
			})
		}
		// Labelled controls, wrapping.
		row := ui.Row().Style(s.Wrap(true), s.Gap(16), s.Align(s.End))
		field := func(label string, control func()) {
			ui.Column().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
				nui.SectLabel(label)
				control()
			})
		}
		row.Children(func() {
			if len(modes) > 0 {
				field(nui.T("Permissions"), func() {
					d.drop(func() string { return d.cur().Mode }, nui.T("Agent's default"), named(modes), d.setMode)
				})
			}
			if len(efforts) > 0 {
				field(nui.T("Reasoning effort"), func() {
					d.drop(func() string { return d.cur().Effort }, nui.T("Default"), named(efforts), d.setEffort)
				})
			}
		})
	})
}

// tools is the program's tools, one line each with Change: the tools it
// runs without asking and those it never uses (edited in place), and the
// team tools and MCP servers it is given from Extensions.
func (d *panel) tools() {
	k, pr := nui.Tok(), d.pr
	line := func(label string, value, button func() string, change func()) {
		ui.Row().Style(s.Gap(10), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.Width(110), s.NoShrink(true), s.SingleLine(true))
			ui.Text(value).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(value)
			ui.Spacer()
			nui.Btn(button, "", nui.BtnDefault, nui.BtnXs).Style(s.NoShrink(true)).OnClick(change)
		})
	}
	d.part(nui.T("Tools"), "", pr.Tunable.Unverified && pr.Tunable.Tools, func() {
		rules := func(label, hint string, part func(x *draft) *list) {
			open := ui.NewSignal(false)
			at := func() list { x := d.form.Get(); return *part(&x) }
			line(label, func() string { return said(at()) }, func() string {
				if open.Get() {
					return nui.T("Done")
				}
				return nui.T("Change")
			}, func() { open.Set(!open.Peek()) })
			ui.Show(open, func() { d.chips(hint, at, func(l list) { d.form.Edit(func(x *draft) { *part(x) = l }) }) })
		}
		if pr.Tunable.Tools {
			rules(nui.T("Allowed without asking"), nui.T("A tool or rule, such as Bash(git diff:*) or WebSearch"), func(x *draft) *list { return &x.allow })
			rules(nui.T("Never used"), nui.T("A tool or rule, such as Edit or Bash(rm *)"), func(x *draft) *list { return &x.deny })
		}
		n := d.servers()
		line(nui.T("Team tools & MCP"), func() string { return nui.T("{0} from Extensions", n.Get()) }, func() string { return nui.T("Change") }, func() { d.p.Go("/library") })
	})
}

// said is a list of rules in a line.
func said(l list) string {
	if l == "" {
		return nui.T("None set")
	}
	return strings.Join(l.items(), " · ")
}

// servers is how many MCP servers it is given from Extensions.
func (d *panel) servers() *ui.Memo[int] {
	return nui.Pick(d.p.Page, func(w *client.Workspace) int {
		n := 0
		for _, it := range w.Library {
			if it.Kind == "mcp" && slices.Contains(it.Targets, d.pr.ID) {
				n++
			}
		}
		return n
	})
}

// adder is a box that adds an entry to a list, by its button or Enter.
func (d *panel) adder(hint string, at func() list, set func(list)) {
	typed := ui.NewSignal("")
	add := func() {
		set(at().add(typed.Peek()))
		typed.Set("")
	}
	ui.Row().Style(s.Gap(6)).Children(func() {
		in := nui.TextBox(typed, hint).OnSubmit(add)
		d.form.Watch(in)
		tall(d.p, in.Style(s.Grow(1), s.MinWidth(0), s.Font(nui.Mono)))
		tall(d.p, nui.Btn(nui.T("Add"), "", nui.BtnDefault, nui.BtnSm)).Disabled(func() bool { return strings.TrimSpace(typed.Get()) == "" }).OnClick(add)
	})
}

// chips edits a list of short entries (tool rules): each a chip with its
// remove button, and a box to add one.
func (d *panel) chips(hint string, at func() list, set func(list)) {
	h := float32(24)
	if d.p.Phone {
		h = 44
	}
	ui.Column().Style(s.Gap(6), s.Width(520), s.MaxWidth(s.Fill)).Children(func() {
		ui.Show(func() bool { return at() != "" }, func() {
			ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
				ui.For(func() []string { return at().items() }, func(x string) string { return x }, func(x string) {
					kit.Well(ui.Row().Style(s.Height(h), s.Padding(0, 4, 0, 8), s.Gap(4), s.Align(s.Center)), nui.RTag).Children(func() {
						ui.Text(x).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.SingleLine(true))
						nui.IconBtn("xmark", nui.T("Remove {0}", x), 10).OnClick(func() { set(at().without(x)) })
					})
				})
			})
		})
		d.adder(hint, at, set)
	})
}
