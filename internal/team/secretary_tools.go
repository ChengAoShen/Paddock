package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// ---- the tools ----

func (svc *secretarySvc) secretaryCall(ctx context.Context, me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a struct {
		Action      string          `json:"action"`
		ApprovalIDs []string        `json:"approval_ids"`
		Session     string          `json:"session"`
		Limit       int             `json:"limit"`
		To          string          `json:"to"`
		Text        string          `json:"text"`
		Approval    string          `json:"approval_id"`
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
	cfg := svc.secRecord()
	switch tool {
	case "overview":
		return jsonResult(svc.overview(me.ID)), nil
	case "list_approvals":
		return jsonResult(svc.secApprovals(me.ID)), nil
	case "read_messages":
		return svc.secMessages(a.Limit)
	case "session_summary":
		return svc.secSummary(me.ID, a.Session, a.Limit)
	case "send_message":
		return svc.secSend(me, a.To, a.Text)
	case "suggest":
		return svc.secSuggest(me.ID, a.Approval, a.Decision, a.Reason)
	case "suggest_action":
		return svc.secSuggestAction(me.ID, a.Action, a.ApprovalIDs, a.Decision, a.Session, a.Text, a.Reason)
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
			err = svc.h.m.Stop(ctx, x.ID)
		} else {
			_, err = svc.h.m.Resume(ctx, x.ID)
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
	case "list_plans", "propose_plan", "propose_plan_change", "propose_plan_delete",
		"propose_plan_rule", "propose_plan_rule_change", "propose_plan_rule_delete":
		return svc.secPlanCall(me, tool, args) // secretary_plan_tools.go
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
	Now       string          `json:"now"`
	Projects  []string        `json:"projects"`
	Agents    []OverviewAgent `json:"agents"`
	More      int             `json:"more_agents,omitempty"`
	Approvals int             `json:"approvals_waiting"`
	Dangerous int             `json:"dangerous_approvals,omitempty"`
	Unread    int             `json:"unread_messages_to_person"`
}

// secAgents are the sessions the secretary oversees: not itself, not side
// threads.
func (svc *secretarySvc) secAgents(self string) []agentd.Meta { return svc.secAgentsIn(self, false) }

// secAgentsIn: withArchived keeps archived sessions (target lookup: an
// archived agent is off the lists but still addressable).
func (svc *secretarySvc) secAgentsIn(self string, withArchived bool) []agentd.Meta {
	all, _ := svc.h.m.Sessions()
	gone, _ := svc.h.db.DeletedIDs()
	if !withArchived {
		off, _ := svc.h.db.Hidden() // archived and deleted
		gone = map[string]bool{}
		for _, id := range off {
			gone[id] = true
		}
	}
	var out []agentd.Meta
	for _, m := range all {
		if gone[m.ID] || m.ID == self || m.Role == agentd.RoleSecretary || m.Role == agentd.RoleAdvisor || m.SideOf != "" {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (svc *secretarySvc) overview(self string) Overview {
	ov := Overview{Now: time.Now().Format(time.RFC3339), Projects: []string{}, Agents: []OverviewAgent{}}
	waiting := map[string]int{}
	for _, a := range svc.h.m.HumanApprovals() {
		if a.Session == self {
			continue
		}
		waiting[a.Session]++
		ov.Approvals++
		if len(a.Danger) > 0 {
			ov.Dangerous++
		}
	}
	if msgs, err := svc.h.db.Inbox(store.ToHuman, true); err == nil {
		for _, m := range msgs {
			if forPerson(m) {
				ov.Unread++
			}
		}
	}
	metas := svc.secAgents(self)
	sort.Slice(metas, func(i, j int) bool { return metas[i].Updated.After(metas[j].Updated) })
	projects := map[string]bool{}
	names := map[string]string{} // registered project names by repo
	regd, _ := svc.h.db.Projects()
	for _, p := range regd {
		names[p.Repo] = p.Name
	}
	teams := map[string]string{}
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
			continue
		}
		x := OverviewAgent{Session: m.ID, Title: m.Title, Agent: m.Agent, Model: m.Model, Status: m.Status, Project: filepath.Base(repo),
			Device: m.Node, Error: m.Error, Waiting: waiting[m.ID], Turns: m.Turns, Updated: m.Updated.Format(time.RFC3339),
			Mode: m.PermissionMode, Worktree: m.Worktree != ""}
		x.State = svc.h.agentState(m.ID, &metas[i], waiting[m.ID])
		if row, err := svc.h.db.Session(m.ID); err == nil {
			x.Name = row.Name
			if row.ReportStatus != "" {
				x.Report = row.ReportStatus + ": " + secClip(row.ReportSummary, 300)
			}
			if row.Team != "" {
				if _, ok := teams[row.Team]; !ok {
					t, _ := svc.h.db.Team(row.Team)
					teams[row.Team] = firstNonEmpty(t.Name, row.Team)
				}
				x.Team = teams[row.Team]
			}
		}
		ov.Agents = append(ov.Agents, x)
	}
	// Registered projects with no sessions are part of the person's work too.
	for _, p := range regd {
		if p.Repo != "" && !projects[p.Repo] {
			projects[p.Repo] = true
			ov.Projects = append(ov.Projects, firstNonEmpty(p.Name, filepath.Base(p.Repo))+" ("+p.Repo+")")
		}
	}
	if len(ov.Projects) > 60 {
		more := len(ov.Projects) - 60
		ov.Projects = append(ov.Projects[:60], fmt.Sprintf("…and %d more", more))
	}
	return ov
}

func secClip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// SecApproval is one waiting approval as list_approvals shows it.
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

func (svc *secretarySvc) secApprovals(self string) []SecApproval {
	out := []SecApproval{}
	svc.mu.Lock()
	sugg := map[string]SecretarySuggestion{}
	for k, v := range svc.sugg {
		sugg[k] = v
	}
	svc.mu.Unlock()
	for _, a := range svc.h.m.HumanApprovals() {
		if a.Session == self {
			continue
		}
		x := SecApproval{ID: a.ID, Session: a.Session, Agent: firstNonEmpty(a.Name, a.AgentName, a.Agent), Type: a.Type, Tool: a.Tool, Kind: a.Kind,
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

func (svc *secretarySvc) secMessages(limit int) (mcpbus.Result, error) {
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 100)
	msgs, err := svc.h.db.Inbox(store.ToHuman, false)
	if err != nil {
		return mcpbus.Result{}, err
	}
	sort.SliceStable(msgs, func(i, j int) bool {
		if msgs[i].Read != msgs[j].Read {
			return !msgs[i].Read
		}
		return msgs[i].ID > msgs[j].ID
	})
	type view struct {
		ID     int64  `json:"id"`
		From   string `json:"from"`
		Name   string `json:"from_name,omitempty"`
		Text   string `json:"text"`
		Unread bool   `json:"unread_by_person,omitempty"`
		Time   string `json:"time"`
	}
	out := []view{}
	for _, m := range msgs {
		if len(out) >= limit {
			break
		}
		if !forPerson(m) {
			continue // a member's report to its lead: the lead answers for it
		}
		out = append(out, view{ID: m.ID, From: m.From, Name: firstNonEmpty(m.FromName, svc.h.nameOf(m.From)), Text: secClip(m.Text, 2000),
			Unread: !m.Read, Time: m.Created.Format(time.RFC3339)})
	}
	return jsonResult(out), nil
}

// secTarget finds an agent the secretary names: a session id, a name or a
// title (never itself).
func (svc *secretarySvc) secTarget(self, who string) (store.Session, error) {
	t := strings.TrimSpace(strings.TrimPrefix(who, "@"))
	if t == "" {
		return store.Session{}, errors.New("say which agent (a session id or a name from overview)")
	}
	metas := svc.secAgentsIn(self, true)
	for _, m := range metas {
		if m.ID == t {
			return svc.h.ensureRow(m.ID), nil
		}
	}
	var hits []store.Session
	for _, m := range metas {
		row := svc.h.ensureRow(m.ID)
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

func (svc *secretarySvc) secSummary(self, who string, limit int) (mcpbus.Result, error) {
	x, err := svc.secTarget(self, who)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	if limit <= 0 {
		limit = 12
	}
	limit = min(limit, 40)
	msgs, err := svc.h.db.History(x.ID)
	if err != nil {
		return mcpbus.Result{}, err
	}
	if len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Conversation %s, agent %s, status %s.\n", nameOr(x), x.Agent, svc.h.liveStatus(x))
	if x.ReportStatus != "" {
		fmt.Fprintf(&b, "Last report: %s: %s\n", x.ReportStatus, secClip(x.ReportSummary, 400))
	}
	for _, m := range msgs {
		var tools []string
		for _, c := range m.Content {
			if c.Type == "tool_use" && c.Name != "" {
				tools = append(tools, c.Name)
			}
		}
		text := secClip(m.Text(), 800)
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

func (svc *secretarySvc) secSend(me store.Session, to, text string) (mcpbus.Result, error) {
	if strings.TrimSpace(text) == "" {
		return mcpbus.Errorf("empty message"), nil
	}
	if isHuman(to) {
		return mcpbus.Errorf("you talk to the person in your own replies, not with send_message"), nil
	}
	x, err := svc.secTarget(me.ID, to)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	msg, err := svc.h.Send(store.BusMessage{Team: x.Team, From: me.ID, FromName: SecretaryName, To: x.ID, Kind: "message", Text: text}, []string{x.ID})
	if err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text(fmt.Sprintf("sent (message %d) to %s", msg.ID, nameOr(x))), nil
}

func (svc *secretarySvc) secFind(self, id string) (agentd.Approval, error) {
	for _, a := range svc.h.m.HumanApprovals() {
		if a.ID == id {
			if a.Session == self {
				return a, errors.New("that request is your own")
			}
			return a, nil
		}
	}
	return agentd.Approval{}, fmt.Errorf("no waiting approval %q (see list_approvals)", id)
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

func (svc *secretarySvc) secSuggest(self, id, decision, reason string) (mcpbus.Result, error) {
	a, err := svc.secFind(self, id)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	d, ok := normAllow(decision)
	if !ok {
		return mcpbus.Errorf("decision is allow or reject"), nil
	}
	svc.mu.Lock()
	svc.sugg[a.ID] = SecretarySuggestion{Approval: a.ID, Decision: d, Reason: secClip(reason, 300), Created: time.Now().UTC()}
	svc.mu.Unlock()
	return mcpbus.Text("noted: the person sees your suggestion beside the approval"), nil
}

// secretaryMayAnswer is the hard limit on what the secretary answers,
// whatever the settings: never what the guard flags, never a mode request
// (bypass or any other), never anything but a permission or a question.
func secretaryMayAnswer(a agentd.Approval) error {
	switch {
	case len(a.Danger) > 0:
		return errors.New("refused: Paddock's guard flags this as dangerous; only the person answers it (suggest instead)")
	case a.Type == agentd.ApprovalMode || a.Mode != nil:
		return errors.New("refused: a request for another permission mode is the person's to answer")
	case a.Type != agentd.ApprovalPermission && a.Type != agentd.ApprovalQuestion:
		return errors.New("refused: only permission requests and questions are yours to answer")
	}
	return nil
}

func (svc *secretarySvc) secAnswer(ctx context.Context, self, id, decision, reason, text string, answers map[string]any) (mcpbus.Result, error) {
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
	if err := svc.h.m.AnswerWith(ctx, a.ID, req); err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	svc.mu.Lock()
	delete(svc.sugg, a.ID)
	svc.mu.Unlock()
	return mcpbus.Text(fmt.Sprintf("answered %s (%s) for the person; it shows as the secretary's answer", a.ID, d)), nil
}

func (svc *secretarySvc) secPropose(decision, tool, pattern, project, agent, reason string) (mcpbus.Result, error) {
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
	if len(list) >= 20 {
		return mcpbus.Errorf("20 proposals already wait for the person"), nil
	}
	p := RuleProposal{ID: store.NewID("rp_"), Decision: d, Tool: strings.TrimSpace(tool), Pattern: strings.TrimSpace(pattern),
		Project: strings.TrimSpace(project), Agent: strings.TrimSpace(agent), Reason: secClip(reason, 300), Created: time.Now().UTC()}
	if err := svc.putProposals(append(list, p)); err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text("proposed (" + p.ID + "): the person sees it and confirms or dismisses it"), nil
}
