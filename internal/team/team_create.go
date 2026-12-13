package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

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
	// Base is what the lead's worktree branches from: a branch, tag or
	// commit (default the repository's HEAD); the start menu's branch.
	Base string `json:"base,omitempty"`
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
		create: agentd.CreateRequest{Agent: req.Lead.Agent, Dir: dir, Worktree: wt, Base: strings.TrimSpace(req.Base), Model: req.Lead.Model, Mode: req.Lead.Mode,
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
		if err := h.reviews.putRule(t.ID, req.Review.rule("")); err != nil {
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
	if err := h.m.Prompt(ctx, lead.ID, agentd.PromptRequest{Text: prompt}); err != nil { // the person's task: their own message
		return TeamStatus{}, err
	}
	return h.TeamStatus(t.ID)
}
