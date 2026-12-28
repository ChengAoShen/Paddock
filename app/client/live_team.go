package client

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/agents"
)

// The team layer on the live source: agentd's teams, trees, bus messages
// and deliverables (PLAN-旧版 (git history) §9) become the board's tasks, agents,
// sub-agents, team messages and deliverables.

type teamLayer struct {
	teams    []TeamStatus
	trees    map[string][]*TeamNode
	messages map[string][]BusMessage
	dlv      []TeamDeliverable
	err      error
	// hidden are the archived and deleted sessions: a sub-agent of the
	// tree among them (and what is under it) is left out, as members are
	// (withoutHidden)
	hidden map[string]bool
}

func (l *Live) readTeams(ctx context.Context) teamLayer {
	tl := teamLayer{trees: map[string][]*TeamNode{}, messages: map[string][]BusMessage{}}
	tl.teams, tl.err = l.agentd.Teams(ctx)
	if tl.err != nil {
		return tl
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, t := range tl.teams {
		if i >= 24 && (t.State == "done" || t.State == "idle" || t.State == "") {
			continue // the board shows the recent ones and every one at work; older stay in the store
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			tree, _ := l.agentd.TeamTree(ctx, t.ID)
			msgs, _ := l.agentd.TeamMessages(ctx, t.ID)
			mu.Lock()
			tl.trees[t.ID], tl.messages[t.ID] = tree, msgs
			mu.Unlock()
		}()
	}
	wg.Add(1)
	go func() { defer wg.Done(); tl.dlv, _ = l.agentd.Deliverables(ctx) }()
	wg.Wait()
	return tl
}

var templateFromTeam = map[string]string{"single": "solo", "lead_workers": "lead-workers", "versions": "variants", "executor_advisor": TemplateAdvised}
var templateToTeam = map[string]string{"solo": "single", "lead-workers": "lead_workers", "variants": "versions", TemplateAdvised: "executor_advisor"}

// applyTeams replaces the one-task-per-session view of team members with
// their teams, and adds sub-agents, messages and deliverables.
func (l *Live) applyTeams(w *Workspace, tl teamLayer, sessions []AgentdMeta, programs map[string]AgentdAgent) {
	meta := map[string]AgentdMeta{}
	for _, s := range sessions {
		meta[s.ID] = s
	}
	members := map[string]bool{}
	for _, t := range tl.teams {
		for _, m := range t.Members {
			members[m.ID] = true
		}
	}
	var tasks []Task
	for _, t := range w.Tasks {
		if !members[t.ID] {
			tasks = append(tasks, t)
		}
	}
	var agents []Agent
	for _, a := range w.Agents {
		if !members[a.ID] {
			agents = append(agents, a)
		}
	}
	icon := func(agent string) string {
		if p, ok := programs[agent]; ok && p.Icon != "" {
			return p.Icon
		}
		return IconFor(agent)
	}
	progName := func(agent string) string { return nonEmpty(programs[agent].Name, agent) }
	names := map[string]string{} // session → name, for deliverables

	var teamTasks []Task
	for _, t := range tl.teams {
		title := nonEmpty(t.Name, t.ID)
		pid := ""
		if t.TaskInfo != nil {
			title = nonEmpty(t.TaskInfo.Title, title)
		}
		inTeam := map[string]bool{}
		for _, m := range t.Members {
			inTeam[m.ID] = true
		}
		took := handedTo(t.Members)
		if m, repo := teamRepo(t, meta); repo != "" {
			sm := meta[m.ID]
			pid = "p:" + repo
			found := false
			for _, p := range w.Projects {
				found = found || p.ID == pid
			}
			if !found {
				w.Projects = append(w.Projects, Project{ID: pid, Name: filepath.Base(repo), Path: repo, Branch: m.Branch, Gone: sm.DirGone, Away: sm.DiskAway})
			}
		}
		for _, m := range t.Members {
			sm := meta[m.ID]
			st := mapStatus(nonEmpty(m.Live, m.Status))
			role := Role(nonEmpty(m.Role, "worker"))
			if m.ID == t.Lead {
				role = RoleLead
			}
			to := took[m.ID]
			if to.ID != "" && m.ID != t.Lead {
				role = RoleHistory // handed off: history, never a lead beside the current one
			}
			if strings.HasPrefix(string(role), "version") {
				role = RoleWorker
			}
			parent := ""
			if inTeam[m.Parent] {
				parent = m.Parent
			}
			activity := convTitle(m.Title)
			if role == RoleAdvisor {
				activity = "" // its title is its name
			}
			switch st {
			case StatusWaiting:
				activity = "Waiting for your approval"
			case StatusError:
				activity = nonEmpty(sm.Error, activity)
			}
			if sm.Outage != nil {
				activity = sm.Outage.Text()
			}
			if sm.Offline {
				activity = "Node " + sm.Node + " is offline"
			}
			name := nonEmpty(m.Name, string(role))
			if role == RoleAdvisor {
				name = roleWord(name)
			}
			names[m.ID] = name
			mode, until := modeOf(sm)
			agents = append(agents, Agent{ID: m.ID, TaskID: t.ID, ParentID: parent, Name: name, Role: role, Mode: mode, ModeUntil: until, PlanOver: planOver(sm),
				Program: m.Agent, ProgramName: progName(m.Agent), Icon: nonEmpty(sm.Icon, icon(m.Agent)),
				Model: nonEmpty(sm.Model, m.Model), ModelIcon: IconFor(nonEmpty(sm.Model, m.Model)), Device: l.machineName(nonEmpty(m.Machine, m.Device, sm.Node, "local")),
				Offline: sm.Offline || m.Offline, Effort: sm.Effort, Direct: sm.ID != "" && !sm.Gateway, Only: sm.Only,
				StartedAs: sm.SignIn.Name(), SignedInAs: sm.SignInNow.Name(), Status: st, Background: st == StatusIdle && sm.Background > 0, Activity: activity, Error: endError(nonEmpty(sm.Status, m.Live, m.Status), sm.Error), Branch: m.Branch, Dir: nonEmpty(m.Worktree, m.Dir), Worktree: m.Worktree != "", Turns: sm.Turns,
				TokensIn: m.Usage.InputTokens, TokensOut: m.Usage.OutputTokens, TokensCached: m.Usage.CachedTokens, TokensCacheWrite: m.Usage.CacheWriteTokens, CostUSD: m.Usage.USD(),
				ContextUsed: m.Usage.Used, ContextSize: m.Usage.Size, AutoCompact: sm.AutoCompact, View: viewOf(sm.View), Started: m.Created, Updated: m.Updated,
				HandedTo: to.ID, HandedToName: progName(to.Agent),
				Asleep: restingStop(st, nonEmpty(m.StopReason, sm.StopReason), historyOf(sm.History)), ReportStatus: m.ReportStatus, Merge: m.Merge, Outage: sm.Outage, Browser: sm.Browser, DelegatedBy: m.DelegatedBy,
				History: historyOf(sm.History), ReportSummary: m.ReportSummary, Step: m.Step})
		}
		// Sub-agents come from the tree.
		var walk func(parent string, ns []*TeamNode)
		walk = func(parent string, ns []*TeamNode) {
			for _, n := range ns {
				if tl.hidden[n.Session] {
					continue // archived or deleted, with what is under it
				}
				if n.Kind == "subagent" && subEnded(n.Status) {
					// a sub-agent its program ran is over: what it found is
					// in its card in the parent's conversation, and a row
					// for each one finished only piled up in the sidebar;
					// the Graph keeps it, faint, folded (graphkids.go)
					if !inTeam[n.Session] {
						inTeam[n.Session] = true
						w.EndedSubs = append(w.EndedSubs, Agent{ID: n.Session, TaskID: t.ID, ParentID: parent, Name: nonEmpty(n.Name, n.Title, "Sub-agent"),
							Role: RoleSubagent, Program: n.Agent, ProgramName: progName(n.Agent), Icon: icon(n.Agent), Model: n.Model,
							Status: mapSubStatus(n.Status), Activity: nonEmpty(n.Summary, n.Title, n.Report), Device: l.machine(), Ended: true,
							Started: t.Created, Updated: t.Updated})
					}
					continue
				}
				if n.Kind == "subagent" && !inTeam[n.Session] {
					inTeam[n.Session] = true
					agents = append(agents, Agent{ID: n.Session, TaskID: t.ID, ParentID: parent, Name: nonEmpty(n.Name, n.Title, "Sub-agent"),
						Role: RoleSubagent, Program: n.Agent, ProgramName: progName(n.Agent), Icon: icon(n.Agent), Model: n.Model,
						Status: mapSubStatus(n.Status), Activity: nonEmpty(n.Summary, n.Title, n.Report), Device: l.machine(),
						Started: t.Created, Updated: t.Updated})
				}
				walk(n.Session, n.Children)
			}
		}
		walk("", tl.trees[t.ID])

		task := Task{ID: t.ID, ProjectID: pid, Title: title, Template: nonEmpty(templateFromTeam[t.Template], t.Template),
			Lead: t.Lead, Created: t.Created, Updated: t.Updated}
		if t.TaskInfo != nil {
			task.Branch = t.TaskInfo.Branch
		}
		// the snapshot names it by its store task, the team's own id
		// without one (internal/team/snapshot.go); done is the team's status
		task.snapID, task.teamDone = nonEmpty(t.Task, t.ID), t.Status == "done"
		var set struct {
			Workflow  *WorkflowTag `json:"workflow"`
			AutoMerge *bool        `json:"auto_merge"`
		}
		if json.Unmarshal(t.Settings, &set) == nil {
			task.AutoMerge = set.AutoMerge
		}
		if set.Workflow != nil {
			wt := set.Workflow
			task.Badges, task.Workflow = wt.Badges, "r:"+wt.Run
			if wt.Schedule != "" {
				task.Workflow = "s:" + wt.Schedule
			} else if wt.Trigger != "" {
				task.Workflow = "t:" + wt.Trigger
			}
		}
		task.Machines = l.teamMachines(t.Machines)
		if t.Template == "lead_workers" {
			task.Planned = rosterOf(t.Settings, progName, icon)
		}
		task.Advisor = t.Advisor.task()
		task.Reviews = t.Reviews
		teamTasks = append(teamTasks, task)

		for _, m := range tl.messages[t.ID] {
			var ats []Attachment
			for _, a := range m.Attachments {
				ats = append(ats, Attachment{Hash: a.Hash, Mime: a.Mime})
			}
			w.Messages = append(w.Messages, TeamMessage{ID: strconv.FormatInt(m.ID, 10), TaskID: t.ID, From: m.From, To: m.To, Text: busText(m.Kind, m.Text), Time: m.Created, Kind: m.Kind, Report: reportOf(m.Kind, m.Text),
				Attachments: ats, FromDevice: l.machineName(m.FromDevice), ToDevice: l.machineName(m.ToDevice), CrossMachine: m.CrossMachine})
		}
	}
	w.Tasks = append(teamTasks, tasks...)
	w.Agents = agents
	// The teams come newest first, each its messages in order: the feed
	// reads one timeline.
	sort.SliceStable(w.Messages, func(i, j int) bool { return w.Messages[i].Time.Before(w.Messages[j].Time) })

	agentByID := map[string]Agent{}
	for _, a := range agents {
		agentByID[a.ID] = a
	}
	for _, d := range tl.dlv {
		// Older Hubs can still return automatic turn diffs.
		if d.Kind == "diff" && strings.HasPrefix(d.URL, "diff://") {
			continue
		}
		a := agentByID[d.Session]
		who := roleWord(nonEmpty(names[d.Session], a.Name, "Agent"))
		agentTitle := nonEmpty(d.Title, filepath.Base(d.Path), d.URL)
		dl := Deliverable{ID: d.ID, TaskID: nonEmpty(d.Team, a.TaskID), SessionID: d.Session, Agent: who,
			Icon: a.Icon, Title: nonEmpty(d.Label, agentTitle), Kind: deliverableKind(d.Kind, d.Path), Path: nonEmpty(d.Path, d.URL),
			Version: d.Latest, Created: d.Updated, Presented: d.Presented, Type: d.Type, Missing: d.Missing, Hidden: d.Hidden, EventID: d.EventID}
		if d.Label != "" {
			dl.AgentTitle = agentTitle
		}
		if d.Device != "" && d.Device != "local" {
			dl.Device = nonEmpty(a.Device, d.Device)
		}
		dl.Latest = d.Latest
		for _, v := range d.Versions {
			if v.N == d.Latest {
				dl.Mime, dl.Size = v.Mime, v.Size
			}
			dl.Versions = append(dl.Versions, DeliverableVersion{N: v.N, Time: v.Created, Size: v.Size, Mime: v.Mime, Source: v.Source})
		}
		if d.Kind == "url" {
			dl.Path = d.URL
		}
		w.Deliverables = append(w.Deliverables, dl)
	}
}

// teamRepo is the folder of a team's project and the member it is read
// from: its lead's first, else the first member's with one. A member's
// folder in one of Paddock's worktrees is its repository's (checkoutOf),
// as a conversation's own is: read as it was, each worktree made a
// project of its own, and the team was missing from its real project.
func teamRepo(t TeamStatus, meta map[string]AgentdMeta) (TeamMember, string) {
	of := func(m TeamMember) string {
		sm := meta[m.ID]
		if r := nonEmpty(m.Repo, sm.Repo); r != "" {
			return r
		}
		return checkoutOf(nonEmpty(m.Dir, sm.Dir))
	}
	for _, m := range t.Members {
		if m.ID == t.Lead {
			if r := of(m); r != "" {
				return m, r
			}
		}
	}
	for _, m := range t.Members {
		if r := of(m); r != "" {
			return m, r
		}
	}
	return TeamMember{}, ""
}

// subEnded: a sub-agent that is not running goes to EndedSubs, as before;
// one waiting for the person stays among the team's agents (矛盾 9,
// decided 2026-12-12).
func subEnded(status string) bool {
	st := agents.StateOf(agents.Signals{Sub: true, SubStatus: status})
	return st != agents.Running && st != agents.NeedsYou
}

// mapSubStatus is a sub-agent's status in the app's words, by the Hub's
// own table (agents.SubState).
func mapSubStatus(s string) Status {
	if st, ok := agents.SubState(s); ok {
		return statusOf(st)
	}
	return mapStatus(s)
}

func deliverableKind(k, path string) string {
	switch k {
	case "image", "pdf", "html", "markdown", "diff", "url", "video", "audio":
		return k
	}
	if m := mediaExt[strings.ToLower(filepath.Ext(path))]; m != "" {
		return m
	}
	return "code"
}

// createTeam starts a task as an agentd team.
func (l *Live) createTeam(ctx context.Context, t NewTask) (*Task, error) {
	tmpl := templateToTeam[t.Template]
	if tmpl == "" {
		tmpl = "lead_workers"
	}
	if len(t.Members) == 1 && tmpl != "executor_advisor" {
		tmpl = "single"
	}
	spec := func(m Member) TeamMemberSpec {
		// Each agent's own mode, Paddock's id (ask, edit, plan, bypass):
		// the Hub puts each program in its own mode for it, as a switch
		// in a running conversation does. An old page's Permission
		// still gives edit to an agent with none.
		mode := cmp.Or(hubMode(m.Mode), legacyMode(t.Permission))
		return TeamMemberSpec{Agent: m.Program, Model: m.Model, Role: string(m.Role), Mode: mode, Effort: m.Effort, Name: m.Name, Device: l.nodeName(m.Device)}
	}
	yes := true
	req := TeamCreate{Title: t.Title, Description: t.Prompt, Dir: t.ProjectPath, Template: tmpl, Lead: spec(t.Members[0]),
		Worktree: &yes, AutoApprove: t.Permission == "full-auto", Lang: Lang(), Base: strings.TrimSpace(t.Branch)}
	for _, m := range t.Members[1:] {
		req.Workers = append(req.Workers, spec(m))
	}
	switch {
	case t.Advisor != nil:
		req.Advisor = t.Advisor.wire()
	case tmpl == "executor_advisor":
		req.Advisor = DefaultAdvisorSpec().wire()
	}
	req.Review = t.Review
	for _, m := range t.Members {
		if m.Model != "" && !strings.HasPrefix(m.Model, "default") {
			req.Gateway = true
		}
	}
	if req.Title == "" {
		req.Title = firstLine(t.Prompt, 60) // none: the Hub calls it after the project
	}
	ts, err := l.agentd.CreateTeam(ctx, req)
	if err != nil {
		return nil, err
	}
	l.notify(Change{Kind: "workspace"})
	return &Task{ID: ts.ID, Title: req.Title, Status: StatusStarting, Template: t.Template, Lead: ts.Lead, Created: ts.Created, Updated: ts.Updated}, nil
}

// ── Conversation operations (TeamAPI) ──────────────────────

func (l *Live) Fork(ctx context.Context, id string, in ForkInput) (string, error) {
	body := map[string]any{"agent": in.Agent, "model": in.Model, "prompt": in.Prompt, "name": in.Name}
	if !in.At.IsZero() {
		body["at"] = in.At
	}
	if in.Start {
		body["start"] = true
	}
	if in.Role != "" {
		body["role"] = in.Role
	}
	r, err := l.agentd.Op(ctx, id, "fork", body)
	l.notify(Change{Kind: "workspace"})
	return r.Session, err
}

func (l *Live) Handoff(ctx context.Context, id string, in HandoffInput) (string, error) {
	r, err := l.agentd.Op(ctx, id, "handoff", map[string]any{"agent": in.Agent, "model": in.Model, "how": in.How, "note": in.Note})
	l.notify(Change{Kind: "workspace"})
	return r.Session, err
}

// Rewind undoes the last turn: back to before the latest user message.
func (l *Live) Rewind(ctx context.Context, id string) error {
	l.mu.Lock()
	var last Item
	if c := l.convs[id]; c != nil && !l.rawEvents {
		for _, it := range c.conv.Items() {
			if it.Seq > 0 {
				last = it
			}
		}
	}
	l.mu.Unlock()
	if last.Seq > 0 {
		return l.rewind(ctx, id, map[string]any{"seq": last.Seq, "at": last.Time})
	}
	msgs, err := l.agentd.SessionMessages(ctx, id)
	if err != nil {
		return err
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return l.rewind(ctx, id, map[string]any{"message": msgs[i].ID})
		}
	}
	return errors.New("nothing to undo")
}

// rewind asks the Hub to go back; its stream then takes the undone
// messages away. The older items read before are let go.
func (l *Live) rewind(ctx context.Context, id string, to map[string]any) error {
	_, err := l.agentd.Op(ctx, id, "rewind", to)
	l.mu.Lock()
	if l.older.id == id {
		l.older = olderCache{}
	}
	l.mu.Unlock()
	return err
}

// RewindTo rewinds to before the person's message it, named by its event.
// A Hub before 0.0.31 names no event: the message stored at that very time
// is the one, and with none there (it was taken back already) nothing is
// undone. The nearest before it once stood for it, and a second click
// undid the turn before.
func (l *Live) RewindTo(ctx context.Context, id string, it Item) error {
	l.mu.Lock()
	raw := l.rawEvents
	l.mu.Unlock()
	if it.Seq > 0 && !raw {
		return l.rewind(ctx, id, map[string]any{"seq": it.Seq, "at": it.Time})
	}
	msgs, err := l.agentd.SessionMessages(ctx, id)
	if err != nil {
		return err
	}
	pick := ""
	for _, m := range msgs {
		if m.Role == "user" && m.Created.Sub(it.Time).Abs() < 500*time.Millisecond {
			pick = m.ID
		}
	}
	if pick == "" {
		return errors.New("this message was already taken back")
	}
	return l.rewind(ctx, id, map[string]any{"message": pick})
}

func (l *Live) Merge(ctx context.Context, taskID string, sessions []string) (string, error) {
	r, err := l.agentd.Merge(ctx, taskID, sessions, "")
	return r.Session, err
}

func (l *Live) SendTeam(ctx context.Context, taskID, to, text string, files ...FileInput) error {
	var hashes []string
	for _, f := range files {
		b, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			return fmt.Errorf("%s: %v", f.Name, err)
		}
		at, err := l.agentd.Upload(ctx, b, FileMime(f.Name, b))
		if err != nil {
			return fmt.Errorf("%s: %v", f.Name, err)
		}
		hashes = append(hashes, at.Hash)
	}
	err := l.agentd.SendTeam(ctx, taskID, to, text, hashes...)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
	}
	return err
}

func (l *Live) StopTask(ctx context.Context, taskID string) error {
	if err := l.agentd.StopTeam(ctx, taskID); err != nil {
		// A solo task is a session.
		if err2 := l.agentd.Control(ctx, taskID, "stop"); err2 != nil {
			return fmt.Errorf("%v; %v", err, err2)
		}
	}
	return nil
}

// dropConv forgets a folded conversation, so the next read replays it.
func (l *Live) dropConv(id string) {
	l.mu.Lock()
	if c, ok := l.convs[id]; ok {
		c.stop()
		delete(l.convs, id)
	}
	if l.older.id == id {
		l.older = olderCache{}
	}
	l.mu.Unlock()
}

// machineName names a machine as the workspace does: the Hub ("local" on
// the wire, or nothing) by its machine's name, a node by its own.
func (l *Live) machineName(n string) string {
	if n == "" {
		return ""
	}
	if n == "local" {
		return l.machine()
	}
	return n
}

// teamMachines names the team's machines as the workspace does.
func (l *Live) teamMachines(ms []Machine) []Machine {
	out := make([]Machine, len(ms))
	for i, m := range ms {
		m.Name = l.machineName(m.Name)
		out[i] = m
	}
	return out
}

// roleWord is a name that is only a role's word ("lead") in the pages'
// language.
func roleWord(n string) string {
	if strings.EqualFold(n, "lead") {
		return Zh("Lead")
	}
	if n == "Advisor" { // the advisor's system name (internal/team advisor.go)
		return Zh("Advisor")
	}
	return n
}

// handedTo is, for each handed-off member, the member that took its work
// over: its parent once it is hand-off history (the Hub since 0.0.7), else
// a member below it that began as its hand-off (an older Hub's record).
func handedTo(members []TeamMember) map[string]TeamMember {
	byID := map[string]TeamMember{}
	for _, m := range members {
		byID[m.ID] = m
	}
	out := map[string]TeamMember{}
	for _, m := range members {
		if m.Status != "handed_off" && m.Role != string(RoleHistory) {
			continue
		}
		if p, ok := byID[m.Parent]; ok && m.Role == string(RoleHistory) {
			out[m.ID] = p
			continue
		}
		for _, x := range members {
			if x.Origin == "handoff" && x.Parent == m.ID {
				out[m.ID] = x
				break
			}
		}
	}
	// A conversation handed off twice went on in the last one: each
	// points there, not at history in between.
	for id, to := range out {
		for range 32 {
			next, ok := out[to.ID]
			if !ok || next.ID == id {
				break
			}
			to = next
		}
		out[id] = to
	}
	return out
}
