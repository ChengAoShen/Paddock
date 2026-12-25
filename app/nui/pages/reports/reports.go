// Package reports is the report page (汇报): what the agents' work came
// to, without opening a conversation. A list at the left, the one chosen at
// the right (list.go): first what needs the person, answered in place (an
// approval or a question in the card that answers it, a stuck or failed
// report with a reply), then the goals and the Secretary Bot's last word
// when it is on, then every report under its project, newest first. A
// report (card.go) says four lines, what was asked, what came of it, how,
// and what the person has to do (client.Report.Lines4: the agent's own,
// the brief tool), and under them the whole of it. On a phone and in a
// narrow window the list is the page, and one opens as a page of its own
// (/reports/<key>). There is no acceptance: a person not happy with a
// result replies.
//
// The page reads client.Report (GET /v1/reports) and the workspace;
// its Overview widget (widget.go) shows the same reports, smaller.
package reports

import (
	"maps"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "reports", Title: "Reports", OwnStage: true, View: view})
}

// state is the page's, kept while the app runs.
type state struct {
	busy ids                // the reports and proposals being answered
	sel  *ui.Signal[string] // the key of the one chosen at the left
}

func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.List", func() *state { return &state{busy: newIDs(), sel: ui.NewSignal("")} })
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
	l := newList(p)
	switch {
	case p.Rest != "":
		l.one()
	case p.Phone:
		nui.PhoneHead(p, nui.T("Reports"))
		l.whole(func() { l.rows(false) })
		ui.Row().Style(s.Margin(12, 0, 0, 0)).Children(l.newGoal)
	default:
		nui.Panel().Style(s.Grow(1)).Children(func() {
			nui.PageColumn(12).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				nui.PageHeadTip(nui.T("Reports"), nui.T("What each piece of work came to, by project. A blue dot is one you have not read. Reply and the agent goes on."), nil, l.newGoal)
				l.whole(func() {
					ui.Show(func() bool { return p.Width() >= twoPanes }, l.panes, func() { scroll().Children(func() { l.rows(false) }) })
				})
			})
		})
	}
}
