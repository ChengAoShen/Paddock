package agents

import (
	"fmt"
	"maps"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// more is the last row of the panel, folded until opened: everything used
// rarely, one setting a row: the machine, the program's own options (fast
// mode…), where it compacts (in its own unit), limits, the rest of its
// tools' access, extra directories, instructions, hooks, extra environment
// and arguments. What the program has no way to take is not shown; what
// Paddock has only the program's documentation for wears a "not verified"
// tag.
func (d *panel) more() {
	caps := d.pr.Tunable
	var own []client.ConfigOption
	if d.pr.Reported != nil {
		own = client.OtherOptions(d.pr.Reported.Options)
	}
	// What is in it, said on the fold.
	names := []string{nui.T("Machine")}
	for _, o := range own {
		names = append(names, nui.T(o.Name))
	}
	names = append(names, nui.T("Context"))
	if caps.MaxTurns || caps.Budget || caps.MaxAICredits {
		names = append(names, nui.T("Limits"))
	}
	if _, prompt := takes(d.pr); caps.OutputStyle || prompt {
		names = append(names, nui.T("Instructions"))
	}
	names = append(names, nui.T("Extra environment"))

	// Open or not, as the person left it (kept between launches).
	folds := map[string]bool{}
	d.p.App.LoadPref("agent-groups", &folds)
	open := ui.NewSignal(folds["more"])
	ui.Row().Style(s.Gap(6), s.Padding(10, 0), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		flip := func() {
			open.Set(!open.Peek())
			d.p.App.SavePref("agent-groups", map[string]bool{"more": open.Peek()})
		}
		ui.DynamicOn(open.Get, func(on bool) {
			icon := "chevron.right"
			if on {
				icon = "chevron.down"
			}
			nui.Btn(nui.T("More"), icon, nui.BtnGhost, nui.BtnSm).Style(s.NoShrink(true)).OnClick(flip)
		})
		nui.Faint(strings.Join(names, nui.T(", "))).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Spacer()
		nui.Faint(nui.T("Saved as you change it")).Style(s.SingleLine(true), s.NoShrink(true))
	})
	ui.Show(open, d.rest)
}

// rest is what More holds; a phone's is a page of its own.
func (d *panel) rest() {
	ui.Column().Style(s.Gap(0), s.MinWidth(0)).Children(func() {
		d.machine()
		if d.pr.Reported != nil {
			for _, o := range client.OtherOptions(d.pr.Reported.Options) {
				d.option(o)
			}
		}
		d.compacting()
		d.limits()
		d.access()
		d.instructions()
		d.launch()
	})
}

// setting is one setting a row, its control as wide as it is (a phone's,
// the row's). documented: only the program's documentation vouches for it.
func (d *panel) setting(label string, documented bool, control func()) {
	d.partPad(label, "", documented && d.pr.Tunable.Unverified, 6, func() {
		ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Center), s.MinWidth(0)).Children(control)
	})
}

// line is a row of a control and what it says beside it.
func (d *panel) line(control func()) {
	r := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true), s.MinHeight(32))
	if d.p.Phone {
		r.Style(s.MinHeight(44))
	}
	r.Children(control)
}

// text is a text box of a part of the draft.
func (d *panel) text(part func(x *draft) *string, hint string, width float32, look ...s.Attr) {
	in := nui.TextBox(d.form.Text(part), hint)
	d.form.Watch(in)
	fit(d.p, in.Style(s.Width(width), s.Of(look...)))
}

// area is a text area of a part of the draft; a phone's grows from 44pt.
func (d *panel) area(part func(x *draft) *string, hint string, least, most int, width float32, look ...s.Attr) {
	in := nui.TextAreaBox(d.form.Text(part), hint).Lines(least, most)
	d.form.Watch(in)
	e := in.Style(s.Width(width), s.MaxWidth(s.Fill), s.Of(look...))
	if d.p.Phone {
		e.Style(s.MinHeight(44), s.Width(s.Fill))
	}
}

// choose is a dropdown of a part of the draft.
func (d *panel) choose(part func(x *draft) *string, choices [][2]string) {
	d.drop(func() string { x := d.form.Get(); return *part(&x) }, nui.T("Agent's default"), choices, func(v string) { d.form.Edit(func(x *draft) { *part(x) = v }) })
}

// onOff is a setting left to the agent, on, or off.
func onOff() [][2]string { return [][2]string{{"on", nui.T("On")}, {"off", nui.T("Off")}} }

// toggle is a switch of a part of the draft.
func (d *panel) toggle(label string, part func(x *draft) *bool) {
	nui.Toggle(func() bool { x := d.form.Get(); return *part(&x) }, func(on bool) { d.form.Edit(func(x *draft) { *part(x) = on }) }).Label(label)
}

// machine is where its conversations run.
func (d *panel) machine() {
	d.setting(nui.T("Machine"), false, func() {
		at := func() string { return d.cur().Device }
		fit(d.p, nui.Dropdown(at, nui.PickList(d.p.Page, func(w *client.Workspace) []nui.Option {
			opts := []nui.Option{{Value: "", Label: nui.T("The Hub")}}
			for _, dv := range w.Devices {
				if dv.Perm == "" && dv.Kind != "phone" {
					opts = append(opts, nui.MachineOption(w, dv.Name))
				}
			}
			return opts
		}), nui.DropdownOpts{Placeholder: ui.Untrack(at), Field: d.p.Phone}, func(v string) { d.save(func(x *client.AgentDefault) { x.Device = v }) }))
	})
}

// setOption sets one of the program's own options; nil leaves it to the
// program.
func (d *panel) setOption(id string, v any) {
	d.save(func(x *client.AgentDefault) {
		opts := maps.Clone(x.Options)
		if opts == nil {
			opts = map[string]any{}
		}
		opts[id] = v
		if v == nil {
			delete(opts, id)
		}
		x.Options = opts
		if len(opts) == 0 {
			x.Options = nil
		}
	})
}

// option is one of the program's own options.
func (d *panel) option(o client.ConfigOption) {
	d.setting(nui.T(o.Name), false, func() {
		if o.Type == "boolean" {
			d.drop(func() string {
				switch on, ok := d.cur().Options[o.ID].(bool); {
				case !ok:
					return ""
				case on:
					return "on"
				}
				return "off"
			}, nui.T("Agent's default"), onOff(), func(v string) {
				if v == "" {
					d.setOption(o.ID, nil)
				} else {
					d.setOption(o.ID, v == "on")
				}
			}).Tooltip(o.Description)
			return
		}
		var choices [][2]string
		for _, ch := range o.Choices {
			choices = append(choices, [2]string{ch.Value, ch.Name})
		}
		d.optionText(o.ID, named(choices)).Tooltip(o.Description)
	})
}

// optionText is a dropdown of an option kept as text.
func (d *panel) optionText(id string, choices [][2]string) ui.Element {
	return d.drop(func() string { v, _ := d.cur().Options[id].(string); return v }, nui.T("Agent's default"), choices, func(v string) {
		if v == "" {
			d.setOption(id, nil)
		} else {
			d.setOption(id, v)
		}
	})
}

// compacting is where the program compacts, in its own unit.
func (d *panel) compacting() {
	caps, tokens := d.pr.Tunable, func(x *draft) *string { return &x.tokens }
	if caps.CompactToggle {
		d.setting(nui.T("Auto-compact"), true, func() { d.choose(func(x *draft) *string { return &x.compact }, onOff()) })
	}
	switch caps.Compact {
	case "percent", "fraction":
		d.setting(nui.T("Compact threshold"), true, func() { d.line(d.threshold) })
	case "tokens":
		d.setting(nui.T("Compact at (tokens)"), true, func() {
			d.text(tokens, nui.T("The agent's own threshold"), 200, s.Font(nui.Mono))
			nui.Faint(nui.T("{0} takes a token count, not a percentage", d.pr.Name))
		})
	case "tokens_or_percent":
		d.setting(nui.T("Compact at (tokens or %)"), true, func() {
			d.text(tokens, nui.T("The agent's own threshold"), 200, s.Font(nui.Mono))
			nui.Faint(nui.T("Tokens like 700000, or a share like 80%"))
		})
	default:
		d.setting(nui.T("Auto-compact"), false, func() {
			ui.Row().Style(s.MinHeight(32), s.Align(s.Center)).Children(func() { nui.Faint(nui.T("Set in {0}'s own settings.", d.pr.Name)) })
		})
	}
}

// threshold is the share of the window it compacts at.
func (d *panel) threshold() {
	via := d.pr.Tunable.CompactVia // the program has no threshold: Paddock runs its command
	d.toggle(nui.T("Set where it compacts"), func(x *draft) *bool { return &x.custom })
	ui.Show(func() bool { return d.form.Get().custom }, func() {
		share := func() float64 { return d.form.Get().share }
		at := ui.NewSignal(ui.Untrack(share))
		ui.Watch(share, func(v, _ float64) { at.Set(v) })
		ui.Watch(func() float64 { return math.Round(at.Get()) }, func(v, _ float64) { d.form.Edit(func(x *draft) { x.share = v }) })
		tall(d.p, ui.Slider(at, 50, 95).Label(nui.T("Compact threshold")).OnFocus(d.form.Hold).Style(s.Width(160)))
		ui.Text(func() string {
			pct := int(share())
			switch {
			case via != "":
				return nui.T("Compact at {0}% of the window by running {1}", pct, "/"+via)
			case d.pr.Tunable.Compact == "fraction":
				return nui.T("Compact at {0} of the window", fmt.Sprintf("%.2f", share()/100))
			}
			return nui.T("Compact at {0}% of the window", pct)
		}).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2))
	}, func() {
		if via != "" {
			nui.Faint(nui.T("Not compacted unless you ask"))
		} else {
			nui.Faint(nui.T("The agent's own threshold"))
		}
	})
}

func (d *panel) limits() {
	caps := d.pr.Tunable
	limit := func(label string, part func(x *draft) *string) {
		d.setting(label, true, func() { d.text(part, nui.T("No limit"), 110, s.Font(nui.Mono)) })
	}
	if caps.MaxTurns {
		limit(nui.T("Max turns"), func(x *draft) *string { return &x.turns })
	}
	if caps.Budget {
		limit(nui.T("Budget (USD)"), func(x *draft) *string { return &x.budget })
	}
	if caps.MaxAICredits {
		d.setting(nui.T("AI credits per response"), true, func() {
			d.text(func(x *draft) *string { return &x.credits }, nui.T("No limit"), 110, s.Font(nui.Mono))
			nui.Faint(nui.T("A soft limit that starts over with each message."))
		})
	}
}

// access is the rest of its tools' access.
func (d *panel) access() {
	caps := d.pr.Tunable
	if caps.WebSearch {
		d.setting(nui.T("Web search"), false, func() {
			d.optionText("web_search", [][2]string{{"disabled", nui.T("Off")}, {"cached", nui.T("Cached")}, {"live", nui.T("Live")}})
		})
	}
	if caps.NetworkAccess {
		d.setting(nui.T("Network access in the sandbox"), false, func() { d.choose(func(x *draft) *string { return &x.network }, onOff()) })
	}
	if caps.ApprovalsReviewer {
		d.setting(nui.T("Approvals reviewer"), false, func() {
			d.choose(func(x *draft) *string { return &x.reviewer }, [][2]string{{"user", nui.T("You")}, {"auto_review", nui.T("Auto review")}})
		})
	}
	if caps.Sandbox {
		d.setting(nui.T("Shell sandbox"), true, func() {
			d.line(func() {
				d.toggle(nui.T("Run shell commands in the OS sandbox"), func(x *draft) *bool { return &x.sandbox })
			})
		})
	}
	if dirs, _ := takes(d.pr); dirs {
		d.setting(nui.T("Extra directories"), true, d.directories)
	}
}

func (d *panel) directories() {
	k := nui.Tok()
	at := func() list { return d.form.Get().dirs }
	set := func(l list) { d.form.Edit(func(x *draft) { x.dirs = l }) }
	ui.Column().Style(s.Gap(4), s.Width(520), s.MaxWidth(s.Fill)).Children(func() {
		ui.For(func() []string { return at().items() }, func(dir string) string { return dir }, func(dir string) {
			r := ui.Row().Style(s.Gap(6), s.Align(s.Center))
			if d.p.Phone {
				r.Style(s.MinHeight(44))
			}
			r.Children(func() {
				nui.Icon("folder", 13).Style(s.TextColor(k.Text3))
				ui.Text(dir).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1))
				nui.IconBtn("xmark", nui.T("Remove {0}", dir), 12).OnClick(func() { set(at().without(dir)) })
			})
		})
		d.adder(nui.T("An absolute path on the agent's machine"), at, set)
	})
}

func (d *panel) instructions() {
	if d.pr.Tunable.OutputStyle {
		d.setting(nui.T("Output style"), true, func() {
			var styles [][2]string
			for _, x := range outputStyles {
				styles = append(styles, [2]string{x, nui.T(x)})
			}
			d.choose(func(x *draft) *string { return &x.style }, append(styles, [2]string{styleCustom, nui.T("Custom style")}))
			ui.Show(func() bool { return d.form.Get().style == styleCustom }, func() {
				d.text(func(x *draft) *string { return &x.styleText }, nui.T("The style's name"), 200)
			})
		})
	}
	if _, prompt := takes(d.pr); prompt {
		d.setting(nui.T("Custom instructions"), true, func() {
			d.area(func(x *draft) *string { return &x.instructions }, nui.T("Added to the agent's own system prompt"), 3, 10, 520)
		})
	}
}

// launch is hooks, extra environment and arguments.
func (d *panel) launch() {
	if d.pr.Tunable.HooksOff {
		d.setting(nui.T("Hooks"), false, func() {
			d.line(func() {
				d.toggle(nui.T("Hooks: off"), func(x *draft) *bool { return &x.hooksOff })
				nui.Faint(nui.T("When off, your hooks and status line run as in your terminal"))
			})
		})
	}
	d.setting(nui.T("Extra environment"), false, func() {
		d.area(func(x *draft) *string { return &x.env }, "KEY=value", 2, 8, 300, s.Font(nui.Mono))
	})
	d.setting(nui.T("Extra arguments"), false, func() {
		d.area(func(x *draft) *string { return &x.args }, nui.T("One argument per line"), 2, 8, 300, s.Font(nui.Mono))
	})
}
