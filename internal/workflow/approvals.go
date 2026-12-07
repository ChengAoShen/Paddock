package workflow

import (
	"fmt"
	"sort"
	"time"
)

// Pending is an approval item a limit raised: "the run hit its limit —
// continue?". Through the ApprovalSink (AgentdSink in agentd) it sits in
// agentd's approval queue as type workflow_limit, next to permission and
// question items; GET /v1/workflows/approvals is the same items, filtered.
type Pending struct {
	ID      string    `json:"id"`
	Type    string    `json:"type"` // "workflow_limit"
	Run     string    `json:"run"`
	RunName string    `json:"run_name"`
	Kind    string    `json:"kind"` // the workflow kind
	Team    string    `json:"team,omitempty"`
	Project string    `json:"project,omitempty"`
	Limit   string    `json:"limit"` // iterations, duration, cost
	Used    float64   `json:"used"`
	Max     float64   `json:"max"`
	Message string    `json:"message"`
	Options []Option  `json:"options"`
	Created time.Time `json:"created"`
}

// Option is an answer offered on a pending item.
type Option struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AnswerRequest answers a pending item.
type AnswerRequest struct {
	// Decision: continue (raise the limit that was hit and go on) or stop.
	Decision string `json:"decision"`
	// How far to raise it; default: by the original limit again (another
	// N iterations, the same duration or budget).
	AddIterations int      `json:"add_iterations,omitempty"`
	AddDuration   Duration `json:"add_duration,omitempty"`
	AddCost       float64  `json:"add_cost,omitempty"`
}

// raiseLimit parks a run on a limit and asks.
func (e *Engine) raiseLimit(r *Run, le *LimitError) {
	p := Pending{ID: newID("wfa_"), Type: "workflow_limit", Run: r.ID, RunName: r.Name, Kind: r.Kind, Team: r.Team, Project: r.Project,
		Limit: le.Limit, Used: le.Used, Max: le.Max, Created: e.clock.Now().UTC(),
		Options: []Option{{ID: "continue", Name: "Continue"}, {ID: "stop", Name: "Stop"}}}
	switch le.Limit {
	case "iterations":
		what := "iterations"
		switch r.Kind {
		case KindReview:
			what = "review rounds"
		case KindWatch:
			what = "events handled"
		case KindPipeline:
			what = "stages"
		}
		p.Message = fmt.Sprintf("%s reached its limit of %d %s. Continue for another %d?", r.Name, int(le.Max), what, max(1, r.Def.Limits.MaxIterations))
	case "duration":
		p.Message = fmt.Sprintf("%s ran for its limit of %s. Continue?", r.Name, r.Limits.MaxDuration.D())
	case "cost":
		p.Message = fmt.Sprintf("%s spent $%.2f of its $%.2f budget. Continue?", r.Name, le.Used, le.Max)
	default:
		p.Message = r.Name + ": " + le.Error()
	}
	e.mu.Lock()
	e.pending[p.ID] = p
	e.mu.Unlock()
	_ = e.db.putApproval(p)
	r.Approval = p.ID
	e.hold(r, RunWaiting, le.Error())
	e.ev.publish(EvApproval, p)
	if e.opts.Sink != nil {
		e.opts.Sink.Add(p)
	}
}

// Approvals lists the pending limit items, oldest first.
func (e *Engine) Approvals() []Pending {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Pending, 0, len(e.pending))
	for _, p := range e.pending {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

func (e *Engine) resolvePending(id, decision string) (Pending, bool) {
	e.mu.Lock()
	p, ok := e.pending[id]
	delete(e.pending, id)
	e.mu.Unlock()
	if !ok {
		return p, false
	}
	_ = e.db.deleteRow("approvals", id)
	e.ev.publish(EvResolved, map[string]string{"id": id, "run": p.Run, "decision": decision})
	if e.opts.Sink != nil {
		e.opts.Sink.Remove(id, decision)
	}
	return p, true
}

// Answer answers a limit item: continue raises the limit and resumes the
// run; stop ends it.
func (e *Engine) Answer(id string, req AnswerRequest) (*Run, error) {
	switch req.Decision {
	case "continue", "allow", "allow_once", "yes":
		req.Decision = "continue"
	case "stop", "reject", "reject_once", "deny", "no":
		req.Decision = "stop"
	default:
		return nil, fmt.Errorf("decision must be continue or stop")
	}
	p, ok := e.resolvePending(id, req.Decision)
	if !ok {
		return nil, fmt.Errorf("no pending item %s", id)
	}
	r, err := e.db.run(p.Run)
	if err != nil {
		return nil, err
	}
	r.Approval = ""
	if req.Decision == "stop" {
		_ = e.db.putRun(r)
		return e.Stop(r.ID)
	}
	orig := r.Def.Limits
	switch p.Limit {
	case "iterations":
		add := req.AddIterations
		if add <= 0 {
			add = max(1, orig.MaxIterations)
		}
		r.Limits.MaxIterations = max(r.Limits.MaxIterations, r.Iteration) + add
	case "duration":
		add := req.AddDuration.D()
		if add <= 0 {
			add = orig.MaxDuration.D()
		}
		r.Limits.MaxDuration = Duration(max(r.Limits.MaxDuration.D(), r.Elapsed.D()) + add)
	case "cost":
		add := req.AddCost
		if add <= 0 {
			add = orig.MaxCost
		}
		r.Limits.MaxCost = max(r.Limits.MaxCost, r.Cost) + add
	}
	if err := e.db.putRun(r); err != nil {
		return nil, err
	}
	return e.Resume(r.ID)
}
