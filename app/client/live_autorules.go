package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// Rules on agentd's workflow engine: /v1/workflows/rules.

var _ AutoRules = (*Live)(nil)

type (
	// wfWhere is a rule's WHERE as the engine has it.
	wfWhere struct {
		Place      string          `json:"place,omitempty"`
		Workflow   string          `json:"workflow,omitempty"`
		Definition json.RawMessage `json:"definition,omitempty"`
		Project    string          `json:"project,omitempty"`
		Dir        string          `json:"dir,omitempty"`
	}
	wfRule struct {
		ID        string     `json:"id"`
		Name      string     `json:"name"`
		When      AutoWhen   `json:"when"`
		Where     wfWhere    `json:"where"`
		What      AutoWhat   `json:"what"`
		Disabled  bool       `json:"disabled,omitempty"`
		Ended     string     `json:"ended,omitempty"`
		NextRun   *time.Time `json:"next_run,omitempty"`
		LastRun   *time.Time `json:"last_run,omitempty"`
		LastRunID string     `json:"last_run_id,omitempty"`
		LastError string     `json:"last_error,omitempty"`
		Runs      int        `json:"runs"`
		Created   time.Time  `json:"created"`
	}
)

const rulesPath = "/v1/workflows/rules"

// shapeOf is the team shape a definition starts.
func shapeOf(where wfWhere, d *wfDefinition) string {
	if d != nil && d.Kind != "" {
		return d.Kind
	}
	return nonEmpty(where.Workflow, WorkflowSingle)
}

// membersOf are a definition's members as the app has them.
func membersOf(d *wfDefinition) []Member {
	if d == nil || d.Lead.Agent == "" {
		return nil
	}
	m := func(x wfMember, role Role) Member {
		return Member{Role: role, Program: x.Agent, Model: x.Model, Mode: clientMode(x.Mode), Device: x.Device}
	}
	out := []Member{m(d.Lead, RoleLead)}
	for _, w := range d.Workers {
		out = append(out, m(w, RoleWorker))
	}
	return out
}

func permissionOf(d *wfDefinition) string {
	switch {
	case d == nil:
		return ""
	case d.AutoApprove:
		return "full-auto"
	case d.Mode == "edit":
		return "auto-edit"
	case d.Mode == "ask":
		return "ask"
	}
	return ""
}

func (l *Live) autoRuleOf(x wfRule) AutoRule {
	r := AutoRule{ID: x.ID, Name: x.Name, When: x.When, What: x.What, Disabled: x.Disabled, Ended: x.Ended, LastRunID: x.LastRunID,
		LastError: x.LastError, Runs: x.Runs, Created: x.Created}
	if x.NextRun != nil {
		r.NextRun = *x.NextRun
	}
	if x.LastRun != nil {
		r.LastRun = *x.LastRun
	}
	r.Where = AutoWhere{Place: x.Where.Place, Dir: nonEmpty(x.Where.Dir, x.Where.Project)}
	if x.Where.Place == "" {
		var d *wfDefinition
		if len(x.Where.Definition) > 0 {
			d = &wfDefinition{}
			if json.Unmarshal(x.Where.Definition, d) != nil {
				d = nil
			}
		}
		r.Where.Shape, r.Where.Members, r.Where.Permission, r.Where.def = shapeOf(x.Where, d), membersOf(d), permissionOf(d), x.Where.Definition
	}
	return r
}

// wireOf is the engine's rule for r: a definition from its shape and
// members, or the one read when they did not change.
func (l *Live) wireOf(r AutoRule) (wfRule, error) {
	x := wfRule{ID: r.ID, Name: r.Name, When: r.When, What: r.What, Disabled: r.Disabled}
	x.Where.Place = r.Where.Place
	if r.Where.Place != "" {
		return x, nil
	}
	x.Where.Dir, x.Where.Workflow = r.Where.Dir, nonEmpty(r.Where.Shape, WorkflowSingle)
	if len(r.Where.def) > 0 {
		var old wfDefinition
		if json.Unmarshal(r.Where.def, &old) == nil && shapeOf(x.Where, &old) == x.Where.Workflow &&
			slices.Equal(membersOf(&old), r.Where.Members) && permissionOf(&old) == r.Where.Permission {
			x.Where.Definition = r.Where.def
			return x, nil
		}
	}
	if len(r.Where.Members) > 0 {
		d, err := l.definitionOf(WorkflowSpec{Kind: x.Where.Workflow, Title: r.Name, Members: r.Where.Members, Permission: r.Where.Permission})
		if err != nil {
			return x, err
		}
		x.Where.Definition, _ = json.Marshal(d)
	}
	return x, nil
}

// rulesOldHub is oldHub for the rules' list and a new rule: a Hub from
// before rules (0.0.6) takes "rules" for a workflow's id and answers 404
// {"error":"not found"}, which the page showed as "agentd: not found". A
// Hub with rules never answers the list so.
func rulesOldHub(err error) error {
	if err != nil && err.Error() == "agentd: not found" {
		return ErrOldHub
	}
	return oldHub(err)
}

func (l *Live) AutoRules(ctx context.Context) ([]AutoRule, error) {
	var list []wfRule
	if err := l.agentd.do(ctx, http.MethodGet, rulesPath, nil, &list); err != nil {
		return nil, rulesOldHub(err)
	}
	var runs []wfRun
	_ = l.agentd.do(ctx, http.MethodGet, "/v1/workflows/runs?limit=100", nil, &runs)
	last := map[string]Status{}
	for _, run := range runs {
		last[run.ID] = runOf(run).Status
	}
	out := make([]AutoRule, 0, len(list))
	for _, x := range list {
		r := l.autoRuleOf(x)
		r.LastStatus = last[r.LastRunID]
		if r.LastStatus == "" && r.LastRunID != "" {
			r.LastStatus = StatusDone
		}
		out = append(out, r)
	}
	return out, nil
}

func (l *Live) SaveAutoRule(ctx context.Context, r AutoRule) (*AutoRule, error) {
	x, err := l.wireOf(r)
	if err != nil {
		return nil, err
	}
	method, path := http.MethodPost, rulesPath
	if r.ID != "" {
		method, path = http.MethodPut, rulesPath+"/"+url.PathEscape(r.ID)
	}
	var out wfRule
	if err := l.agentd.do(ctx, method, path, x, &out); err != nil {
		if r.ID == "" {
			return nil, rulesOldHub(err)
		}
		return nil, oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	got := l.autoRuleOf(out)
	return &got, nil
}

func (l *Live) DeleteAutoRule(ctx context.Context, id string) error {
	if err := l.agentd.do(ctx, http.MethodDelete, rulesPath+"/"+url.PathEscape(id), nil, nil); err != nil {
		return oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) RunAutoRule(ctx context.Context, id string) error {
	if err := l.agentd.do(ctx, http.MethodPost, rulesPath+"/"+url.PathEscape(id)+"/run", struct{}{}, nil); err != nil {
		return oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) EnableAutoRule(ctx context.Context, id string, on bool) error {
	act := "/disable"
	if on {
		act = "/enable"
	}
	if err := l.agentd.do(ctx, http.MethodPost, rulesPath+"/"+url.PathEscape(id)+act, struct{}{}, nil); err != nil {
		return oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

// ruleRunOf is a run as the rules page lists it.
func ruleRunOf(r wfRun, names map[string]string) AutoRuleRun {
	w := runOf(r)
	out := AutoRuleRun{ID: r.ID, Rule: r.Rule, RuleName: nonEmpty(names[r.Rule], r.Name), Kind: r.Kind, TaskID: r.Team, Status: w.Status,
		Summary: w.Summary, Started: r.Started, Ended: w.Ended}
	for i := len(r.Steps) - 1; i >= 0 && out.Session == ""; i-- {
		out.Session = r.Steps[i].Session
	}
	return out
}

func (l *Live) AutoRuleRuns(ctx context.Context, id string) ([]AutoRuleRun, error) {
	names := map[string]string{}
	var rules []wfRule
	if err := l.agentd.do(ctx, http.MethodGet, rulesPath, nil, &rules); err != nil {
		return nil, rulesOldHub(err)
	}
	for _, x := range rules {
		names[x.ID] = x.Name
	}
	path := "/v1/workflows/runs?limit=60"
	if id != "" {
		path = rulesPath + "/" + url.PathEscape(id) + "/runs?limit=30"
	}
	var runs []wfRun
	if err := l.agentd.do(ctx, http.MethodGet, path, nil, &runs); err != nil {
		return nil, oldHub(err)
	}
	var out []AutoRuleRun
	for _, r := range runs {
		if id == "" && r.Rule == "" && r.Kind != WorkflowPipeline {
			continue
		}
		out = append(out, ruleRunOf(r, names))
	}
	return out, nil
}
