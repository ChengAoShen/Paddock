// Package reports is the report page (汇报, PLAN-0.0.22 (git history) 二.8):
// read the reports that come to the person, without opening a
// conversation: one a task, from its lead (a teammate reports to whoever
// gave it the task, 0.0.23). At the top, what needs the person, each
// answered in place: an approval or a question in the card that answers
// it (kit/approvals.Item), a blocked or failed report with a reply,
// anything else with a way to it. Under it every report, newest first,
// one card each: who, which task, the outcome, three lines, the files the
// work changed and what it presented, and Open conversation. There is no
// acceptance: a person not happy with a result replies in the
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
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/markdown"
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "reports", Title: "Reports", MaxWidth: 860, View: view})
}

// state is the page's, kept while the app runs.
type state struct {
	// last is the last list read: shown while a newer one loads.
	last []client.Report
	// back is the report whose Reply is open, text what is written.
	back, text string
	open       bool
	// busy are the reports being answered.
	busy map[string]bool
	// whole are the reports shown in full (md draws them, mdTok the tokens
	// its theme was made for).
	whole map[string]bool
	md    markdown.Options
	mdTok *nui.Tokens
}

func stateOf(a *nui.App) *state {
	return nui.StateOf[state](a, "pages.reports", func() *state { return &state{busy: map[string]bool{}, whole: map[string]bool{}} })
}

// key names the list to load: it changes when a report may have come or
// changed (an agent's report, a message on the bus) and every two
// minutes, so a workspace change alone does not read it again.
func key(w *client.Workspace) string {
	h := fnv.New64a()
	for _, a := range w.Agents {
		if a.ReportStatus != "" {
			fmt.Fprintf(h, "%s|%s|%s\n", a.ID, a.ReportStatus, a.ReportSummary)
		}
	}
	for _, a := range w.Agents {
		// A turn's end may keep the agent's reply as its report.
		if client.Matters(w, a) {
			fmt.Fprintf(h, "%s|%d|%s\n", a.ID, a.Turns, a.Status)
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

// needs are the items that wait on the person: the approvals and
// questions, the blocked and the deadlines at risk, the riskiest first. A
// blocked or failed report is not among them: its report card is.
func needs(w *client.Workspace, rs []client.Report) []client.AttentionItem {
	reported := map[string]bool{}
	for _, r := range rs {
		if r.Open() {
			reported[r.SessionID] = true
		}
	}
	var out []client.AttentionItem
	for _, it := range w.Attention {
		if !it.NeedsYou() {
			continue
		}
		if it.Kind == client.AttentionBlocked && (it.SubKind == "blocked" || it.SubKind == "failed") && reported[it.SessionID] {
			continue
		}
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b client.AttentionItem) int {
		if a.HighRisk != b.HighRisk {
			if a.HighRisk {
				return -1
			}
			return 1
		}
		return a.Created.Compare(b.Created)
	})
	return out
}

func view(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil {
		nui.Loading(c)
		return
	}
	rs, ok := Load(p, w)
	items := needs(w, rs)
	var stuck, rest []client.Report
	for _, r := range rs {
		if r.Open() {
			stuck = append(stuck, r)
		} else {
			rest = append(rest, r)
		}
	}
	ui.Column(c).Gap(nui.PageGap).MinWidth(0).Children(func() {
		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Reports"))
		} else {
			nui.PageHeadTip(c, nui.T("Reports"), nui.T("How each piece of work went, newest first, from the agent that answers to you. A blue dot is one you have not read. Reply on the card and the agent goes on."), nil)
		}
		// The order says what the page is for, reading the agent team's
		// reports: what needs the person first, then the agents' reports,
		// then the Secretary Bot's three parts (0.0.22).
		goalsSection(c, p, w) // goals.go: the goals the Secretary Bot drives come first
		// The reports' own head only under another group: alone it said
		// the page's title again.
		grouped := w.Secretary != nil && w.Secretary.Enabled
		if len(items) > 0 || len(stuck) > 0 {
			grouped = true
			// its count once, on its own head (no "N need you" line above
			// it saying it again): the one number the sidebar shows
			head := nui.T("Needs you")
			if need := client.NeedsYouOf(w); need > 0 {
				head += " · " + strconv.Itoa(need)
			}
			nui.GroupHead(c, head)
			ui.Column(c).Gap(10).MinWidth(0).Children(func() {
				for _, r := range stuck {
					Card(c.Key("r:"+r.ID), p, w, r)
				}
				for _, it := range items {
					NeedCard(c.Key("n:"+it.ID), p, w, it)
				}
			})
		}
		if grouped {
			nui.GroupHead(c, nui.T("Reports"))
		}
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
