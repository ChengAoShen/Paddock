package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"paddock/internal/planner"
	"paddock/internal/store"
)

// An agent that is there as a plan's target: a rule's Where.Place (its
// session id) or an event's SessionID. Firing sends the work to it,
// bringing an archived one back onto the board and resuming a stopped
// one (Prompt); a gone one fails with store.ErrTargetGone (「目标 Agent
// 已不存在」). It never falls back to starting a new agent.

// targeter is a runtime that can make a target ready (HubRuntime).
type targeter interface {
	Target(ctx context.Context, session string) (current, team string, err error)
}

// target is who gets a plan's work now: the place's current session
// (hand-offs followed), made ready.
func (e *Engine) target(ctx context.Context, session string) (string, string, error) {
	if t, ok := e.rt.(targeter); ok {
		return t.Target(ctx, session)
	}
	cur, team := e.rt.Place(session)
	if cur == "" {
		return "", "", fmt.Errorf("%w (%s)", store.ErrTargetGone, session)
	}
	return cur, team, nil
}

// Target follows hand-offs like Place, then makes the session ready for
// work: a deleted or unknown one is gone, an archived one comes back.
func (r *HubRuntime) Target(ctx context.Context, session string) (string, string, error) {
	cur, team := r.Place(session)
	if cur == "" {
		return "", "", fmt.Errorf("%w (%s)", store.ErrTargetGone, session)
	}
	if r.H == nil || r.H.Store() == nil {
		return cur, team, nil
	}
	if x, err := r.H.Store().Conversation(cur); err == nil {
		if !x.DeletedAt.IsZero() {
			return "", "", fmt.Errorf("%w (%s)", store.ErrTargetGone, session)
		}
		if x.Archived {
			if _, err := r.H.Archive(cur, false, false); err != nil {
				return "", "", fmt.Errorf("bring back %s: %w", cur, err)
			}
		}
	}
	if _, err := r.M.Session(cur); err != nil {
		return "", "", fmt.Errorf("%w (%s)", store.ErrTargetGone, session)
	}
	return cur, team, nil
}

// eventGoal is what an event's agent is told: the event, what to
// deliver, by when.
func eventGoal(ev store.Deadline) string {
	var b strings.Builder
	b.WriteString(firstNonEmpty(strings.TrimSpace(ev.Description), ev.Title))
	if s := strings.TrimSpace(ev.DeliverableSpec); s != "" {
		b.WriteString("\n\nDeliver: " + s)
	}
	if len(ev.Materials) > 0 {
		b.WriteString("\n\nMaterials: " + strings.Join(ev.Materials, ", "))
	}
	if !ev.DeadlineAt.IsZero() {
		b.WriteString("\n\nDeadline: " + ev.DeadlineAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	return b.String()
}

// DispatchEvent starts a due event's work (planner.Runner's Dispatch):
// to the agent in SessionID, else a new agent in the event's project.
func (e *Engine) DispatchEvent(ctx context.Context, ev store.Deadline) (planner.Dispatched, error) {
	evb, _ := json.Marshal(map[string]any{"kind": "event", "event_id": ev.ID, "title": ev.Title,
		"deadline_at": ev.DeadlineAt, "summary": "scheduled event " + ev.Title})
	req := StartRequest{Goal: eventGoal(ev), Title: ev.Title, Event: evb, Vars: map[string]string{"event_id": ev.ID}}
	if sid := strings.TrimSpace(ev.SessionID); sid != "" {
		cur, _, err := e.target(ctx, sid)
		if err != nil {
			return planner.Dispatched{}, err
		}
		req.Definition = &Definition{Kind: KindPlace, Place: cur}
	} else {
		if ev.ProjectID == "" {
			return planner.Dispatched{}, errors.New("the event has no project and no agent to go to")
		}
		req.Workflow, req.Project = KindSingle, ev.ProjectID
		if ev.AutoApprove {
			req.Definition = &Definition{AutoApprove: true}
		}
	}
	run, err := e.Start(req)
	if err != nil {
		return planner.Dispatched{}, err
	}
	return planner.Dispatched{RunID: run.ID, TeamID: run.Team}, nil
}

// UnmarshalJSON reads a WHERE; session_id is another name for place (the
// agent that is there a plan goes to).
func (w *Where) UnmarshalJSON(b []byte) error {
	type plain Where
	var x struct {
		plain
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	*w = Where(x.plain)
	if w.Place == "" {
		w.Place = x.SessionID
	}
	return nil
}

// autoRules are the engine's rules for the Secretary (secretary.AutoRules).
type autoRules struct{ e *Engine }

func (p autoRules) Rules() ([]json.RawMessage, error) {
	list, err := p.e.Rules()
	out := make([]json.RawMessage, 0, len(list))
	for _, r := range list {
		b, _ := json.Marshal(r)
		out = append(out, b)
	}
	return out, err
}

func (p autoRules) Rule(id string) (json.RawMessage, error) {
	r, err := p.e.RuleByID(id)
	if err != nil {
		return nil, err
	}
	return json.Marshal(r)
}

func (p autoRules) CheckRule(raw json.RawMessage) error {
	var r AutoRule
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	return r.validate()
}

func (p autoRules) SaveRule(raw json.RawMessage) (json.RawMessage, error) {
	var r AutoRule
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	r, err := p.e.SaveRule(r)
	if err != nil {
		return nil, err
	}
	return json.Marshal(r)
}

func (p autoRules) DeleteRule(id string) error { return p.e.DeleteRule(id) }

// EventRunState is planner.RunState on this engine's runs.
func (e *Engine) EventRunState(id string) (string, string) {
	r, err := e.Run(id)
	if err != nil {
		return "", ""
	}
	switch r.Status {
	case RunDone:
		return "done", ""
	case RunFailed, RunStopped:
		return "failed", firstNonEmpty(r.Reason, r.Status)
	}
	return "running", ""
}
