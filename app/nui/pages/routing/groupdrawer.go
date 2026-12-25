package routing

import (
	"context"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// drawer is a group being made, edited or pinned, in the drawer at the
// right: the page stays where it is.
type drawer struct {
	p     *page
	e     *ui.Signal[editor]
	id    string // the group it is about, "" for a new one
	mode  string
	close func()
}

func (d *drawer) get() editor { return d.e.Get() }

// set changes the form.
func (d *drawer) set(fn func(e *editor)) {
	e := d.e.Peek().clone()
	fn(&e)
	d.e.Set(e)
}

// text is a text field's signal over a part of the form.
func (d *drawer) text(part func(e *editor) *string) *ui.Signal[string] {
	e := d.e.Peek()
	sig := ui.NewSignal(*part(&e))
	ui.Watch(sig.Get, func(v, _ string) { d.set(func(e *editor) { *part(e) = v }) })
	return sig
}

// group is the group as the Hub has it.
func (d *drawer) group() client.Group {
	for _, g := range d.p.Workspace().Groups {
		if g.ID == d.id {
			return g
		}
	}
	return client.Group{}
}

// models are the choices for the group's members and tiers: the pool's
// models and the other groups.
func (d *drawer) models() []client.ModelInfo {
	return slices.DeleteFunc(slices.Clone(d.p.Workspace().Models), func(m client.ModelInfo) bool { return m.ID == "group/"+d.id })
}

// openGroup opens the drawer on e. It has input, so a press on the page
// does not throw it away; Escape and Close do.
func (p *page) openGroup(e *editor) {
	title := nui.T("New group")
	if e.mode != "new" {
		title = "group/" + e.id
	}
	p.OpenDialog(func(open *ui.Signal[bool]) {
		d := &drawer{p: p, e: ui.NewSignalFunc(e.clone(), nil), id: e.id, mode: e.mode, close: func() { open.Set(false) }}
		kit.Drawer(open, title, func(func()) { ui.Column().Style(s.Gap(10)).Children(d.view) },
			nui.DialogFoot(nui.T("Save"), nui.BtnPrimary, func() bool { return d.wrong() != "" }, d.save), nui.Busy(true))
	})
}

func (d *drawer) view() {
	k := nui.Tok()
	say := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
	switch {
	case d.mode == "pin":
		d.pins()
	default:
		if d.mode == "new" {
			nui.FieldRow(nui.T("Name"), func() {
				nui.TextBox(d.text(func(e *editor) *string { return &e.name }), "coding").Style(s.Font(nui.Mono), s.Grow(1), s.MinWidth(0)).Label(nui.T("Group name"))
			})
		}
		nui.FieldRow(nui.T("Kind"), func() {
			nui.Seg(func() string { return d.get().kind }, nui.Opts("members", nui.T("Members"), "tiers", nui.T("By difficulty")), func(v string) { d.set(func(e *editor) { e.kind = v }) })
		})
		ui.Show(func() bool { return d.get().kind == "tiers" }, func() {
			ui.Text(nui.T("Each request goes to the model you set for how hard it is")).Style(say)
			for _, t := range tiers {
				tierRow(nui.T(t[1]), func() {
					nui.ModelPicker(d.tier(t[0]), d.models, nui.T("Fall back"), 220, d.setTier(t[0])).Style(s.NoShrink(false), s.MinWidth(0))
				})
			}
		}, func() {
			ui.Text(nui.T("Candidates: a model and, if you like, one account of it. Drag to reorder")).Style(say)
			d.members() // members.go
			d.strategies()
			d.switchRules()
			nui.FieldRow(nui.T("When all are used up"), func() {
				nui.ModelPicker(func() string { return d.get().fallback }, d.models, nui.T("Nothing more"), 240, func(v string) { d.set(func(e *editor) { e.fallback = v }) }).Style(s.NoShrink(false), s.MinWidth(0))
			})
			d.defaults()
		})
	}
	nui.CheckRow(func() bool { return d.get().allowScarce }, nui.T("Allow scarce top-tier models"), func(on bool) { d.set(func(e *editor) { e.allowScarce = on }) })
	nui.CheckRow(func() bool { return d.get().crossVendor }, nui.T("Disable harness affinity"), func(on bool) { d.set(func(e *editor) { e.crossVendor = on }) })
	d.tryNow() // trynow.go
	nui.ShownLine(func() string {
		if d.mode == "new" && d.get().name == "" {
			return "" // nothing typed yet
		}
		return d.wrong()
	}, nil, s.FontSize(nui.FSSm), s.TextColor(k.RedFG))
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(d.actions)
}

// wrong is why it cannot be saved yet, "" when it can.
func (d *drawer) wrong() string { e := d.get(); return e.check(d.p.Workspace()) }

func (d *drawer) tier(t string) func() string {
	return func() string { e := d.get(); return *tierRef(&e.tiers, t) }
}

func (d *drawer) setTier(t string) func(string) {
	return func(v string) { d.set(func(e *editor) { *tierRef(&e.tiers, t) = v }) }
}

func tierRow(label string, picker func()) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.Width(96), s.NoShrink(true), s.SingleLine(true))
		picker()
	})
}

// pins are an automatic group's: a tier or a model held to one.
func (d *drawer) pins() {
	say := s.Of(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2))
	ui.Show(func() bool { return d.group().Tiers != nil }, func() {
		ui.Text(nui.T("Pin a tier to a model; the others stay automatic")).Style(say)
		rows := ui.Column().Style(s.Gap(10), s.AlignSelf(s.Start))
		models := nui.PickList(d.p.Page, tierModels)
		opened := ui.NewSignal("")
		rows.Children(func() {
			for _, t := range tiers {
				label := nui.T(t[1])
				tierRow(label, func() {
					nui.TierModelPicker(d.tier(t[0]), models, label, rows, opened, d.setTier(t[0])).Style(s.NoShrink(false), s.MinWidth(0))
				})
			}
		})
	}, func() {
		ui.Text(nui.T("Pin a model to go first; the ranking stays behind it")).Style(say)
		nui.ModelPicker(func() string { return d.get().pin }, d.models, nui.T("Automatic"), 260, func(v string) { d.set(func(e *editor) { e.pin = v }) }).Style(s.NoShrink(false), s.MinWidth(0))
	})
}

// heading is a part's title in the drawer.
func heading(text string) {
	ui.Text(text).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(nui.Tok().Text))
}

// strategies chooses how the group picks.
func (d *drawer) strategies() {
	k := nui.Tok()
	ui.Column().Style(s.Gap(4)).Children(func() {
		heading(nui.T("Which account goes first"))
		ui.Show(func() bool { return d.get().strategy == "usage" }, func() { nui.Faint(nui.T("Least used first")) })
		for _, x := range strategies {
			on := func() bool { return d.get().strategy == x[0] }
			ui.ButtonBase().Style(s.Padding(5, 8), s.Gap(8), s.Radius(8), s.Justify(s.Start), s.Align(s.Center), s.Hover(s.Background(k.Hover)),
				s.When(on, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).Label(nui.T(x[1])).AccessSelected(on).
				OnClick(func() { d.set(func(e *editor) { e.strategy = x[0] }) }).Children(func() {
				nui.Dot(k.Track, 8).Style(s.When(on, s.Background(k.Accent)))
				ui.Text(nui.T(x[1])).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.Text), s.Width(120), s.NoShrink(true))
				ui.Text(nui.T(x[2])).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.Shrink(1), s.MinWidth(0))
			})
		}
	})
}

// switchRules is 什么时候换下一个 (SPEC §7): allowance below X %, or N
// errors in a row, puts an account behind the group's others.
func (d *drawer) switchRules() {
	pick := func(label string, offered []int, part func(e *editor) *int, words func(int) string) {
		at := func() int { e := d.get(); return *part(&e) }
		nui.FieldRow(label, func() {
			nui.Dropdown(func() string { return strconv.Itoa(at()) }, func() []nui.Option { return intOpts(offered, at(), words) }, nui.DropdownOpts{Small: true, Width: 200}, func(v string) {
				n, _ := strconv.Atoi(v)
				d.set(func(e *editor) { *part(e) = n })
			})
		})
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		heading(nui.T("When to move on to the next"))
		pick(nui.T("Allowance"), switchBelowOpts(), func(e *editor) *int { return &e.switchBelow }, func(n int) string {
			if n == 0 {
				return nui.T("Only when used up")
			}
			return nui.T("Under {0}% left", n)
		})
		pick(nui.T("Errors"), switchAfterOpts(), func(e *editor) *int { return &e.switchAfter }, func(n int) string {
			if n == 0 {
				return nui.T("Never by errors")
			}
			return nui.T("After {0} errors in a row", n)
		})
		nui.Faint(nui.T("An account past either goes behind the others until it recovers; the fallback still comes last"))
	})
}

// intOpts are ns as options worded by label, with cur among them.
func intOpts(ns []int, cur int, label func(int) string) []nui.Option {
	if !slices.Contains(ns, cur) {
		ns = append(slices.Clone(ns), cur)
		slices.Sort(ns)
	}
	out := make([]nui.Option, len(ns))
	for i, n := range ns {
		out[i] = nui.Option{Value: strconv.Itoa(n), Label: label(n)}
	}
	return out
}

// defaults is 默认给谁用 (SPEC §7): who asking group/auto gets this group.
// Another group that is the default for one is named; saving takes it over.
func (d *drawer) defaults() {
	ui.Column().Style(s.Gap(4)).Children(func() {
		heading(nui.T("Default for"))
		nui.Faint(nui.T("Who asks for group/auto and gets this group instead"))
		for _, r := range defaultRoles() {
			on := func() bool { return slices.Contains(d.get().defaultFor, r[0]) }
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				nui.CheckRow(on, nui.T(r[1]), func(v bool) {
					d.set(func(e *editor) {
						e.defaultFor = slices.DeleteFunc(e.defaultFor, func(x string) bool { return x == r[0] })
						if v {
							e.defaultFor = append(e.defaultFor, r[0])
						}
					})
				})
				nui.ShownLine(func() string {
					if other := defaultHolder(d.p.Workspace(), r[0], d.id); other != "" && !on() {
						return nui.T("now group/{0}", other)
					}
					return ""
				}, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3))
			})
		}
	})
}

// defaultHolder is the group other than self that is the default for role.
func defaultHolder(w *client.Workspace, role, self string) string {
	for _, g := range w.Groups {
		if g.ID != self && slices.Contains(g.DefaultFor, role) {
			return g.ID
		}
	}
	return ""
}

func (d *drawer) save() {
	p, e, g0 := d.p, d.e.Peek(), d.group()
	g := e.group(&g0)
	create := e.mode == "new"
	reset := e.mode == "pin" && g.Tiers == nil && g.Models[0] == ""
	if reset && (g.AllowScarce || g.CrossVendor) {
		g.Models = nil
		reset = false
	}
	if e.mode == "pin" && g.Tiers != nil && *g.Tiers == automaticTiers && !g.AllowScarce && !g.CrossVendor {
		reset = true
	}
	p.App.Do(func(ctx context.Context, src client.Source) error {
		return groupsOf(src, func(api client.QuotaRoutingAPI) error {
			if reset {
				return api.DeleteGroup(ctx, g.ID, false)
			}
			return api.PutGroup(ctx, g, create)
		})
	}, func() {
		d.close()
		p.App.Toast(nui.T("Saved group/{0}", g.ID))
	})
}

// actions are what else can be done to the group: Delete for the
// person's own group (asked by the button); Reset to automatic and
// Customise a copy for an automatic one.
func (d *drawer) actions() {
	p := d.p
	switch d.mode {
	case "edit":
		asking := ui.NewSignal(false)
		del := nui.Btn(nui.T("Delete group"), "trash", nui.BtnGhost, nui.BtnSm).Style(s.TextColor(nui.Tok().RedFG)).OnClick(func() { asking.Set(true) })
		kit.Popover(del, asking, kit.PopoverOpts{}, func(done func()) { p.deleteConfirm(d.id, done, d.close) })
	case "pin":
		ui.Show(func() bool { return d.group().Customised }, func() {
			nui.Btn(nui.T("Reset to automatic"), "restore", nui.BtnGhost, nui.BtnSm).OnClick(func() {
				p.App.Do(func(ctx context.Context, src client.Source) error {
					return groupsOf(src, func(api client.QuotaRoutingAPI) error { return api.DeleteGroup(ctx, d.id, false) })
				}, func() {
					d.close()
					p.App.Toast(nui.T("group/{0} is automatic again", d.id))
				})
			})
		})
		nui.Btn(nui.T("Customise a copy"), "copy", nui.BtnGhost, nui.BtnSm).OnClick(func() {
			g := d.group()
			d.close()
			p.openGroup(editorFor(g, "copy"))
		})
	}
}

// tierModels uses the catalog when available. The automatic rankings still
// advertise concrete pool models if the catalog request fails independently.
func tierModels(w *client.Workspace) []client.ModelInfo {
	var models []client.ModelInfo
	seen := map[string]bool{}
	add := func(m client.ModelInfo) {
		if m.ID == "" || m.Group || strings.HasPrefix(m.ID, "group/") || seen[m.ID] {
			return
		}
		seen[m.ID] = true
		models = append(models, m)
	}
	for _, m := range w.Models {
		add(m)
	}
	if len(models) == 0 {
		for _, g := range w.Groups {
			if !g.Automatic {
				continue
			}
			for _, id := range g.Models {
				add(client.ModelInfo{ID: id, Icon: client.IconFor(id)})
			}
			for _, id := range g.Picks {
				add(client.ModelInfo{ID: id, Icon: client.IconFor(id)})
			}
		}
	}
	slices.SortFunc(models, func(a, b client.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
	return models
}
