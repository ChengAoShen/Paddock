package plan

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The 规则 tab: a card a rule, its sentence with the words that matter
// highlighted, and under it the switch · last run · next run · how many
// runs. Edit opens it in the drawer (on a phone it is in ⋯); ⋯ has Run
// now, Duplicate and Delete (only Run now without full use of the Hub).

// part is a piece of a rule's sentence; key is one of the words that
// matter (.sent b).
type part struct {
	text string
	key  bool
}

// sentenceParts is a rule as one sentence: its trigger, who and what are
// its keys.
func sentenceParts(w *client.Workspace, r client.AutoRule) []part {
	when, where := WhenText(w, r.When), WhereText(w, r.Where)
	if r.When.Kind != client.WhenDone {
		when = midSentence(when)
	}
	if r.Where.Place == "" && r.Where.Dir != "" {
		where = midSentence(where)
	}
	args := []string{when, where, doText(r.What)}
	tpl := nui.T("When {0}, have {1} {2}")
	var out []part
	for len(tpl) > 0 {
		i := indexArg(tpl)
		if i < 0 {
			out = append(out, part{text: tpl})
			break
		}
		if i > 0 {
			out = append(out, part{text: tpl[:i]})
		}
		out = append(out, part{args[int(tpl[i+1]-'0')], true})
		tpl = tpl[i+3:]
	}
	return out
}

// sentence follows a rule's sentence (read), a line that wraps between its
// words and its highlighted phrases, never inside one: in Chinese a phrase
// broke anywhere ("开始任 / 务", "在 / Paddock"). A phrase longer than the
// line is cut with "…", whole in the tip.
func sentence(read func() []part) ui.Element {
	k := nui.Tok()
	whole := func() string {
		var b strings.Builder
		for _, x := range read() {
			b.WriteString(x.text)
		}
		return b.String()
	}
	return ui.Row().Style(s.Wrap(true), s.GapY(4), s.Align(s.Center), s.MinWidth(0)).Label(whole).Children(func() {
		ui.DynamicOn(whole, func(string) {
			for _, x := range ui.Untrack(read) {
				if x.key {
					ui.Spans([]ui.Span{{Text: x.text, Style: s.Of(s.TextColor(k.AccentInk), s.FontWeight(600), s.Background(k.AccentSoft), s.Radius(5), s.Padding(1, 5))}}).
						Style(s.FontSize(nui.FS), s.Margin(0, 2), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(x.text)
					continue
				}
				for word := range strings.SplitAfterSeq(x.text, " ") {
					if strings.TrimSpace(word) == "" {
						continue
					}
					// A word's space kept as a no-break one: a line's own
					// spaces at its ends are not measured.
					word = strings.TrimSuffix(word, " ") + strings.Repeat("\u00a0", len(word)-len(strings.TrimRight(word, " ")))
					ui.Text(word).Style(s.FontSize(nui.FS), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true))
				}
			}
		})
	})
}

// indexArg is where the next "{n}" (n a digit) starts in s, or -1.
func indexArg(s string) int {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == '{' && s[i+1] >= '0' && s[i+1] <= '2' && s[i+2] == '}' {
			return i
		}
	}
	return -1
}

// metaLine is 上次 · 下次 · 运行过 N 次.
func metaLine(r client.AutoRule) string {
	last := nui.T("Never")
	if !r.LastRun.IsZero() {
		last = nui.RunTime(r.LastRun, true)
	}
	next := "—"
	switch {
	case r.Disabled:
		next = nui.T("Off")
	case r.Ended != "":
		next = nui.T("Ended")
	case !r.NextRun.IsZero() && r.When.Kind == client.WhenSchedule:
		next = nui.ZoneRunTime(r.NextRun, r.When.TZ) // 上海时间 · 你这里 …
	case !r.NextRun.IsZero():
		next = nui.RunTime(r.NextRun, true)
	case r.When.Kind != client.WhenSchedule:
		next = nui.T("When it happens")
	}
	if r.Runs == 1 {
		return nui.T("Last {0} · Next {1} · Ran once", last, next)
	}
	return nui.T("Last {0} · Next {1} · Ran {2} times", last, next, r.Runs)
}

// ruleState is a rule's line under its sentence, "" for none: why it
// cannot run, why it ended, why its last run failed (raw: the Hub's
// words), or that it runs.
func ruleState(w *client.Workspace, r client.AutoRule) (line, raw string, col s.Color) {
	k := nui.Tok()
	switch {
	case Blocked(w, r) != "":
		return Blocked(w, r), "", k.RedFG
	case r.Ended != "":
		return nui.T("Ended: {0}", nui.T(r.Ended)), "", k.Text3
	case r.LastError != "":
		return Reason(r.LastError), r.LastError, k.RedFG
	case !r.LastRun.IsZero() && r.LastStatus == client.StatusRunning:
		return nui.T("Running"), "", nui.ToneFG(nui.ToneOK)
	}
	return "", "", k.Text3
}

// ruleMeta is ruleState, then metaLine.
func (p *page) ruleMeta(r func() client.AutoRule) {
	state := func() (string, string, s.Color) { return ruleState(p.Workspace(), r()) }
	nui.ShownLine(func() string { line, _, _ := state(); return line }, func() string { _, raw, _ := state(); return raw },
		s.FontSize(nui.FSXs), s.TextColor(func() s.Color { _, _, col := state(); return col }))
	ui.Text(func() string { return metaLine(r()) }).Style(s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3)).Tooltip(func() string { return nui.FullTime(r().NextRun) })
}

// ruleLabel names a rule for assistive technology and the tests.
func ruleLabel(r client.AutoRule) string { return cmp.Or(nui.T(r.Name), r.ID) }

func (p *page) ruleList() {
	k := nui.Tok()
	other := p.runsOf(func(l []client.AutoRuleRun) []client.AutoRuleRun { return otherRunsOf(loaded(p.rules), l) })
	ids := func() []string {
		var out []string
		for _, r := range loaded(p.rules) {
			out = append(out, r.ID)
		}
		return out
	}
	// what stands in the list's place while there is none
	none := func() string {
		switch d := p.rules.Get(); {
		case !d.Ready:
			return nui.T("Loading…")
		case errors.Is(d.Err, client.ErrUnsupported) || errors.Is(d.Err, client.ErrOldHub):
			return nui.T("This Hub's version has no rules yet; they work once it is updated.")
		case d.Err != nil:
			return nui.ErrText(d.Err)
		}
		return ""
	}
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Show(func() bool { return none() != "" }, func() { nui.Faint(none) }, func() {
			ui.Show(func() bool { return len(ids()) == 0 }, func() { kit.Empty(nui.T("No rules yet"), p.templates) }, func() {
				nui.ShownLine(p.err.Get, nil, s.FontSize(nui.FSSm), s.TextColor(k.RedFG))
				ui.For(ids, func(id string) string { return id }, p.ruleRow)
				ui.Show(func() bool { return len(other()) > 0 }, func() {
					nui.Btn(func() string { return nui.T("Other runs") + " · " + strconv.Itoa(len(other())) }, "", nui.BtnGhost, nui.BtnSm).
						Style(s.AlignSelf(s.Start)).Tooltip(nui.T("Pipelines, and rules that were deleted")).OnClick(p.openRuns)
				})
			})
		})
	})
}

func (p *page) ruleRow(id string) {
	r := p.rule(id)
	name := func() string { return ruleLabel(r.Get()) }
	kit.Card().Style(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center), s.Padding(14, 16)).Children(func() {
		// the switch stays where it was put while it saves
		nui.Toggle(func() bool { return nui.Chosen(p.App, "rule-on:"+id, !r.Get().Disabled) }, func(on bool) {
			p.do(func(ctx context.Context, x client.WorkspaceAPI) error { return x.EnableAutoRule(ctx, id, on) },
				nui.Choose(p.App, "rule-on:"+id, !on, on))
		}).Disabled(func() bool { return !p.full() }).Tooltip(nui.T("On")).Label(func() string { return nui.T("On") + ": " + name() })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			sentence(func() []part { return sentenceParts(p.Workspace(), r.Get()) }).
				Style(s.When(func() bool { return r.Get().Disabled }, s.Opacity(.6))).Tooltip(func() string { return r.Get().What.Text })
			nui.ShownLine(func() string { return nui.T(r.Get().Name) }, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.SingleLine(true))
			p.ruleMeta(r.Get)
		})
		if !p.Phone {
			ui.Show(p.full, func() {
				nui.Btn(nui.T("Edit"), "", nui.BtnDefault, nui.BtnSm).Style(s.NoShrink(true)).Label(func() string { return nui.T("Edit") + ": " + name() }).
					OnClick(func() { p.openRule(r.Peek()) })
			})
		}
		ui.Show(func() bool { return nui.Can(p.Workspace(), "approve") }, func() {
			nui.MenuButton(nui.IconBtn("more", func() string { return nui.T("More") + ": " + name() }, 14), p.ruleMenu(r), nui.MenuEnd)
		})
	})
}

// ruleMenu is a rule's ⋯.
func (p *page) ruleMenu(rule *ui.Memo[client.AutoRule]) func(m *nui.Menu) {
	return func(m *nui.Menu) {
		r := rule.Peek()
		m.Item(nui.T("Run now")).OnClick(func() { p.runNow(r) })
		if !ui.Untrack(p.full) {
			m.Item(nui.T("Details")).OnClick(func() { p.openRule(r) })
			return
		}
		if p.Phone { // a computer's row has the button
			m.Item(nui.T("Edit")).OnClick(func() { p.openRule(r) })
		}
		m.Item(nui.T("Duplicate")).OnClick(func() { p.openRule(duplicate(r)) })
		m.Separator()
		m.Item(nui.T("Delete…")).OnClick(func() { p.deleteRule(r, nil) })
	}
}

// deleteRule asks, then deletes r; done runs once it is gone.
func (p *page) deleteRule(r client.AutoRule, done func()) {
	p.App.Confirm(nui.Question{Title: nui.T("Delete “{0}”?", ruleLabel(r)), Text: nui.T("It does not start anything any more. What it started stays."), OK: nui.T("Delete"), Do: func() {
		p.do(func(ctx context.Context, x client.WorkspaceAPI) error { return x.DeleteAutoRule(ctx, r.ID) }, func(err error) {
			if err == nil && done != nil {
				done()
			}
		})
	}})
}

// duplicate is a new rule like r: no id, its own webhook token, off
// until it is turned on, nothing it has done.
func duplicate(r client.AutoRule) client.AutoRule {
	out := client.AutoRule{Name: r.Name, When: r.When, Where: r.Where, What: r.What, Disabled: true}
	if out.Name != "" {
		out.Name = nui.T("{0} (copy)", nui.T(r.Name))
	}
	out.When.Token = "" // the Hub makes a new one
	out.When.Events = append([]string(nil), r.When.Events...)
	out.When.Patterns = append([]string(nil), r.When.Patterns...)
	out.Where.Members = append([]client.Member(nil), r.Where.Members...)
	return out
}
