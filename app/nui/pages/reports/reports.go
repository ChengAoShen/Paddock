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
	"maps"
	"reflect"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "reports", Title: "Reports", MaxWidth: 860, View: view})
}

// state is the page's, kept while the app runs.
type state struct {
	// busy are the reports and proposals being answered, whole the reports
	// shown in full.
	busy, whole ids
}

func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.List", func() *state { return &state{busy: newIDs(), whole: newIDs()} })
}

// ids is a set of ids, followed.
type ids struct {
	sig *ui.Signal[map[string]bool]
}

func newIDs() ids { return ids{ui.NewSignalFunc(map[string]bool{}, nil)} }

func (x ids) has(id string) bool { return x.sig.Get()[id] }

func (x ids) set(id string, on bool) {
	m := maps.Clone(x.sig.Peek())
	if m[id] = on; !on {
		delete(m, id)
	}
	x.sig.Set(m)
}

// needs are the items that wait on the person: the approvals and
// questions, the blocked and the deadlines at risk, the riskiest first. A
// blocked or failed report is not among them: its report card is.
func needs(w *client.Workspace, rs []client.Report) []need {
	reported := map[string]bool{}
	for _, r := range rs {
		if r.Open() {
			reported[r.SessionID] = true
		}
	}
	var out []need
	for _, it := range w.Attention {
		if !it.NeedsYou() {
			continue
		}
		if it.Kind == client.AttentionBlocked && (it.SubKind == "blocked" || it.SubKind == "failed") && reported[it.SessionID] {
			continue
		}
		n := need{AttentionItem: it}
		if it.Kind == client.AttentionApproval && it.ApprovalID != "" {
			for _, ap := range w.Approvals {
				if ap.ID == it.ApprovalID {
					n.ap = ap
				}
			}
		}
		for _, a := range w.Agents {
			if a.ID == it.SessionID {
				n.icon = a.Icon
			}
		}
		out = append(out, n)
	}
	slices.SortStableFunc(out, func(a, b need) int {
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

// cards are cards one under another.
func cards(fn func()) { ui.Column().Style(s.Gap(10), s.MinWidth(0)).Children(fn) }

func view(p *nui.Page) {
	all := kit.Reports(p)
	pick := func(open bool) *ui.Memo[[]client.Report] {
		return ui.NewMemoFunc(func() []client.Report {
			return slices.DeleteFunc(slices.Clone(all.Get().List), func(r client.Report) bool { return r.Open() != open })
		}, func(x, y []client.Report) bool { return reflect.DeepEqual(x, y) })
	}
	stuck, rest := pick(true), pick(false)
	items := nui.PickList(p, func(w *client.Workspace) []need { return needs(w, all.Get().List) })
	waiting := func() bool { return len(items.Get())+len(stuck.Get()) > 0 }
	reportCards := func(of *ui.Memo[[]client.Report]) {
		ui.For(of, func(r client.Report) string { return r.ID }, func(r client.Report) { card(p, r) })
	}
	page := func() {
		// The order says what the page is for, reading the agent team's
		// reports: what needs the person first, then the agents' reports,
		// then the Secretary Bot's three parts (0.0.22).
		goalsSection(p) // goals.go: the goals the Secretary Bot drives come first
		ui.Show(waiting, func() {
			// its count once, on its own head (no "N need you" line above
			// it saying it again): the one number the sidebar shows
			nui.GroupHead(nui.Pick(p, func(w *client.Workspace) string {
				if n := client.NeedsYouOf(w); n > 0 {
					return nui.T("Needs you") + " · " + strconv.Itoa(n)
				}
				return nui.T("Needs you")
			}))
			cards(func() {
				reportCards(stuck)
				ui.For(items, func(it need) string { return it.ID }, func(it need) { needCard(p, it) })
			})
		})
		// The reports' own head only under another group: alone it said
		// the page's title again.
		on := nui.Pick(p, secretaryOn)
		ui.Show(func() bool { return waiting() || on.Get() }, func() { nui.GroupHead(nui.T("Reports")) })
		ui.Show(func() bool { return !all.Get().Read }, func() { nui.Loading() }, func() {
			ui.Show(func() bool { return len(rest.Get()) == 0 }, func() {
				kit.Empty(nui.T("No reports yet"), func() {
					nui.Muted(nui.T("When an agent finishes, fails or gets stuck, its report shows here."))
				})
			}, func() { cards(func() { reportCards(rest) }) })
		})
		secretarySection(p)
	}
	ui.Column().Style(s.Gap(nui.PageGap), s.MinWidth(0)).Children(func() {
		if p.Phone {
			nui.PhoneTitle(p, nui.T("Reports"))
		} else {
			nui.PageHeadTip(nui.T("Reports"), nui.T("How each piece of work went, newest first, from the agent that answers to you. A blue dot is one you have not read. Reply on the card and the agent goes on."), nil, nil)
		}
		ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, page)
	})
}
