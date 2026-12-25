package library

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The plan: what each item found would do, to pick from.

func pickable(a string) bool { return a == "add" || a == "replace" || a == "conflict" }

// actionName are the actions' words, English, and their tones.
var actionName = map[string]struct {
	label string
	tone  nui.Tone
}{
	"add": {"New", nui.ToneOK}, "replace": {"Replaces", nui.ToneWarn}, "unchanged": {"Unchanged", nui.ToneGray},
	"conflict": {"Conflict", nui.ToneWarn}, "duplicate": {"Duplicate", nui.ToneGray}, "invalid": {"Invalid", nui.ToneError},
	"skip": {"Skipped", nui.ToneGray},
}

var findingName = map[string]string{"download": "Piped download", "credentials": "Reads credentials", "hidden": "Hidden file", "env": "Reads environment"}

// item is an MCP server or a skill of a plan.
type item struct {
	name, action, reason string
	m                    *client.ImportMCP
	s                    *client.ImportSkill
}

func (m *importer) items(p *client.ImportPlan) []item { return itemsOf(p, m.kind.Get() == "skill") }

func itemsOf(p *client.ImportPlan, skills bool) []item {
	if p == nil {
		return nil
	}
	var out []item
	if skills {
		for i := range p.Skills {
			x := &p.Skills[i]
			out = append(out, item{name: x.Name, action: x.Action, reason: x.Reason, s: x})
		}
		return out
	}
	for i := range p.MCP {
		x := &p.MCP[i]
		out = append(out, item{name: x.Name, action: x.Action, reason: x.Reason, m: x})
	}
	return out
}

// count is how many items can be imported, and how many are picked.
func (m *importer) count() (picked, all int) {
	for _, it := range m.items(m.plan.Get()) {
		if pickable(it.action) {
			all++
			if m.picked.Get()[it.name] {
				picked++
			}
		}
	}
	return picked, all
}

func (m *importer) planFoot() {
	nui.Btn(nui.T("Back"), "chevron.left", nui.BtnGhost, nui.BtnMd).OnClick(m.back)
	ui.Text(func() string { n, all := m.count(); return nui.T("{0} of {1} selected", n, all) }).
		Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2), s.SingleLine(true), s.AlignSelf(s.Center), s.Shrink(1), s.MinWidth(0))
	ui.Spacer()
	nui.DialogFoot(func() string {
		if n, _ := m.count(); n != 1 {
			return nui.T("Import {0} items", n)
		}
		return nui.T("Import 1 item")
	}, nui.BtnPrimary, func() bool { n, _ := m.count(); return n == 0 || m.busy.Get() }, m.apply)(m.close)
}

func (m *importer) planView() {
	problems(func() []string {
		if p := m.plan.Get(); p != nil {
			return p.Problems
		}
		return nil
	})
	items := func() []item { return m.items(m.plan.Get()) }
	ui.Show(func() bool { return len(items()) == 0 }, func() { nui.Empty(nui.T("Nothing to import"), nil) }, func() {
		ui.Row().Style(s.Gap(12), s.Padding(0, 2), s.Align(s.Center), s.Wrap(true)).Children(func() {
			nui.CheckRow(func() bool { n, all := m.count(); return all > 0 && n == all }, nui.T("Select all"), func(on bool) {
				picked := map[string]bool{}
				for _, it := range items() {
					if on && pickable(it.action) {
						picked[it.name] = true
					}
				}
				m.picked.Set(picked)
			})
			ui.Spacer()
			secret := func() bool {
				for _, it := range items() {
					if it.m != nil && len(it.m.Secrets) > 0 {
						return true
					}
				}
				return m.refs.Get()
			}
			ui.Show(secret, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Tooltip(nui.T("Secrets become ${VAR} references. Set them in each agent's environment.")).Children(func() {
					nui.CheckRow(m.refs.Get, nui.T("Move secrets to variables"), func(on bool) {
						if !m.busy.Peek() {
							m.preview(*m.src.Peek(), on)
						}
					})
					ui.Show(m.busy, func() { ui.Spinner().Style(s.Width(12), s.Height(12)) })
				})
			})
		})
		kit.Card().Style(s.Padding(0), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: nui.Tok().Hairline}).Children(func() {
			ui.For(items, func(it item) string { return it.name + "/" + it.action }, m.planRow)
		})
	})
}

func hostText(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}
	return u
}

func plural(n int, one, many string) string {
	if n == 1 {
		return nui.T(one, n)
	}
	return nui.T(many, n)
}

// metaPart is a fact under an item: an icon, its words, a tip, warn.
type metaPart struct {
	icon, text, tip string
	warn            bool
}

// meta are an item's facts in short: what it needs, reaches and offers.
func (it item) meta() []metaPart {
	var out []metaPart
	hosts := func(net []string) {
		switch len(net) {
		case 0:
		case 1:
			out = append(out, metaPart{icon: "globe", text: hostText(net[0]), tip: net[0]})
		default:
			out = append(out, metaPart{icon: "globe", text: nui.T("{0} hosts", len(net)), tip: strings.Join(net, "\n")})
		}
	}
	if m := it.m; m != nil {
		if n := len(m.EnvNeeded); n > 0 {
			t := m.EnvNeeded[0]
			if n > 1 {
				t = nui.T("{0} variables", n)
			}
			out = append(out, metaPart{icon: "lock", text: t, tip: strings.Join(m.EnvNeeded, "\n")})
		}
		hosts(m.Network)
		if len(m.Secrets) > 0 {
			out = append(out, metaPart{icon: "lock", text: nui.T("Secret in the config"), tip: strings.Join(agentd(m.Secrets), "\n"), warn: true})
		}
		if m.OAuth != "" {
			out = append(out, metaPart{text: nui.T("Needs sign-in"), tip: m.OAuth, warn: true})
		}
		// started to check it: what it offers, or why it did not start
		if n := len(m.Tools); n > 0 {
			out = append(out, metaPart{icon: "wrench", text: plural(n, "{0} tool", "{0} tools"), tip: strings.Join(m.Tools, "\n")})
		} else if m.CheckError != "" {
			out = append(out, metaPart{text: nui.T("Did not start"), tip: nui.AgentdText(m.CheckError), warn: true})
		}
		return out
	}
	sk := it.s
	out = append(out, metaPart{icon: "doc", text: plural(sk.Files, "{0} file", "{0} files") + " · " + nui.Bytes(sk.Bytes)})
	if n := len(sk.Scripts); n > 0 {
		var paths []string
		for _, x := range sk.Scripts {
			paths = append(paths, x.Path)
		}
		out = append(out, metaPart{icon: "terminal", text: plural(n, "{0} script", "{0} scripts"), tip: strings.Join(paths, "\n")})
	}
	hosts(sk.Network)
	if n := len(sk.Findings); n > 0 {
		var lines []string
		for _, f := range sk.Findings {
			lines = append(lines, findingAt(f)+" "+f.Text)
		}
		out = append(out, metaPart{text: plural(n, "{0} finding", "{0} findings"), tip: strings.Join(lines, "\n"), warn: true})
	}
	return out
}

func findingAt(f client.ImportFinding) string {
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d", f.File, f.Line)
	}
	return f.File
}

// agentd are the Hub's words in the page's language.
func agentd(l []string) []string {
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = nui.AgentdText(x)
	}
	return out
}

func (m *importer) planRow(it item) {
	k := nui.Tok()
	an, ok := actionName[it.action]
	if !ok {
		an.label = it.action
	}
	reason := nui.AgentdText(it.reason)
	picked := func() bool { return m.picked.Get()[it.name] }
	open := func() bool { return m.details.Get() == it.name }
	flip := func() {
		if open() {
			m.details.Set("")
		} else {
			m.details.Set(it.name)
		}
	}
	ui.Column().Style(s.When(picked, s.Background(k.AccentSoft.Alpha(.5)))).Children(func() {
		ui.Row().Style(s.Align(s.Start), s.Gap(10), s.Padding(9, 8, 9, 12)).Children(func() {
			nui.CheckBox(picked, it.name, func(on bool) { put(m.picked, it.name, on) }).Disabled(!pickable(it.action)).Tooltip(reason).Style(s.Margin(3, 0, 0, 0))
			ui.ButtonBase().Style(s.Direction(s.Vertical), s.Grow(1), s.MinWidth(0), s.Align(s.Stretch), s.Justify(s.Start)).Label(it.name).OnClick(flip).Children(func() {
				ui.Row().Style(s.Gap(6), s.MinWidth(0), s.Align(s.Center)).Children(func() {
					ui.Text(it.name).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					if it.m != nil {
						word := strings.ToUpper(it.m.Transport)
						if it.m.Transport == "stdio" {
							word = nui.T("local")
						}
						nui.Chip("", word)
					}
					nui.Pill(nui.T(an.label), an.tone).Tooltip(reason)
				})
				line := s.Of(s.TextColor(k.Text2), s.SingleLine(true), s.Margin(2, 0, 0, 0))
				if it.m != nil {
					text := it.m.Runs
					if text == "" {
						text = it.m.URL
					}
					ui.Text(text).Style(line, s.Font(nui.Mono), s.FontSize(nui.FSXs)).Tooltip(text)
				} else if text := it.s.Description; text != "" {
					ui.Text(text).Style(line, s.FontSize(nui.FSSm)).Tooltip(text)
				}
				ui.Row().Style(s.Wrap(true), s.GapX(12), s.GapY(4), s.Margin(4, 0, 0, 0)).Children(func() {
					for _, x := range it.meta() {
						col := k.Text3
						if x.warn {
							col = k.OrangeFG
						}
						ui.Row().Style(s.Gap(4), s.MaxWidth(260), s.TextColor(col), s.Align(s.Center)).Tooltip(x.tip).Children(func() {
							if x.icon != "" {
								nui.Icon(x.icon, 11)
							}
							ui.Text(x.text).Style(s.FontSize(nui.FSXs), s.SingleLine(true))
						})
					}
				})
			})
			nui.IconBtn(func() string {
				if open() {
					return "chevron.down"
				}
				return "chevron.right"
			}, func() string {
				if open() {
					return nui.T("Hide details")
				}
				return nui.T("Details")
			}, 12).OnClick(flip)
		})
		ui.Show(open, func() { ui.Column().Style(s.Padding(2, 14, 12, 38), s.Gap(8)).Children(it.details) })
	})
}

// details are everything the plan says of an item.
func (it item) details() {
	k := nui.Tok()
	small := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text))
	warn := s.TextColor(k.OrangeFG)
	row := func(label string, build func()) {
		ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
			nui.SectLabel(label).Style(s.Width(104), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(build)
		})
	}
	command := func(text string) {
		kit.Well(code(text, s.Padding(5, 8)), 6).Style(s.AlignSelf(s.Start), s.MaxWidth(s.Percent(100))).Selectable()
	}
	one := func(label, text string, look ...s.Attr) {
		if text != "" {
			row(label, func() { ui.Text(text).Style(small, s.Of(look...)) })
		}
	}
	lines := func(label string, l []string, look ...s.Attr) {
		if len(l) > 0 {
			row(label, func() {
				for _, x := range l {
					ui.Text(x).Style(small, s.Of(look...))
				}
			})
		}
	}
	chips := func(label string, l []string, gold bool) {
		if len(l) == 0 {
			return
		}
		row(label, func() {
			ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
				for _, x := range l {
					if gold {
						nui.GoldChip(x)
					} else {
						nui.Chip("", x)
					}
				}
			})
		})
	}
	one(nui.T("Why"), nui.AgentdText(it.reason))
	var network, notes []string
	var origin client.ImportOrigin
	from := ""
	if m := it.m; m != nil {
		if m.Runs != "" {
			row(nui.T("Runs"), func() { command(m.Runs) })
		}
		if m.URL != "" {
			row(nui.T("Connects to"), func() { command(m.URL) })
		}
		one(nui.T("Program"), m.Binary, s.Font(nui.Mono))
		chips(nui.T("Needs"), m.EnvNeeded, true)
		chips(nui.T("Environment"), m.Env, false)
		chips(nui.T("Headers"), m.Headers, false)
		lines(nui.T("Secrets"), agentd(m.Secrets), warn)
		one(nui.T("Sign-in"), m.OAuth, warn)
		if len(m.Tools) > 0 {
			chips(nui.T("Tools"), m.Tools, false)
		} else if m.CheckError != "" {
			one(nui.T("Started"), nui.AgentdText(m.CheckError), warn)
		}
		network, notes, origin, from = m.Network, m.Notes, m.Source, m.From
	} else if sk := it.s; sk != nil {
		if len(sk.Scripts) > 0 {
			row(nui.T("Scripts"), func() {
				for _, x := range sk.Scripts {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(x.Path).Style(small, s.Font(nui.Mono))
						t := x.Kind
						if x.Exec {
							t += " · " + nui.T("executable")
						}
						nui.Faint(t)
					})
				}
			})
		}
		if len(sk.Findings) > 0 {
			row(nui.T("Findings"), func() {
				for _, f := range sk.Findings {
					name := f.Kind
					if n := findingName[f.Kind]; n != "" {
						name = nui.T(n)
					}
					nui.Faint(name + " · " + findingAt(f))
					command(f.Text)
				}
			})
		}
		network, notes, origin = sk.Network, sk.Notes, sk.Source
	}
	chips(nui.T("Network"), network, false)
	lines(nui.T("Notes"), agentd(notes))
	if from == "" {
		var parts []string
		for _, x := range []string{origin.Source, origin.Ref, origin.Path, origin.Commit[:min(7, len(origin.Commit))]} {
			if x != "" {
				parts = append(parts, x)
			}
		}
		from = strings.Join(parts, " · ")
	}
	if from != "" {
		row(nui.T("From"), func() {
			ui.Text(from).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.SingleLine(true)).Tooltip(from)
		})
	}
}
