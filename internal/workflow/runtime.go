package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/hubtext"
	"paddock/internal/store"
	"paddock/internal/team"
)

// Runtime is what the engine needs to grow agent trees. HubRuntime is the
// real one (agentd + the team layer); tests may substitute their own.
type Runtime interface {
	// NewTree starts a tree (a team from a template) whose lead gets
	// spec.Goal as its first prompt.
	NewTree(ctx context.Context, spec TreeSpec) (Seat, error)
	// Continue grows a child node of from: a fork from from's latest
	// checkpoint (its files and conversation), possibly another agent or
	// model, prompted with spec.Prompt.
	Continue(ctx context.Context, from string, spec SeatSpec) (Seat, error)
	// Attach adds a node in team under parent that works in dir (shares
	// the parent's worktree; a reviewer). It is not prompted.
	Attach(ctx context.Context, team, parent, dir string, spec SeatSpec) (Seat, error)
	// Delegate has from spawn a worker of its own (own worktree from
	// from's checkpoint) with spec.Prompt as the task.
	Delegate(ctx context.Context, from string, spec SeatSpec) (Seat, error)
	// Prompt sends text to a session (restarting it if it stopped).
	Prompt(ctx context.Context, session, text string) error
	// WaitTurn waits for the turn whose prompt contains marker to end.
	WaitTurn(ctx context.Context, session, marker string) (Turn, error)
	// WaitTeam waits until the team's lead reports done or failed.
	WaitTeam(ctx context.Context, team string) (string, error)
	// Report is the session's last report (paddock report tool).
	Report(session string) (status, summary string)
	ClearReport(session string)
	// Cost is the sessions' total cost in USD.
	Cost(sessions []string) float64
	// Dir is where the session works.
	Dir(session string) string
	Cancel(ctx context.Context, session string)
	Stop(ctx context.Context, session string)
	// Asks are the approval items the run's agents wait on a person for:
	// the sessions', and any other session's of team (workers a lead
	// delegated to). Limit items are not among them.
	Asks(team string, sessions []string) []Ask
	// Tag marks the team with the run (team settings "workflow"), for the
	// board; lead, when set, becomes the team's lead (the newest node of a
	// chain, so its reports go to the person).
	Tag(team string, tag Tag, lead string)

	// Place is who has a place now: the session, or the one that took
	// its work over (hand-offs followed), and its team ("" when gone).
	Place(session string) (current, team string)
	// SetGoal sets a session's goal (agentd's session goal).
	SetGoal(ctx context.Context, session, objective string) error
	// WaitGoal waits until the session's goal is no longer running and
	// says how it ended (done, failed, paused, stopped) and why.
	WaitGoal(ctx context.Context, session string) (state, note string, err error)
	// Finishes says each time a place finishes its work (a turn of whoever
	// has the place ends, not cancelled and with no goal still going),
	// from now on, until ctx ends.
	Finishes(ctx context.Context, place string) <-chan Finish
	// Review asks for one review of the session's changes (internal/team
	// review.go; the review card comes back in its conversation).
	Review(ctx context.Context, session string, req team.ReviewRequest) error
}

// Finish is a place's work ending.
type Finish struct {
	Session string // who has the place
	Name    string // the place's name in its team, or its title
	Text    string // the turn's reply
	Status  string // its report's status (done, blocked, failed), if it made one
	Report  string // its report's summary
	// Prompt is the message that started the turn; Reported says the
	// agent reported (done, blocked, failed) through the team bus in it.
	Prompt   string
	Reported bool
}

// work says whether a finished turn was work, which fires done rules:
// a turn a person's message started (anything not a Paddock note), a
// rule's or workflow's brief, the last round of a goal (a goal still
// going is no finish at all), or any turn in which the agent reported
// through the team bus. A turn that only took in another Paddock note
// (a team message, a review's findings, a hand-off's context) is not.
func (f Finish) work() bool {
	if f.Reported || !strings.HasPrefix(f.Prompt, "[Paddock") {
		return true
	}
	return strings.HasPrefix(f.Prompt, "[Paddock goal]") || strings.HasPrefix(f.Prompt, briefMark) || strings.HasPrefix(f.Prompt, "[Paddock workflow ")
}

// TreeSpec starts a tree.
type TreeSpec struct {
	Template    string // single, lead_workers, versions
	Title       string
	Goal        string
	Dir         string
	Lead        team.MemberSpec
	Workers     []team.MemberSpec
	Worktree    *bool
	Direct      bool
	AutoApprove bool
}

// SeatSpec describes a seat (a session) to add to a tree.
type SeatSpec struct {
	team.MemberSpec
	Prompt      string
	Title       string
	Direct      bool
	AutoApprove bool
}

// Seat is a session in a tree.
type Seat struct {
	Session string `json:"session"`
	Team    string `json:"team,omitempty"`
}

// Turn is how a turn ended.
type Turn struct {
	Text       string `json:"text,omitempty"`
	StopReason string `json:"stop_reason,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Tag is what a team's settings say about its workflow run.
type Tag struct {
	Run       string `json:"run"`
	Kind      string `json:"kind"`
	Badges    Badges `json:"badges,omitempty"`
	Workflow  string `json:"workflow,omitempty"`
	Rule      string `json:"rule,omitempty"`
	Schedule  string `json:"schedule,omitempty"`
	Trigger   string `json:"trigger,omitempty"`
	Iteration int    `json:"iteration,omitempty"`
	Status    string `json:"status,omitempty"`
}

// Ask is an item in the approval queue an agent of a run waits on: a
// permission (an edit, a command), a mode request or a question. A run
// started with nobody there stays on it until someone answers.
type Ask struct {
	ID      string    `json:"id"`
	Session string    `json:"session"`
	Type    string    `json:"type"`           // permission | mode | question
	Kind    string    `json:"kind,omitempty"` // edit, execute, fetch…
	Title   string    `json:"title,omitempty"`
	Created time.Time `json:"created"`
}

// ErrSessionEnded: the session stopped before the awaited turn ended.
var ErrSessionEnded = errors.New("the session ended before its turn finished")

// HubRuntime runs workflows on agentd through the team layer.
type HubRuntime struct {
	M *agentd.Manager
	H *team.Hub

	mu    sync.Mutex
	since map[string]int64 // session -> seq of the last turn end consumed
}

// NewHubRuntime makes the runtime.
func NewHubRuntime(m *agentd.Manager, h *team.Hub) *HubRuntime {
	return &HubRuntime{M: m, H: h, since: map[string]int64{}}
}

func (r *HubRuntime) NewTree(ctx context.Context, s TreeSpec) (Seat, error) {
	req := team.CreateTeamRequest{Title: s.Title, Description: s.Goal, Dir: s.Dir, Template: s.Template, Lead: s.Lead,
		Worktree: s.Worktree, Direct: s.Direct, AutoApprove: s.AutoApprove}
	req.Workers = append(req.Workers, s.Workers...)
	ts, err := r.H.CreateTeam(ctx, req)
	if err != nil {
		return Seat{}, err
	}
	return Seat{Session: ts.Lead, Team: ts.ID}, nil
}

func (r *HubRuntime) Continue(ctx context.Context, from string, s SeatSpec) (Seat, error) {
	res, err := r.H.Fork(ctx, from, team.ForkRequest{Agent: s.Agent, Model: s.Model, Mode: s.Mode, Prompt: s.Prompt, Name: s.Name, Role: s.Role})
	if err != nil {
		return Seat{}, err
	}
	if s.Title != "" {
		// The conversation too (agentd's title is the fork's "… (fork)"),
		// first: the Hub copies agentd's title into the store.
		_, _ = r.M.SetTitle(ctx, res.Session, s.Title)
	}
	row, _ := r.H.Store().UpdateSession(res.Session, func(x *store.Session) {
		if s.Title != "" {
			x.Title = s.Title
		}
	})
	return Seat{Session: res.Session, Team: row.Team}, nil
}

func (r *HubRuntime) Attach(ctx context.Context, teamID, parent, dir string, s SeatSpec) (Seat, error) {
	meta, err := r.M.Create(ctx, agentd.CreateRequest{Agent: s.Agent, Dir: dir, Model: s.Model, Mode: s.Mode, Direct: s.Direct,
		AutoApprove: s.AutoApprove, Title: s.Title, Node: s.Device})
	if err != nil {
		return Seat{}, err
	}
	_, err = r.H.Store().UpdateSession(meta.ID, func(x *store.Session) {
		x.Kind, x.Agent, x.Dir = store.KindAgent, meta.Agent, meta.Dir
		x.Team, x.Parent, x.Role, x.Name, x.Origin = teamID, parent, s.Role, s.Name, "workflow"
		if x.Title == "" {
			x.Title = s.Title
		}
		if x.Model == "" {
			x.Model = s.Model
		}
	})
	return Seat{Session: meta.ID, Team: teamID}, err
}

func (r *HubRuntime) Delegate(ctx context.Context, from string, s SeatSpec) (Seat, error) {
	args, _ := json.Marshal(map[string]string{"task": s.Prompt, "agent": s.Agent, "model": s.Model, "mode": s.Mode, "name": s.Name, "role": s.Role, "device": s.Device})
	res, err := r.H.Call(ctx, from, "delegate", args)
	if err != nil {
		return Seat{}, err
	}
	var text strings.Builder
	for _, c := range res.Content {
		text.WriteString(c.Text)
	}
	if res.IsError {
		return Seat{}, errors.New(text.String())
	}
	var out struct {
		Session string `json:"session"`
	}
	if err := json.Unmarshal([]byte(text.String()), &out); err != nil || out.Session == "" {
		return Seat{}, fmt.Errorf("delegate: unexpected result %q", text.String())
	}
	row, _ := r.H.Store().Session(out.Session)
	if s.Title != "" {
		// Not the first line of its task (the workflow's step marker).
		// agentd's first: the Hub copies its title into the store.
		_, _ = r.M.SetTitle(ctx, out.Session, s.Title)
		_, _ = r.H.Store().UpdateSession(out.Session, func(x *store.Session) { x.Title = s.Title })
	}
	return Seat{Session: out.Session, Team: row.Team}, nil
}

func ended(status string) bool {
	switch status {
	case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
		return true
	}
	return false
}

func (r *HubRuntime) Prompt(ctx context.Context, session, text string) error {
	meta, err := r.M.Session(session)
	if err != nil {
		return err
	}
	if ended(meta.Status) {
		if _, err := r.M.Resume(ctx, session); err != nil {
			return fmt.Errorf("resume %s: %w", session, err)
		}
	}
	return r.M.Prompt(ctx, session, agentd.PromptRequest{Text: text})
}

func (r *HubRuntime) WaitTurn(ctx context.Context, session, marker string) (Turn, error) {
	r.mu.Lock()
	since := r.since[session]
	r.mu.Unlock()
	found := false
	var text strings.Builder
	for {
		ch, err := r.M.Events(ctx, session, since)
		if err != nil {
			return Turn{}, err
		}
		for e := range ch {
			since = e.Seq
			switch e.Kind {
			case agentd.EventPrompt:
				var p struct {
					Text string `json:"text"`
				}
				_ = json.Unmarshal(e.Data, &p)
				if strings.Contains(p.Text, marker) {
					found = true
					text.Reset()
				}
			case agentd.EventUpdate:
				if found {
					text.WriteString(chunkText(e.Data))
				}
			case agentd.EventTurnEnd:
				if found {
					var end map[string]string
					_ = json.Unmarshal(e.Data, &end)
					r.mu.Lock()
					if e.Seq > r.since[session] {
						r.since[session] = e.Seq
					}
					r.mu.Unlock()
					return Turn{Text: text.String(), StopReason: end["stop_reason"], Error: end["error"]}, nil
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return Turn{}, err
		}
		// The stream closed: the session stopped, or this reader fell
		// behind (then continue from the last event seen).
		meta, err := r.M.Session(session)
		if err != nil {
			return Turn{}, err
		}
		if ended(meta.Status) {
			return Turn{}, ErrSessionEnded
		}
	}
}

// chunkText is the agent's message text in a session/update event.
func chunkText(data json.RawMessage) string {
	var u struct {
		Update struct {
			SessionUpdate string `json:"sessionUpdate"`
			Content       struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	if json.Unmarshal(data, &u) != nil || u.Update.SessionUpdate != "agent_message_chunk" || u.Update.Content.Type != "text" {
		return ""
	}
	return u.Update.Content.Text
}

func (r *HubRuntime) WaitTeam(ctx context.Context, teamID string) (string, error) {
	if t, err := r.H.Store().Team(teamID); err == nil && (t.Status == "done" || t.Status == "failed") {
		return t.Status, nil
	}
	var since int64
	for {
		ch, err := r.H.TeamEvents(ctx, teamID, since)
		if err != nil {
			return "", err
		}
		for e := range ch {
			since = e.Seq
			if e.Kind != "team" {
				continue
			}
			var d struct {
				Status string `json:"status"`
			}
			_ = json.Unmarshal(e.Data, &d)
			if d.Status == "done" || d.Status == "failed" {
				return d.Status, nil
			}
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
}

func (r *HubRuntime) Report(session string) (string, string) {
	x, err := r.H.Store().Session(session)
	if err != nil {
		return "", ""
	}
	return x.ReportStatus, x.ReportSummary
}

func (r *HubRuntime) ClearReport(session string) {
	_, _ = r.H.Store().UpdateSession(session, func(x *store.Session) { x.ReportStatus, x.ReportSummary = "", "" })
}

func (r *HubRuntime) Cost(sessions []string) float64 {
	var c float64
	for _, s := range sessions {
		c += CostUSD(r.H.Store().GetUsage(s).Cost)
	}
	return c
}

func (r *HubRuntime) Dir(session string) string {
	meta, err := r.M.Session(session)
	if err != nil {
		return ""
	}
	return meta.Dir
}

func (r *HubRuntime) Cancel(ctx context.Context, session string) { _ = r.M.Cancel(ctx, session) }

func (r *HubRuntime) Stop(ctx context.Context, session string) {
	if meta, err := r.M.Session(session); err == nil && !ended(meta.Status) {
		_ = r.M.Stop(ctx, session)
	}
}

func (r *HubRuntime) Asks(teamID string, sessions []string) []Ask {
	var out []Ask
	for _, a := range r.M.Approvals() {
		if a.Type == agentd.ApprovalWorkflowLimit || !(teamID != "" && a.Team == teamID || slices.Contains(sessions, a.Session)) {
			continue
		}
		out = append(out, Ask{ID: a.ID, Session: a.Session, Type: a.Type, Kind: firstNonEmpty(a.Kind, a.ToolCall.Kind),
			Title: firstNonEmpty(a.Title, a.ToolCall.Title), Created: a.Created})
	}
	return out
}

func (r *HubRuntime) Tag(teamID string, tag Tag, lead string) {
	if teamID == "" {
		return
	}
	old := ""
	_, _ = r.H.Store().UpdateTeam(teamID, func(t *store.Team) {
		old = t.Lead
		set := map[string]any{}
		_ = json.Unmarshal(t.Settings, &set)
		if set == nil {
			set = map[string]any{}
		}
		set["workflow"] = tag
		t.Settings, _ = json.Marshal(set)
		if lead != "" {
			t.Lead = lead
		}
	})
	// the sessions' roles follow the team's lead: the new lead is "lead",
	// the one it took over from a worker unless it is history
	if lead != "" && lead != old {
		db := r.H.Store()
		if _, err := db.Session(lead); err == nil { // never make a row of a session the Hub doesn't know
			_, _ = db.UpdateSession(lead, func(x *store.Session) {
				if x.Role != team.RoleHistory {
					x.Role = "lead"
				}
			})
		}
		if _, err := db.Session(old); err == nil && old != "" {
			_, _ = db.UpdateSession(old, func(x *store.Session) {
				if x.Role == "lead" {
					x.Role = "worker"
				}
			})
		}
	}
}

// Place is the conversation in session's seat now (it may have been
// handed off since: team.Hub.Current) and its team.
func (r *HubRuntime) Place(session string) (string, string) {
	cur := r.H.Current(session)
	if cur == "" {
		if _, err := r.M.Session(session); err == nil {
			return session, "" // agentd's only
		}
		return "", ""
	}
	x, err := r.H.Store().Session(cur)
	if err != nil {
		return cur, ""
	}
	return cur, x.Team
}

func (r *HubRuntime) SetGoal(ctx context.Context, session, objective string) error {
	return r.M.Goal(ctx, session, agentd.GoalRequest{Action: "set", Objective: objective})
}

func (r *HubRuntime) Review(ctx context.Context, session string, req team.ReviewRequest) error {
	_, err := r.H.Review(ctx, session, req)
	return err
}

func (r *HubRuntime) WaitGoal(ctx context.Context, session string) (string, string, error) {
	ended := func(g *agentd.SessionGoal) bool {
		return g != nil && g.State != agentd.GoalRunning
	}
	var since int64
	for {
		meta, err := r.M.Session(session)
		if err != nil {
			return "", "", err
		}
		if ended(meta.Goal) {
			return meta.Goal.State, firstNonEmpty(meta.Goal.Note, meta.Goal.Reason), nil
		}
		ch, err := r.M.Events(ctx, session, since)
		if err != nil {
			return "", "", err
		}
		for e := range ch {
			since = e.Seq
			if e.Kind != agentd.EventGoal {
				continue
			}
			var g *agentd.SessionGoal
			_ = json.Unmarshal(e.Data, &g)
			if ended(g) {
				// The goal's last state, unless a newer one is set.
				if m, err := r.M.Session(session); err == nil && m.Goal != nil && m.Goal.State == agentd.GoalRunning {
					continue
				}
				return g.State, firstNonEmpty(g.Note, g.Reason), nil
			}
		}
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		// The stream closed (the session stopped, or this reader fell
		// behind): look again in a moment.
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (r *HubRuntime) Finishes(ctx context.Context, place string) <-chan Finish {
	out := make(chan Finish)
	go func() {
		defer close(out)
		from := time.Now()
		var cur string
		var since int64
		for ctx.Err() == nil {
			s, _ := r.Place(place)
			if s != cur {
				cur, since = s, 0
			}
			if cur != "" {
				if ch, err := r.M.Events(ctx, cur, since); err == nil {
					var text strings.Builder
					var prompt string
					reported := false
					for e := range ch {
						since = e.Seq
						if e.Time.Before(from) {
							continue // what happened before the rule was watching
						}
						switch e.Kind {
						case agentd.EventPrompt:
							var p agentd.PromptRecord
							_ = json.Unmarshal(e.Data, &p)
							text.Reset()
							prompt, reported = p.Text, false
						case agentd.EventUpdate:
							text.WriteString(chunkText(e.Data))
						case agentd.EventBus:
							var b struct {
								Direction string `json:"direction"`
								Message   struct {
									Kind string `json:"kind"`
									Text string `json:"text"`
								} `json:"message"`
							}
							_ = json.Unmarshal(e.Data, &b)
							if b.Direction == "out" && b.Message.Kind == "report" && !hubtext.IsReportOf(b.Message.Text, "working") {
								reported = true
							}
						case agentd.EventTurnEnd:
							if f, ok := r.finished(cur, e.Data, text.String()); ok {
								f.Prompt, f.Reported = prompt, reported
								select {
								case out <- f:
								case <-ctx.Done():
									return
								}
							}
						}
					}
				}
			}
			// The stream closed: the session stopped (it is followed when
			// it comes back or someone takes it over) or fell behind.
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
	return out
}

// finished says whether a turn's end is the place's work ending: not
// cancelled or failed, and no goal of the session still going (its next
// round follows).
func (r *HubRuntime) finished(session string, data json.RawMessage, text string) (Finish, bool) {
	var end map[string]string
	_ = json.Unmarshal(data, &end)
	if end["error"] != "" || end["stop_reason"] == "cancelled" || end["stop_reason"] == "refusal" {
		return Finish{}, false
	}
	if meta, err := r.M.Session(session); err == nil && meta.Goal != nil && meta.Goal.State == agentd.GoalRunning {
		return Finish{}, false
	}
	f := Finish{Session: session, Text: text}
	if x, err := r.H.Store().Session(session); err == nil {
		f.Name, f.Status, f.Report = firstNonEmpty(x.Name, x.Title), x.ReportStatus, x.ReportSummary
	}
	return f, true
}

// CostUSD reads an ACP usage cost: a number, or {amount, currency} (only
// USD amounts count).
func CostUSD(raw json.RawMessage) float64 {
	if len(raw) == 0 {
		return 0
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var c struct {
		Amount   float64 `json:"amount"`
		Currency string  `json:"currency"`
	}
	if json.Unmarshal(raw, &c) == nil && (c.Currency == "" || strings.EqualFold(c.Currency, "USD")) {
		return c.Amount
	}
	return 0
}
