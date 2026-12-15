package plan

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The 规则 tab: a card a rule, its sentence with the words that matter
// highlighted, and under it the switch · last run · next run · how many
// runs. A click (or Edit) opens it in the drawer; ⋯ has Run now, Edit,
// Duplicate and Delete (only Run now on a phone or without full use of
// the Hub).

// sentenceSpans is a rule as one sentence, its trigger, who and what
// highlighted (.sent b).
func sentenceSpans(c *ui.Context, w *client.Workspace, r client.AutoRule) []ui.Span {
	k := nui.Tok(c)
	when, where := WhenText(w, r.When), WhereText(w, r.Where)
	if r.When.Kind != client.WhenDone {
		when = midSentence(when)
	}
	if r.Where.Place == "" && r.Where.Dir != "" {
		where = midSentence(where)
	}
	args := []string{when, where, doText(r.What)}
	tpl := nui.T("When {0}, have {1} {2}")
	plain := func(s string) ui.Span { return ui.Span{Text: s, Color: k.Text} }
	key := func(s string) ui.Span {
		return ui.Span{Text: s, Color: k.AccentInk, Weight: 600, Background: k.AccentSoft, Radius: 5, PaddingX: 5, PaddingY: 1}
	}
	var out []ui.Span
	for len(tpl) > 0 {
		i := indexArg(tpl)
		if i < 0 {
			out = append(out, plain(tpl))
			break
		}
		if i > 0 {
			out = append(out, plain(tpl[:i]))
		}
		n := int(tpl[i+1] - '0')
		out = append(out, key(args[n]))
		tpl = tpl[i+3:]
	}
	return out
}

// sentence draws spans (sentenceSpans) as a line that wraps between its
// words and its highlighted phrases, never inside one: in Chinese a phrase
// broke anywhere ("开始任 / 务", "在 / Paddock"). A phrase longer than the
// line is cut with "…", whole in the tip.
func sentence(c *ui.Context, spans []ui.Span) ui.Element {
	var whole strings.Builder
	for _, sp := range spans {
		whole.WriteString(sp.Text)
	}
	return ui.Row(c).Wrap().GapY(4).AlignItems(ui.Center).MinWidth(0).Label(whole.String()).Children(func() {
		for i, sp := range spans {
			if sp.Background != (ui.Color{}) {
				// The phrase is a span of its own: its highlight is the
				// span's (no hand-drawn card), and it never breaks.
				sp.Size = nui.FS
				ui.RichText(c.Key(i), sp).Margin(0, 2).SingleLine().Shrink(1).MinWidth(0).Tooltip(sp.Text)
				continue
			}
			for j, word := range strings.SplitAfter(sp.Text, " ") {
				if strings.TrimSpace(word) == "" {
					continue
				}
				// A word's space kept as a no-break one: a line's own
				// spaces at its ends are not measured.
				word = strings.TrimSuffix(word, " ") + strings.Repeat("\u00a0", len(word)-len(strings.TrimRight(word, " ")))
				ui.Text(c.Key(i*1000+j), word).FontSize(nui.FS).TextColor(sp.Color).SingleLine().Shrink(0)
			}
		}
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

// ruleMeta is a rule's state under its sentence: why it cannot run, why
// it ended, why its last run failed, then metaLine.
func ruleMeta(c *ui.Context, w *client.Workspace, r client.AutoRule) {
	k := nui.Tok(c)
	switch {
	case Blocked(w, r) != "":
		ui.Text(c, Blocked(w, r)).FontSize(nui.FSXs).TextColor(k.RedFG)
	case r.Ended != "":
		ui.Text(c, nui.T("Ended: {0}", nui.T(r.Ended))).FontSize(nui.FSXs).TextColor(k.Text3)
	case r.LastError != "":
		ui.Text(c, Reason(r.LastError)).FontSize(nui.FSXs).TextColor(k.RedFG).Tooltip(r.LastError)
	case !r.LastRun.IsZero() && r.LastStatus == client.StatusRunning:
		ui.Text(c, nui.T("Running")).FontSize(nui.FSXs).TextColor(nui.ToneFG(c, nui.ToneOK))
	}
	ui.Text(c, metaLine(r)).FontSize(nui.FSXs).TextColor(k.Text3).Tooltip(nui.FullTime(r.NextRun))
}

// ruleLabel names a rule for assistive technology and the tests.
func ruleLabel(r client.AutoRule) string { return cmp.Or(nui.T(r.Name), r.ID) }

func ruleList(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	d := nui.Load(p.App, rulesKey, loadRules)
	runs := nui.Load(p.App, runsKey, loadRuns)
	ui.Column(c).Gap(10).Children(func() {
		switch {
		case !d.Ready:
			nui.Faint(c, nui.T("Loading…"))
			return
		case d.Err != nil:
			msg := nui.ErrText(d.Err)
			if errors.Is(d.Err, client.ErrUnsupported) || errors.Is(d.Err, client.ErrOldHub) {
				msg = nui.T("This Hub's version has no rules yet; they work once it is updated.")
			}
			nui.Faint(c, msg)
			return
		case len(d.Value) == 0:
			kit.Empty(c, nui.T("No rules yet"), func() { templates(c, p, st, w) })
			return
		}
		if st.err != "" {
			ui.Text(c, st.err).FontSize(nui.FSSm).TextColor(k.RedFG)
		}
		for _, r := range d.Value {
			ruleRow(c.Key(r.ID), p, st, w, r)
		}
		if runs.Ready && runs.Err == nil {
			if other := otherRunsOf(d.Value, runs.Value); len(other) > 0 {
				ui.Row(c).Children(func() {
					if nui.Btn(c, nui.T("Other runs")+" · "+strconv.Itoa(len(other)), "", nui.BtnGhost, nui.BtnSm).
						Tooltip(nui.T("Pipelines, and rules that were deleted")).Clicked() {
						st.dr = runsDrawer()
					}
				})
			}
		}
	})
}

func ruleRow(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, r client.AutoRule) {
	on := nui.Chosen(p.App, "rule-on:"+r.ID, !r.Disabled) // the switch stays where it was put while it saves
	name := ruleLabel(r)
	kit.Card(c).Row().Gap(12).AlignItems(ui.Center).Padding(14, 16).Children(func() {
		tg := nui.Toggle(c, &on).Tooltip(nui.T("On")).Label(nui.T("On") + ": " + name)
		if !can(w, "full") {
			tg.Disabled(true)
		}
		if tg.Changed() && can(w, "full") {
			id, now := r.ID, on
			doErr(p, st, func(ctx context.Context, x client.WorkspaceAPI) error { return x.EnableAutoRule(ctx, id, now) },
				nui.Choose(p.App, "rule-on:"+id, !now, now))
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			s := sentence(c, sentenceSpans(c, w, r)).Tooltip(r.What.Text)
			if r.Disabled {
				s.Opacity(.6)
			}
			if r.Name != "" {
				nui.Faint(c, nui.T(r.Name)).SingleLine()
			}
			ruleMeta(c, w, r)
		})
		if editable(p, w) && nui.Btn(c, nui.T("Edit"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Edit")+": "+name).Clicked() {
			st.dr = ruleDrawer(w, r)
		}
		moreMenu(c, p, st, w, r)
	})
}

// moreMenu is a rule's ⋯: Run now, Edit, Duplicate, Delete (only Run now
// on a phone or without full use of the Hub); a view-only device has none.
func moreMenu(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, r client.AutoRule) {
	if !can(w, "approve") {
		return
	}
	edit := editable(p, w)
	menu := func(m *ui.Menu) {
		if m.Item(nui.T("Run now")).Chosen() {
			rr := r
			st.run = &rr
		}
		if !edit {
			if m.Item(nui.T("Details")).Chosen() {
				st.dr = ruleDrawer(w, r)
			}
			return
		}
		if m.Item(nui.T("Edit")).Chosen() {
			st.dr = ruleDrawer(w, r)
		}
		if m.Item(nui.T("Duplicate")).Chosen() {
			st.dr = ruleDrawer(w, duplicate(r))
		}
		m.Separator()
		if m.Item(nui.T("Delete")).Chosen() {
			id := r.ID
			do(p, st, func(ctx context.Context, x client.WorkspaceAPI) error { return x.DeleteAutoRule(ctx, id) }, nil)
		}
	}
	nui.IconBtn(c, "more", nui.T("More")+": "+ruleLabel(r), 14).PopoverMenuButton(menu, nui.MenuLook(c))
}

// ── Templates and the empty page ────────────────────────────

// template is a plan to start from: the drawer opens with it filled in.
type template struct {
	label, desc string
	rule        *client.AutoRule
	event       *client.Deadline
}

// templates are the three of SPEC §5, in the page's language.
func templateList(w *client.Workspace, now time.Time) []template {
	morning := client.AutoRule{When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 9 * * *"},
		What: client.AutoWhat{Do: client.DoTask, Text: nui.T("Sum up how every team is doing: what got done, what is stuck, what needs me.")}}
	if w != nil && w.Secretary != nil {
		morning.Name = nui.T("Morning summary")
	}
	quota := client.AutoRule{When: client.AutoWhen{Kind: client.WhenIdleQuota},
		What: client.AutoWhat{Do: client.DoTask, Text: nui.T("Quota that would go unused is about to reset. Take the next unfinished item from the project's plan or TODO and work on it.")}}
	fri := friday(now)
	ev := client.Deadline{Title: nui.T("Deliver by Friday"), StartPolicy: "before_deadline", DeadlineAt: fri, BufferMinutes: 24 * 60}
	if w != nil && len(w.Projects) > 0 {
		ev.ProjectID = w.Projects[0].ID
	}
	return []template{
		{nui.T("Every morning, a summary"), nui.T("Every day at 9:00, sum up how every team is doing"), &morning, nil},
		{nui.T("Go on when quota resets"), nui.T("When quota resets, start the queued work"), &quota, nil},
		{nui.T("Deliver by Friday"), nui.T("Due Friday 18:00, started a day ahead"), nil, &ev},
	}
}

// templates are the three cards; each opens the drawer filled in.
func templates(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	if !can(w, "full") {
		return
	}
	k := nui.Tok(c)
	cards := ui.Row(c).Gap(12).Wrap().AlignItems(ui.Stretch).MarginTop(8)
	if p.Phone {
		cards = ui.Column(c).Gap(10).MarginTop(8)
	}
	cards.Children(func() {
		for _, t := range templateList(w, time.Now()) {
			b := kit.CardButton(c.Key(t.label)).Label(t.label).Gap(2)
			if !p.Phone {
				b.Width(0).Grow(1).MinWidth(200)
			}
			b.Children(func() {
				ui.Text(c, t.label).FontSize(nui.FS).FontWeight(600).TextColor(k.Text)
				ui.Text(c, t.desc).FontSize(nui.FSSm).TextColor(k.Text2)
			})
			if b.Clicked() {
				if t.rule != nil && !editable(p, w) {
					continue // rules are made on a computer
				}
				st.dr = newFrom(w, p, t)
			}
		}
	})
}

// empty is the page with no plan at all: what it is for, and the
// templates.
func empty(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	kit.Card(c).Padding(18, 20).Children(func() {
		kit.Empty(c, nui.T("Nothing planned yet"), func() {
			nui.Faint(c, nui.T("Start from a template, or tell the Secretary Bot: “finish the sign-in page by Friday”."))
		})
	})
	nui.SectLabel(c, nui.T("Templates"))
	templates(c, p, st, w)
}
