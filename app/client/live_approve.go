package client

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Live's scoped and batch answers, approval rules and permission modes
// (client.SessionAPI), on agentd's approvals API (internal/agentd/
// approvalsapi.go). A Hub reached from another device is a Live too: its
// relay lets an "approve" device answer (POST /v1/approvals/…) and keeps
// rules and modes to "full" devices.

// clientMode is agentd's permission mode as the pages name it.
func clientMode(pm string) string {
	if pm == "edit" {
		return "edits"
	}
	return pm
}

// agentdMode is a page's permission mode as agentd names it.
func agentdMode(m string) string {
	if m == "edits" {
		return "edit"
	}
	return m
}

// modeOf is a session's permission mode and, while it is time-boxed, when
// it ends.
func modeOf(s AgentdMeta) (string, time.Time) {
	mode := clientMode(s.PermissionMode)
	var until time.Time
	if g := s.ModeGrant; g != nil {
		mode = nonEmpty(clientMode(g.Mode), mode)
		until = g.Until
	}
	return mode, until
}

// planOver is, under the plan switch, the mode it goes back to.
func planOver(s AgentdMeta) string {
	if s.PermissionMode != "plan" {
		return ""
	}
	if m := PermMode(s.WorkMode); m != "" && m != "plan" {
		return m
	}
	return ""
}

// grantMinutes reads a mode request's duration ("30m", "2h", minutes).
func grantMinutes(s string) int {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "task" {
		return 0
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return int(n)
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "in"), "utes")
	if d, err := time.ParseDuration(s); err == nil {
		return int(d.Round(time.Minute).Minutes())
	}
	return 0
}

// approvalOf is a pending item of agentd as the pages show it.
func approvalOf(a AgentdApproval, ag Agent, limits map[string]LimitInfo) Approval {
	ap := Approval{Escalated: a.Escalated, ID: a.ID, SessionID: a.Session, TaskID: nonEmpty(ag.TaskID, a.Session), Agent: nonEmpty(ag.ProgramName, a.Session),
		Icon: ag.Icon, Kind: nonEmpty(a.ToolCall.Kind, a.Kind, "other"), Title: nonEmpty(a.ToolCall.Title, a.Title, "Permission requested"), Created: a.Created}
	tc := toolOf(a.ToolCall)
	if tc.Kind == "execute" || tc.Input != "" && !strings.HasPrefix(tc.Input, "{") {
		ap.Command = tc.Input
	}
	if a.Command != "" {
		ap.Command = a.Command
	}
	if a.ForAgent() {
		ap.RoutedTo, ap.RoutedToName = a.AssigneeID, a.AssigneeName
	}
	ap.Diff = tc.Diff
	ap.Tool, ap.ReadOnly, ap.Danger = a.Tool, a.ReadOnly, len(a.Danger) > 0
	switch {
	case a.Cwd != "":
		ap.Dir = a.Cwd
	case len(a.Paths) > 0:
		ap.Dir = filepath.Dir(a.Paths[0])
	}
	for _, o := range a.Options {
		ap.Options = append(ap.Options, ApprovalOption{ID: o.OptionID, Name: o.Name, Kind: o.Kind})
	}
	switch a.Type {
	case "workflow_limit": // a workflow run reached a limit: a person continues or stops it
		ap.Kind, ap.Agent, ap.TaskID = "workflow_limit", nonEmpty(a.Name, ap.Agent), nonEmpty(a.Team, ap.TaskID)
		li := LimitInfo{Message: ap.Title, RunName: a.Name}
		if x, ok := limits[a.ID]; ok {
			li = x
		}
		ap.Limit = &li
	case "confirm": // a proposal (a rule, a plan, work) the person confirms (proposals.go)
		ap.Kind, ap.Agent, ap.Reason = "confirm", nonEmpty(a.AgentName, ap.Agent), a.Title
		if ap.Reason == ap.Title {
			ap.Reason = ""
		}
		ap.Proposal = proposalOf(a.Proposal)
	case "mode":
		ap.Kind = "mode"
		if mr := a.ModeRequest; mr != nil {
			ap.Mode, ap.Minutes, ap.Reason = clientMode(mr.Mode), grantMinutes(mr.Duration), mr.Reason
		}
	case "question":
		ap.Kind = "question"
		if q := a.Question; q != nil {
			ap.Title = nonEmpty(q.Message, ap.Title)
			if q.URL != "" {
				ap.Title += " " + q.URL
			}
			ap.Questions = questionsOf(a, q)
		}
	}
	return ap
}

// questionsOf is a question's form as the question card asks it.
func questionsOf(a AgentdApproval, q *AgentdQuestion) []Question {
	if q.Choices {
		x := Question{ID: "choice", Text: nonEmpty(q.Message, a.ToolCall.Title), Closed: true}
		for _, o := range a.Options {
			if !strings.HasPrefix(o.Kind, "reject") {
				x.Options = append(x.Options, QuestionOption{Label: o.Name})
			}
		}
		return []Question{x}
	}
	var out []Question
	for _, f := range q.Fields {
		x := Question{ID: f.Key, Text: nonEmpty(f.Question, f.Title, f.Key), Multi: f.Type == "multi"}
		if f.Question != "" {
			x.Header = f.Title
		}
		for _, o := range f.Options {
			x.Options = append(x.Options, QuestionOption{Label: nonEmpty(o.Label, o.Value), Description: o.Description})
		}
		switch f.Type {
		case "boolean":
			x.Options = []QuestionOption{{Label: "Yes"}, {Label: "No"}}
		case "text", "number":
			x.Free = true
		}
		if f.Other != "" {
			x.Free = true
		}
		out = append(out, x)
	}
	return out
}

// answersOf turns the card's answers (question id → the labels chosen and
// the text written) into agentd's (field key → value; the text that is
// not a choice goes to the field's "Other" box).
func answersOf(q *AgentdQuestion, in map[string][]string) map[string]any {
	out := map[string]any{}
	fields := map[string]AgentdQuestionField{}
	for _, f := range q.Fields {
		fields[f.Key] = f
	}
	for key, vals := range in {
		f, ok := fields[key]
		if !ok {
			out[key] = strings.Join(vals, "\n") // agentd says it has no such field
			continue
		}
		choice := func(s string) (string, bool) {
			for _, o := range f.Options {
				if o.Value == s || strings.EqualFold(nonEmpty(o.Label, o.Value), s) {
					return o.Value, true
				}
			}
			return "", false
		}
		var picked, other []string
		for _, v := range vals {
			if c, ok := choice(v); ok {
				picked = append(picked, c)
			} else if strings.TrimSpace(v) != "" {
				other = append(other, v)
			}
		}
		// Text that is no choice, where the field has no box for it, goes
		// as the answer itself (agentd tells when it is not a choice).
		if f.Other == "" && (f.Type == "single" || f.Type == "multi") {
			picked, other = append(picked, other...), nil
		}
		switch f.Type {
		case "single":
			if len(picked) > 0 {
				out[key] = picked[0]
			}
		case "multi":
			if len(picked) > 0 {
				out[key] = picked
			}
		case "boolean":
			if len(vals) > 0 {
				switch strings.ToLower(strings.TrimSpace(vals[0])) {
				case "yes", "true", "y", "1", "是":
					out[key] = true
				default:
					out[key] = false
				}
			}
			other = nil
		case "number":
			s := strings.TrimSpace(strings.Join(vals, ""))
			if n, err := strconv.ParseFloat(s, 64); err == nil {
				out[key] = n
			} else {
				out[key] = s
			}
			other = nil
		default:
			out[key] = strings.Join(vals, "\n")
			other = nil
		}
		if len(other) > 0 && f.Other != "" {
			out[f.Other] = strings.Join(other, "\n")
		}
	}
	return out
}

// agentdAnswer is what agentd's POST /v1/approvals/{id} takes.
type agentdAnswer struct {
	Decision string         `json:"decision"`
	Reason   string         `json:"reason,omitempty"`
	Scope    string         `json:"scope,omitempty"`
	Rule     *agentdRule    `json:"rule,omitempty"`
	Answers  map[string]any `json:"answers,omitempty"`
	Choice   string         `json:"choice,omitempty"`
}

// AnswerWith answers one item: an "always" with its scope (agentd makes
// the rule), a rejection with the reason the agent is told, a question's
// answers.
func (l *Live) AnswerWith(ctx context.Context, in AnswerInput) error {
	req := agentdAnswer{Decision: in.Decision, Reason: strings.TrimSpace(in.Reason)}
	var raw *AgentdApproval
	if list, err := l.agentd.Queue(ctx); err == nil {
		if i := slices.IndexFunc(list, func(a AgentdApproval) bool { return a.ID == in.ID }); i >= 0 {
			raw = &list[i]
		}
	}
	switch {
	case raw != nil && raw.Type == "question" && raw.Question != nil && len(in.Answers) > 0:
		req.Decision = "accept"
		if raw.Question.Choices {
			if c := in.Answers["choice"]; len(c) > 0 {
				req.Choice = c[0]
			}
		} else {
			req.Answers = answersOf(raw.Question, in.Answers)
		}
	case in.Scope != "" && (in.Decision == "allow_always" || in.Decision == "always" || in.Decision == "reject_always"):
		switch in.Scope {
		case "pattern":
			// "Commands like it" as the person wrote it: the rule itself,
			// scoped as agentd scopes the ones it makes.
			if in.Pattern == "" || raw == nil {
				req.Scope = "prefix"
				break
			}
			r := agentdRule{Command: in.Pattern, Agent: raw.Agent, Project: raw.Project}
			if r.Project == "" {
				if m, err := l.agentd.Session(ctx, raw.Session); err == nil {
					r.Project = nonEmpty(m.Checkout, m.Dir)
				}
			}
			req.Rule = &r
		default: // command, tool, dir, url, session: the same words
			req.Scope = in.Scope
		}
	}
	if err := l.agentd.do(ctx, http.MethodPost, "/v1/approvals/"+in.ID, req, nil); err != nil {
		return err
	}
	l.changed(sessionOf(raw))
	return nil
}

func sessionOf(a *AgentdApproval) string {
	if a == nil {
		return ""
	}
	return a.Session
}

// changed tells the pages, and re-reads the workspace soon.
func (l *Live) changed(sessionID string) {
	l.notify(Change{Kind: "workspace"})
	if sessionID != "" {
		l.notify(Change{Kind: "session", SessionID: sessionID})
	}
	l.wake()
}

// AnswerBatch answers several items the same way, in one request.
func (l *Live) AnswerBatch(ctx context.Context, ids []string, decision string) error {
	var res struct {
		Answered []string `json:"answered"`
		Skipped  []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"skipped"`
		Failed []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"failed"`
	}
	err := l.agentd.do(ctx, http.MethodPost, "/v1/approvals/answer", map[string]any{"ids": ids, "decision": decision}, &res)
	if err != nil {
		return err
	}
	l.changed("")
	var errs []string
	for _, x := range res.Failed {
		errs = append(errs, x.ID+": "+x.Reason)
	}
	for _, x := range res.Skipped {
		errs = append(errs, x.ID+": "+x.Reason)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d of %d not answered: %s", len(errs), len(ids), strings.Join(errs, "; "))
	}
	return nil
}

// agentdRule is agentd's approval rule (store.Rule).
type agentdRule struct {
	ID       string    `json:"id,omitempty"`
	Decision string    `json:"decision,omitempty"` // allow | reject
	Agent    string    `json:"agent,omitempty"`
	Project  string    `json:"project,omitempty"`
	Device   string    `json:"device,omitempty"`
	Session  string    `json:"session,omitempty"`
	Team     string    `json:"team,omitempty"`
	Task     string    `json:"task,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Command  string    `json:"command,omitempty"`
	Dir      string    `json:"dir,omitempty"`
	URL      string    `json:"url,omitempty"`
	Note     string    `json:"note,omitempty"`
	Source   string    `json:"source,omitempty"`
	Approval string    `json:"approval,omitempty"`
	Hits     int       `json:"hits,omitempty"`
	LastUsed time.Time `json:"last_used,omitzero"`
	Created  time.Time `json:"created,omitzero"`
	Updated  time.Time `json:"updated,omitzero"`
}

// ruleOf is agentd's rule as the pages show it: reject is deny, the
// command glob the pattern, hits the uses, the Hub's "local" its name.
func (l *Live) ruleOf(r agentdRule) ApprovalRule {
	d := r.Decision
	if d == "reject" {
		d = "deny"
	}
	return ApprovalRule{ID: r.ID, Decision: d, Agent: r.Agent, Project: r.Project, Device: l.machineName(r.Device), Session: r.Session,
		Tool: r.Tool, Pattern: r.Command, Dir: r.Dir, Note: r.Note, Uses: r.Hits, Created: r.Created,
		Team: r.Team, Task: r.Task, Kind: r.Kind, URL: r.URL, Source: r.Source, Approval: r.Approval, LastUsed: r.LastUsed, Updated: r.Updated}
}

// agentdRuleOf is the reverse of ruleOf.
func (l *Live) agentdRuleOf(r ApprovalRule) agentdRule {
	d := r.Decision
	if d == "deny" {
		d = "reject"
	}
	dev := r.Device
	if dev != "" && dev == l.machine() {
		dev = "local"
	}
	return agentdRule{ID: r.ID, Decision: d, Agent: r.Agent, Project: r.Project, Device: dev, Session: r.Session,
		Team: r.Team, Task: r.Task, Tool: r.Tool, Kind: r.Kind, Command: r.Pattern, Dir: r.Dir, URL: r.URL, Note: r.Note,
		Source: r.Source, Approval: r.Approval}
}

func (l *Live) ApprovalRules(ctx context.Context) ([]ApprovalRule, error) {
	var list []agentdRule
	if err := l.agentd.do(ctx, http.MethodGet, "/v1/rules", nil, &list); err != nil {
		return nil, err
	}
	out := make([]ApprovalRule, 0, len(list))
	for _, r := range list {
		out = append(out, l.ruleOf(r))
	}
	return out, nil
}

// SaveApprovalRule adds a rule (no ID) or replaces one.
func (l *Live) SaveApprovalRule(ctx context.Context, r ApprovalRule) (*ApprovalRule, error) {
	method, path := http.MethodPost, "/v1/rules"
	if r.ID != "" {
		method, path = http.MethodPut, "/v1/rules/"+r.ID
	}
	var saved agentdRule
	if err := l.agentd.do(ctx, method, path, l.agentdRuleOf(r), &saved); err != nil {
		return nil, err
	}
	l.changed("")
	out := l.ruleOf(saved)
	return &out, nil
}

func (l *Live) DeleteApprovalRule(ctx context.Context, id string) error {
	if err := l.agentd.do(ctx, http.MethodDelete, "/v1/rules/"+id, nil, nil); err != nil {
		return err
	}
	l.changed("")
	return nil
}

// SetMode switches a session's permission mode; minutes > 0 makes it a
// grant that ends by itself (back to the mode before).
func (l *Live) SetMode(ctx context.Context, sessionID, mode string, minutes int) error {
	if base, ok := strings.CutPrefix(mode, PlanOff); ok {
		// Plan off: back to the mode beneath, which an older Hub is given
		// as the mode to switch to.
		req := map[string]any{"plan": false, "mode": agentdMode(nonEmpty(base, "edits"))}
		if err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+sessionID+"/mode", req, nil); err != nil {
			return err
		}
		l.changed(sessionID)
		return nil
	}
	if !slices.Contains(Modes, mode) {
		return fmt.Errorf("unknown permission mode %q", mode)
	}
	req := map[string]any{"mode": agentdMode(mode)}
	if minutes > 0 {
		req["duration"] = fmt.Sprintf("%dm", minutes)
	}
	if mode == "plan" {
		req["plan"] = true // a switch over the mode it is in (a Hub before 0.0.22: the plan mode)
	}
	if err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+sessionID+"/mode", req, nil); err != nil {
		return err
	}
	l.changed(sessionID)
	return nil
}

// RevokeMode ends a grant now; a mode that is no grant (bypass until
// revoked) goes back to ask.
func (l *Live) RevokeMode(ctx context.Context, sessionID string) error {
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+sessionID+"/mode/revoke", struct{}{}, nil)
	if err != nil && strings.Contains(err.Error(), "no temporary mode") {
		return l.SetMode(ctx, sessionID, "ask", 0)
	}
	if err != nil {
		return err
	}
	l.changed(sessionID)
	return nil
}
