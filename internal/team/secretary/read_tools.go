package secretary

// The secretary's read-only tools beyond overview (秘书范围 0.0.22): teams,
// what waits for the person (attention), routing, deliverables and devices. None of
// them changes anything; what the secretary may change stays in
// tools.go behind the person's settings and confirm cards.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"paddock/internal/team"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"paddock/internal/agents"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// secReadArgs are the read tools' arguments.
type secReadArgs struct {
	Team    string `json:"team"`
	Session string `json:"session"`
	Project string `json:"project"`
	Query   string `json:"query"`
	Limit   int    `json:"limit"`
}

func (svc *Svc) secReadCall(me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a secReadArgs
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return mcpbus.Errorf("bad arguments: %v", err), nil
		}
	}
	switch tool {
	case "list_teams":
		return team.JSONResult(svc.secTeams(me.ID, a.Team)), nil
	case "attention":
		return svc.secWaiting(me.ID, a.Limit)
	case "routing_log":
		q := url.Values{}
		if a.Session != "" {
			x, err := svc.secTarget(me.ID, a.Session)
			if err != nil {
				return mcpbus.Errorf("%v", err), nil
			}
			q.Set("session", x.ID)
		}
		p := "/paddock/routes"
		if len(q) > 0 {
			p += "?" + q.Encode()
		}
		return svc.secGateway(p, clampLimit(a.Limit, 30, 100))
	case "list_deliverables":
		return svc.secDeliverables(me.ID, a)
	case "devices":
		return team.JSONResult(svc.secDevices(me.ID)), nil
	}
	return mcpbus.Errorf("unknown tool %q", tool), nil
}

// secReadTools are the tools secReadCall answers.
var secReadTools = map[string]bool{"list_teams": true, "attention": true, "routing_log": true,
	"list_deliverables": true, "devices": true}

func clampLimit(n, def, most int) int {
	if n <= 0 {
		return def
	}
	return min(n, most)
}

// ---- teams ----

// SecTeam is one team as list_teams shows it.
type SecTeam struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Status  string          `json:"status"`
	Task    string          `json:"task,omitempty"`
	Goal    string          `json:"goal,omitempty"`
	Project string          `json:"project,omitempty"`
	Lead    string          `json:"lead,omitempty"`
	Updated string          `json:"updated"`
	Members []SecTeamMember `json:"members"`
}

// SecTeamMember is one member of a SecTeam.
type SecTeamMember struct {
	Session string `json:"session"`
	Name    string `json:"name,omitempty"`
	Role    string `json:"role,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Status  string `json:"status"`
	State   string `json:"state,omitempty"`
	Device  string `json:"device,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Task    string `json:"task,omitempty"`
	Report  string `json:"report,omitempty"`
}

// secTeams lists the teams with their members (the archived and deleted
// left out), the most recently active first; only (an id or a name)
// picks one.
func (svc *Svc) secTeams(self, only string) []SecTeam {
	out := []SecTeam{}
	teams, _ := svc.h.Store().Teams()
	hiddenList, _ := svc.h.Store().Hidden()
	hidden := map[string]bool{}
	for _, id := range hiddenList {
		hidden[id] = true
	}
	projects := map[string]string{}
	if ps, err := svc.h.Store().Projects(); err == nil {
		for _, p := range ps {
			projects[p.ID] = team.FirstNonEmpty(p.Name, filepath.Base(p.Repo))
		}
	}
	waiting := map[string]int{}
	for _, ap := range svc.h.Manager().HumanApprovals() {
		waiting[ap.Session]++
	}
	only = strings.TrimSpace(only)
	for _, t := range teams {
		if only != "" && t.ID != only && !strings.EqualFold(t.Name, only) {
			continue
		}
		if t.Lead != "" && hidden[t.Lead] || t.Lead == self {
			continue
		}
		x := SecTeam{ID: t.ID, Name: team.FirstNonEmpty(t.Name, t.ID), Status: t.Status, Members: []SecTeamMember{}}
		latest := t.Updated
		if task, err := svc.h.Store().Task(t.TaskID()); err == nil {
			x.Task, x.Goal, x.Project = task.Title, team.Clip(task.Description, 400), projects[task.Project]
		}
		sess, _ := svc.h.Store().TeamSessions(t.ID)
		for _, s := range sess {
			if s.Kind != store.KindAgent || hidden[s.ID] || s.ID == self {
				continue
			}
			m := SecTeamMember{Session: s.ID, Name: s.Name, Role: s.Role, Agent: s.Agent, Model: s.Model, Status: svc.h.LiveStatus(s),
				Device: s.Device, Branch: s.Branch, Task: team.Clip(s.TaskText, 300)}
			meta := svc.h.Meta(s.ID)
			if meta != nil {
				m.Model = team.FirstNonEmpty(meta.Model, m.Model)
				m.Device = team.FirstNonEmpty(meta.Node, m.Device)
			}
			m.State = string(svc.h.AgentState(s.ID, meta, waiting[s.ID]))
			if s.ReportStatus != "" {
				m.Report = s.ReportStatus + ": " + team.Clip(s.ReportSummary, 300)
			}
			if s.ID == t.Lead {
				x.Lead = team.FirstNonEmpty(s.Name, s.ID)
				m.Role = "lead"
			}
			if s.Updated.After(latest) {
				latest = s.Updated
			}
			x.Members = append(x.Members, m)
		}
		if x.Project == "" && len(sess) > 0 {
			x.Project = filepath.Base(team.FirstNonEmpty(sess[0].Repo, sess[0].Dir))
		}
		if len(x.Members) == 0 && only == "" {
			continue // a team whose start failed, or all archived
		}
		x.Updated = latest.Format(time.RFC3339)
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// ---- attention ----

// secAttention is the Hub's Needs-You queue (approvals, blocked or failed
// agents, merge conflicts, deadline risks, messages) without the
// secretary's own items.
func (svc *Svc) secAttention(self string) []team.AttentionItem {
	out := []team.AttentionItem{}
	for _, it := range svc.h.Attention() {
		if self != "" && it.SessionID == self {
			continue
		}
		out = append(out, it)
	}
	return out
}

// Waiting is the attention tool's answer: the approvals and questions in
// full, the messages to the person, and the rest of the Needs-You queue
// (0.0.23's attention, list_approvals and read_messages, in one).
type Waiting struct {
	Approvals []SecApproval        `json:"approvals"`
	Messages  []SecMessage         `json:"messages"`
	Other     []team.AttentionItem `json:"other_items"`
}

func (svc *Svc) secWaiting(self string, limit int) (mcpbus.Result, error) {
	msgs, err := svc.secMessages(limit)
	if err != nil {
		return mcpbus.Result{}, err
	}
	out := Waiting{Approvals: svc.secApprovals(self), Messages: msgs, Other: []team.AttentionItem{}}
	for _, it := range svc.secAttention(self) {
		if it.Kind != team.AttentionApproval && it.Kind != team.AttentionMessage {
			out.Other = append(out.Other, it) // the approvals and messages are above, in full
		}
	}
	return team.JSONResult(out), nil
}

// ---- quotas and routing ----

// secGateway reads one of the gateway's read-only endpoints and returns
// its JSON; a list is cut to limit (0: whole).
func (svc *Svc) secGateway(path string, limit int) (mcpbus.Result, error) {
	if svc.gateway() == "" {
		return mcpbus.Text("This Hub has no quota gateway, so there are no quotas or routing to show."), nil
	}
	ctx, cancel := context.WithTimeout(svc.h.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(svc.gateway(), "/")+path, nil)
	if err != nil {
		return mcpbus.Result{}, err
	}
	client := svc.h.Options().HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return mcpbus.Errorf("the quota gateway did not answer: %v", err), nil
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return mcpbus.Errorf("the quota gateway answered HTTP %d: %s", res.StatusCode, team.Clip(string(body), 200)), nil
	}
	if limit > 0 {
		var rows []json.RawMessage
		if json.Unmarshal(body, &rows) == nil {
			more := 0
			if len(rows) > limit {
				more, rows = len(rows)-limit, rows[:limit]
			}
			return team.JSONResult(struct {
				Rows []json.RawMessage `json:"rows"`
				More int               `json:"more,omitempty"`
			}{rows, more}), nil
		}
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return mcpbus.Errorf("the quota gateway's answer is not JSON"), nil
	}
	return team.JSONResult(v), nil
}

// ---- deliverables ----

// SecDeliverable is one deliverable as list_deliverables shows it.
type SecDeliverable struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Type    string `json:"type"`
	Path    string `json:"path,omitempty"`
	URL     string `json:"url,omitempty"`
	Session string `json:"session,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Team    string `json:"team,omitempty"`
	Project string `json:"project,omitempty"`
	Device  string `json:"device,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Version int    `json:"version"`
	Updated string `json:"updated"`
}

func (svc *Svc) secDeliverables(self string, a secReadArgs) (mcpbus.Result, error) {
	f := store.DeliverableFilter{Show: "presented", Query: strings.TrimSpace(a.Query)}
	projects, _ := svc.h.Store().Projects()
	pname := map[string]string{}
	for _, p := range projects {
		pname[p.ID] = team.FirstNonEmpty(p.Name, filepath.Base(p.Repo))
	}
	if p := strings.TrimSpace(a.Project); p != "" {
		for _, x := range projects {
			if x.ID == p || strings.EqualFold(x.Name, p) || x.Repo == p {
				f.Project = x.ID
			}
		}
		if f.Project == "" {
			return mcpbus.Errorf("no project %q (see overview)", p), nil
		}
	}
	if a.Session != "" {
		x, err := svc.secTarget(self, a.Session)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		f.Session = x.ID
	}
	if t := strings.TrimSpace(a.Team); t != "" {
		for _, x := range svc.secTeams(self, t) {
			f.Team = x.ID
		}
		if f.Team == "" {
			return mcpbus.Errorf("no team %q (see list_teams)", t), nil
		}
	}
	list, err := svc.h.ListDeliverables(f)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	limit := clampLimit(a.Limit, 30, 100)
	out := []SecDeliverable{}
	for _, d := range list {
		if d.Session == self {
			continue
		}
		if len(out) >= limit {
			break
		}
		x := SecDeliverable{ID: d.ID, Title: team.FirstNonEmpty(d.Label, d.Title, filepath.Base(d.Path)), Type: d.Type, Path: d.Path, URL: d.URL,
			Session: d.Session, Agent: svc.h.NameOf(d.Session), Device: d.Device, Missing: d.Missing, Version: d.Latest,
			Project: pname[d.Project], Updated: d.Updated.Format(time.RFC3339)}
		if strings.HasPrefix(x.URL, "diff://") {
			x.URL = ""
		}
		if d.Team != "" {
			if t, err := svc.h.Store().Team(d.Team); err == nil {
				x.Team = team.FirstNonEmpty(t.Name, t.ID)
			}
		}
		out = append(out, x)
	}
	return team.JSONResult(out), nil
}

// ---- devices ----

// SecDevice is one machine as devices shows it.
type SecDevice struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	This     bool     `json:"hub,omitempty"`
	Online   bool     `json:"online"`
	Status   string   `json:"status"`
	Error    string   `json:"error,omitempty"`
	OS       string   `json:"os,omitempty"`
	Load     float64  `json:"load,omitempty"`
	MemUsed  float64  `json:"mem_used,omitempty"`
	LastSeen string   `json:"last_seen,omitempty"`
	Sessions int      `json:"live_sessions"`
	Agents   []string `json:"agents"`
}

// secDevices lists the machines the Hub can run agents on, each with the
// agents (every project, team and solo one) it runs.
func (svc *Svc) secDevices(self string) []SecDevice {
	f := svc.h.MachinesFunc()
	byName := map[string]*SecDevice{}
	var order []string
	put := func(m team.Machine) *SecDevice {
		name := team.NormDevice(m.Name)
		if d, ok := byName[name]; ok {
			return d
		}
		d := &SecDevice{Name: name, Kind: m.Kind, This: m.This, Online: m.Online, Status: m.Status, Error: m.Error,
			OS: strings.Trim(m.OS+"/"+m.Arch, "/"), Load: m.Load, MemUsed: m.MemUsed, Sessions: m.Sessions, Agents: []string{}}
		if !m.LastSeen.IsZero() {
			d.LastSeen = m.LastSeen.Format(time.RFC3339)
		}
		byName[name] = d
		order = append(order, name)
		return d
	}
	if f != nil {
		for _, m := range f() {
			put(m)
		}
	}
	if _, ok := byName["local"]; !ok {
		put(team.Machine{Name: "local", Kind: "hub", This: true, Online: true, Status: "online"})
	}
	for _, m := range svc.secAgents(self) {
		name := team.NormDevice(m.Node)
		d, ok := byName[name]
		if !ok {
			d = put(team.Machine{Name: name, Kind: "ssh", Status: "unknown"})
		}
		if agents.ProcessAlive(m.Status) && f == nil {
			d.Sessions++
		}
		d.Agents = append(d.Agents, fmt.Sprintf("%s (%s, %s)", team.FirstNonEmpty(svc.h.NameOf(m.ID), m.Title, m.ID), m.ID, m.Status))
	}
	out := make([]SecDevice, 0, len(order))
	for _, n := range order {
		d := byName[n]
		if len(d.Agents) > 30 {
			d.Agents = append(d.Agents[:30], fmt.Sprintf("…and %d more", len(d.Agents)-30))
		}
		out = append(out, *d)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].This != out[j].This {
			return out[i].This
		}
		return out[i].Name < out[j].Name
	})
	return out
}
