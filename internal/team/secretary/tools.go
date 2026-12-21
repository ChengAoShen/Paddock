package secretary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"paddock/internal/team"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// ---- the tools ----

func (svc *Svc) secretaryCall(ctx context.Context, me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a struct {
		Action      string          `json:"action"`
		ApprovalIDs []string        `json:"approval_ids"`
		Session     string          `json:"session"`
		Limit       int             `json:"limit"`
		To          string          `json:"to"`
		Text        string          `json:"text"`
		Approval    string          `json:"approval_id"` // answer_approval; suggest takes it too (0.0.23's suggest)
		Decision    string          `json:"decision"`
		Reason      string          `json:"reason"`
		Answers     map[string]any  `json:"answers"`
		Tool        string          `json:"tool"`
		Pattern     string          `json:"pattern"`
		Project     string          `json:"project"`
		Agent       string          `json:"agent"`
		Extra       json.RawMessage `json:"-"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return mcpbus.Errorf("bad arguments: %v", err), nil
	}
	if secReadTools[tool] {
		return svc.secReadCall(me, tool, args) // read_tools.go
	}
	if tool == "propose_work" {
		return svc.secWorkCall(me, args) // work.go
	}
	if secGoalTools[tool] {
		return svc.secGoalCall(me, tool, args) // goals.go
	}
	if secControlReadTools[tool] {
		return svc.secControlRead(me, tool, args) // control.go
	}
	cfg := svc.secRecord()
	switch tool {
	case "overview":
		return team.JSONResult(svc.overview(me.ID)), nil
	case "session_summary":
		return svc.secSummary(me.ID, a.Session, a.Limit)
	case "send_message":
		return svc.secSend(me, a.To, a.Text)
	case "suggest":
		return svc.secSuggestCall(me.ID, a.Action, append(a.ApprovalIDs, a.Approval), a.Decision, a.Session, a.Text, a.Reason)
	case "answer_approval":
		if cfg.Act != SecretaryAnswer {
			return mcpbus.Errorf("refused: the person lets you advise only (Settings › Secretary); use suggest"), nil
		}
		return svc.secAnswer(ctx, me.ID, a.Approval, a.Decision, a.Reason, a.Text, a.Answers)
	case "stop_session", "resume_session":
		if !cfg.Control {
			return mcpbus.Errorf("refused: the person has not let you stop or resume agents (Settings › Secretary); tell them instead"), nil
		}
		x, err := svc.secTarget(me.ID, a.Session)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		if tool == "stop_session" {
			err = svc.h.Manager().Stop(ctx, x.ID)
		} else {
			_, err = svc.h.Manager().Resume(ctx, x.ID)
		}
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		verb := "stopped"
		if tool == "resume_session" {
			verb = "resumed"
		}
		return mcpbus.Text(fmt.Sprintf("%s %s", verb, nameOr(x))), nil
	case "propose_rule":
		return svc.secPropose(a.Decision, a.Tool, a.Pattern, a.Project, a.Agent, a.Reason)
	case "list_plans", "propose_plan":
		return svc.secPlanCall(me, tool, args) // plan_tools.go
	}
	return mcpbus.Errorf("unknown tool %q", tool), nil
}

func nameOr(x store.Session) string {
	if x.Name != "" {
		return x.Name + " (" + x.ID + ")"
	}
	if x.Title != "" {
		return x.Title + " (" + x.ID + ")"
	}
	return x.ID
}

// Overview is the overview tool's answer.
type Overview struct {
	Now       string               `json:"now"`
	Projects  []string             `json:"projects"`
	Agents    []team.OverviewAgent `json:"agents"`
	More      int                  `json:"more_agents,omitempty"`
	MoreHint  string               `json:"more_hint,omitempty"`
	Teams     int                  `json:"teams"`
	Solo      int                  `json:"solo_conversations"`
	Attention int                  `json:"attention_items"`
	Approvals int                  `json:"approvals_waiting"`
	Dangerous int                  `json:"dangerous_approvals,omitempty"`
	Unread    int                  `json:"unread_messages_to_person"`
}

// secAgents are the sessions the secretary oversees: not itself, not side
// threads.
func (svc *Svc) secAgents(self string) []agentd.Meta { return svc.secAgentsIn(self, false) }

// secAgentsIn: withArchived keeps archived sessions (target lookup: an
// archived agent is off the lists but still addressable).
func (svc *Svc) secAgentsIn(self string, withArchived bool) []agentd.Meta {
	all, _ := svc.h.Manager().Sessions()
	gone, _ := svc.h.Store().DeletedIDs()
	if !withArchived {
		off, _ := svc.h.Store().Hidden() // archived and deleted
		gone = map[string]bool{}
		for _, id := range off {
			gone[id] = true
		}
	}
	var out []agentd.Meta
	for _, m := range all {
		if gone[m.ID] || m.ID == self || agentd.GrantsOf(m).NotInTeamStatus {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (svc *Svc) overview(self string) Overview {
	ov := Overview{Now: time.Now().Format(time.RFC3339), Projects: []string{}, Agents: []team.OverviewAgent{}}
	waiting := map[string]int{}
	for _, a := range svc.h.Manager().HumanApprovals() {
		if a.Session == self {
			continue
		}
		waiting[a.Session]++
		ov.Approvals++
		if len(a.Danger) > 0 {
			ov.Dangerous++
		}
	}
	if msgs, err := svc.h.Store().Inbox(store.ToHuman, true); err == nil {
		for _, m := range msgs {
			if team.ForPerson(m) {
				ov.Unread++
			}
		}
	}
	metas := svc.secAgents(self)
	sort.Slice(metas, func(i, j int) bool { return metas[i].Updated.After(metas[j].Updated) })
	projects := map[string]bool{}
	names := map[string]string{} // registered project names by repo
	regd, _ := svc.h.Store().Projects()
	for _, p := range regd {
		names[p.Repo] = p.Name
	}
	teams := map[string]string{}
	leads := map[string]string{}
	teamSeen := map[string]bool{}
	for i, m := range metas {
		repo := m.Repo
		if repo == "" {
			repo = m.Checkout
		}
		if repo == "" {
			repo = m.Dir
		}
		if !projects[repo] {
			projects[repo] = true
			name := filepath.Base(repo)
			if n := names[repo]; n != "" {
				name = n
			}
			ov.Projects = append(ov.Projects, name+" ("+repo+")")
		}
		if i >= 60 {
			ov.More++
			if row, err := svc.h.Store().Session(m.ID); err == nil && row.Team != "" {
				teamSeen[row.Team] = true
			} else {
				ov.Solo++
			}
			continue
		}
		x := team.OverviewAgent{Session: m.ID, Title: m.Title, Agent: m.Agent, Model: m.Model, Status: m.Status, Project: filepath.Base(repo),
			Device: m.Node, Error: m.Error, Waiting: waiting[m.ID], Turns: m.Turns, Updated: m.Updated.Format(time.RFC3339),
			Mode: m.PermissionMode, Worktree: m.Worktree != ""}
		x.State = svc.h.AgentState(m.ID, &metas[i], waiting[m.ID])
		if row, err := svc.h.Store().Session(m.ID); err == nil {
			x.Name = row.Name
			if row.ReportStatus != "" {
				x.Report = row.ReportStatus + ": " + team.Clip(row.ReportSummary, 300)
			}
			x.Kind = "solo"
			if row.Team != "" {
				teamSeen[row.Team] = true
				if _, ok := teams[row.Team]; !ok {
					t, _ := svc.h.Store().Team(row.Team)
					teams[row.Team] = team.FirstNonEmpty(t.Name, row.Team)
					leads[row.Team] = t.Lead
				}
				x.Team = teams[row.Team]
				x.Kind = "team member"
				if leads[row.Team] == m.ID {
					x.Kind = "team lead"
				}
			}
		}
		if x.Kind == "solo" || x.Kind == "" {
			x.Kind = "solo"
			ov.Solo++
		}
		ov.Agents = append(ov.Agents, x)
	}
	ov.Teams = len(teamSeen)
	ov.Attention = len(svc.secAttention(self))
	if ov.More > 0 {
		ov.MoreHint = "only the 60 most recently active agents are listed; list_teams shows every team, and session_summary reads any conversation by id or name"
	}
	// Registered projects with no sessions are part of the person's work too.
	for _, p := range regd {
		if p.Repo != "" && !projects[p.Repo] {
			projects[p.Repo] = true
			ov.Projects = append(ov.Projects, team.FirstNonEmpty(p.Name, filepath.Base(p.Repo))+" ("+p.Repo+")")
		}
	}
	if len(ov.Projects) > 60 {
		more := len(ov.Projects) - 60
		ov.Projects = append(ov.Projects[:60], fmt.Sprintf("…and %d more", more))
	}
	return ov
}

// SecApproval is one waiting approval as attention shows it.
type SecApproval struct {
	ID                  string               `json:"id"`
	Session             string               `json:"session"`
	Agent               string               `json:"agent"`
	Type                string               `json:"type"`
	Tool                string               `json:"tool,omitempty"`
	Kind                string               `json:"kind,omitempty"`
	Title               string               `json:"title,omitempty"`
	Command             string               `json:"command,omitempty"`
	Cwd                 string               `json:"cwd,omitempty"`
	Paths               []string             `json:"paths,omitempty"`
	URLs                []string             `json:"urls,omitempty"`
	ReadOnly            bool                 `json:"read_only,omitempty"`
	Dangerous           []string             `json:"dangerous,omitempty"`
	Mode                string               `json:"mode_requested,omitempty"`
	Question            string               `json:"question,omitempty"`
	Project             string               `json:"project,omitempty"`
	Waiting             string               `json:"waiting_since"`
	SecretarySuggestion *SecretarySuggestion `json:"your_suggestion,omitempty"`
}

func (svc *Svc) secApprovals(self string) []SecApproval {
	out := []SecApproval{}
	svc.mu.Lock()
	sugg := map[string]SecretarySuggestion{}
	for k, v := range svc.sugg {
		sugg[k] = v
	}
	svc.mu.Unlock()
	for _, a := range svc.h.Manager().HumanApprovals() {
		if a.Session == self {
			continue
		}
		x := SecApproval{ID: a.ID, Session: a.Session, Agent: team.FirstNonEmpty(a.Name, a.AgentName, a.Agent), Type: a.Type, Tool: a.Tool, Kind: a.Kind,
			Title: a.Title, Command: a.Command, Cwd: a.Cwd, Paths: a.Paths, URLs: a.URLs, ReadOnly: a.ReadOnly,
			Project: a.ProjectName, Waiting: a.Created.Format(time.RFC3339)}
		for _, d := range a.Danger {
			x.Dangerous = append(x.Dangerous, d.Message)
		}
		if a.Mode != nil {
			x.Mode = a.Mode.Mode
		}
		if a.Question != nil {
			x.Question = a.Question.Message
		}
		if s, ok := sugg[a.ID]; ok {
			x.SecretarySuggestion = &s
		}
		out = append(out, x)
	}
	return out
}

// SecMessage is one message to the person as attention shows it.
type SecMessage struct {
	ID     int64  `json:"id"`
	From   string `json:"from"`
	Name   string `json:"from_name,omitempty"`
	Text   string `json:"text"`
	Unread bool   `json:"unread_by_person,omitempty"`
	Time   string `json:"time"`
}

// secMessages are the messages agents sent the person, the unread first.
func (svc *Svc) secMessages(limit int) ([]SecMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 100)
	msgs, err := svc.h.Store().Inbox(store.ToHuman, false)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(msgs, func(i, j int) bool {
		if msgs[i].Read != msgs[j].Read {
			return !msgs[i].Read
		}
		return msgs[i].ID > msgs[j].ID
	})
	out := []SecMessage{}
	for _, m := range msgs {
		if len(out) >= limit {
			break
		}
		if !team.ForPerson(m) {
			continue // a member's report to its lead: the lead answers for it
		}
		out = append(out, SecMessage{ID: m.ID, From: m.From, Name: team.FirstNonEmpty(m.FromName, svc.h.NameOf(m.From)), Text: team.Clip(m.Text, 2000),
			Unread: !m.Read, Time: m.Created.Format(time.RFC3339)})
	}
	return out, nil
}

// secTarget finds an agent the secretary names: a session id, a name or a
// title (never itself).
func (svc *Svc) secTarget(self, who string) (store.Session, error) {
	t := strings.TrimSpace(strings.TrimPrefix(who, "@"))
	if t == "" {
		return store.Session{}, errors.New("say which agent (a session id or a name from overview)")
	}
	metas := svc.secAgentsIn(self, true)
	for _, m := range metas {
		if m.ID == t {
			return svc.h.EnsureRow(m.ID), nil
		}
	}
	var hits []store.Session
	for _, m := range metas {
		row := svc.h.EnsureRow(m.ID)
		if strings.EqualFold(row.Name, t) || strings.EqualFold(m.Title, t) {
			hits = append(hits, row)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return store.Session{}, fmt.Errorf("no agent %q (see overview)", t)
	}
	return store.Session{}, fmt.Errorf("%q matches several agents; use a session id from overview", t)
}

func (svc *Svc) secSummary(self, who string, limit int) (mcpbus.Result, error) {
	x, err := svc.secTarget(self, who)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	svc.noteRead(x.ID)
	if limit <= 0 {
		limit = 12
	}
	limit = min(limit, 40)
	msgs, err := svc.h.Store().History(x.ID)
	if err != nil {
		return mcpbus.Result{}, err
	}
	if len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Conversation %s, agent %s, status %s.\n", nameOr(x), x.Agent, svc.h.LiveStatus(x))
	if x.ReportStatus != "" {
		fmt.Fprintf(&b, "Last report: %s: %s\n", x.ReportStatus, team.Clip(x.ReportSummary, 400))
	}
	for _, m := range msgs {
		var tools []string
		for _, c := range m.Content {
			if c.Type == "tool_use" && c.Name != "" {
				tools = append(tools, c.Name)
			}
		}
		text := team.Clip(m.Text(), 800)
		if text == "" && len(tools) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n[%s %s]", m.Role, m.Created.Format("15:04"))
		if len(tools) > 0 {
			fmt.Fprintf(&b, " tools: %s", strings.Join(tools, ", "))
		}
		if text != "" {
			b.WriteString("\n" + text)
		}
		b.WriteString("\n")
		if b.Len() > 12000 {
			b.WriteString("\n(cut)")
			break
		}
	}
	return mcpbus.Text(b.String()), nil
}

func (svc *Svc) secSend(me store.Session, to, text string) (mcpbus.Result, error) {
	if strings.TrimSpace(text) == "" {
		return mcpbus.Errorf("empty message"), nil
	}
	if team.IsHuman(to) {
		return mcpbus.Errorf("you talk to the person in your own replies, not with send_message"), nil
	}
	x, err := svc.secTarget(me.ID, to)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	msg, err := svc.h.Send(store.BusMessage{Team: x.Team, From: me.ID, FromName: team.SecretaryName, To: x.ID, Kind: "message", Text: text}, []string{x.ID})
	if err != nil {
		return mcpbus.Result{}, err
	}
	out := fmt.Sprintf("sent (message %d) to %s", msg.ID, nameOr(x))
	if note := svc.h.StoppedNote([]string{x.ID}); note != "" {
		out += ". " + note
	}
	return mcpbus.Text(out), nil
}

func (svc *Svc) secFind(self, id string) (agentd.Approval, error) {
	for _, a := range svc.h.Manager().HumanApprovals() {
		if a.ID == id {
			if a.Session == self {
				return a, errors.New("that request is your own")
			}
			return a, nil
		}
	}
	return agentd.Approval{}, fmt.Errorf("no waiting approval %q (see attention)", id)
}

func normAllow(d string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(d)) {
	case "allow", "allow_once", "yes", "approve":
		return "allow", true
	case "reject", "reject_once", "deny", "no":
		return "reject", true
	}
	return "", false
}

// secSuggestCall is suggest: advice beside approvals (and, for ordinary
// permission requests, buttons under the reply), or a button to message,
// stop, resume or open a session (actions.go). 0.0.23's suggest and
// suggest_action, in one.
func (svc *Svc) secSuggestCall(self, action string, ids []string, decision, session, text, reason string) (mcpbus.Result, error) {
	switch strings.TrimSpace(action) {
	case "", "approval":
		return svc.secSuggestApprovals(self, ids, decision, reason)
	}
	return svc.secSuggestAction(self, action, nil, "", session, text, reason)
}

// secSuggestApprovals records the advice beside each approval; when all
// are ordinary permission requests, the reply also gets buttons.
func (svc *Svc) secSuggestApprovals(self string, ids []string, decision, reason string) (mcpbus.Result, error) {
	ids = slices.DeleteFunc(ids, func(id string) bool { return strings.TrimSpace(id) == "" })
	if len(ids) == 0 || len(ids) > 20 {
		return mcpbus.Errorf("give 1 to 20 approval_ids (see attention)"), nil
	}
	d, ok := normAllow(decision)
	if !ok {
		return mcpbus.Errorf("decision is allow or reject"), nil
	}
	if strings.TrimSpace(reason) == "" {
		return mcpbus.Errorf("give a short reason"), nil
	}
	var found []agentd.Approval
	buttons := true
	for _, id := range ids {
		a, err := svc.secFind(self, id)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		found = append(found, a)
		buttons = buttons && a.Type == agentd.ApprovalPermission && len(a.Danger) == 0
	}
	now := time.Now().UTC()
	svc.mu.Lock()
	for _, a := range found {
		svc.sugg[a.ID] = SecretarySuggestion{Approval: a.ID, Decision: d, Reason: team.Clip(reason, 300), Created: now}
	}
	svc.mu.Unlock()
	out := "noted: the person sees your suggestion beside the approval"
	if !buttons {
		return mcpbus.Text(out + " (no buttons under your reply: a question or a flagged request is answered where it is)"), nil
	}
	r, err := svc.secSuggestAction(self, "approval", ids, d, "", "", reason)
	if err != nil || r.IsError {
		return r, err
	}
	return mcpbus.Text(out + ", and buttons under your reply (" + r.Content[0].Text + ")"), nil
}

// secretaryMayAnswer is the hard limit on what the secretary answers,
// whatever the settings: agentd.AnswerPolicy (never what the guard flags,
// never a mode request, never anything but a permission or a question).
func secretaryMayAnswer(a agentd.Approval) error {
	return agentd.AnswerPolicy(a, agentd.RoleSecretary, "", acp.AllowOnce)
}

func (svc *Svc) secAnswer(ctx context.Context, self, id, decision, reason, text string, answers map[string]any) (mcpbus.Result, error) {
	a, err := svc.secFind(self, id)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	if err := secretaryMayAnswer(a); err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	d, ok := normAllow(decision)
	if !ok {
		return mcpbus.Errorf("decision is allow or reject"), nil
	}
	req := agentd.AnswerRequest{By: agentd.RoleSecretary, Reason: strings.TrimSpace(reason)}
	switch {
	case a.Type == agentd.ApprovalQuestion && d == "reject":
		req.Decision = "decline"
	case a.Type == agentd.ApprovalQuestion:
		req.Decision, req.Text, req.Answers = "accept", text, answers
		if a.Question != nil && a.Question.Choices {
			req.Choice = text
		}
	case d == "allow":
		req.Decision = acp.AllowOnce // never "always": rules are the person's
	default:
		req.Decision = acp.RejectOnce
	}
	if err := svc.h.Manager().AnswerWith(ctx, a.ID, req); err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	svc.mu.Lock()
	delete(svc.sugg, a.ID)
	svc.mu.Unlock()
	return mcpbus.Text(fmt.Sprintf("answered %s (%s) for the person; it shows as the secretary's answer", a.ID, d)), nil
}

func (svc *Svc) secPropose(decision, tool, pattern, project, agent, reason string) (mcpbus.Result, error) {
	d, ok := normAllow(decision)
	if !ok {
		return mcpbus.Errorf("decision is allow or reject"), nil
	}
	if strings.TrimSpace(tool+pattern+project+agent) == "" {
		return mcpbus.Errorf("a rule needs at least a tool, a pattern, a project or an agent"), nil
	}
	svc.open.Lock()
	defer svc.open.Unlock()
	list := svc.proposals()
	p := ApprovalRuleProposal{ID: store.NewID("rp_"), Decision: d, Tool: strings.TrimSpace(tool), Pattern: strings.TrimSpace(pattern),
		Project: strings.TrimSpace(project), Agent: strings.TrimSpace(agent), Reason: team.Clip(reason, 300), Created: time.Now().UTC()}
	// The same rule proposed again is the one card, with the new reason.
	for i, x := range list {
		if x.Decision == p.Decision && x.Tool == p.Tool && x.Pattern == p.Pattern && x.Project == p.Project && x.Agent == p.Agent {
			list[i].Reason, list[i].Created = p.Reason, p.Created
			if err := svc.putProposals(list); err != nil {
				return mcpbus.Result{}, err
			}
			return mcpbus.Text("already proposed (" + x.ID + "): its card now gives your new reason"), nil
		}
	}
	note := ""
	if len(list) >= proposalCap {
		// Past the cap the oldest goes: a full list never stops it.
		note = fmt.Sprintf(" (%d were waiting: the oldest, %s, was dropped)", proposalCap, list[0].ID)
		list = list[1:]
	}
	if err := svc.putProposals(append(list, p)); err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text("proposed (" + p.ID + "): the person sees a card and confirms or dismisses it" + note), nil
}
