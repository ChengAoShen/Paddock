// Package reports is the report page (汇报, docs/PLAN-0.0.22.md 二.8):
// read the agent team's reports, without opening a conversation. At the
// top, what needs the person, each answered in place: an approval or a
// question in the card that answers it (kit/approvals.Item), a blocked or
// failed report with a reply, anything else with a way to it. Under it
// every report, newest first, one card each: who, which task, the
// outcome, three lines, the files the work changed and what it
// presented, with Accept, Send back (with a comment) and Open
// conversation. When the Secretary Bot is on, its last word comes after
// them in its three parts (已处理 / 待你确认 / 需要你), with the
// proposals that wait for the person's yes (secretary.go).
//
// The page reads client.Report (GET /v1/reports) and the workspace;
// its Overview widget (widget.go) shows the same cards, smaller.
package reports

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "reports", Title: "Reports", MaxWidth: 860, View: view})
}

// The filter's choices.
const (
	showAll  = "all"
	showOpen = "open"
)

// state is the page's, kept while the app runs.
type state struct {
	show string
	// last is the last list read: shown while a newer one loads.
	last []client.Report
	// back is the report whose Send back is open, text what is written.
	back, text string
	open       bool
	// busy are the reports being accepted or sent back.
	busy map[string]bool
}

func stateOf(a *nui.App) *state {
	return nui.StateOf[state](a, "pages.reports", func() *state { return &state{show: showAll, busy: map[string]bool{}} })
}

// key names the list to load: it changes when a report may have come or
// changed (an agent's report, a task accepted, a message on the bus) and
// every two minutes, so a workspace change alone does not read it again.
func key(w *client.Workspace) string {
	h := fnv.New64a()
	for _, a := range w.Agents {
		if a.ReportStatus != "" {
			fmt.Fprintf(h, "%s|%s|%s\n", a.ID, a.ReportStatus, a.ReportSummary)
		}
	}
	for _, t := range w.Tasks {
		if !t.Accepted.IsZero() {
			fmt.Fprintf(h, "%s|%d\n", t.ID, t.Accepted.Unix())
		}
	}
	n := 0
	for _, m := range w.Messages {
		if m.Kind == "report" {
			n++
		}
	}
	return fmt.Sprintf("%sreports:%x:%d:%d", nui.KeepPrefix, h.Sum64(), n, time.Now().Unix()/120)
}

// Load is the reports, newest first: the last list read while a newer one
// loads.
func Load(p *nui.Page, w *client.Workspace) ([]client.Report, bool) {
	st := stateOf(p.App)
	d := nui.Load(p.App, key(w), func(ctx context.Context, s client.Source) ([]client.Report, error) {
		r, ok := s.(client.ReportsAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return r.Reports(ctx, 0)
	})
	if d.Ready && d.Err == nil {
		st.last = d.Value
		return d.Value, true
	}
	return st.last, st.last != nil
}

// openCount is how many reports wait for the person.
func openCount(rs []client.Report) int {
	n := 0
	for _, r := range rs {
		if r.Open() {
			n++
		}
	}
	return n
}

// needs are the items that wait on the person: the approvals and
// questions, the blocked and the deadlines at risk; in the Secretary
// Bot's order (now, today, later: its triage) and else the riskiest
// first. A blocked or failed report is not among them: its report card
// is. snoozed are the ones the Bot folded away for now.
func needs(w *client.Workspace, rs []client.Report) (out, snoozed []client.AttentionItem) {
	reported := map[string]bool{}
	for _, r := range rs {
		if r.Open() && r.Outcome != client.ReportDone {
			reported[r.SessionID] = true
		}
	}
	for _, it := range w.Attention {
		if !it.NeedsYou() {
			continue
		}
		if it.Kind == client.AttentionBlocked && (it.SubKind == "blocked" || it.SubKind == "failed") && reported[it.SessionID] {
			continue
		}
		if m, ok := w.Secretary.MarkOf(it.ID); ok && m.SnoozedNow() && it.Kind != client.AttentionApproval {
			snoozed = append(snoozed, it)
			continue
		}
		out = append(out, it)
	}
	rank := func(it client.AttentionItem) int {
		m, _ := w.Secretary.MarkOf(it.ID)
		switch m.Level {
		case "now":
			return 0
		case "today":
			return 2
		case "later":
			return 3
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b client.AttentionItem) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		if a.HighRisk != b.HighRisk {
			if a.HighRisk {
				return -1
			}
			return 1
		}
		return a.Created.Compare(b.Created)
	})
	return out, snoozed
}

func view(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil {
		nui.Loading(c)
		return
	}
	st := stateOf(p.App)
	rs, ok := Load(p, w)
	items, snoozed := needs(w, rs)
	var stuck, rest []client.Report
	for _, r := range rs {
		switch {
		case r.Open() && r.Outcome != client.ReportDone:
			stuck = append(stuck, r)
		case st.show == showOpen && !r.Open():
		default:
			rest = append(rest, r)
		}
	}
	ui.Column(c).Gap(nui.PageGap).MinWidth(0).Children(func() {
		head := func() {
			kit.Segmented(c, &st.show, []nui.Option{{Value: showAll, Label: nui.T("All")}, {Value: showOpen, Label: nui.T("To handle")}})
		}
		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Reports"))
			head()
		} else {
			sub := ""
			// the one "needs you" number (client.NeedsYouOf), as the
			// sidebar, the top bar and the Overview show it
			if n, need := openCount(rs), client.NeedsYouOf(w); n > 0 || need > 0 {
				sub = nui.T("{0} to read · {1} need you", n, need)
			}
			nui.PageHeadTip(c, nui.T("Reports"), nui.T("What your agents did, newest first. Accept the work or send it back without opening a conversation."), head)
			if sub != "" {
				nui.Muted(c, sub).MarginTop(-8)
			}
		}
		// The order says what the page is for, reading the agent team's
		// reports: what needs the person first, then the agents' reports,
		// then the Secretary Bot's three parts (0.0.22).
		goalsSection(c, p, w) // goals.go: the goals the Secretary Bot drives come first
		if len(items) > 0 || len(stuck) > 0 {
			nui.GroupHead(c, nui.T("Needs you"))
			ui.Column(c).Gap(10).MinWidth(0).Children(func() {
				for _, r := range stuck {
					Card(c.Key("r:"+r.ID), p, w, r)
				}
				for _, it := range items {
					NeedCard(c.Key("n:"+it.ID), p, w, it)
				}
			})
		}
		for _, it := range snoozed {
			snoozedRow(c.Key("z:"+it.ID), p, w, it)
		}
		nui.GroupHead(c, nui.T("Reports"))
		switch {
		case !ok:
			nui.Loading(c)
		case len(rest) == 0:
			kit.Empty(c, nui.T("No reports yet"), func() {
				nui.Muted(c, nui.T("When an agent finishes, fails or gets stuck, its report shows here."))
			})
		default:
			ui.Column(c).Gap(10).MinWidth(0).Children(func() {
				for _, r := range rest {
					Card(c.Key("r:"+r.ID), p, w, r)
				}
			})
		}
		secretarySection(c, p, w)
	})
}
