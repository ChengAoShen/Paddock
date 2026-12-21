package secretary

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"paddock/internal/team"
	"strings"
	"time"

	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// The Secretary's plan tools: list_plans reads the plans (events and
// rules); propose_plan (op create, change or delete; kind event, one
// deadline, or rule, repeating) only stores a proposal. The person sees
// each as a card in the Secretary chat (title, time and zone, project,
// target agent, what changes) with 确认 / 取消; only 确认 writes, and only
// if the plan is as it was when proposed (else the card says so and the
// Secretary proposes again). propose_rule stays the approval rules' tool.

// AutoRules is the workflow engine's automation rules, as JSON (internal/workflow
// imports this package, so it sets them: Svc.SetAutoRules).
type AutoRules interface {
	Rules() ([]json.RawMessage, error)
	Rule(id string) (json.RawMessage, error)
	// SaveRule validates and saves a rule (a new one when it has no id).
	SaveRule(rule json.RawMessage) (json.RawMessage, error)
	// CheckRule validates a rule and fills its defaults without saving.
	CheckRule(rule json.RawMessage) error
	DeleteRule(id string) error
}

// SetAutoRules gives the Secretary the engine's rules.
func (svc *Svc) SetAutoRules(p AutoRules) { svc.autoRules.Store(&p) }

func (svc *Svc) autoRuleStore() AutoRules {
	if p := svc.autoRules.Load(); p != nil {
		return *p
	}
	return nil
}

// Plan proposal ops and kinds.
const (
	PlanCreate = "create"
	PlanChange = "change"
	PlanDelete = "delete"
	PlanEvent  = "event"
	PlanRule   = "rule"
)

// ErrPlanStale: the plan changed after the Secretary proposed the change.
var ErrPlanStale = errors.New("这个计划在提议后被改过，请让秘书重新提议")

// PlanProposal is a create, change or delete of a plan the Secretary
// proposes; nothing is written until the person confirms it.
type PlanProposal struct {
	ID     string `json:"id"`
	Op     string `json:"op"`   // create | change | delete
	Kind   string `json:"kind"` // event | rule
	Target string `json:"target,omitempty"`
	// Base is the plan's fingerprint when proposed: a confirm of a plan
	// changed since is refused.
	Base    string          `json:"base,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	// What the card shows: the title, the time (At, an event's deadline;
	// Cron, a rule's repeat) in TZ, the project, the target agent ("" a
	// new agent), and the changes as "field: old → new".
	Title   string    `json:"title"`
	At      time.Time `json:"at,omitzero"`
	Cron    string    `json:"cron,omitempty"`
	TZ      string    `json:"tz,omitempty"`
	Project string    `json:"project,omitempty"`
	Agent   string    `json:"agent,omitempty"`
	AgentID string    `json:"agent_id,omitempty"`
	Changes []string  `json:"changes,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Created time.Time `json:"created"`
	// Stale: a confirm found the plan changed (Error says so).
	Stale bool   `json:"stale,omitempty"`
	Error string `json:"error,omitempty"`
	// ProposedBy is who proposed it: the Secretary (ProposedBySecretary,
	// also when empty) or the person's quick card (ProposedByPersonQuick).
	ProposedBy string `json:"proposed_by,omitempty"`
}

// planArgs are the plan tools' arguments.
type planArgs struct {
	Op          string  `json:"op"`   // create | change | delete
	Kind        string  `json:"kind"` // event | rule
	ID          string  `json:"id"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Deadline    *string `json:"deadline"`
	Cron        *string `json:"cron"`
	TZ          *string `json:"tz"`
	Project     *string `json:"project"`
	Agent       *string `json:"agent"` // a session id or a name; "new" for a new agent
	StartPolicy *string `json:"start_policy"`
	Text        *string `json:"text"`
	Do          *string `json:"do"`
	Enabled     *bool   `json:"enabled"`
	Reason      string  `json:"reason"`
}

// secPlanCall runs a plan tool.
func (svc *Svc) secPlanCall(me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a planArgs
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return mcpbus.Errorf("bad arguments: %v", err), nil
		}
	}
	var p PlanProposal
	var err error
	if tool == "list_plans" {
		return team.JSONResult(svc.listPlans()), nil
	}
	op, kind, id := strings.TrimSpace(a.Op), strings.TrimSpace(a.Kind), strings.TrimSpace(a.ID)
	if kind != PlanEvent && kind != PlanRule {
		return mcpbus.Errorf("kind is event (one deadline) or rule (repeating)"), nil
	}
	if op != PlanCreate && id == "" {
		return mcpbus.Errorf("say which plan (id from list_plans)"), nil
	}
	switch {
	case op == PlanCreate && id != "":
		return mcpbus.Errorf("create takes no id: to change a plan use op change"), nil
	case op == PlanDelete:
		p, err = svc.proposeDelete(kind, id)
	case op != PlanCreate && op != PlanChange:
		return mcpbus.Errorf("op is create, change or delete"), nil
	case kind == PlanEvent:
		p, err = svc.proposeEvent(me.ID, id, a)
	default:
		p, err = svc.proposeRule(me.ID, id, a)
	}
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	p.Reason = team.Clip(a.Reason, 300)
	if err := svc.addPlanProposal(p); err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	return mcpbus.Text("proposed (" + p.ID + "): it shows as a card in your chat; nothing changes until the person presses 确认"), nil
}

// ---- list_plans ----

// PlanItem is one plan in list_plans.
type PlanItem struct {
	Kind      string `json:"kind"` // event | rule
	ID        string `json:"id"`
	Title     string `json:"title"`
	When      string `json:"when"` // an event's deadline / a rule's cron or trigger
	TZ        string `json:"tz,omitempty"`
	Next      string `json:"next_run,omitempty"`
	Project   string `json:"project,omitempty"`
	Agent     string `json:"agent"` // the target agent's name (id), or "a new agent"
	Status    string `json:"status,omitempty"`
	Error     string `json:"error,omitempty"`
	Text      string `json:"text,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
	Repeating bool   `json:"repeating,omitempty"`
}

// PlanList is list_plans's answer.
type PlanList struct {
	MyTimeZone string     `json:"my_time_zone"`
	Plans      []PlanItem `json:"plans"`
	Pending    int        `json:"proposals_waiting,omitempty"`
}

// ruleView is what the Secretary reads and changes of a rule.
type ruleView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	When struct {
		Kind     string    `json:"kind"`
		Cron     string    `json:"cron"`
		TZ       string    `json:"tz"`
		Deadline time.Time `json:"deadline_at,omitzero"`
	} `json:"when"`
	Where struct {
		Place   string `json:"place"`
		Project string `json:"project"`
		Dir     string `json:"dir"`
	} `json:"where"`
	What struct {
		Do   string `json:"do"`
		Text string `json:"text"`
	} `json:"what"`
	Disabled  bool       `json:"disabled"`
	NextRun   *time.Time `json:"next_run"`
	LastError string     `json:"last_error"`
}

func (svc *Svc) myZone() string {
	if tz := svc.h.TimeZone(); tz != "" {
		return tz
	}
	return "UTC"
}

func (svc *Svc) projectName(id string) string {
	if id == "" {
		return ""
	}
	if p, err := svc.h.Store().Project(id); err == nil && p.Name != "" {
		return p.Name
	}
	return id
}

// agentName is the target agent's name for the card ("" a new agent).
func (svc *Svc) agentName(session string) string {
	if session == "" {
		return ""
	}
	if x, err := svc.h.Store().Session(session); err == nil {
		return team.FirstNonEmpty(x.Name, x.Title, session)
	}
	return session
}

func (svc *Svc) listPlans() PlanList {
	out := PlanList{MyTimeZone: svc.myZone(), Plans: []PlanItem{}, Pending: len(svc.planProposals())}
	loc, _ := time.LoadLocation(out.MyTimeZone)
	if loc == nil {
		loc = time.UTC
	}
	agent := func(s string) string {
		if s == "" {
			return "a new agent"
		}
		return svc.agentName(s) + " (" + s + ")"
	}
	if evs, err := svc.h.Store().Deadlines(store.DeadlineFilter{}); err == nil {
		for _, ev := range evs {
			if ev.Status == store.DeadlineCanceled {
				continue
			}
			it := PlanItem{Kind: PlanEvent, ID: ev.ID, Title: ev.Title, TZ: out.MyTimeZone, Project: svc.projectName(ev.ProjectID),
				Agent: agent(ev.SessionID), Status: ev.Status, Error: ev.Error, Text: team.Clip(ev.Description, 200)}
			if !ev.DeadlineAt.IsZero() {
				it.When = ev.DeadlineAt.In(loc).Format("2006-01-02 15:04")
			}
			out.Plans = append(out.Plans, it)
		}
	}
	if pr := svc.autoRuleStore(); pr != nil {
		raws, _ := pr.Rules()
		for _, raw := range raws {
			var r ruleView
			if json.Unmarshal(raw, &r) != nil {
				continue
			}
			it := PlanItem{Kind: PlanRule, ID: r.ID, Title: r.Name, When: r.When.Kind, TZ: r.When.TZ, Project: svc.projectName(r.Where.Project),
				Agent: agent(r.Where.Place), Error: r.LastError, Text: team.Clip(r.What.Text, 200), Disabled: r.Disabled}
			if r.When.Kind == "schedule" {
				it.When, it.Repeating = r.When.Cron, true
			}
			if r.NextRun != nil {
				it.Next = r.NextRun.In(loc).Format("2006-01-02 15:04")
			}
			if it.Project == "" {
				it.Project = r.Where.Dir
			}
			out.Plans = append(out.Plans, it)
		}
	}
	return out
}

// ---- proposing ----

// resolveAgent is a target agent from the tool's agent ("" and "new": a
// new agent).
func (svc *Svc) resolveAgent(self, who string) (id, name string, err error) {
	who = strings.TrimSpace(who)
	if who == "" || strings.EqualFold(who, "new") {
		return "", "", nil
	}
	x, err := svc.secTarget(self, who)
	if err != nil {
		return "", "", err
	}
	return x.ID, team.FirstNonEmpty(x.Name, x.Title, x.ID), nil
}

// resolveProject is a project from its id or name.
func (svc *Svc) resolveProject(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	list, _ := svc.h.Store().Projects()
	for _, p := range list {
		if p.ID == v {
			return p.ID, nil
		}
	}
	var hit []string
	for _, p := range list {
		if strings.EqualFold(p.Name, v) || p.Repo == v {
			hit = append(hit, p.ID)
		}
	}
	if len(hit) == 1 {
		return hit[0], nil
	}
	return "", fmt.Errorf("no single project %q (use a project id from overview)", v)
}

// zoneOf is the tool's zone, else 我的时区.
func (svc *Svc) zoneOf(tz *string) (string, *time.Location, error) {
	z := svc.myZone()
	if tz != nil && strings.TrimSpace(*tz) != "" {
		z = strings.TrimSpace(*tz)
	}
	if err := team.ValidZone(z); err != nil {
		return "", nil, err
	}
	loc, _ := time.LoadLocation(z)
	return z, loc, nil
}

// parseWhen reads a deadline in loc: "2026-12-20 18:00" or RFC 3339.
func parseWhen(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, f := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(f, s, loc); err == nil {
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("give the deadline as YYYY-MM-DD HH:MM (in %s)", loc)
}

func change(list *[]string, field, old, new string) {
	if old != new {
		*list = append(*list, field+": "+cmpOr(old, "—")+" → "+cmpOr(new, "—"))
	}
}

func cmpOr(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// eventPrint is an event's fingerprint: what a person can edit.
func eventPrint(ev store.Deadline) string {
	b, _ := json.Marshal([]any{ev.Title, ev.Description, ev.DeliverableSpec, ev.ProjectID, ev.SessionID,
		ev.DeadlineAt.UTC().Format(time.RFC3339), ev.StartPolicy, ev.BufferMinutes, ev.AutoApprove})
	return hashOf(b)
}

// rulePrint is a rule's fingerprint: its name, WHEN, WHERE, WHAT and
// whether it is on (not what firing it changes: next run, runs, state).
func rulePrint(raw json.RawMessage) string {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	b, _ := json.Marshal([]json.RawMessage{m["name"], m["when"], m["where"], m["what"], m["disabled"]})
	return hashOf(b)
}

func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

func (svc *Svc) proposeEvent(self, id string, a planArgs) (PlanProposal, error) {
	p := PlanProposal{ID: store.NewID("pp_"), Op: PlanCreate, Kind: PlanEvent, Created: time.Now().UTC()}
	var ev, old store.Deadline
	if id != "" {
		cur, err := svc.h.Store().Deadline(id)
		if err != nil {
			return p, fmt.Errorf("no plan %s (see list_plans)", id)
		}
		ev, old = cur, cur
		p.Op, p.Target, p.Base = PlanChange, id, eventPrint(cur)
	} else {
		ev = store.Deadline{StartPolicy: store.StartBeforeDeadline}
	}
	tz, loc, err := svc.zoneOf(a.TZ)
	if err != nil {
		return p, err
	}
	if a.Title != nil {
		ev.Title = strings.TrimSpace(*a.Title)
	}
	if a.Description != nil {
		ev.Description = strings.TrimSpace(*a.Description)
	}
	if a.Deadline != nil {
		t, err := parseWhen(*a.Deadline, loc)
		if err != nil {
			return p, err
		}
		ev.DeadlineAt = t.UTC()
	}
	if a.StartPolicy != nil {
		switch *a.StartPolicy {
		case store.StartNow, store.StartWhenQuota, store.StartBeforeDeadline:
			ev.StartPolicy = *a.StartPolicy
		default:
			return p, errors.New("start_policy is now, when_quota or before_deadline")
		}
	}
	if a.Project != nil {
		if ev.ProjectID, err = svc.resolveProject(*a.Project); err != nil {
			return p, err
		}
	}
	if a.Agent != nil {
		if ev.SessionID, p.Agent, err = svc.resolveAgent(self, *a.Agent); err != nil {
			return p, err
		}
	} else {
		p.Agent = svc.agentName(ev.SessionID)
	}
	if ev.Title == "" {
		return p, errors.New("give the plan a title")
	}
	if ev.DeadlineAt.IsZero() {
		return p, errors.New("give the deadline (YYYY-MM-DD HH:MM)")
	}
	if ev.SessionID == "" && ev.ProjectID == "" {
		return p, errors.New("say which project a new agent works in, or which agent it goes to")
	}
	if id != "" {
		change(&p.Changes, "标题", old.Title, ev.Title)
		change(&p.Changes, "说明", team.Clip(old.Description, 80), team.Clip(ev.Description, 80))
		if !old.DeadlineAt.Equal(ev.DeadlineAt) {
			change(&p.Changes, "时间", old.DeadlineAt.In(loc).Format("2006-01-02 15:04"), ev.DeadlineAt.In(loc).Format("2006-01-02 15:04"))
		}
		change(&p.Changes, "项目", svc.projectName(old.ProjectID), svc.projectName(ev.ProjectID))
		change(&p.Changes, "交给", cmpOr(svc.agentName(old.SessionID), "新 Agent"), cmpOr(svc.agentName(ev.SessionID), "新 Agent"))
		change(&p.Changes, "开始", old.StartPolicy, ev.StartPolicy)
		if len(p.Changes) == 0 {
			return p, errors.New("that changes nothing")
		}
	}
	p.Title, p.At, p.TZ, p.Project, p.AgentID = ev.Title, ev.DeadlineAt, tz, svc.projectName(ev.ProjectID), ev.SessionID
	p.Payload, _ = json.Marshal(ev)
	return p, nil
}

func (svc *Svc) proposeRule(self, id string, a planArgs) (PlanProposal, error) {
	p := PlanProposal{ID: store.NewID("pp_"), Op: PlanCreate, Kind: PlanRule, Created: time.Now().UTC()}
	pr := svc.autoRuleStore()
	if pr == nil {
		return p, errors.New("rules are not available on this Hub")
	}
	m := map[string]any{}
	var old ruleView
	if id != "" {
		raw, err := pr.Rule(id)
		if err != nil {
			return p, fmt.Errorf("no rule %s (see list_plans)", id)
		}
		_ = json.Unmarshal(raw, &m)
		_ = json.Unmarshal(raw, &old)
		p.Op, p.Target, p.Base = PlanChange, id, rulePrint(raw)
	} else {
		m["when"] = map[string]any{"kind": "schedule"}
		m["what"] = map[string]any{"do": "task"}
		m["where"] = map[string]any{}
	}
	sub := func(k string) map[string]any {
		x, _ := m[k].(map[string]any)
		if x == nil {
			x = map[string]any{}
			m[k] = x
		}
		return x
	}
	when, where, what := sub("when"), sub("where"), sub("what")
	if a.Title != nil {
		m["name"] = strings.TrimSpace(*a.Title)
	}
	if a.Text != nil {
		what["text"] = strings.TrimSpace(*a.Text)
	}
	if a.Do != nil {
		if *a.Do != "task" && *a.Do != "goal" {
			return p, errors.New("do is task or goal")
		}
		what["do"] = *a.Do
	}
	if a.Cron != nil {
		if when["kind"] != "schedule" {
			return p, errors.New("only a schedule rule has a cron")
		}
		when["cron"] = strings.TrimSpace(*a.Cron)
	}
	// A schedule's zone: the one given, else what it has, else 我的时区.
	if cur, _ := when["tz"].(string); when["kind"] == "schedule" && (a.TZ != nil || cur == "") {
		tz, _, err := svc.zoneOf(a.TZ)
		if err != nil {
			return p, err
		}
		when["tz"] = tz
	}
	if a.Agent != nil {
		sid, name, err := svc.resolveAgent(self, *a.Agent)
		if err != nil {
			return p, err
		}
		if sid != "" {
			for k := range where {
				delete(where, k)
			}
			where["place"] = sid
		} else {
			delete(where, "place")
		}
		p.Agent = name
	}
	if a.Project != nil {
		pid, err := svc.resolveProject(*a.Project)
		if err != nil {
			return p, err
		}
		if where["place"] != nil && where["place"] != "" {
			return p, errors.New("a rule for an agent that is there works in its folder: give the project only for a new agent")
		}
		where["project"] = pid
		delete(where, "dir")
	}
	if a.Enabled != nil {
		m["disabled"] = !*a.Enabled
	}
	raw, _ := json.Marshal(m)
	if err := pr.CheckRule(raw); err != nil {
		return p, err
	}
	var nr ruleView
	_ = json.Unmarshal(raw, &nr)
	if p.Agent == "" {
		p.Agent = svc.agentName(nr.Where.Place)
	}
	if id != "" {
		change(&p.Changes, "名称", old.Name, nr.Name)
		change(&p.Changes, "做什么", team.Clip(old.What.Text, 80), team.Clip(nr.What.Text, 80))
		change(&p.Changes, "重复", old.When.Cron, nr.When.Cron)
		change(&p.Changes, "时区", old.When.TZ, nr.When.TZ)
		change(&p.Changes, "项目", svc.projectName(old.Where.Project), svc.projectName(nr.Where.Project))
		change(&p.Changes, "交给", cmpOr(svc.agentName(old.Where.Place), "新 Agent"), cmpOr(svc.agentName(nr.Where.Place), "新 Agent"))
		if old.Disabled != nr.Disabled {
			change(&p.Changes, "开关", onOff(!old.Disabled), onOff(!nr.Disabled))
		}
		if len(p.Changes) == 0 {
			return p, errors.New("that changes nothing")
		}
	}
	p.Title = team.FirstNonEmpty(nr.Name, team.Clip(nr.What.Text, 60))
	p.Cron, p.TZ, p.Project, p.AgentID = nr.When.Cron, nr.When.TZ, svc.projectName(nr.Where.Project), nr.Where.Place
	if nr.When.Kind == "deadline" {
		p.At = nr.When.Deadline
	}
	p.Payload = raw
	return p, nil
}

func onOff(on bool) string {
	if on {
		return "开"
	}
	return "关"
}

func (svc *Svc) proposeDelete(kind, id string) (PlanProposal, error) {
	p := PlanProposal{ID: store.NewID("pp_"), Op: PlanDelete, Kind: kind, Target: id, Created: time.Now().UTC()}
	if strings.TrimSpace(id) == "" {
		return p, errors.New("say which plan (an id from list_plans)")
	}
	switch kind {
	case PlanEvent:
		ev, err := svc.h.Store().Deadline(id)
		if err != nil {
			return p, fmt.Errorf("no plan %s (see list_plans)", id)
		}
		p.Base, p.Title, p.At, p.TZ = eventPrint(ev), ev.Title, ev.DeadlineAt, svc.myZone()
		p.Project, p.Agent, p.AgentID = svc.projectName(ev.ProjectID), svc.agentName(ev.SessionID), ev.SessionID
	default:
		pr := svc.autoRuleStore()
		if pr == nil {
			return p, errors.New("rules are not available on this Hub")
		}
		raw, err := pr.Rule(id)
		if err != nil {
			return p, fmt.Errorf("no rule %s (see list_plans)", id)
		}
		var r ruleView
		_ = json.Unmarshal(raw, &r)
		p.Base, p.Title, p.Cron, p.TZ = rulePrint(raw), team.FirstNonEmpty(r.Name, team.Clip(r.What.Text, 60)), r.When.Cron, r.When.TZ
		p.Project, p.Agent, p.AgentID = svc.projectName(r.Where.Project), svc.agentName(r.Where.Place), r.Where.Place
	}
	p.Changes = []string{"删除"}
	return p, nil
}

// ---- the proposals ----

func (svc *Svc) addPlanProposal(p PlanProposal) error {
	svc.open.Lock()
	defer svc.open.Unlock()
	list := svc.planProposals()
	if len(list) >= proposalCap {
		list = list[1:] // past the cap the oldest goes: a full list never stops it
	}
	return svc.putPlanProposals(append(list, p))
}

// targetAlive checks a plan's target agent is still there.
func (svc *Svc) targetAlive(session string) error {
	if session == "" {
		return nil
	}
	x, err := svc.h.Store().Conversation(session)
	if err != nil || !x.DeletedAt.IsZero() {
		return store.ErrTargetGone
	}
	return nil
}

// DecidePlanProposal confirms (writes) or cancels (drops) a plan
// proposal. A confirm of a plan changed since, or whose target agent is
// gone, writes nothing: the card stays with why.
func (svc *Svc) DecidePlanProposal(id string, accept bool) (SecretaryState, error) {
	svc.open.Lock()
	list := svc.planProposals()
	i := -1
	for j, p := range list {
		if p.ID == id {
			i = j
		}
	}
	if i < 0 {
		svc.open.Unlock()
		return svc.Secretary(), team.NotFound(fmt.Errorf("no plan proposal %s", id))
	}
	p := list[i]
	var err error
	if accept {
		err = svc.applyPlan(p)
	}
	if err != nil {
		list[i].Error, list[i].Stale = err.Error(), errors.Is(err, ErrPlanStale)
	} else {
		list = append(list[:i], list[i+1:]...)
	}
	perr := svc.putPlanProposals(list)
	svc.open.Unlock()
	if err == nil && p.ProposedBy != ProposedByPersonQuick { // the person's own: no news for the Secretary
		outcome := "cancelled by the person"
		if accept {
			outcome = "confirmed: written to the Plan page"
		}
		svc.noteHandled(LastHandled{What: "plan " + p.Op + ": " + p.Title, Outcome: outcome, Session: p.AgentID})
	}
	if err == nil {
		err = perr
	} else {
		err = team.Conflict(err)
	}
	return svc.Secretary(), err
}

// applyPlan writes a confirmed proposal after checking it again.
func (svc *Svc) applyPlan(p PlanProposal) error {
	switch p.Kind {
	case PlanEvent:
		var ev store.Deadline
		if p.Op != PlanDelete {
			if err := json.Unmarshal(p.Payload, &ev); err != nil {
				return err
			}
			if err := svc.targetAlive(ev.SessionID); err != nil {
				return err
			}
		}
		if p.Op != PlanCreate {
			cur, err := svc.h.Store().Deadline(p.Target)
			if err != nil {
				return ErrPlanStale
			}
			if eventPrint(cur) != p.Base {
				return ErrPlanStale
			}
		}
		switch p.Op {
		case PlanCreate:
			ev.ID, ev.Status = "", ""
			_, err := svc.h.Store().CreateDeadline(ev)
			return err
		case PlanChange:
			_, err := svc.h.Store().UpdateDeadline(p.Target, func(e *store.Deadline) {
				e.Title, e.Description, e.DeadlineAt, e.StartPolicy, e.ProjectID, e.SessionID = ev.Title, ev.Description, ev.DeadlineAt, ev.StartPolicy, ev.ProjectID, ev.SessionID
				if e.Status == store.DeadlineFailed {
					e.Status, e.Error = store.DeadlinePending, ""
				}
			})
			return err
		default:
			return svc.h.Store().DeleteDeadline(p.Target)
		}
	case PlanRule:
		pr := svc.autoRuleStore()
		if pr == nil {
			return errors.New("rules are not available on this Hub")
		}
		if p.Op != PlanCreate {
			raw, err := pr.Rule(p.Target)
			if err != nil || rulePrint(raw) != p.Base {
				return ErrPlanStale
			}
		}
		if p.Op == PlanDelete {
			return pr.DeleteRule(p.Target)
		}
		var r ruleView
		_ = json.Unmarshal(p.Payload, &r)
		if err := svc.targetAlive(r.Where.Place); err != nil {
			return err
		}
		_, err := pr.SaveRule(p.Payload)
		return err
	}
	return fmt.Errorf("unknown plan kind %q", p.Kind)
}
