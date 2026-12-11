package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Team templates.
const (
	TemplateSingle   = "single"       // one agent
	TemplateLead     = "lead_workers" // a lead that delegates to workers
	TemplateVersions = "versions"     // N agents each do a version, the lead picks
	// TemplateAdvised is one fast executor with an advisor (advisor.go): a
	// strong model that reads and advises, never changes anything.
	TemplateAdvised = "executor_advisor"
)

// MemberSpec picks an agent program and model for a team member.
type MemberSpec struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// Effort is the reasoning effort, where the program offers it.
	Effort string `json:"effort,omitempty"`
	Name   string `json:"name,omitempty"`
	Role   string `json:"role,omitempty"`
	// Device is the machine to run on: a node's name, "auto" (by load) or
	// empty for this one; Dir is the project's checkout there (default the
	// same path as here).
	Device string `json:"device,omitempty"`
	Dir    string `json:"dir,omitempty"`
	// Brief is told to it before its first prompt (a draft's duty and
	// what it may do: drafts.go); never kept in a team's settings.
	Brief string `json:"-"`
}

// Settings are a team's defaults, kept with the team.
type Settings struct {
	Gateway     bool         `json:"gateway,omitempty"` // older teams; the gateway is the default
	Direct      bool         `json:"direct,omitempty"`  // agents bypass Paddock's gateway
	AutoApprove bool         `json:"auto_approve,omitempty"`
	Mode        string       `json:"mode,omitempty"`
	Roster      []MemberSpec `json:"roster,omitempty"` // suggested workers for delegate
	// Pool and Only are the way the team's first session reached its
	// models when the team was made around it (the quota pool, or its
	// vendor's own accounts): its teammates reach theirs the same way.
	// With none of Direct, Pool and Only, each agent's default decides.
	Pool bool   `json:"pool,omitempty"`
	Only string `json:"only,omitempty"`
	// Advisor is the team's advisor, when it has one (advisor.go).
	Advisor *AdvisorConfig `json:"advisor,omitempty"`
	// Reviews are the rules "when it reports done, X reviews" (review.go).
	Reviews []ReviewRule `json:"reviews,omitempty"`
	// AutoMerge: merge a member's branch into its lead's when it reports
	// done (automerge.go); nil follows the Hub's setting.
	AutoMerge *bool `json:"auto_merge,omitempty"`
}

// route makes req reach its models the way the team's settings say.
func (s Settings) route(req *agentd.CreateRequest) {
	switch {
	case s.Only != "":
		req.Follow(true, s.Only)
	case s.Direct:
		req.Follow(false, "")
	case s.Pool:
		req.Follow(true, "")
	}
}

// CreateTeamRequest starts a team for a task.
type CreateTeamRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"` // the task, as told to the lead
	Dir         string `json:"dir"`
	// Template is single, lead_workers or versions.
	Template string       `json:"template"`
	Lead     MemberSpec   `json:"lead"`
	Workers  []MemberSpec `json:"workers,omitempty"`
	// Worktree gives the lead its own worktree (default true in a repo).
	Worktree    *bool `json:"worktree,omitempty"`
	Gateway     bool  `json:"gateway,omitempty"` // ignored: the gateway is the default
	Direct      bool  `json:"direct,omitempty"`  // agents bypass Paddock's gateway
	AutoApprove bool  `json:"auto_approve,omitempty"`
	// Pool sends the team's agents through the quota pool even where an
	// agent's default is Direct; Only holds them to one vendor's own
	// accounts ("claude", "codex"), as agentd's CreateRequest has them.
	// With none of Direct, Pool and Only each agent's default decides.
	Pool bool   `json:"pool,omitempty"`
	Only string `json:"only,omitempty"`
	// Advisor adds an advisor to the team (advisor.go); the
	// executor_advisor template has one whether asked or not.
	Advisor *AdvisorSpec `json:"advisor,omitempty"`
	// Review is the rule "when done, X reviews, at most N rounds" on all
	// the team's working agents (review.go).
	Review *ReviewRuleSpec `json:"review,omitempty"`
	// Lang is the language of the app that asks ("zh", "en"): the lead's
	// default name is in it (leadName).
	Lang string `json:"lang,omitempty"`
}

// way is the request's one way to the models: Only before Direct before
// Pool, as Settings.route reads them.
func (req CreateTeamRequest) way() (direct, pool bool, only string) {
	switch {
	case req.Only != "":
		return false, false, req.Only
	case req.Direct:
		return true, false, ""
	}
	return false, req.Pool, ""
}

// TeamStatus is a team as the board shows it.
type TeamStatus struct {
	store.Team
	TaskInfo     *store.Task   `json:"task_info,omitempty"`
	State        string        `json:"state"` // working, waiting, attention, done, idle
	Members      []MemberState `json:"members"`
	Messages     int           `json:"messages"`
	UnreadForYou int           `json:"unread_for_you"`
	Deliverables int           `json:"deliverables"`
	Approvals    int           `json:"approvals"`
	// Machines are the Hub and the machines the members run on.
	Machines []Machine `json:"machines"`
	// Advisor is the team's advisor, when it has one: its conversation is
	// among Members too (role "advisor"), never counted as a teammate.
	Advisor *AdvisorStatus `json:"advisor,omitempty"`
	// Reviews are its review rules (review.go).
	Reviews []ReviewRule `json:"reviews,omitempty"`
	// Accepted is when the person accepted the finished task (accept.go);
	// absent while it is not.
	Accepted *time.Time `json:"accepted,omitempty"`
}

// MemberState is one member on the board.
type MemberState struct {
	store.Session
	Live      string      `json:"live_status"`
	Approvals int         `json:"approvals,omitempty"`
	Usage     store.Usage `json:"usage"`
	Subagents int         `json:"subagents,omitempty"`
	// Machine is the machine the member runs on ("local" is the Hub) and
	// Offline is set while that machine is disconnected.
	Machine string `json:"machine"`
	Offline bool   `json:"offline,omitempty"`
	// StopReason is "idle" when Paddock stopped it after it was idle a
	// while (reclaim.go): finished and asleep, not broken.
	StopReason string `json:"stop_reason,omitempty"`
	// Merge is what auto-merge did with its branch (automerge.go).
	Merge *MergeRecord `json:"merge,omitempty"`
	// Step is the title of its latest tool call (what it is doing now,
	// in the program's words; never its prompt), "" before any.
	Step string `json:"step,omitempty"`
}

func (h *Hub) settings(team string) Settings {
	var s Settings
	if t, err := h.db.Team(team); err == nil {
		_ = json.Unmarshal(t.Settings, &s)
	}
	return s
}

// ensureTeam puts a session that is in no team into a new single-agent
// team as its lead (so it can delegate and message).
func (h *Hub) ensureTeam(me store.Session) store.Session {
	if me.Team != "" {
		return me
	}
	meta, _ := h.m.Session(me.ID)
	task, _ := h.db.CreateTask(store.Task{Title: firstNonEmpty(me.Title, "Task of "+me.ID), Branch: me.Branch, Status: "open"})
	if me.Repo != "" {
		if p, err := h.db.ProjectFor(me.Repo); err == nil {
			task.Project = p.ID
		}
	}
	set, _ := json.Marshal(Settings{Direct: !meta.Gateway, Pool: meta.Gateway && meta.Only == "", Only: meta.Only,
		AutoApprove: meta.AutoApprove, Mode: meta.Mode})
	t, err := h.db.CreateTeam(store.Team{Task: task.ID, Template: TemplateSingle, Lead: me.ID, Settings: set})
	if err != nil {
		return me
	}
	// a conversation made a team on its own (it delegated): its lead is
	// named in the language the person writes to it in
	hist, _ := h.db.Messages(me.ID)
	lang := langOf(hist)
	me, _ = h.db.UpdateSession(me.ID, func(x *store.Session) {
		x.Team, x.Role = t.ID, "lead"
		if x.Name == "" {
			x.Name, x.NameSource = defaultLeadName(lang), store.NameSystem
		}
	})
	h.teamEvent(t.ID, "member", me)
	return me
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// spawn creates an agentd session and links it in the store before any
// of its events are imported; then queues its first prompt (so context
// set here is in place for it).
type spawnReq struct {
	create   agentd.CreateRequest
	row      store.Session // team, parent, role, name, origin, forked_from
	prefix   string        // context sent before the first prompt
	prompt   string        // first prompt ("" for none)
	copyFrom string        // message whose chain becomes the session's history
	strip    bool          // strip vendor-bound reasoning from that history
}

func (h *Hub) spawn(ctx context.Context, r spawnReq) (store.Session, agentd.Meta, error) {
	h.hold.Lock()
	r.create.Prompt = nil
	meta, err := h.m.Create(ctx, r.create)
	if err != nil {
		h.hold.Unlock()
		return store.Session{}, meta, err
	}
	row, err := h.db.UpdateSession(meta.ID, func(x *store.Session) {
		fromMeta(x, meta)
		x.Team, x.Parent, x.Role, x.Name, x.Origin, x.ForkedFrom = r.row.Team, r.row.Parent, r.row.Role, r.row.Name, r.row.Origin, r.row.ForkedFrom
		x.NameSource, x.DelegatedBy, x.TaskText = r.row.NameSource, r.row.DelegatedBy, r.row.TaskText
		if r.row.Title != "" {
			x.Title = r.row.Title
		}
		if x.Model == "" {
			x.Model = r.create.Model
		}
	})
	if err == nil && r.copyFrom != "" {
		if _, err = h.db.CopyChain(r.copyFrom, meta.ID, r.strip); err == nil {
			row, err = h.db.Session(meta.ID)
		}
	}
	if r.prefix != "" {
		h.addPrefix(meta.ID, r.prefix)
	}
	h.hold.Unlock()
	if err != nil {
		return row, meta, err
	}
	h.teamEvent(row.Team, "member", row)
	if r.prompt != "" {
		if err := h.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: r.prompt}); err != nil {
			return row, meta, err
		}
	}
	return row, meta, nil
}

// CreateTeam starts a team for a task from a template.
func (h *Hub) CreateTeam(ctx context.Context, req CreateTeamRequest) (TeamStatus, error) {
	// A single agent may start with nothing to do: it opens idle, for the
	// person to talk to. Any other team needs the task told to its lead.
	alone := strings.TrimSpace(req.Description) == "" && len(req.Workers) == 0 && (req.Template == "" || req.Template == TemplateSingle || req.Template == TemplateAdvised)
	// A lead with workers may start with nothing to do too: it opens idle,
	// its team's instructions told with the person's first message. Only
	// versions need the task now: each version is started on it.
	idleLead := strings.TrimSpace(req.Description) == "" && req.Template == TemplateLead
	if strings.TrimSpace(req.Description) == "" && !alone && !idleLead {
		return TeamStatus{}, errors.New("describe the task")
	}
	if req.Lead.Agent == "" {
		req.Lead.Agent = "claude"
	}
	if req.Template == "" {
		req.Template = TemplateSingle
		if len(req.Workers) > 0 {
			req.Template = TemplateLead
		}
	}
	switch req.Template {
	case TemplateSingle, TemplateLead:
	case TemplateVersions:
		if len(req.Workers) < 2 {
			return TeamStatus{}, errors.New("the versions template needs at least two workers")
		}
	case TemplateAdvised:
		if req.Advisor == nil {
			req.Advisor = &AdvisorSpec{} // the defaults: the lead's program, its strongest model
		}
	default:
		return TeamStatus{}, fmt.Errorf("unknown template %q (single, lead_workers, versions, executor_advisor)", req.Template)
	}
	dir := req.Dir
	if dir == "" {
		dir = "."
	}
	repo, isRepo := "", false
	if req.Lead.Device == "" {
		req.Lead.Device = h.m.DefaultDevice(req.Lead.Agent)
	}
	remoteLead := !agentd.IsLocalNode(req.Lead.Device)
	if remoteLead {
		// The directory is on the lead's machine; agentd there checks it.
		// Without one, the project of the directory here is looked up (or
		// cloned) there.
		dir = req.Lead.Dir
		if dir == "" {
			mapped, err := h.localCheckoutOn(ctx, firstNonEmpty(req.Dir, "."), req.Lead.Device)
			if err != nil {
				return TeamStatus{}, err
			}
			dir = mapped
		}
	} else {
		// The folder is read first within a few seconds: one macOS holds
		// while it asks at this machine would leave git (and the device
		// that asked) waiting for ever.
		if abs, err := filepath.Abs(dir); err == nil {
			if err := agentd.CheckDirSoon(abs); err != nil {
				return TeamStatus{}, err
			}
		}
		if top, err := worktree.Root(dir); err == nil {
			repo, isRepo = top, true
		}
	}
	wt := isRepo || remoteLead
	if req.Worktree != nil {
		wt = *req.Worktree && (isRepo || remoteLead)
	}
	title := firstNonEmpty(req.Title, firstLine(req.Description, 80), filepath.Base(firstNonEmpty(repo, dir)))
	// With no first message the session has no title yet: agentd names it
	// from the first one, and the task is called after the project till then.
	sessionTitle := title
	if alone || idleLead {
		sessionTitle = ""
	}
	task := store.Task{Title: title, Description: req.Description}
	if isRepo {
		main, err := worktree.MainRoot(repo)
		if err != nil {
			main = repo
		}
		p, err := h.db.ProjectForCheckout("local", main, worktree.RemoteURL(main), "session")
		if err != nil {
			return TeamStatus{}, err
		}
		task.Project = p.ID
	}
	task, err := h.db.CreateTask(task)
	if err != nil {
		return TeamStatus{}, err
	}
	direct, pool, only := req.way()
	set := Settings{Direct: direct, Pool: pool, Only: only, AutoApprove: req.AutoApprove, Mode: req.Lead.Mode, Roster: req.Workers}
	sb, _ := json.Marshal(set)
	t, err := h.db.CreateTeam(store.Team{Task: task.ID, Name: title, Template: req.Template, Settings: sb})
	if err != nil {
		return TeamStatus{}, err
	}
	leadName, leadSource := normName(req.Lead.Name), store.NameUser
	if leadName == "" {
		leadName, leadSource = defaultLeadName(req.Lang), store.NameSystem
	}
	lead, leadMeta, err := h.spawn(ctx, spawnReq{
		create: agentd.CreateRequest{Agent: req.Lead.Agent, Dir: dir, Worktree: wt, Model: req.Lead.Model, Mode: req.Lead.Mode,
			Direct: direct, Pool: pool, Only: only, AutoApprove: req.AutoApprove, Title: sessionTitle, Node: req.Lead.Device},
		row: store.Session{Team: t.ID, Role: "lead", Name: leadName, Origin: "team", NameSource: leadSource, DelegatedBy: store.ToHuman,
			TaskText: req.Description},
		prefix: req.Lead.Brief,
	})
	if err != nil {
		h.dropTeam(t.ID) // a start that failed leaves no empty team behind
		return TeamStatus{}, err
	}
	_, _ = h.db.UpdateTeam(t.ID, func(x *store.Team) { x.Lead = lead.ID })
	_ = h.db.UpdateTask(task.ID, "running", leadMeta.Branch)
	if req.Advisor != nil {
		c, err := h.startAdvisor(ctx, t.ID, lead, newAdvisorConfig(*req.Advisor))
		if err != nil {
			return TeamStatus{}, fmt.Errorf("the advisor: %w", err)
		}
		if err := h.putAdvisor(t.ID, &c); err != nil {
			return TeamStatus{}, err
		}
	}
	if req.Review != nil && !req.Review.By.Self {
		if err := h.putRule(t.ID, req.Review.rule("")); err != nil {
			return TeamStatus{}, err
		}
	}
	h.teamEvent(t.ID, "team", map[string]string{"status": "active", "template": req.Template})

	var prompt string
	switch req.Template {
	case TemplateSingle, TemplateAdvised:
		if alone {
			if c, ok := h.advisorOf(t.ID); ok {
				h.addPrefix(lead.ID, "[Paddock team] "+executorPrompt(lead, c)) // told with the person's first message
			}
			return h.TeamStatus(t.ID) // idle: nothing is sent to the agent
		}
		prompt = req.Description
		if c, ok := h.advisorOf(t.ID); ok {
			prompt = executorPrompt(lead, c) + "\n\n## Task\n\n" + req.Description
		}
	case TemplateLead:
		if idleLead {
			h.addPrefix(lead.ID, "[Paddock team] "+h.withAdvisorNote(t.ID, h.leadPrompt(lead, req)))
			return h.TeamStatus(t.ID) // idle: the person's first message is the task
		}
		prompt = h.leadPrompt(lead, req) + "\n\n## Task\n\n" + req.Description
	case TemplateVersions:
		var vs []store.Session
		for i, w := range req.Workers {
			nm := workerName{By: store.ToHuman}
			if normName(w.Name) != "" {
				nm.Name, nm.Source = h.uniqueName(t.ID, w.Name), store.NameUser
			} else {
				nm.Name, nm.Source = fallbackName(h.takenNames(store.Session{Team: t.ID}, ""), req.Lang), store.NameFallback
			}
			x, _, err := h.spawnWorker(ctx, lead, t.ID, w, nm, firstNonEmpty(w.Role, fmt.Sprintf("version %d", i+1)), req.Description, "versions")
			if err != nil {
				return TeamStatus{}, fmt.Errorf("worker %s: %w", nm.Name, err)
			}
			if nm.Source == store.NameFallback {
				h.autoName(x.ID, req.Description)
			}
			vs = append(vs, x)
		}
		prompt = h.versionsLeadPrompt(lead, vs) + "\n\n## Task\n\n" + req.Description
	}
	if req.Template == TemplateLead || req.Template == TemplateVersions {
		prompt = h.withAdvisorNote(t.ID, prompt)
	}
	if err := h.m.Prompt(ctx, lead.ID, agentd.PromptRequest{Text: prompt}); err != nil {
		return TeamStatus{}, err
	}
	return h.TeamStatus(t.ID)
}

func (h *Hub) agentList() string {
	var ids []string
	for _, a := range h.m.Agents() {
		if a.Installed {
			ids = append(ids, a.ID)
		}
	}
	return strings.Join(ids, ", ")
}

// busToolNames says once how the bus tools are named: through the quota
// pool Claude Code defers MCP tools behind its tool search, and an agent
// told only a bare name calls it and fails.
const busToolNames = "The tools are on the `paddock` MCP server: in Claude Code they are named `mcp__paddock__<tool>` (load them with tool search if they are not listed yet); other agents show them as `paddock` tools."

func (h *Hub) leadPrompt(lead store.Session, req CreateTeamRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q, the lead of a Paddock agent team. Your teammates are AI coding agents, possibly from other vendors, each working in its own git worktree.\n", lead.Name)
	b.WriteString(busToolNames + " Use them:\n")
	b.WriteString("- delegate(task, agent?, model?, name?, role?) hands a well-described sub-task to a new teammate (it starts in a worktree branched from your current files);\n")
	b.WriteString("- send_message / read_inbox / wait_for_message to coordinate (\"you\" is the person supervising);\n")
	b.WriteString("- list_teammates to see who is doing what; present to show finished files to the person.\n")
	b.WriteString("Workers report back to you when they are done; you will also be prompted when messages arrive. Split the work, delegate the parts, then review and merge their branches into yours (git merge or cherry-pick). Finish with report(status=\"done\", summary).\n")
	if len(req.Workers) > 0 {
		b.WriteString("Suggested teammates (agent / model): ")
		for i, w := range req.Workers {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(firstNonEmpty(w.Name, w.Role, w.Agent) + " = " + w.Agent)
			if w.Model != "" {
				b.WriteString(" / " + w.Model)
			}
		}
		b.WriteString("\n")
	}
	if l := h.agentList(); l != "" {
		fmt.Fprintf(&b, "Agent programs available on this machine: %s.\n", l)
	}
	return b.String()
}

func (h *Hub) versionsLeadPrompt(lead store.Session, vs []store.Session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q, the lead of a Paddock agent team. %d agents are each doing their own version of the task below, independently, in their own git worktrees:\n", lead.Name, len(vs))
	for _, v := range vs {
		fmt.Fprintf(&b, "- %s (%s", v.Name, v.Agent)
		if v.Model != "" {
			b.WriteString(" / " + v.Model)
		}
		fmt.Fprintf(&b, "): branch %s, worktree %s\n", v.Branch, v.Worktree)
	}
	b.WriteString(busToolNames + " Wait for their reports with wait_for_message (they report when done). Then compare the versions (e.g. `git diff HEAD...<branch>` and by reading their worktrees), pick the best one (or combine the best parts), merge it into your branch, and finish with report(status=\"done\", summary) explaining your choice. Do not do the task yourself before the versions arrive.")
	return b.String()
}

// idleWorkerNote is what a teammate started with no task is told with the
// first message it gets: its place on the team and the bus.
func idleWorkerNote(me, lead store.Session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q", me.Name)
	if me.Role != "" {
		fmt.Fprintf(&b, " (%s)", me.Role)
	}
	fmt.Fprintf(&b, " on a Paddock agent team, working under %q; you have no task yet: the next message is it.", lead.Name)
	if me.Branch != "" {
		fmt.Fprintf(&b, " You work in your own git worktree on branch %s.", me.Branch)
	}
	b.WriteString(" " + busToolNames + " Use them to coordinate: list_teammates, send_message (to a teammate's name, or \"you\" for the person supervising), read_inbox / wait_for_message.")
	b.WriteString(" When you finish a task, commit your work on your branch if you can and call report(status=\"done\", summary=...).")
	return b.String()
}

func workerPrompt(me, lead store.Session, task string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q", me.Name)
	if me.Role != "" {
		fmt.Fprintf(&b, " (%s)", me.Role)
	}
	fmt.Fprintf(&b, " on a Paddock agent team; %q gave you the task below.", lead.Name)
	if me.Branch != "" {
		fmt.Fprintf(&b, " You work in your own git worktree on branch %s.", me.Branch)
	}
	b.WriteString(" " + busToolNames + " Use them to coordinate: list_teammates, send_message (to a teammate's name, or \"you\" for the person supervising), read_inbox / wait_for_message.")
	b.WriteString(" When you finish, commit your work on your branch if you can and call report(status=\"done\", summary=...) — that is how the lead learns you are done. If you are stuck, report(status=\"blocked\", ...).\n\n## Task\n\n")
	b.WriteString(task)
	return b.String()
}

// DelegateRequest is a delegate call (from an agent or the board).
type DelegateRequest struct {
	Task  string `json:"task"`
	To    string `json:"to,omitempty"`
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Mode and Effort are the new teammate's (the team's mode when empty,
	// and the program's own effort).
	Mode   string `json:"mode,omitempty"`
	Effort string `json:"effort,omitempty"`
	Device string `json:"device,omitempty"`
	// Dir is the project's checkout on Device (default the delegator's
	// repository path).
	Dir string `json:"dir,omitempty"`
	// Name is the new teammate's name: a 2-6 character role name like
	// 后端, 测试 or 代码审查 (see names.go); without one it is generated
	// from the task.
	Name string `json:"name,omitempty"`
	Role string `json:"role,omitempty"`
	// Parent is the agent of the team the new one works under and reports
	// to (POST /v1/sessions/{id}/delegate; default the team's lead).
	Parent string `json:"parent,omitempty"`

	Keep bool `json:"keep,omitempty"`

	byUser bool // the person delegated (the team API): Name is theirs
}

func (h *Hub) delegate(ctx context.Context, me store.Session, r DelegateRequest) (mcpbus.Result, error) {
	if strings.TrimSpace(r.Task) == "" {
		return mcpbus.Errorf("describe the task"), nil
	}
	me = h.ensureTeam(me)
	if r.To != "" {
		recips, target, err := h.resolve(me, r.To)
		if err != nil || target == store.ToHuman || target == store.ToAll {
			if err == nil {
				err = errors.New("delegate to one teammate")
			}
			return mcpbus.Errorf("%v", err), nil
		}
		if err := h.prepareDelegation(ctx, target); err != nil {
			return mcpbus.Errorf("cannot resume %s: %v", h.nameOf(target), err), nil
		}
		if _, err := h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: target, Kind: "task", Text: r.Task}, recips); err != nil {
			return mcpbus.Result{}, err
		}
		return mcpbus.Text(fmt.Sprintf("Task sent to %s; they will report back to you.", h.nameOf(target))), nil
	}
	spec := MemberSpec{Agent: r.Agent, Model: r.Model, Mode: r.Mode, Effort: r.Effort, Name: r.Name, Role: r.Role, Device: r.Device, Dir: r.Dir}
	if spec.Agent == "" {
		// The team's roster suggests one; else the same program as me.
		spec = fromRoster(h.settings(me.Team).Roster, spec, r.Role, r.Name)
		if spec.Agent == "" {
			spec.Agent = me.Agent
		}
	}
	if spec.Mode == "" {
		// The mode the person gave this program's row when the team was
		// made (else the lead's, in spawnWorker).
		for _, w := range h.settings(me.Team).Roster {
			if w.Agent == spec.Agent && w.Mode != "" {
				spec.Mode = w.Mode
				break
			}
		}
	}
	if _, ok := findAgent(h.m.Agents(), spec.Agent); !ok && agentd.IsLocalNode(spec.Device) {
		return mcpbus.Errorf("unknown agent %q (available: %s)", spec.Agent, h.agentList()), nil
	}
	nm, auto := h.delegateName(me, r)
	origin := "delegate"
	if !r.Keep && !r.byUser {
		origin = originDelegateOnce
	}
	x, meta, err := h.spawnWorker(ctx, me, me.Team, spec, nm, firstNonEmpty(r.Role, "worker"), r.Task, origin)
	if err != nil {
		return mcpbus.Errorf("could not start %s: %v", spec.Agent, err), nil
	}
	if auto {
		h.autoName(x.ID, r.Task)
	}
	return jsonResult(map[string]any{"started": x.Name, "session": x.ID, "agent": x.Agent, "model": x.Model,
		"branch": meta.Branch, "worktree": meta.Worktree, "device": x.Device,
		"note": "It works on its own and reports back to you (you will be prompted, or use wait_for_message)."}), nil
}

// fromRoster fills a delegation that names no program from the roster's
// row for that role or name: the first that matches, its program and its
// model together. (Going on through the rows left one row's model on a
// later row's program.) A model the delegator named was named without a
// program, so it is for its own: it stays only when the row's program is
// that one or the row has none.
func fromRoster(roster []MemberSpec, spec MemberSpec, role, name string) MemberSpec {
	for _, w := range roster {
		if w.Agent == "" || !(role != "" && strings.EqualFold(w.Role, role) || name != "" && strings.EqualFold(w.Name, name)) {
			continue
		}
		spec.Agent, spec.Model = w.Agent, firstNonEmpty(w.Model, spec.Model)
		spec.Device, spec.Dir = firstNonEmpty(spec.Device, w.Device), firstNonEmpty(spec.Dir, w.Dir)
		break
	}
	return spec
}

// prepareDelegation starts a stopped member and waits for its adapter so
// a startup failure is reported to the delegator before storing the task.
func (h *Hub) prepareDelegation(ctx context.Context, id string) error {
	h.memberMu.Lock()
	meta, err := h.m.Session(id)
	restarting := err == nil && !meta.Offline && meta.Status == agentd.StatusStopped && meta.StopReason == agentd.StopIdle
	if err == nil && !meta.Offline {
		switch {
		case meta.Status == agentd.StatusStopped && !restarting:
			err = errors.New("the conversation was stopped by the person")
		case meta.Status == agentd.StatusExited || meta.Status == agentd.StatusError:
			err = errors.New(firstNonEmpty(meta.Error, "the conversation has ended"))
		default:
			_, err = h.db.UpdateSession(id, func(x *store.Session) {
				if x.Origin == originDelegateOnce {
					x.ReportStatus, x.ReportSummary = "", ""
				}
			})
		}
	}
	if err == nil && restarting {
		meta, err = h.m.Resume(ctx, id)
	}
	h.memberMu.Unlock()
	if err != nil {
		return err
	}
	if meta.Offline {
		return errors.New("the member's machine is offline")
	}
	if !restarting && meta.Status != agentd.StatusStarting {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		switch meta.Status {
		case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
			return errors.New(firstNonEmpty(meta.Error, "the session stopped during startup"))
		case agentd.StatusStarting:
		default:
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the agent to start: %w", ctx.Err())
		case <-tick.C:
			meta, err = h.m.Session(id)
			if err != nil {
				return err
			}
			if meta.Offline {
				return errors.New("the member's machine went offline")
			}
		}
	}
}

func findAgent(list []agentd.Agent, id string) (agentd.Agent, bool) {
	for _, a := range list {
		if a.ID == id {
			return a, true
		}
	}
	return agentd.Agent{}, false
}

// spawnWorker starts a teammate for parent with task, in a worktree made
// from parent's current files.
func (h *Hub) spawnWorker(ctx context.Context, parent store.Session, team string, spec MemberSpec, nm workerName, role, task, origin string) (store.Session, agentd.Meta, error) {
	name := nm.Name
	set := h.settings(team)
	// Worktrees go under the main repository, not inside the parent's.
	dir, wt, base := firstNonEmpty(parent.Repo, parent.Dir), false, ""
	if spec.Device == "" && !remote(parent) {
		spec.Device = h.m.DefaultDevice(spec.Agent)
	}
	if !agentd.IsLocalNode(spec.Device) || remote(parent) {
		return h.spawnElsewhere(ctx, parent, team, spec, set, nm, role, task, origin)
	}
	// A read-only member works in the repository itself, in plan mode.
	mode, ro := readOnlyMode(role, firstNonEmpty(spec.Mode, set.Mode))
	if dir != "" && worktree.IsRepo(dir) && !ro {
		wt = true
		if cp, err := h.snapshot(parent, "delegate to "+name); err == nil {
			base = cp.Commit
		}
	}
	if dir == "" {
		return store.Session{}, agentd.Meta{}, errors.New("the delegating session has no directory")
	}
	create := agentd.CreateRequest{Agent: spec.Agent, Dir: dir, Worktree: wt, Base: base, Model: spec.Model, Effort: spec.Effort, Node: "local",
		Mode: mode, AutoApprove: set.AutoApprove,
		Title: name + ": " + firstLine(taskLine(task), 60)}
	set.route(&create)
	row, meta, err := h.spawn(ctx, spawnReq{
		create: create,
		row: store.Session{Team: team, Parent: parent.ID, Role: role, Name: name, Origin: origin, NameSource: nm.Source,
			DelegatedBy: nm.By, TaskText: task},
		prefix: spec.Brief,
	})
	if err != nil {
		return row, meta, err
	}
	return row, meta, h.firstPrompt(ctx, row, parent, team, task)
}

// firstPrompt gives a new teammate its task; with none (a draft launched
// without one: drafts.go) it waits idle, told who it works for with the
// first message it gets.
func (h *Hub) firstPrompt(ctx context.Context, x, parent store.Session, team, task string) error {
	if strings.TrimSpace(task) == "" {
		h.addPrefix(x.ID, "[Paddock team] "+h.withAdvisorNote(team, idleWorkerNote(x, parent)))
		return nil
	}
	return h.m.Prompt(ctx, x.ID, agentd.PromptRequest{Text: h.withAdvisorNote(team, workerPrompt(x, parent, task))})
}

// spawnElsewhere starts a teammate when it or its parent runs on another
// machine. The project's checkout there is spec.Dir, else the parent's
// repository path; files do not cross machines (work is delivered on git
// branches), so the worktree branches from that checkout's HEAD.
func (h *Hub) spawnElsewhere(ctx context.Context, parent store.Session, team string, spec MemberSpec, set Settings, nm workerName, role, task, origin string) (store.Session, agentd.Meta, error) {
	name := nm.Name
	// No device: the delegator's own machine. "local" is the Hub.
	node := spec.Device
	if node == "" && remote(parent) {
		node = parent.Device
	}
	if node == "auto" {
		picked, err := h.m.PickNode(node, spec.Agent)
		if err != nil {
			return store.Session{}, agentd.Meta{}, err
		}
		node = picked
	}
	if agentd.IsLocalNode(node) {
		node = "local" // explicit: not the agent's default device
	}
	dir := spec.Dir
	if dir == "" {
		// The project's checkout on that machine (cloned there if it has
		// none), else the delegator's own path when it is the same machine.
		if path, remoteURL, err := h.repoOf(ctx, parent.ID); err == nil {
			if dir, err = h.checkoutOn(ctx, device(parent), path, remoteURL, node); err != nil {
				return store.Session{}, agentd.Meta{}, err
			}
		} else if normDevice(node) == device(parent) {
			dir = firstNonEmpty(parent.Repo, parent.Dir)
		}
	}
	if dir == "" {
		return store.Session{}, agentd.Meta{}, errors.New("give the project's directory on that device (dir)")
	}
	mode, ro := readOnlyMode(role, firstNonEmpty(spec.Mode, set.Mode))
	create := agentd.CreateRequest{Agent: spec.Agent, Dir: dir, Worktree: !ro, Model: spec.Model, Effort: spec.Effort, Node: node,
		Mode: mode, AutoApprove: set.AutoApprove,
		Title: name + ": " + firstLine(taskLine(task), 60)}
	set.route(&create) // the node is told the way, not left to its own defaults
	row := store.Session{Team: team, Parent: parent.ID, Role: role, Name: name, Origin: origin, NameSource: nm.Source,
		DelegatedBy: nm.By, TaskText: task}
	x, meta, err := h.spawn(ctx, spawnReq{create: create, row: row, prefix: spec.Brief})
	if err != nil && strings.Contains(err.Error(), "not in a git repository") {
		create.Worktree = false
		x, meta, err = h.spawn(ctx, spawnReq{create: create, row: row, prefix: spec.Brief})
	}
	if err != nil {
		return x, meta, err
	}
	return x, meta, h.firstPrompt(ctx, x, parent, team, task)
}

// snapshot checkpoints a session's working tree now, on the machine that
// runs it (announced like the checkpoints agentd takes before turns).
func (h *Hub) snapshot(x store.Session, msg string) (worktree.Checkpoint, error) {
	res, err := h.m.Snapshot(context.Background(), x.ID, msg)
	return res.Checkpoint, err
}

// inRepo reports whether a session works in a git repository, on the
// machine that runs it.
func (h *Hub) inRepo(id string, meta agentd.Meta) bool {
	if meta.Node == "" {
		return worktree.IsRepo(meta.Dir)
	}
	g, err := h.m.Git(context.Background(), id)
	return err == nil && g.Repo
}

// TeamStatus describes a team for the board.
func (h *Hub) TeamStatus(id string) (TeamStatus, error) {
	h.migrateReviews(id)
	t, err := h.db.Team(id)
	if err != nil {
		return TeamStatus{}, fmt.Errorf("no team %s", id)
	}
	ts := TeamStatus{Team: t, Members: []MemberState{}, Reviews: h.settings(id).Reviews}
	if task, err := h.db.Task(t.Task); err == nil {
		ts.TaskInfo = &task
	}
	approvals := map[string]int{}
	for _, a := range h.m.Approvals() {
		approvals[a.Session]++
	}
	all, _ := h.db.TeamSessions(id)
	subs := map[string]int{}
	for _, x := range all {
		if x.Kind == store.KindSubagent {
			subs[x.Parent]++
		}
	}
	running, waiting, attention, done := 0, 0, 0, 0
	adv, hasAdv := h.advisorOf(id)
	if hasAdv {
		ts.Advisor = h.advisorStatus(id, adv)
	}
	for _, x := range all {
		if x.Kind == store.KindAdvisor && hasAdv && x.ID == adv.Session {
			// Shown with the team, never counted as a teammate at work.
			ms := MemberState{Session: x, Live: ts.Advisor.Status, Usage: h.db.GetUsage(x.ID), Machine: device(x)}
			if meta, err := h.m.Session(x.ID); err == nil {
				ms.Offline = meta.Offline
			}
			ts.Members = append(ts.Members, ms)
			continue
		}
		if x.Kind != store.KindAgent {
			continue
		}
		ms := MemberState{Session: x, Live: h.liveStatus(x), Approvals: approvals[x.ID], Usage: h.db.GetUsage(x.ID), Subagents: subs[x.ID],
			Machine: device(x)}
		if meta, err := h.m.Session(x.ID); err == nil {
			ms.Offline, ms.StopReason = meta.Offline, meta.StopReason
		}
		ms.Merge = h.mergeRecord(x.ID)
		ms.Step = h.stepOf(x.ID)
		ts.Members = append(ts.Members, ms)
		ts.Approvals += ms.Approvals
		if x.Status == "handed_off" {
			continue
		}
		switch {
		case ms.Approvals > 0 || ms.Live == agentd.StatusWaiting:
			waiting++
		case ms.Live == agentd.StatusError || x.ReportStatus == "blocked" || x.ReportStatus == "failed":
			attention++
		case ms.Live == agentd.StatusRunning || ms.Live == agentd.StatusStarting:
			running++
		case x.ReportStatus == "done":
			done++
		}
	}
	switch {
	case t.Status == "done":
		ts.State = "done"
	case waiting > 0:
		ts.State = "waiting"
	case attention > 0:
		ts.State = "attention"
	case running > 0:
		ts.State = "working"
	default:
		ts.State = "idle"
	}
	if msgs, err := h.db.TeamMessages(id, 0); err == nil {
		ts.Messages = len(msgs)
	}
	if in, err := h.db.Inbox(store.ToHuman, true); err == nil {
		for _, m := range in {
			if m.Team == id && forPerson(m) {
				ts.UnreadForYou++
			}
		}
	}
	if ds, err := h.db.Deliverables(id, ""); err == nil {
		ts.Deliverables = len(withoutWorkingFiles(ds))
	}
	ts.Machines = h.machines(ts.Members)
	if at := h.acceptedAt(id); !at.IsZero() {
		ts.Accepted = &at
	}
	return ts, nil
}

// Node is one node of a team or session tree: lead → workers → sub-agents.
type Node struct {
	Session string `json:"session"`
	Kind    string `json:"kind"`
	Role    string `json:"role,omitempty"`
	Name    string `json:"name,omitempty"`
	// NameSource: user, delegate, auto, subagent, fallback or system.
	NameSource  string  `json:"name_source,omitempty"`
	DelegatedBy string  `json:"delegated_by,omitempty"`
	Task        string  `json:"task,omitempty"`
	Agent       string  `json:"agent,omitempty"`
	Model       string  `json:"model,omitempty"`
	Status      string  `json:"status,omitempty"`
	Title       string  `json:"title,omitempty"`
	Branch      string  `json:"branch,omitempty"`
	Origin      string  `json:"origin,omitempty"`
	Report      string  `json:"report,omitempty"`
	Summary     string  `json:"summary,omitempty"`
	Children    []*Node `json:"children"`

	// Edge styles the link to the parent on the board: "split" for a line
	// split off it.
	Edge string `json:"edge,omitempty"`
	// StopReason is "idle" for a member stopped after being idle (reclaim.go).
	StopReason string `json:"stop_reason,omitempty"`
}

func (h *Hub) node(x store.Session) *Node {
	edge := ""
	if x.Origin == "split" {
		edge = "split"
	}
	n := &Node{Edge: edge, Session: x.ID, Kind: x.Kind, Role: x.Role, Name: x.Name, NameSource: x.NameSource, DelegatedBy: x.DelegatedBy,
		Task: x.TaskText, Agent: x.Agent, Model: x.Model, Status: x.Status,
		Title: x.Title, Branch: x.Branch, Origin: x.Origin, Report: x.ReportStatus, Summary: x.ReportSummary, Children: []*Node{}}
	if x.Kind == store.KindAgent {
		if meta, err := h.m.Session(x.ID); err == nil {
			n.Status, n.StopReason = meta.Status, meta.StopReason
		}
	}
	return n
}

// TeamTree is the team's hierarchy: roots (the lead, sessions without a
// parent in the team) with their workers and sub-agents below.
func (h *Hub) TeamTree(id string) ([]*Node, error) {
	all, err := h.db.TeamSessions(id)
	if err != nil {
		return nil, err
	}
	nodes := map[string]*Node{}
	for _, x := range all {
		nodes[x.ID] = h.node(x)
	}
	roots := []*Node{}
	for _, x := range all {
		if p := nodes[x.Parent]; p != nil && x.Parent != x.ID {
			p.Children = append(p.Children, nodes[x.ID])
		} else {
			roots = append(roots, nodes[x.ID])
		}
	}
	return roots, nil
}

// SessionTree is a session with everything below it (workers it
// delegated to, forks, sub-agents).
func (h *Hub) SessionTree(id string) (*Node, error) {
	x, err := h.db.Session(id)
	if errors.Is(err, store.ErrNotFound) {
		x = h.ensureRow(id)
		if x.Agent == "" {
			return nil, fmt.Errorf("no session %s", id)
		}
	} else if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var build func(x store.Session) *Node
	build = func(x store.Session) *Node {
		n := h.node(x)
		seen[x.ID] = true
		kids, _ := h.db.Children(x.ID)
		for _, k := range kids {
			if !seen[k.ID] {
				n.Children = append(n.Children, build(k))
			}
		}
		return n
	}
	return build(x), nil
}
