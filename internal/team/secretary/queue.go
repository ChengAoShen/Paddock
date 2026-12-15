package secretary

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"paddock/internal/team"
	"slices"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// Every proposal waits in one place: the approval queue. A proposal is a
// rule, a plan change or a piece of work (a retry, a review, a batch)
// that someone proposed (the Secretary, or the person's own quick card on
// the Overview) and that only the person confirms. The Hub keeps them in
// one list (proposalsKey); each is an item of the approval queue of type
// agentd.ApprovalConfirm that carries the whole proposal (Approval.Proposal),
// so every surface (the report page, the Secretary's chat, the approvals
// page, the Overview) renders the queue's items, and answers them with
// POST /v1/approvals/{id} (confirm or dismiss). A confirm is applied here,
// on the Hub, and only if what it acts on is as it was when proposed (its
// fingerprint): else the item stays, saying why.

// Proposal types (QueuedProposal.Type) and who proposed one (ProposedBy).
const (
	ProposalRule = "rule"
	ProposalPlan = "plan"
	ProposalWork = "work"

	ProposedBySecretary   = "secretary"
	ProposedByPersonQuick = "person-quick"

	// WhoApprovesPerson: only the person answers a proposal.
	WhoApprovesPerson = "person"
)

// QueuedProposal is one proposal in the queue: exactly one of Rule, Plan, Work.
type QueuedProposal struct {
	ID          string                `json:"id"`
	Type        string                `json:"type"`
	ProposedBy  string                `json:"proposed_by"`
	WhoApproves string                `json:"who_approves"`
	Created     time.Time             `json:"created"`
	Rule        *ApprovalRuleProposal `json:"rule,omitempty"`
	Plan        *PlanProposal         `json:"plan,omitempty"`
	Work        *WorkProposal         `json:"work,omitempty"`
}

// ItemID is its id in the approval queue.
func (p QueuedProposal) ItemID() string { return proposalItem + p.Type + "-" + p.ID }

const (
	proposalItem = "proposal-"
	// proposalsKey is the one list; the three lists before it were these.
	proposalsKey         = "proposals/queue"
	legacyRuleProposals  = "secretary/proposals"
	legacyPlanProposals  = "secretary/plan_proposals"
	legacyWorkProposals  = "secretary/work_proposals"
	proposalsMigratedKey = "proposals/migrated"
)

var confirmOptions = []acp.PermissionOption{
	{OptionID: "confirm", Name: "Confirm", Kind: acp.AllowOnce},
	{OptionID: "dismiss", Name: "Dismiss", Kind: acp.RejectOnce},
}

// allProposals is the one list, oldest first.
func (svc *Svc) allProposals() []QueuedProposal {
	out := []QueuedProposal{}
	if v, err := svc.h.Store().GetKV(proposalsKey); err == nil {
		_ = json.Unmarshal([]byte(v), &out)
	}
	if out == nil { // a stored "null" (an empty queue saved by 0.0.22's first run)
		out = []QueuedProposal{}
	}
	slices.SortStableFunc(out, func(a, b QueuedProposal) int { return a.Created.Compare(b.Created) })
	return out
}

// putType replaces the proposals of one type with list (the others stay),
// then the queue follows.
func (svc *Svc) putType(typ string, list []QueuedProposal) error {
	svc.pmu.Lock()
	all := slices.DeleteFunc(svc.allProposals(), func(p QueuedProposal) bool { return p.Type == typ })
	all = append(all, list...)
	b, _ := json.Marshal(all)
	err := svc.h.Store().PutKV(proposalsKey, string(b))
	svc.pmu.Unlock()
	svc.syncProposals()
	return err
}

// proposedBy is who proposed the proposal of typ with id ("" for none).
func (svc *Svc) proposedBy(typ, id string) string {
	for _, p := range svc.allProposals() {
		if p.Type == typ && p.ID == id {
			return p.ProposedBy
		}
	}
	return ""
}

// ---- the three kinds, as lists of their own ----

func (svc *Svc) proposals() []ApprovalRuleProposal {
	out := []ApprovalRuleProposal{}
	for _, p := range svc.allProposals() {
		if p.Type == ProposalRule && p.Rule != nil {
			out = append(out, *p.Rule)
		}
	}
	return out
}

func (svc *Svc) putProposals(list []ApprovalRuleProposal) error {
	by := svc.byOf(ProposalRule)
	out := make([]QueuedProposal, 0, len(list))
	for _, r := range list {
		out = append(out, QueuedProposal{ID: r.ID, Type: ProposalRule, ProposedBy: cmp.Or(by[r.ID], ProposedBySecretary), WhoApproves: WhoApprovesPerson, Created: r.Created, Rule: &r})
	}
	return svc.putType(ProposalRule, out)
}

func (svc *Svc) planProposals() []PlanProposal {
	out := []PlanProposal{}
	for _, p := range svc.allProposals() {
		if p.Type == ProposalPlan && p.Plan != nil {
			out = append(out, *p.Plan)
		}
	}
	return out
}

func (svc *Svc) putPlanProposals(list []PlanProposal) error {
	by := svc.byOf(ProposalPlan)
	out := make([]QueuedProposal, 0, len(list))
	for _, x := range list {
		out = append(out, QueuedProposal{ID: x.ID, Type: ProposalPlan, ProposedBy: cmp.Or(x.ProposedBy, by[x.ID], ProposedBySecretary), WhoApproves: WhoApprovesPerson, Created: x.Created, Plan: &x})
	}
	return svc.putType(ProposalPlan, out)
}

func (svc *Svc) workProposals() []WorkProposal {
	out := []WorkProposal{}
	for _, p := range svc.allProposals() {
		if p.Type == ProposalWork && p.Work != nil {
			out = append(out, *p.Work)
		}
	}
	return out
}

func (svc *Svc) putWorkProposals(list []WorkProposal) error {
	by := svc.byOf(ProposalWork)
	out := make([]QueuedProposal, 0, len(list))
	for _, w := range list {
		out = append(out, QueuedProposal{ID: w.ID, Type: ProposalWork, ProposedBy: cmp.Or(by[w.ID], ProposedBySecretary), WhoApproves: WhoApprovesPerson, Created: w.Created, Work: &w})
	}
	return svc.putType(ProposalWork, out)
}

// byOf is who proposed each proposal of typ, by id.
func (svc *Svc) byOf(typ string) map[string]string {
	out := map[string]string{}
	for _, p := range svc.allProposals() {
		if p.Type == typ {
			out[p.ID] = p.ProposedBy
		}
	}
	return out
}

// migrateProposals moves the three lists of 0.0.22 and before (rules,
// plans, work) into the one list, once.
func (svc *Svc) migrateProposals() {
	if _, err := svc.h.Store().GetKV(proposalsMigratedKey); err == nil {
		return
	}
	all := []QueuedProposal{}
	if _, err := svc.h.Store().GetKV(proposalsKey); err == nil {
		all = svc.allProposals()
	}
	var rules []ApprovalRuleProposal
	var plans []PlanProposal
	var work []WorkProposal
	read := func(key string, into any) {
		if v, err := svc.h.Store().GetKV(key); err == nil && v != "" {
			if err := json.Unmarshal([]byte(v), into); err != nil {
				svc.h.Log().Warn("proposals: skip an unreadable old list", "key", key, "err", err)
			}
		}
	}
	read(legacyRuleProposals, &rules)
	read(legacyPlanProposals, &plans)
	read(legacyWorkProposals, &work)
	for _, r := range rules {
		all = append(all, QueuedProposal{ID: r.ID, Type: ProposalRule, ProposedBy: ProposedBySecretary, WhoApproves: WhoApprovesPerson, Created: r.Created, Rule: &r})
	}
	for _, x := range plans {
		all = append(all, QueuedProposal{ID: x.ID, Type: ProposalPlan, ProposedBy: ProposedBySecretary, WhoApproves: WhoApprovesPerson, Created: x.Created, Plan: &x})
	}
	for _, w := range work {
		all = append(all, QueuedProposal{ID: w.ID, Type: ProposalWork, ProposedBy: ProposedBySecretary, WhoApproves: WhoApprovesPerson, Created: w.Created, Work: &w})
	}
	b, _ := json.Marshal(all)
	if err := svc.h.Store().PutKV(proposalsKey, string(b)); err != nil {
		svc.h.Log().Warn("proposals: migrate", "err", err)
		return
	}
	for _, k := range []string{legacyRuleProposals, legacyPlanProposals, legacyWorkProposals} {
		_ = svc.h.Store().DeleteKV(k)
	}
	_ = svc.h.Store().PutKV(proposalsMigratedKey, time.Now().UTC().Format(time.RFC3339))
	if n := len(rules) + len(plans) + len(work); n > 0 {
		svc.h.Log().Info("proposals: moved into the one queue", "count", n)
	}
}

// ---- the queue ----

// proposalApproval is a proposal as an item of the approval queue.
func (svc *Svc) proposalApproval(p QueuedProposal, sec string) agentd.Approval {
	var title, kind, why, project string
	switch {
	case p.Rule != nil:
		r := p.Rule
		title = fmt.Sprintf("Rule: %s %s", r.Decision, strings.TrimSpace(strings.Join([]string{r.Tool, r.Pattern}, " ")))
		kind, why, project = "rule", r.Reason, r.Project
	case p.Plan != nil:
		x := p.Plan
		title = fmt.Sprintf("Plan: %s %s", x.Op, x.Title)
		kind, why, project = "plan", x.Reason, x.Project
	case p.Work != nil:
		title = "Work: " + workTitle(*p.Work)
		kind, why = "work", p.Work.Reason
	}
	raw, _ := json.Marshal(p)
	name := "Secretary"
	session := sec
	if p.ProposedBy == ProposedByPersonQuick {
		name, session = "You", ""
	}
	return agentd.Approval{ID: p.ItemID(), Session: session, Type: agentd.ApprovalConfirm,
		Created: p.Created, Project: project, AgentName: name,
		ToolCall: acp.ToolCall{Title: title, Kind: kind}, Options: confirmOptions,
		Facts: agentd.Facts{Kind: kind, Title: team.FirstNonEmpty(why, title)}, Proposal: raw}
}

// syncProposals puts every waiting proposal in the queue (again, when it
// changed: a confirm found it stale) and takes out those no longer
// waiting.
func (svc *Svc) syncProposals() {
	svc.qmu.Lock()
	defer svc.qmu.Unlock()
	m := svc.h.Manager()
	want := map[string]agentd.Approval{}
	sec := svc.SecretaryID()
	for _, p := range svc.allProposals() {
		a := svc.proposalApproval(p, sec)
		want[a.ID] = a
	}
	have := map[string]bool{}
	for _, a := range m.Approvals() {
		if a.Type != agentd.ApprovalConfirm || !strings.HasPrefix(a.ID, proposalItem) {
			continue
		}
		w, ok := want[a.ID]
		if ok && string(w.Proposal) == string(a.Proposal) {
			have[a.ID] = true
			continue
		}
		m.RemoveExternal(a.ID, agentd.Resolution{Outcome: "cancelled"})
	}
	for id, a := range want {
		if !have[id] {
			if err := m.AddExternal(a, svc.answerProposal); err != nil {
				svc.h.Log().Warn("queue a proposal", "id", id, "err", err)
			}
		}
	}
}

// answerProposal is the person's answer to a proposal in the queue.
func (svc *Svc) answerProposal(ctx context.Context, a agentd.Approval, req agentd.AnswerRequest) (agentd.Resolution, error) {
	accept := req.Decision == "confirm"
	rest, ok := strings.CutPrefix(a.ID, proposalItem)
	typ, id, _ := strings.Cut(rest, "-")
	var err error
	switch {
	case !ok:
		err = fmt.Errorf("not a proposal: %s", a.ID)
	case typ == ProposalRule:
		_, err = svc.DecideProposal(id, accept)
	case typ == ProposalPlan:
		_, err = svc.DecidePlanProposal(id, accept)
	case typ == ProposalWork:
		_, err = svc.decideWork(ctx, id, accept, req.By)
	default:
		err = fmt.Errorf("not a proposal: %s", a.ID)
	}
	return agentd.Resolution{}, err
}

// QuickProposal is a plan the person typed on the Overview (an event by a
// time, or an automatic rule), which the App recognized and showed as a
// card: POST /v1/proposals puts it in the queue as the person's own
// (ProposedByPersonQuick). Confirm: their click on the card was their
// yes: it is applied at once, as any confirmed proposal is; if that
// fails it stays in the queue, saying why.
type QuickProposal struct {
	Plan    *PlanProposal `json:"plan"`
	Confirm bool          `json:"confirm,omitempty"`
}

// addQuickProposal queues the person's own plan and, with Confirm, applies
// it. It returns the queue item's id.
func (svc *Svc) addQuickProposal(q QuickProposal) (string, error) {
	if q.Plan == nil {
		return "", team.BadRequest(fmt.Errorf("a proposal needs a plan"))
	}
	x := *q.Plan
	if x.Op != PlanCreate || x.Kind != PlanEvent && x.Kind != PlanRule || len(x.Payload) == 0 || strings.TrimSpace(x.Title) == "" {
		return "", team.BadRequest(fmt.Errorf("a quick proposal creates an event or a rule, with a title and its payload"))
	}
	x.ID, x.Created, x.Stale, x.Error, x.Base, x.Target = store.NewID("pq_"), time.Now().UTC(), false, "", "", ""
	x.ProposedBy = ProposedByPersonQuick
	if err := svc.addPlanProposal(x); err != nil {
		return "", err
	}
	item := QueuedProposal{ID: x.ID, Type: ProposalPlan}.ItemID()
	if !q.Confirm {
		return item, nil
	}
	_, err := svc.DecidePlanProposal(x.ID, true)
	return item, err
}
