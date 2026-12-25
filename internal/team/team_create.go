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
	Gateway     bool  `json:"gateway,omitempty"`      // ignored: the gateway is the default
	Direct      bool  `json:"direct,omitempty"`       // agents bypass Paddock's gateway
	AutoApprove bool  `json:"auto_approve,omitempty"` // older clients: the lead starts in bypass
	// Pool sends the team's agents through the quota pool even where an
	// agent's default is Direct; Only holds them to one vendor's own
	// accounts ("claude", "codex"), as agentd's CreateRequest has them.
	// With none of Direct, Pool and Only each agent's default decides.
	Pool bool   `json:"pool,omitempty"`
	Only string `json:"only,omitempty"`
	// Advisor adds an advisor to the team (internal/team/advisor); the
	// executor_advisor template has one whether asked or not.
	Advisor *AdvisorSpec `json:"advisor,omitempty"`
	// Review is the rule "when done, X reviews, at most N rounds" on all
	// the team's working agents (advising.go, internal/team/advisor).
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

// EnsureTeam puts a session that is in no team into a new single-agent
// team as its lead (so it can delegate and message).
func (h *Hub) EnsureTeam(me store.Session) store.Session {
	if me.Team != "" {
		return me
	}
	meta, _ := h.m.Session(me.ID)
	set, _ := json.Marshal(Settings{Direct: !meta.Gateway, Pool: meta.Gateway && meta.Only == "", Only: meta.Only})
	t, err := h.db.CreateTeam(store.Team{Template: TemplateSingle, Lead: me.ID, Settings: set,
		Title: FirstNonEmpty(me.Title, "Task of "+me.ID), Branch: me.Branch, Project: h.ProjectOf(me)})
	if err != nil {
		return me
	}
	// a conversation made a team on its own (it delegated): its lead is
	// named in the language the person writes to it in
	hist, _ := h.db.Messages(me.ID)
	lang := LangOf(hist)
	me, _ = h.db.UpdateSession(me.ID, func(x *store.Session) {
		x.Team, x.Role = t.ID, "lead"
		if x.Name == "" {
			x.Name, x.NameSource = defaultLeadName(lang), store.NameSystem
		}
	})
	h.TeamEvent(t.ID, "member", me)
	return me
}

// ProjectOf is the project of a session's repository, as CreateTeam finds
// it for a team's lead ("" outside one): the task of a team a conversation
// makes by itself belongs to it too, so the board and the lists put the
// team under its project.
func (h *Hub) ProjectOf(me store.Session) string {
	repo := me.Repo
	if !agentd.IsLocalNode(me.Device) {
		if repo == "" {
			return ""
		}
		if p, err := h.db.ProjectFor(me.Device + ":" + repo); err == nil {
			return p.ID
		}
		return ""
	}
	if repo == "" && me.Dir != "" {
		// a conversation in the repository itself, with no worktree
		if top, err := worktree.Root(me.Dir); err == nil {
			repo = top
		}
	}
	if repo == "" {
		return ""
	}
	main, err := worktree.MainRoot(repo)
	if err != nil {
		main = repo
	}
	p, err := h.db.ProjectForCheckout("local", main, worktree.RemoteURL(main), "session")
	if err != nil {
		return ""
	}
	return p.ID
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
			mapped, err := h.localCheckoutOn(ctx, FirstNonEmpty(req.Dir, "."), req.Lead.Device)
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
	title := FirstNonEmpty(req.Title, FirstLine(req.Description, 80), filepath.Base(FirstNonEmpty(repo, dir)))
	// With no first message the session has no title yet: agentd names it
	// from the first one, and the task is called after the project till then.
	sessionTitle := title
	if alone || idleLead {
		sessionTitle = ""
	}
	task := store.Team{Title: title, Description: req.Description}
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
	direct, pool, only := req.way()
	set := Settings{Direct: direct, Pool: pool, Only: only, Roster: req.Workers}
	if req.AutoApprove && req.Lead.Mode == "" {
		req.Lead.Mode = agentd.ModeBypass // the older "auto-approve": the lead's mode
	}
	sb, _ := json.Marshal(set)
	t, err := h.db.CreateTeam(store.Team{Name: title, Template: req.Template, Settings: sb,
		Title: task.Title, Description: task.Description, Project: task.Project})
	if err != nil {
		return TeamStatus{}, err
	}
	leadName, leadSource := NormName(req.Lead.Name), store.NameUser
	if leadName == "" {
		leadName, leadSource = defaultLeadName(req.Lang), store.NameSystem
	}
	lead, leadMeta, err := h.Spawn(ctx, SpawnRequest{
		Create: agentd.CreateRequest{Agent: req.Lead.Agent, Dir: dir, Worktree: wt, Base: strings.TrimSpace(req.Base), Model: req.Lead.Model, Mode: req.Lead.Mode, Effort: req.Lead.Effort,
			Direct: direct, Pool: pool, Only: only, Title: sessionTitle, Node: req.Lead.Device},
		Row: store.Session{Team: t.ID, Role: "lead", Name: leadName, Origin: "team", NameSource: leadSource, DelegatedBy: store.ToHuman,
			TaskText: req.Description},
		Prefix: req.Lead.Brief,
	})
	if err != nil {
		h.dropTeam(t.ID) // a start that failed leaves no empty team behind
		return TeamStatus{}, err
	}
	_, _ = h.db.UpdateTeam(t.ID, func(x *store.Team) { x.Lead, x.Branch = lead.ID, FirstNonEmpty(leadMeta.Branch, x.Branch) })
	if req.Advisor != nil {
		c, err := h.startAdvisor(ctx, t.ID, lead, NewAdvisorConfig(*req.Advisor))
		if err != nil {
			h.abortTeam(ctx, t.ID)
			return TeamStatus{}, fmt.Errorf("the advisor: %w", err)
		}
		if err := h.PutAdvisor(t.ID, &c); err != nil {
			h.abortTeam(ctx, t.ID)
			return TeamStatus{}, err
		}
	}
	if req.Review != nil && !req.Review.By.Self {
		if err := h.PutRule(t.ID, req.Review.Rule("")); err != nil {
			return TeamStatus{}, err
		}
	}
	h.TeamEvent(t.ID, "team", map[string]string{"status": "active", "template": req.Template})

	var prompt string
	switch req.Template {
	case TemplateSingle, TemplateAdvised:
		if alone {
			if c, ok := h.AdvisorOf(t.ID); ok {
				h.AddPrefix(lead.ID, "[Paddock team] "+executorPrompt(lead, c)) // told with the person's first message
			}
			return h.TeamStatus(t.ID) // idle: nothing is sent to the agent
		}
		prompt = req.Description
		if c, ok := h.AdvisorOf(t.ID); ok {
			prompt = executorPrompt(lead, c) + "\n\n## Task\n\n" + req.Description
		}
	case TemplateLead:
		if idleLead {
			h.AddPrefix(lead.ID, "[Paddock team] "+h.withAdvisorNote(t.ID, h.leadPrompt(lead, req)))
			return h.TeamStatus(t.ID) // idle: the person's first message is the task
		}
		prompt = h.leadPrompt(lead, req) + "\n\n## Task\n\n" + req.Description
	case TemplateVersions:
		var vs []store.Session
		for i, w := range req.Workers {
			nm := workerName{By: store.ToHuman}
			if NormName(w.Name) != "" {
				nm.Name, nm.Source = h.UniqueName(t.ID, w.Name), store.NameUser
			} else {
				nm.Name, nm.Source = fallbackName(h.takenNames(store.Session{Team: t.ID}, ""), req.Lang), store.NameFallback
			}
			x, _, err := h.spawnWorker(ctx, lead, t.ID, w, nm, FirstNonEmpty(w.Role, fmt.Sprintf("version %d", i+1)), req.Description, "versions")
			if err != nil {
				h.abortTeam(ctx, t.ID)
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
