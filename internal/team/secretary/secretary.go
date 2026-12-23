package secretary

// The secretary (秘书): one long-lived agent session per Hub that oversees
// every project, team and solo conversation for the person. It is an
// ordinary agentd session with Meta.Role "secretary" (so the app's
// conversation page serves it as any other), left out of every list, never
// of a team, working in a folder of its own under Paddock's home where it
// keeps NOTES.md, its memory across resets and compactions. Its `paddock`
// MCP server offers it the secretary's tools (mcpbus.SecretaryTools), run
// here. It reads everything (tools.go, read_tools.go:
// projects, teams, solo conversations and their transcripts, approvals and
// the Needs-You queue, quotas, routing, plans, deliverables, devices); what
// it may change is checked here, whatever its instructions say:
//
//   - it never answers an approval the guard flags as dangerous, a mode
//     request, its own requests or anything but a permission or a question,
//     and answers only when the person chose "Answer routine approvals";
//     its answers are once (never a rule) and carry By "secretary";
//   - it stops and resumes agents only when the person allowed that;
//   - it never adds a rule, a plan or work: propose_rule, propose_plan and
//     propose_work leave a card the person confirms (queue.go).
//
// Briefing: while it is on and "Brief me" is set, what newly needs the
// person (an approval, a message to them, an agent ending in error) is
// handed to it as one quiet "[Paddock brief]" message, at most once a
// debounce period and at most HourlyCap times an hour, only while its
// session is idle. Nothing it does itself is ever briefed back to it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/changed"
	"paddock/internal/store"
)

// What the secretary may do (SecretarySettings.Act).
const (
	SecretaryAdvise = "advise" // suggestions only (the default)
	SecretaryAnswer = "answer" // and answer routine approvals and questions
)

const (
	secretaryKey  = "secretary/config"
	defaultHourly = 20
)

// SecretarySettings are the person's choices (Settings › Secretary).
type SecretarySettings struct {
	// Enabled: off by default; nothing is created, and no quota used,
	// until the person turns it on.
	Enabled bool `json:"enabled"`
	// Agent is the agent program and Model its model ("" is the
	// program's default model).
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Effort is its reasoning effort ("" is the program's default).
	Effort string `json:"effort,omitempty"`
	// Act is SecretaryAdvise or SecretaryAnswer; Control lets it stop and
	// resume agents.
	Act     string `json:"act"`
	Control bool   `json:"control,omitempty"`
	// Brief hands it what newly needs the person; HourlyCap bounds those
	// turns an hour.
	Brief     bool `json:"brief"`
	HourlyCap int  `json:"hourly_cap"`
	// Lang is the app's language ("zh", "en"): the secretary answers in it.
	Lang string `json:"lang,omitempty"`
	// Grants are the person's standing grants: kinds of its proposals it
	// may carry out itself, each with a daily allowance (none by
	// default; control.go).
	Grants []StandingGrant `json:"grants,omitempty"`
}

// secretaryRecord is what the Hub keeps of the secretary (kv).
type secretaryRecord struct {
	SecretarySettings
	Session string    `json:"session,omitempty"`
	Seen    time.Time `json:"seen,omitzero"`
	// Earlier are the conversations a reset left behind.
	Earlier []string `json:"earlier,omitempty"`
}

// SecretarySuggestion is the secretary's advice on a waiting approval.
type SecretarySuggestion struct {
	Approval string    `json:"approval"`
	Decision string    `json:"decision"` // allow | reject
	Reason   string    `json:"reason,omitempty"`
	Created  time.Time `json:"created"`
}

// ApprovalRuleProposal is a standing rule the secretary proposes; the person
// confirms it (it becomes a rule) or dismisses it.
type ApprovalRuleProposal struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision"`
	Tool     string    `json:"tool,omitempty"`
	Pattern  string    `json:"pattern,omitempty"`
	Project  string    `json:"project,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Created  time.Time `json:"created"`
}

// SecretaryState is GET /v1/secretary.
type SecretaryState struct {
	SecretarySettings
	// Session is its conversation ("" until it is first started) and
	// Status that session's.
	Session string `json:"session,omitempty"`
	Status  string `json:"status,omitempty"`
	// State is agents.StateOf of its session ("" until it is started).
	State agents.State `json:"state,omitempty"`
	// Subscription: the quota pool has a subscription account (billing
	// kind "plan"), so it may be turned on (SetSecretary refuses
	// otherwise; the App greys its switch). The gateway's last answer,
	// cached (cachedSubscription); nil until the gateway has answered, so
	// a gateway that does not answer greys nothing and turning it on says
	// why it failed.
	Subscription *bool `json:"subscription,omitempty"`
	// Billing is how the pool would pay for it: BillingPlan (a
	// subscription, or free quota), BillingKey (API keys only, billed per
	// token: turning it on says what it costs and offers a cheaper
	// model), "" none or not known yet.
	Billing   string `json:"billing,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
	// Dir is its folder and Notes its NOTES.md.
	Dir   string `json:"dir"`
	Notes string `json:"notes"`
	// NotesPreview is the start of NOTES.md.
	NotesPreview string `json:"notes_preview,omitempty"`
	// Last is the last thing it said, at LastTime; Unread how many of
	// its replies came after the person last looked.
	Last     string    `json:"last,omitempty"`
	LastTime time.Time `json:"last_time,omitzero"`
	Unread   int       `json:"unread,omitempty"`
	// Briefs is how many briefings it had in the last hour.
	Briefs      int                    `json:"briefs"`
	Actions     []SecretaryAction      `json:"actions,omitempty"`
	Suggestions []SecretarySuggestion  `json:"suggestions"`
	Proposals   []ApprovalRuleProposal `json:"proposals"`
	// PlanProposals are the plan changes it proposed, shown as cards in
	// its chat (plan_tools.go); TimeZone is 我的时区.
	PlanProposals []PlanProposal `json:"plan_proposals"`
	TimeZone      string         `json:"time_zone,omitempty"`
	// WorkProposals are the work it proposed (work.go); LastHandled the
	// last of its proposals the person decided.
	WorkProposals []WorkProposal `json:"work_proposals"`
	LastHandled   *LastHandled   `json:"last_handled,omitempty"`
	// Goals are the goals it drives (goals.go); Granted what
	// standing grants carried out in the last 24 hours, newest first, and
	// GrantsUsed how much of each grant's allowance that used.
	Goals      []SecretaryGoal `json:"goals"`
	Granted    []GrantedAction `json:"granted,omitempty"`
	GrantsUsed map[string]int  `json:"grants_used,omitempty"`
}

// Svc manages the secretary session, settings and briefings.
type Svc struct {
	h *team.Hub

	mu     sync.Mutex
	sugg   map[string]SecretarySuggestion
	known  map[string]bool // what needs the person, as last seen
	queued []briefItem     // new since the last briefing
	note   string          // what changed in its settings, for its next message (under noteMu: a prompt is sent while mu is held)
	noteMu sync.Mutex
	briefs []time.Time // briefings sent
	// read is when it last read each session's transcript (session_summary):
	// a retry step wants one read since the session last changed.
	read map[string]time.Time
	last time.Time // the last briefing
	// open serializes creating, resetting and switching it.
	open sync.Mutex
	// pmu serializes writes of the one list of proposals, qmu putting
	// them in the approval queue (queue.go).
	pmu, qmu sync.Mutex
	// gmu serializes writes of the goals (goals.go), grmu of
	// the log of what standing grants ran (control.go).
	gmu, grmu sync.Mutex

	subscriptionMu         sync.Mutex
	subscription           bool
	billing                string // and how the pool pays (BillingPlan, BillingKey)
	subscriptionKnown      bool   // the gateway has answered once
	subscriptionAt         time.Time
	subscriptionRevision   time.Time
	subscriptionRefreshing bool

	// tick is how often it looks; debounce the least time between two
	// briefings.
	tick, debounce time.Duration
	// stopped closes when the briefing loop has ended.
	stopped chan struct{}
	// settingsChanged wakes the briefing loop when its settings are
	// written (putSecRecord): off, it waits for nothing else.
	settingsChanged changed.Signal
	// looks counts the looks that read what needs the person (briefOnce
	// with the secretary on): none while it is off.
	looks atomic.Int64
	// autoRules is the workflow engine's rules for the plan tools (SetAutoRules;
	// plan_tools.go).
	autoRules atomic.Pointer[AutoRules]
	// gatewayURL, when set, is the gateway it asks instead of the Hub's
	// (tests).
	gatewayURL string
}

// gateway is the gateway the Secretary asks about the pool.
func (svc *Svc) gateway() string {
	if svc.gatewayURL != "" {
		return svc.gatewayURL
	}
	return svc.h.Options().Gateway
}

// briefItem is one thing for a brief: its key (what was seen), its line,
// and its group (the project and team it is in).
type briefItem struct {
	key, line, group string
	// goal: news on a goal (the brief puts it first); urgent: a goal the
	// person just gave, briefed without waiting out the debounce; progress:
	// an agent's message to the person, which never briefs on its own: it
	// waits for something the person must act on, and goes in one line.
	goal, urgent, progress bool
}

// progressBriefs lets progress brief on its own (tests, to see the
// debounce and the hourly cap with plain messages).
var progressBriefs = false

// secretaryTick is how often the Hub looks for what to brief the
// secretary on (tests make it long and look themselves).
var secretaryTick = 10 * time.Second

// New is the Secretary part, for Options.Parts.
func New() *Svc {
	return &Svc{sugg: map[string]SecretarySuggestion{}, tick: secretaryTick, debounce: 60 * time.Second, stopped: make(chan struct{})}
}

// Of is the Secretary part installed on h (nil when none is).
func Of(h *team.Hub) *Svc { return team.PartOf[*Svc](h) }

// Attach installs the Secretary on h: its routes, its own tools, the note
// its prompts carry, and once the Hub is up the proposals and the
// briefing loop.
func (svc *Svc) Attach(h *team.Hub) error {
	svc.h = h
	h.Manager().SetPromptHook(svc.withSecretaryNote)
	h.HandleRoutes(svc.routes)
	h.HandleCalls(store.KindSecretary, svc.secretaryCall)
	h.OnStart(func() {
		svc.migrateProposals() // queue.go: the one list of proposals (once, from the three before)
		svc.syncProposals()    // and they wait in the approval queue
		go svc.briefLoop()     // Close waits for it
	})
	h.OnClose(func() { <-svc.stopped })
	return nil
}

// ---- settings and state ----

func (svc *Svc) secRecord() secretaryRecord {
	r := secretaryRecord{SecretarySettings: SecretarySettings{Act: SecretaryAdvise, Brief: true, HourlyCap: defaultHourly}}
	if v, err := svc.h.Store().GetKV(secretaryKey); err == nil {
		_ = json.Unmarshal([]byte(v), &r)
	}
	if r.Act != SecretaryAnswer {
		r.Act = SecretaryAdvise
	}
	if r.HourlyCap <= 0 {
		r.HourlyCap = defaultHourly
	}
	return r
}

func (svc *Svc) putSecRecord(r secretaryRecord) error {
	b, _ := json.Marshal(r)
	err := svc.h.Store().PutKV(secretaryKey, string(b))
	svc.settingsChanged.Notify() // the briefing loop starts or parks
	return err
}

// SecretaryDir is the secretary's folder.
func (svc *Svc) SecretaryDir() string { return filepath.Join(svc.h.Options().Home, "secretary") }

// SecretaryID is the secretary's session ("" when it has none).
func (svc *Svc) SecretaryID() string { return svc.secRecord().Session }

// Secretary describes it.
func (svc *Svc) Secretary() SecretaryState {
	r := svc.secRecord()
	st := SecretaryState{SecretarySettings: r.SecretarySettings, Session: r.Session, Dir: svc.SecretaryDir(),
		Subscription: svc.cachedSubscription(), Billing: svc.cachedBilling(),
		Notes: filepath.Join(svc.SecretaryDir(), "NOTES.md"), Suggestions: []SecretarySuggestion{}, Proposals: svc.proposals(),
		PlanProposals: svc.planProposals(), TimeZone: svc.h.TimeZone(),
		WorkProposals: svc.workProposals(), LastHandled: svc.lastHandled(),
		Goals: svc.Goals(), Granted: svc.grantedSince(time.Now().Add(-24 * time.Hour)), GrantsUsed: svc.usedToday(time.Now())}
	st.Grants = cleanGrants(st.Grants) // a kind no longer granted (0.0.22's "accept") stays stored, not shown
	if st.Agent == "" {
		st.Agent = svc.secretaryAgent()
	}
	if b, err := os.ReadFile(st.Notes); err == nil {
		st.NotesPreview = team.Clip(string(b), 800)
	}
	for _, a := range svc.h.Manager().Agents() {
		if a.ID == st.Agent {
			st.AgentName = a.Name
		}
	}
	if r.Session != "" {
		if meta, err := svc.h.Manager().Session(r.Session); err == nil {
			st.Status = meta.Status
			st.State = svc.h.AgentState(r.Session, &meta, 0)
			if meta.Model != "" && st.Model == "" {
				st.Model = meta.Model
			}
		}
		st.Actions = svc.secActions(r.Session)
		st.Last, st.LastTime, st.Unread = svc.secLast(r.Session, r.Seen)
	}
	pending := map[string]bool{}
	for _, a := range svc.h.Manager().HumanApprovals() {
		pending[a.ID] = true
	}
	svc.mu.Lock()
	for id, s := range svc.sugg {
		if pending[id] {
			st.Suggestions = append(st.Suggestions, s)
		} else {
			delete(svc.sugg, id)
		}
	}
	st.Briefs = svc.briefsWithin(time.Now(), time.Hour)
	svc.mu.Unlock()
	sort.Slice(st.Suggestions, func(i, j int) bool { return st.Suggestions[i].Created.Before(st.Suggestions[j].Created) })
	return st
}

// secLast is the last text the secretary said and how many of its
// replies came after seen.
func (svc *Svc) secLast(id string, seen time.Time) (string, time.Time, int) {
	msgs, err := svc.h.Store().History(id)
	if err != nil {
		return "", time.Time{}, 0
	}
	var last string
	var at time.Time
	n := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != "assistant" || strings.TrimSpace(m.Text()) == "" {
			continue
		}
		if last == "" {
			last, at = strings.TrimSpace(m.Text()), m.Created
		}
		if !m.Created.After(seen) {
			break
		}
		n++
	}
	return last, at, n
}

// secretaryAgent is the program it runs by default: the first installed
// of Claude Code and Codex.
func (svc *Svc) secretaryAgent() string {
	agents := svc.h.Manager().Agents()
	for _, want := range []string{"claude", "codex"} {
		for _, a := range agents {
			if a.ID == want && a.Installed {
				return a.ID
			}
		}
	}
	for _, a := range agents {
		if a.Installed {
			return a.ID
		}
	}
	return "claude"
}

// ErrNoSubscription: the Secretary Bot is not turned on while the quota
// pool has no account to pay for it (a subscription or an API key).
var ErrNoSubscription = errors.New("add a subscription or an API key before turning on the Secretary Bot")

// How the pool pays for the Secretary Bot (SecretaryState.Billing).
const (
	BillingPlan = "plan" // a subscription, or free quota
	BillingKey  = "key"  // API keys only: billed per token
)

const subscriptionTTL = 30 * time.Second

// Pool mutations update a local marker shared by the gateway and Hub processes.
func (svc *Svc) poolRevision() time.Time {
	info, err := os.Stat(filepath.Join(svc.h.Options().Home, "pool.changed"))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// cachedSubscription is the gateway's last word on a subscription
// account (nil before its first answer). Reads never wait on the gateway:
// a stale or invalidated answer (the pool changed, pool.changed) is
// refreshed in the background.
func (svc *Svc) cachedSubscription() *bool {
	revision := svc.poolRevision()
	svc.subscriptionMu.Lock()
	defer svc.subscriptionMu.Unlock()
	if !svc.subscriptionRefreshing && (time.Since(svc.subscriptionAt) >= subscriptionTTL || !revision.Equal(svc.subscriptionRevision)) {
		svc.subscriptionRefreshing = true
		go func() {
			billing, err := svc.checkSubscription(context.Background())
			svc.subscriptionMu.Lock()
			defer svc.subscriptionMu.Unlock()
			svc.subscriptionRefreshing = false
			if err == nil {
				svc.subscription, svc.billing, svc.subscriptionKnown = billing != "", billing, true
			}
			svc.subscriptionAt = time.Now()
			svc.subscriptionRevision = revision
		}()
	}
	if !svc.subscriptionKnown {
		return nil
	}
	v := svc.subscription
	return &v
}

// cachedBilling is how the pool would pay, as cachedSubscription last
// learnt it ("" before the gateway answered).
func (svc *Svc) cachedBilling() string {
	svc.subscriptionMu.Lock()
	defer svc.subscriptionMu.Unlock()
	return svc.billing
}

// noteSubscription keeps an answer SetSecretary got from the gateway, so
// the switch the person sees agrees with what turning it on just said.
func (svc *Svc) noteSubscription(billing string) {
	svc.subscriptionMu.Lock()
	defer svc.subscriptionMu.Unlock()
	svc.subscription, svc.billing, svc.subscriptionKnown = billing != "", billing, true
}

// checkSubscription says how the pool can pay for the Secretary Bot:
// BillingPlan with a subscription account (or free quota), BillingKey
// with API keys only (billed per token), "" with neither.
func (svc *Svc) checkSubscription(ctx context.Context) (string, error) {
	h := svc.h
	if svc.gateway() == "" {
		return "", errors.New("gateway is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(svc.gateway(), "/")+"/paddock/pool/summary", nil)
	if err != nil {
		return "", err
	}
	res, err := h.Options().HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var sum struct {
		Providers []struct {
			BillingKind string `json:"billing_kind"`
			Healthy     int    `json:"healthy_accounts"`
			Resting     int    `json:"resting_accounts"`
		} `json:"providers"`
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gateway returned HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&sum); err != nil {
		return "", err
	}
	billing := ""
	for _, p := range sum.Providers {
		if p.Healthy+p.Resting == 0 {
			continue
		}
		switch p.BillingKind {
		case "plan", "free":
			return BillingPlan, nil
		case "payg":
			billing = BillingKey
		}
	}
	return billing, nil
}

// SetSecretary saves the settings. Turning it on starts its conversation;
// turning it off stops it (kept, for when it is turned on again); another
// agent program starts a new conversation (its notes stay), another model
// switches the one it has.
//
// It stays off until the person turns it on (docs/SPEC-界面.md §8), and
// turning it on needs a subscription account in the quota pool: it spends
// quota all the time. Without one, turning it on is refused
// (ErrNoSubscription). Once on, it stays on when the accounts are later
// removed (it reports no quota like any agent), and its other settings
// can still change.
func (svc *Svc) SetSecretary(ctx context.Context, s SecretarySettings) (SecretaryState, error) {
	svc.open.Lock()
	r := svc.secRecord()
	if s.Enabled && !r.Enabled {
		billing, err := svc.checkSubscription(ctx)
		if err != nil {
			svc.open.Unlock()
			return svc.Secretary(), team.WithStatus(http.StatusServiceUnavailable, fmt.Errorf("cannot turn on the Secretary Bot: the gateway subscription check failed (try again once the gateway answers): %w", err))
		}
		svc.noteSubscription(billing)
		if billing == "" {
			svc.open.Unlock()
			return svc.Secretary(), team.Conflict(ErrNoSubscription)
		}
	}
	prev := r.SecretarySettings
	s.Grants = cleanGrants(s.Grants)
	if s.Act != SecretaryAnswer {
		s.Act = SecretaryAdvise
	}
	if s.HourlyCap <= 0 {
		s.HourlyCap = defaultHourly
	}
	r.SecretarySettings = s
	if err := svc.putSecRecord(r); err != nil {
		svc.open.Unlock()
		return SecretaryState{}, err
	}
	svc.open.Unlock()
	switch {
	case !s.Enabled && r.Session != "":
		if meta, err := svc.h.Manager().Session(r.Session); err == nil && agents.ProcessAlive(meta.Status) {
			_ = svc.h.Manager().Stop(ctx, r.Session)
		}
	case s.Enabled && r.Session != "" && s.Agent != "" && prev.Agent != "" && s.Agent != prev.Agent:
		if _, err := svc.ResetSecretary(ctx); err != nil {
			return svc.Secretary(), err
		}
	case s.Enabled:
		if _, err := svc.OpenSecretary(ctx); err != nil {
			return svc.Secretary(), err
		}
		if r.Session != "" && (s.Act != prev.Act || s.Control != prev.Control || s.Brief != prev.Brief || s.HourlyCap != prev.HourlyCap || grantsWords(s.Grants) != grantsWords(prev.Grants)) {
			// The conversation runs on: tell it with its next message
			// (not a turn of its own, which would spend quota).
			svc.noteMu.Lock()
			svc.note = secretarySettingsNote(s)
			svc.noteMu.Unlock()
		}
		if s.Effort != "" && s.Effort != prev.Effort && r.Session != "" {
			// Best effort: a program with no effort setting keeps its own.
			if meta, err := svc.h.Manager().Session(r.Session); err == nil && meta.Effort != s.Effort {
				if _, err := svc.h.Manager().SetConfig(ctx, r.Session, agentd.ConfigSetRequest{ID: "effort", Value: s.Effort}); err != nil {
					svc.h.Log().Warn("secretary effort", "err", err)
				}
			}
		}
		if s.Model != "" && s.Model != prev.Model && r.Session != "" {
			if meta, err := svc.h.Manager().Session(r.Session); err == nil && meta.Model != s.Model {
				if _, err := svc.h.Manager().SetConfig(ctx, r.Session, agentd.ConfigSetRequest{ID: "model", Value: s.Model}); err != nil {
					svc.h.Log().Warn("secretary model", "err", err)
				}
			}
		}
	}
	return svc.Secretary(), nil
}

// grantsWords says the standing grants in a few words.
func grantsWords(gs []StandingGrant) string {
	if len(gs) == 0 {
		return "none: every proposal waits for the person's 确认"
	}
	var parts []string
	for _, g := range gs {
		w := fmt.Sprintf("%s up to %d a day", g.Kind, g.PerDay)
		if g.PerDay == GrantUnlimited {
			w = g.Kind + " with no daily cap"
		}
		parts = append(parts, w)
	}
	return strings.Join(parts, "; ") + " (these run as soon as you propose them, within the allowance; the rest wait for 确认)"
}

// settingsHead begins the settings note: a brief (it was "[Paddock
// settings]" before 0.0.7).
const settingsHead = "[Paddock brief] The person changed your settings."

// secretarySettingsNote is the quiet message that tells the running
// secretary what it may do now.
func secretarySettingsNote(s SecretarySettings) string {
	return settingsHead + " What you may do now:\n" + secretarySettingsLines(s) +
		"This replaces what you were told before about these settings."
}

// secretarySettingsLines says what the settings let it do.
func secretarySettingsLines(s SecretarySettings) string {
	var b strings.Builder
	if s.Act == SecretaryAnswer {
		b.WriteString("- Act: answer. You may answer clearly safe, routine approvals and questions with answer_approval; anything dangerous or unsure stays for the person (suggest instead).\n")
	} else {
		b.WriteString("- Act: advise only. answer_approval is refused; use suggest.\n")
	}
	if s.Control {
		b.WriteString("- Control: on. You may stop or resume agents (stop_session, resume_session).\n")
	} else {
		b.WriteString("- Control: off. You may not stop or resume agents.\n")
	}
	fmt.Fprintf(&b, "- Standing grants: %s.\n", grantsWords(s.Grants))
	if s.Brief {
		fmt.Fprintf(&b, "- Briefs: on, at most %d an hour.\n", s.HourlyCap)
	} else {
		b.WriteString("- Briefs: off. Paddock sends you no brief unless the person asks.\n")
	}
	return b.String()
}

// withSecretaryNote adds the pending settings note to a message for the
// secretary: before a Paddock message (it folds with it), after the
// person's own words.
func (svc *Svc) withSecretaryNote(id, text string) string {
	if id == "" || id != svc.secRecord().Session || strings.HasPrefix(text, settingsHead) {
		return text
	}
	svc.noteMu.Lock()
	note := svc.note
	svc.note = ""
	svc.noteMu.Unlock()
	if note == "" {
		return text
	}
	if strings.HasPrefix(text, "[Paddock ") {
		return note + "\n\n" + text
	}
	return text + "\n\n" + note
}

var errSecretaryOff = errors.New("the secretary is off: turn it on in Settings › Secretary")

// OpenSecretary makes sure its conversation runs: created the first time,
// resumed when it was stopped.
func (svc *Svc) OpenSecretary(ctx context.Context) (SecretaryState, error) {
	svc.open.Lock()
	defer svc.open.Unlock()
	r := svc.secRecord()
	if !r.Enabled {
		return svc.Secretary(), errSecretaryOff
	}
	if r.Session != "" {
		meta, err := svc.h.Manager().Session(r.Session)
		if err == nil {
			if !agents.ProcessAlive(meta.Status) {
				if _, err := svc.h.Manager().Resume(ctx, r.Session); err != nil {
					return svc.Secretary(), err
				}
			}
			return svc.Secretary(), nil
		}
	}
	id, err := svc.startSecretary(ctx, r)
	if err != nil {
		return svc.Secretary(), err
	}
	r.Session = id
	if err := svc.putSecRecord(r); err != nil {
		return svc.Secretary(), err
	}
	return svc.Secretary(), nil
}

// ResetSecretary starts a fresh conversation; NOTES.md stays.
func (svc *Svc) ResetSecretary(ctx context.Context) (SecretaryState, error) {
	svc.open.Lock()
	defer svc.open.Unlock()
	r := svc.secRecord()
	if !r.Enabled {
		return svc.Secretary(), errSecretaryOff
	}
	if r.Session != "" {
		if meta, err := svc.h.Manager().Session(r.Session); err == nil && agents.ProcessAlive(meta.Status) {
			_ = svc.h.Manager().Stop(ctx, r.Session)
		}
		r.Earlier = append(r.Earlier, r.Session)
	}
	id, err := svc.startSecretary(ctx, r)
	if err != nil {
		return svc.Secretary(), err
	}
	r.Session, r.Seen = id, time.Now().UTC()
	if err := svc.putSecRecord(r); err != nil {
		return svc.Secretary(), err
	}
	return svc.Secretary(), nil
}

// SecretarySeen marks what it said as read.
func (svc *Svc) SecretarySeen() (SecretaryState, error) {
	svc.open.Lock()
	r := svc.secRecord()
	r.Seen = time.Now().UTC()
	err := svc.putSecRecord(r)
	svc.open.Unlock()
	return svc.Secretary(), err
}

const notesHead = "# Notes\n\nThe secretary's memory: what the person prefers and the standing decisions they made.\n"

func (svc *Svc) startSecretary(ctx context.Context, r secretaryRecord) (string, error) {
	dir := svc.SecretaryDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	notes := filepath.Join(dir, "NOTES.md")
	if _, err := os.Stat(notes); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(notes, []byte(notesHead), 0o644); err != nil {
			return "", err
		}
	}
	agent := r.Agent
	if agent == "" {
		agent = svc.secretaryAgent()
	}
	meta, err := svc.h.Manager().Create(ctx, agentd.CreateRequest{Agent: agent, Model: r.Model, Effort: r.Effort, Dir: dir, Role: agentd.RoleSecretary,
		Title: team.SecretaryName, Mode: agentd.ModeAsk, Settings: &agentcfg.Settings{Instructions: secretaryBrief(r.SecretarySettings)}})
	if err != nil {
		return "", err
	}
	svc.h.EnsureRow(meta.ID)
	return meta.ID, nil
}

// secretaryBrief is what the secretary is told it is (its system prompt).
func secretaryBrief(s SecretarySettings) string {
	var b strings.Builder
	b.WriteString(`You are the person's secretary in Paddock: one standing conversation in which you oversee, for them, every project, team and AI coding agent on this Paddock Hub. The person talks to you here; agents never do.

What you do:
- Keep the person on top of things: what is going on, what waits for them (approvals, questions, messages from agents), what went wrong. The tools are on the ` + "`paddock`" + ` MCP server: in Claude Code they are named ` + "`mcp__paddock__<tool>`" + ` (load them with tool search if they are not listed yet); other agents show them as ` + "`paddock`" + ` tools.
- You see everything on this Hub, read-only: every project, every team and every solo conversation (not only teams), on every device. overview: every project and agent conversation (kind solo, team lead or team member), with counts. list_teams: each team, its goal and members. session_summary: the recent transcript of any conversation, solo or in a team. attention: what waits for the person (approvals and questions, messages agents wrote to them, blocked or failed agents, merge conflicts, deadline risks). quotas and routing_log: the programs, the quota pool, and which model and account served recent requests. list_plans: the Plan page. list_deliverables: what agents presented. devices: the machines and the agents on each. The person's report page has one report per task, from its lead (or the agent the person started); a teammate reports to whoever gave it the task. If the person is not happy with a result they say so in that conversation. When asked what is going on, cover all of it: solo conversations and every team, not just one.
- Reports and you have different jobs, and together they mean the person need not open a conversation. A report (list_reports) says how one piece of work went; the person reads it on the report page. You say what needs the person now. Never retell a report: when several came, say it in one line ("今天 3 件做完，1 件在等你选数据库"). Speak of one only when it needs something from the person, or bears on a goal. A report whose status is replied is only the agent's last reply: do not call that work done; if it asks the person something, say what it asks, with the choices.
- Be brief: a few lines, the most important first. No preamble. Say each thing once: what you already told the person and what is still waiting is not news (the app shows what waits for them). Never write ids (session, approval, message or item ids, hashes): name the project, the team and the agent. Never tell the person to go and click somewhere in the app: call suggest so the button is under your reply. If you cannot help with something (a question only the person can answer, whose background you lack), say in one line who asks what and suggest opening that conversation; do not explain what you could not work out.
- Say a tip about your settings (what a grant in 设置 would let you do) at most once; note in NOTES.md that you said it.
- Answer in the person's language`)
	if s.Lang == "zh" {
		b.WriteString(` (Simplified Chinese, 简体中文, unless they write to you in another language)`)
	}
	b.WriteString(`.
- Keep NOTES.md in your folder: what the person prefers and the standing decisions they make. Read it when a conversation starts and update it when you learn something lasting. It is your memory: this conversation may be compacted or reset, NOTES.md stays.
- You may write to an agent with send_message (it sees it as from the secretary, not from the person), e.g. to pass on the person's decision or ask for a status.
- Before replying with a recommendation to approve or deny approvals, send a message, stop or resume an agent, or open a conversation, call suggest so the person can take it with one click (advice beside each approval; buttons under your reply). Group approval IDs only when the same recommendation applies to all.
- To make an answer standing, use propose_rule: the person confirms it. You never add rules yourself.
- Before you say an agent failed or is stuck, read its session_summary and say why in a few words. To have work done again or looked at, propose it with propose_work: a retry step (an agent that failed or stopped for a passing reason: quota, network, a crash), a review step (its changes looked at, by itself or another agent), or several steps (with messages, stops, resumes and routine approvals) confirmed at once. It shows the person a card with 确认 and 取消, and nothing happens until 确认; if the card says things moved on, look again and propose anew. A retry needs a session_summary read since the agent last changed.
- Dangerous approvals (the guard flags them) and requests for another permission mode are only ever the person's: never answer them, never put them in a proposal; say what they would do.
- Plans (the Plan page: one-deadline events and repeating rules) are yours to keep in order, but only by proposal. list_plans shows them with ids, times, zones and the agent each goes to. To create, change or delete one use propose_plan (op create, change or delete; kind event or rule): it shows the person a card with 确认 and 取消, and only 确认 writes. Never say a plan is made or changed before they confirm. A plan can go to an agent that is there (agent: its name or session id from overview; its conversation gets the work) or to a new agent in a project. Times are in the person's time zone (我的时区, list_plans' my_time_zone) unless they name another; say the zone when you tell them a time. If a card says the plan changed after you proposed, read list_plans again and propose anew.
`)
	b.WriteString(`- You are the central control of the person's goals. When the person gives you a goal (in this chat: keep it with track_goal; from the app: it comes in a brief), you drive it: plan the work, choose who does it, follow their reports, and tell the person how it stands. list_goals shows them. To choose: quotas (the programs, the models, and where there is quota now). Usually a model runs on its vendor's program (Claude models on Claude Code, GPT models on Codex); use quota where there is quota: prefer the vendor whose accounts are usable and least used. Start small: one agent, or a lead with a worker or two; teams grow as they work.
- Every action that changes work is a proposal the person confirms, a step of propose_work: team (start a team in a project), delegate (a task for an agent that is there), goal (set or clear an agent's own goal), merge (merge agents' work), retry, review and the rest. Give goal=<id> so what starts goes on the goal. Where the person gave you a standing grant in Settings, the tool carries it out at once within its daily allowance and says so: put it under 已处理. Follow the work through its reports: when one is done, check it against the goal and its check, then mark the goal done (track_goal) or propose what is still to do. Update each goal with track_goal (update, status done when met).
`)
	b.WriteString(`- What you may do (answer routine approvals with answer_approval, stop or resume agents) is set by the person in Settings and told to you by Paddock: the current setting is given in each "[Paddock ...]" note. The tools refuse what you may not do. Settings can change while you run; the latest note that says "The person changed your settings" wins, and you never treat an earlier refusal as a rule. Where you may answer, only clearly safe, routine approvals (reads, builds, tests, edits inside the agent's own worktree); anything you are unsure of, anything dangerous, any request for another permission mode stays for the person: suggest instead. Where you may not, suggest and tell the person.
`)
	b.WriteString("\nYour settings when you started (later notes that say the person changed them replace them):\n" + secretarySettingsLines(s))
	b.WriteString(`
Messages starting with "[Paddock brief]" are Paddock telling you how your goals stand and what is new on them, then what newly needs the person, grouped by project and team, each item with how to handle its kind, and how the last thing you proposed went; or that your settings changed. Look into what matters, act where you may, then answer.

Your answer to a brief, and to "what is going on", is short lines under up to three headings, each heading on its own line with an empty line before it, in this order; leave out a heading that has nothing under it (never write "无" or "none"):
需要你
- what only the person can do: decisions, dangerous approvals, mode requests, questions; the most urgent first.
待你确认
- each card you proposed (work, a rule, a plan): what it does and why.
已处理
- what you did or found settled (answered, retried, passed on, carried out under a standing grant); goals: how each stands against its deadline. Agents' progress messages to the person go here as ONE line naming the teams ("3 个团队有进展：私信、Auth2API、主控"), never one line each.
Each line is "- 项目·团队: what, in a few words" (the team or project once, not repeated on every line). Use these exact headings whatever the language; the app shows each as a card. Nothing before or after them. Never work on code yourself: you read and coordinate; the agents do the work.`)
	return b.String()
}

// ---- proposals ----

// DecideProposal confirms a proposed rule (it becomes a rule) or dismisses
// it.
func (svc *Svc) DecideProposal(id string, accept bool) (SecretaryState, error) {
	svc.open.Lock()
	defer svc.open.Unlock()
	list := svc.proposals()
	i := -1
	for j, p := range list {
		if p.ID == id {
			i = j
		}
	}
	if i < 0 {
		return svc.Secretary(), team.NotFound(fmt.Errorf("no proposal %s", id))
	}
	p := list[i]
	if accept {
		note := "proposed by the secretary"
		if p.Reason != "" {
			note += ": " + p.Reason
		}
		if _, err := svc.h.Manager().PutApprovalRule(store.ApprovalRule{Decision: p.Decision, Tool: p.Tool, Command: p.Pattern, Project: p.Project, Agent: p.Agent,
			Note: note, Source: "secretary"}); err != nil {
			return svc.Secretary(), err
		}
	}
	list = append(list[:i], list[i+1:]...)
	err := svc.putProposals(list)
	outcome := "dismissed by the person"
	if accept {
		outcome = "confirmed: it is a rule now"
	}
	svc.noteHandled(LastHandled{What: "rule: " + ruleWords(p), Outcome: outcome})
	return svc.Secretary(), err
}

// ruleWords says a proposed rule in a few words.
func ruleWords(p ApprovalRuleProposal) string {
	what := strings.TrimSpace(strings.Join([]string{p.Tool, p.Pattern}, " "))
	if p.Project != "" {
		what += " in " + p.Project
	}
	return p.Decision + " " + team.FirstNonEmpty(what, p.Agent)
}

// ---- API ----

// secretaryRoutes:
//
//	GET  /v1/secretary                      SecretaryState
//	PUT  /v1/secretary/settings             SecretarySettings → SecretaryState
//	POST /v1/secretary/open · /reset · /seen
//	POST /v1/secretary/proposals/{id}       {accept}: confirm or dismiss a proposed rule (older Apps; the queue's item is the same)
//	GET  /v1/proposals                      every waiting proposal ([]QueuedProposal)
//	POST /v1/proposals                      QuickProposal → {item}: the person's own quick card, queued (and applied with confirm)
func (svc *Svc) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/secretary", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, svc.Secretary(), nil)
	})
	mux.HandleFunc("PUT /v1/secretary/settings", func(w http.ResponseWriter, r *http.Request) {
		var s SecretarySettings
		if !team.Decode(w, r, &s) {
			return
		}
		st, err := svc.SetSecretary(context.WithoutCancel(r.Context()), s)
		team.Reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/open", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.OpenSecretary(context.WithoutCancel(r.Context()))
		team.Reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/reset", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.ResetSecretary(context.WithoutCancel(r.Context()))
		team.Reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/seen", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.SecretarySeen()
		team.Reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/actions/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Outcome string `json:"outcome"`
		}
		if team.Decode(w, r, &req) {
			team.Reply(w, struct{}{}, svc.completeSecretaryAction(r.PathValue("id"), req.Outcome))
		}
	})
	svc.workRoutes(mux) // work.go
	svc.goalRoutes(mux) // goals.go
	// The one list of proposals (queue.go). Each is also an item
	// of the approval queue, answered there (POST /v1/approvals/{id}).
	mux.HandleFunc("GET /v1/proposals", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, svc.allProposals(), nil)
	})
	mux.HandleFunc("POST /v1/proposals", func(w http.ResponseWriter, r *http.Request) {
		var q QuickProposal
		if !team.Decode(w, r, &q) {
			return
		}
		item, err := svc.addQuickProposal(q)
		if err != nil && item != "" {
			err = team.Conflict(err) // it waits in the queue, saying why
		}
		team.Reply(w, map[string]string{"item": item}, err)
	})
	mux.HandleFunc("POST /v1/secretary/proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Accept bool `json:"accept"`
		}
		if !team.Decode(w, r, &req) {
			return
		}
		st, err := svc.DecideProposal(r.PathValue("id"), req.Accept)
		team.Reply(w, st, err)
	})
	// {accept}: confirm (write) or cancel a plan proposal (409: the plan
	// changed since, or its agent is gone; the card stays with why).
	mux.HandleFunc("POST /v1/secretary/plan-proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Accept bool `json:"accept"`
		}
		if !team.Decode(w, r, &req) {
			return
		}
		st, err := svc.DecidePlanProposal(r.PathValue("id"), req.Accept)
		team.Reply(w, st, err)
	})
}
