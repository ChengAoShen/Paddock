package team

// The secretary (秘书): one long-lived agent session per Hub that oversees
// every team for the person. It is an ordinary agentd session with Meta.Role
// "secretary" (so the app's conversation page serves it as any other), left
// out of every list, never of a team, working in a folder of its own under
// Paddock's home where it keeps NOTES.md, its memory across resets and
// compactions. Its `paddock` MCP server offers it the secretary's tools
// (mcpbus.SecretaryTools), run here; what it may change is checked here,
// whatever its instructions say:
//
//   - it never answers an approval the guard flags as dangerous, a mode
//     request, its own requests or anything but a permission or a question,
//     and answers only when the person chose "Answer routine approvals";
//     its answers are once (never a rule) and carry By "secretary";
//   - it stops and resumes agents only when the person allowed that;
//   - it never adds a rule: propose_rule leaves a card the person confirms.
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
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// What the secretary may do (SecretarySettings.Act).
const (
	SecretaryAdvise = "advise" // suggestions only (the default)
	SecretaryAnswer = "answer" // and answer routine approvals and questions
)

// SecretaryName is how agents see the secretary's messages.
const SecretaryName = "Secretary Bot"

const (
	secretaryKey  = "secretary/config"
	proposalsKey  = "secretary/proposals"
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

// RuleProposal is a standing rule the secretary proposes; the person
// confirms it (it becomes a rule) or dismisses it.
type RuleProposal struct {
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
	Subscription *bool  `json:"subscription,omitempty"`
	AgentName    string `json:"agent_name,omitempty"`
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
	Briefs      int                   `json:"briefs"`
	Actions     []SecretaryAction     `json:"actions,omitempty"`
	Suggestions []SecretarySuggestion `json:"suggestions"`
	Proposals   []RuleProposal        `json:"proposals"`
	// PlanProposals are the plan changes it proposed, shown as cards in
	// its chat (secretary_plan_tools.go); TimeZone is 我的时区.
	PlanProposals []PlanProposal `json:"plan_proposals"`
	TimeZone      string         `json:"time_zone,omitempty"`
}

// secretarySvc manages the secretary session, settings and briefings.
type secretarySvc struct {
	h *Hub

	mu     sync.Mutex
	sugg   map[string]SecretarySuggestion
	known  map[string]bool // what needs the person, as last seen
	queued []briefItem     // new since the last briefing
	note   string          // what changed in its settings, for its next message (under noteMu: a prompt is sent while mu is held)
	noteMu sync.Mutex
	briefs []time.Time // briefings sent
	last   time.Time   // the last briefing
	// open serializes creating, resetting and switching it.
	open sync.Mutex

	subscriptionMu         sync.Mutex
	subscription           bool
	subscriptionKnown      bool // the gateway has answered once
	subscriptionAt         time.Time
	subscriptionRevision   time.Time
	subscriptionRefreshing bool

	// tick is how often it looks; debounce the least time between two
	// briefings.
	tick, debounce time.Duration
	// stopped closes when the briefing loop has ended.
	stopped chan struct{}
}

type briefItem struct{ key, line string }

// secretaryTick is how often the Hub looks for what to brief the
// secretary on (tests make it long and look themselves).
var secretaryTick = 10 * time.Second

func newSecretarySvc(h *Hub) *secretarySvc {
	return &secretarySvc{h: h, sugg: map[string]SecretarySuggestion{}, tick: secretaryTick, debounce: 60 * time.Second, stopped: make(chan struct{})}
}

// ---- settings and state ----

func (svc *secretarySvc) secRecord() secretaryRecord {
	r := secretaryRecord{SecretarySettings: SecretarySettings{Act: SecretaryAdvise, Brief: true, HourlyCap: defaultHourly}}
	if v, err := svc.h.db.GetKV(secretaryKey); err == nil {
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

func (svc *secretarySvc) putSecRecord(r secretaryRecord) error {
	b, _ := json.Marshal(r)
	return svc.h.db.PutKV(secretaryKey, string(b))
}

// SecretaryDir is the secretary's folder.
func (svc *secretarySvc) SecretaryDir() string { return filepath.Join(svc.h.opts.Home, "secretary") }

// SecretaryID is the secretary's session ("" when it has none).
func (svc *secretarySvc) SecretaryID() string { return svc.secRecord().Session }

// Secretary describes it.
func (svc *secretarySvc) Secretary() SecretaryState {
	r := svc.secRecord()
	st := SecretaryState{SecretarySettings: r.SecretarySettings, Session: r.Session, Dir: svc.SecretaryDir(),
		Subscription: svc.cachedSubscription(),
		Notes:        filepath.Join(svc.SecretaryDir(), "NOTES.md"), Suggestions: []SecretarySuggestion{}, Proposals: svc.proposals(),
		PlanProposals: svc.planProposals(), TimeZone: svc.h.TimeZone()}
	if st.Agent == "" {
		st.Agent = svc.secretaryAgent()
	}
	if b, err := os.ReadFile(st.Notes); err == nil {
		st.NotesPreview = secClip(string(b), 800)
	}
	for _, a := range svc.h.m.Agents() {
		if a.ID == st.Agent {
			st.AgentName = a.Name
		}
	}
	if r.Session != "" {
		if meta, err := svc.h.m.Session(r.Session); err == nil {
			st.Status = meta.Status
			st.State = svc.h.agentState(r.Session, &meta, 0)
			if meta.Model != "" && st.Model == "" {
				st.Model = meta.Model
			}
		}
		st.Actions = svc.secActions(r.Session)
		st.Last, st.LastTime, st.Unread = svc.secLast(r.Session, r.Seen)
	}
	pending := map[string]bool{}
	for _, a := range svc.h.m.HumanApprovals() {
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
func (svc *secretarySvc) secLast(id string, seen time.Time) (string, time.Time, int) {
	msgs, err := svc.h.db.History(id)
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
func (svc *secretarySvc) secretaryAgent() string {
	agents := svc.h.m.Agents()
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
// pool has no subscription account.
var ErrNoSubscription = errors.New("add a subscription before turning on the Secretary Bot")

const subscriptionTTL = 30 * time.Second

// Pool mutations update a local marker shared by the gateway and Hub processes.
func (svc *secretarySvc) poolRevision() time.Time {
	info, err := os.Stat(filepath.Join(svc.h.opts.Home, "pool.changed"))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// cachedSubscription is the gateway's last word on a subscription
// account (nil before its first answer). Reads never wait on the gateway:
// a stale or invalidated answer (the pool changed, pool.changed) is
// refreshed in the background.
func (svc *secretarySvc) cachedSubscription() *bool {
	revision := svc.poolRevision()
	svc.subscriptionMu.Lock()
	defer svc.subscriptionMu.Unlock()
	if !svc.subscriptionRefreshing && (time.Since(svc.subscriptionAt) >= subscriptionTTL || !revision.Equal(svc.subscriptionRevision)) {
		svc.subscriptionRefreshing = true
		go func() {
			available, err := svc.h.checkSubscription(context.Background())
			svc.subscriptionMu.Lock()
			defer svc.subscriptionMu.Unlock()
			svc.subscriptionRefreshing = false
			if err == nil {
				svc.subscription, svc.subscriptionKnown = available, true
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

// noteSubscription keeps an answer SetSecretary got from the gateway, so
// the switch the person sees agrees with what turning it on just said.
func (svc *secretarySvc) noteSubscription(available bool) {
	svc.subscriptionMu.Lock()
	defer svc.subscriptionMu.Unlock()
	svc.subscription, svc.subscriptionKnown = available, true
}

// checkSubscription checks for a subscription account (billing kind "plan").
func (h *Hub) checkSubscription(ctx context.Context) (bool, error) {
	if h.opts.Gateway == "" {
		return false, errors.New("gateway is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.opts.Gateway, "/")+"/paddock/pool/summary", nil)
	if err != nil {
		return false, err
	}
	res, err := h.opts.HTTP.Do(req)
	if err != nil {
		return false, err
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
		return false, fmt.Errorf("gateway returned HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&sum); err != nil {
		return false, err
	}
	for _, p := range sum.Providers {
		if p.BillingKind == "plan" && p.Healthy+p.Resting > 0 {
			return true, nil
		}
	}
	return false, nil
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
func (svc *secretarySvc) SetSecretary(ctx context.Context, s SecretarySettings) (SecretaryState, error) {
	svc.open.Lock()
	r := svc.secRecord()
	if s.Enabled && !r.Enabled {
		available, err := svc.h.checkSubscription(ctx)
		if err != nil {
			svc.open.Unlock()
			return svc.Secretary(), &httpError{http.StatusServiceUnavailable, fmt.Errorf("cannot turn on the Secretary Bot: the gateway subscription check failed (try again once the gateway answers): %w", err)}
		}
		svc.noteSubscription(available)
		if !available {
			svc.open.Unlock()
			return svc.Secretary(), &httpError{http.StatusConflict, ErrNoSubscription}
		}
	}
	prev := r.SecretarySettings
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
		if meta, err := svc.h.m.Session(r.Session); err == nil && agents.ProcessAlive(meta.Status) {
			_ = svc.h.m.Stop(ctx, r.Session)
		}
	case s.Enabled && r.Session != "" && s.Agent != "" && prev.Agent != "" && s.Agent != prev.Agent:
		if _, err := svc.ResetSecretary(ctx); err != nil {
			return svc.Secretary(), err
		}
	case s.Enabled:
		if _, err := svc.OpenSecretary(ctx); err != nil {
			return svc.Secretary(), err
		}
		if r.Session != "" && (s.Act != prev.Act || s.Control != prev.Control || s.Brief != prev.Brief || s.HourlyCap != prev.HourlyCap) {
			// The conversation runs on: tell it with its next message
			// (not a turn of its own, which would spend quota).
			svc.noteMu.Lock()
			svc.note = secretarySettingsNote(s)
			svc.noteMu.Unlock()
		}
		if s.Effort != "" && s.Effort != prev.Effort && r.Session != "" {
			// Best effort: a program with no effort setting keeps its own.
			if meta, err := svc.h.m.Session(r.Session); err == nil && meta.Effort != s.Effort {
				if _, err := svc.h.m.SetConfig(ctx, r.Session, agentd.ConfigSetRequest{ID: "effort", Value: s.Effort}); err != nil {
					svc.h.log.Warn("secretary effort", "err", err)
				}
			}
		}
		if s.Model != "" && s.Model != prev.Model && r.Session != "" {
			if meta, err := svc.h.m.Session(r.Session); err == nil && meta.Model != s.Model {
				if _, err := svc.h.m.SetConfig(ctx, r.Session, agentd.ConfigSetRequest{ID: "model", Value: s.Model}); err != nil {
					svc.h.log.Warn("secretary model", "err", err)
				}
			}
		}
	}
	return svc.Secretary(), nil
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
func (svc *secretarySvc) withSecretaryNote(id, text string) string {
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
func (svc *secretarySvc) OpenSecretary(ctx context.Context) (SecretaryState, error) {
	svc.open.Lock()
	defer svc.open.Unlock()
	r := svc.secRecord()
	if !r.Enabled {
		return svc.Secretary(), errSecretaryOff
	}
	if r.Session != "" {
		meta, err := svc.h.m.Session(r.Session)
		if err == nil {
			if !agents.ProcessAlive(meta.Status) {
				if _, err := svc.h.m.Resume(ctx, r.Session); err != nil {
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
func (svc *secretarySvc) ResetSecretary(ctx context.Context) (SecretaryState, error) {
	svc.open.Lock()
	defer svc.open.Unlock()
	r := svc.secRecord()
	if !r.Enabled {
		return svc.Secretary(), errSecretaryOff
	}
	if r.Session != "" {
		if meta, err := svc.h.m.Session(r.Session); err == nil && agents.ProcessAlive(meta.Status) {
			_ = svc.h.m.Stop(ctx, r.Session)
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
func (svc *secretarySvc) SecretarySeen() (SecretaryState, error) {
	svc.open.Lock()
	r := svc.secRecord()
	r.Seen = time.Now().UTC()
	err := svc.putSecRecord(r)
	svc.open.Unlock()
	return svc.Secretary(), err
}

const notesHead = "# Notes\n\nThe secretary's memory: what the person prefers and the standing decisions they made.\n"

func (svc *secretarySvc) startSecretary(ctx context.Context, r secretaryRecord) (string, error) {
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
	meta, err := svc.h.m.Create(ctx, agentd.CreateRequest{Agent: agent, Model: r.Model, Effort: r.Effort, Dir: dir, Role: agentd.RoleSecretary,
		Title: SecretaryName, Mode: agentd.ModeAsk, Settings: &agentcfg.Settings{Instructions: secretaryBrief(r.SecretarySettings)}})
	if err != nil {
		return "", err
	}
	svc.h.ensureRow(meta.ID)
	return meta.ID, nil
}

// secretaryBrief is what the secretary is told it is (its system prompt).
func secretaryBrief(s SecretarySettings) string {
	var b strings.Builder
	b.WriteString(`You are the person's secretary in Paddock: one standing conversation in which you oversee, for them, every project, team and AI coding agent on this Paddock Hub. The person talks to you here; agents never do.

What you do:
- Keep the person on top of things: what is going on, what waits for them (approvals, questions, messages from agents), what went wrong. Use the paddock tools: overview, list_approvals, read_messages, session_summary. The tools are on the ` + "`paddock`" + ` MCP server: in Claude Code they are named ` + "`mcp__paddock__<tool>`" + ` (load them with tool search if they are not listed yet); other agents show them as ` + "`paddock`" + ` tools.
- Be brief: a few lines, the most important first. No preamble. Do not repeat what you said before.
- Answer in the person's language`)
	if s.Lang == "zh" {
		b.WriteString(` (Simplified Chinese, 简体中文, unless they write to you in another language)`)
	}
	b.WriteString(`.
- Keep NOTES.md in your folder: what the person prefers and the standing decisions they make. Read it when a conversation starts and update it when you learn something lasting. It is your memory: this conversation may be compacted or reset, NOTES.md stays.
- You may write to an agent with send_message (it sees it as from the secretary, not from the person), e.g. to pass on the person's decision or ask for a status.
- Before replying with a recommendation to approve or deny ordinary permissions, send a message, stop or resume an agent, or open a conversation, call suggest_action so your reply has buttons. Group approval IDs only when the same recommendation applies to all. Use suggest for advice beside other approval types.
- To make an answer standing, use propose_rule: the person confirms it. You never add rules yourself.
- Plans (the Plan page: one-deadline events and repeating rules) are yours to keep in order, but only by proposal. list_plans shows them with ids, times, zones and the agent each goes to. To create, change or delete one use propose_plan / propose_plan_change / propose_plan_delete (an event) or propose_plan_rule / propose_plan_rule_change / propose_plan_rule_delete (a repeating rule): each shows the person a card with 确认 and 取消, and only 确认 writes. Never say a plan is made or changed before they confirm. A plan can go to an agent that is there (agent: its name or session id from overview; its conversation gets the work) or to a new agent in a project. Times are in the person's time zone (我的时区, list_plans' my_time_zone) unless they name another; say the zone when you tell them a time. If a card says the plan changed after you proposed, read list_plans again and propose anew.
`)
	b.WriteString(`- What you may do (answer routine approvals with answer_approval, stop or resume agents) is set by the person in Settings and told to you by Paddock: the current setting is given in each "[Paddock ...]" note. The tools refuse what you may not do. Settings can change while you run; the latest note that says "The person changed your settings" wins, and you never treat an earlier refusal as a rule. Where you may answer, only clearly safe, routine approvals (reads, builds, tests, edits inside the agent's own worktree); anything you are unsure of, anything dangerous, any request for another permission mode stays for the person: suggest instead. Where you may not, suggest and tell the person.
`)
	b.WriteString("\nYour settings when you started (later notes that say the person changed them replace them):\n" + secretarySettingsLines(s))
	b.WriteString(`
Messages starting with "[Paddock brief]" are Paddock telling you what newly needs the person, or that your settings changed. Look into what matters, then leave a short note for the person (and suggestions on approvals where you have a view). If nothing needs them, reply with one short line. Never work on code yourself: you read and coordinate; the agents do the work.`)
	return b.String()
}

// ---- proposals ----

func (svc *secretarySvc) proposals() []RuleProposal {
	out := []RuleProposal{}
	if v, err := svc.h.db.GetKV(proposalsKey); err == nil {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

func (svc *secretarySvc) putProposals(list []RuleProposal) error {
	b, _ := json.Marshal(list)
	return svc.h.db.PutKV(proposalsKey, string(b))
}

// DecideProposal confirms a proposed rule (it becomes a rule) or dismisses
// it.
func (svc *secretarySvc) DecideProposal(id string, accept bool) (SecretaryState, error) {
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
		return svc.Secretary(), notFound(fmt.Errorf("no proposal %s", id))
	}
	p := list[i]
	if accept {
		note := "proposed by the secretary"
		if p.Reason != "" {
			note += ": " + p.Reason
		}
		if _, err := svc.h.m.PutRule(store.Rule{Decision: p.Decision, Tool: p.Tool, Command: p.Pattern, Project: p.Project, Agent: p.Agent,
			Note: note, Source: "secretary"}); err != nil {
			return svc.Secretary(), err
		}
	}
	list = append(list[:i], list[i+1:]...)
	err := svc.putProposals(list)
	return svc.Secretary(), err
}

// ---- API ----

// secretaryRoutes:
//
//	GET  /v1/secretary                      SecretaryState
//	PUT  /v1/secretary/settings             SecretarySettings → SecretaryState
//	POST /v1/secretary/open · /reset · /seen
//	POST /v1/secretary/proposals/{id}       {accept}: confirm or dismiss a proposed rule
func (svc *secretarySvc) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/secretary", func(w http.ResponseWriter, r *http.Request) {
		reply(w, svc.Secretary(), nil)
	})
	mux.HandleFunc("PUT /v1/secretary/settings", func(w http.ResponseWriter, r *http.Request) {
		var s SecretarySettings
		if !decode(w, r, &s) {
			return
		}
		st, err := svc.SetSecretary(context.WithoutCancel(r.Context()), s)
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/open", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.OpenSecretary(context.WithoutCancel(r.Context()))
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/reset", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.ResetSecretary(context.WithoutCancel(r.Context()))
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/seen", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.SecretarySeen()
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/actions/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Outcome string `json:"outcome"`
		}
		if decode(w, r, &req) {
			reply(w, struct{}{}, svc.completeSecretaryAction(r.PathValue("id"), req.Outcome))
		}
	})
	mux.HandleFunc("POST /v1/secretary/proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Accept bool `json:"accept"`
		}
		if !decode(w, r, &req) {
			return
		}
		st, err := svc.DecideProposal(r.PathValue("id"), req.Accept)
		reply(w, st, err)
	})
	// {accept}: confirm (write) or cancel a plan proposal (409: the plan
	// changed since, or its agent is gone; the card stays with why).
	mux.HandleFunc("POST /v1/secretary/plan-proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Accept bool `json:"accept"`
		}
		if !decode(w, r, &req) {
			return
		}
		st, err := svc.DecidePlanProposal(r.PathValue("id"), req.Accept)
		reply(w, st, err)
	})
}

// SecretaryDir is the secretary's folder.
func (h *Hub) SecretaryDir() string {
	return h.sec.SecretaryDir()
}

// SecretaryID is the secretary's session ("" when it has none).
func (h *Hub) SecretaryID() string {
	return h.sec.SecretaryID()
}

// Secretary describes it.
func (h *Hub) Secretary() SecretaryState {
	return h.sec.Secretary()
}

// SetSecretary saves the settings. Turning it on starts its conversation;
// turning it off stops it (kept, for when it is turned on again); another
// agent program starts a new conversation (its notes stay), another model
// switches the one it has.
func (h *Hub) SetSecretary(ctx context.Context, s SecretarySettings) (SecretaryState, error) {
	return h.sec.SetSecretary(ctx, s)
}

// OpenSecretary makes sure its conversation runs: created the first time,
// resumed when it was stopped.
func (h *Hub) OpenSecretary(ctx context.Context) (SecretaryState, error) {
	return h.sec.OpenSecretary(ctx)
}

// ResetSecretary starts a fresh conversation; NOTES.md stays.
func (h *Hub) ResetSecretary(ctx context.Context) (SecretaryState, error) {
	return h.sec.ResetSecretary(ctx)
}

// SecretarySeen marks what it said as read.
func (h *Hub) SecretarySeen() (SecretaryState, error) {
	return h.sec.SecretarySeen()
}

// DecideProposal confirms a proposed rule (it becomes a rule) or dismisses
// it.
func (h *Hub) DecideProposal(id string, accept bool) (SecretaryState, error) {
	return h.sec.DecideProposal(id, accept)
}
