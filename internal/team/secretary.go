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

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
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
	Session   string `json:"session,omitempty"`
	Status    string `json:"status,omitempty"`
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
	Briefs      int                   `json:"briefs"`
	Suggestions []SecretarySuggestion `json:"suggestions"`
	Proposals   []RuleProposal        `json:"proposals"`
}

// secretary is the Hub's live state of it.
type secretary struct {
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

func newSecretary() *secretary {
	return &secretary{sugg: map[string]SecretarySuggestion{}, tick: secretaryTick, debounce: 60 * time.Second, stopped: make(chan struct{})}
}

// ---- settings and state ----

func (h *Hub) secRecord() secretaryRecord {
	r := secretaryRecord{SecretarySettings: SecretarySettings{Act: SecretaryAdvise, Brief: true, HourlyCap: defaultHourly}}
	if v, err := h.db.GetKV(secretaryKey); err == nil {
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

func (h *Hub) putSecRecord(r secretaryRecord) error {
	b, _ := json.Marshal(r)
	return h.db.PutKV(secretaryKey, string(b))
}

// SecretaryDir is the secretary's folder.
func (h *Hub) SecretaryDir() string { return filepath.Join(h.opts.Home, "secretary") }

// SecretaryID is the secretary's session ("" when it has none).
func (h *Hub) SecretaryID() string { return h.secRecord().Session }

// isSecretary says whether id is the secretary's session.
func (h *Hub) isSecretary(id string) bool {
	if id == "" {
		return false
	}
	if meta, err := h.m.Session(id); err == nil {
		return meta.Role == agentd.RoleSecretary
	}
	return false
}

// Secretary describes it.
func (h *Hub) Secretary() SecretaryState {
	r := h.secRecord()
	st := SecretaryState{SecretarySettings: r.SecretarySettings, Session: r.Session, Dir: h.SecretaryDir(),
		Notes: filepath.Join(h.SecretaryDir(), "NOTES.md"), Suggestions: []SecretarySuggestion{}, Proposals: h.proposals()}
	if st.Agent == "" {
		st.Agent = h.secretaryAgent()
	}
	if b, err := os.ReadFile(st.Notes); err == nil {
		st.NotesPreview = secClip(string(b), 800)
	}
	for _, a := range h.m.Agents() {
		if a.ID == st.Agent {
			st.AgentName = a.Name
		}
	}
	if r.Session != "" {
		if meta, err := h.m.Session(r.Session); err == nil {
			st.Status = meta.Status
			if meta.Model != "" && st.Model == "" {
				st.Model = meta.Model
			}
		}
		st.Last, st.LastTime, st.Unread = h.secLast(r.Session, r.Seen)
	}
	pending := map[string]bool{}
	for _, a := range h.m.Approvals() {
		pending[a.ID] = true
	}
	h.sec.mu.Lock()
	for id, s := range h.sec.sugg {
		if pending[id] {
			st.Suggestions = append(st.Suggestions, s)
		} else {
			delete(h.sec.sugg, id)
		}
	}
	st.Briefs = h.sec.briefsWithin(time.Now(), time.Hour)
	h.sec.mu.Unlock()
	sort.Slice(st.Suggestions, func(i, j int) bool { return st.Suggestions[i].Created.Before(st.Suggestions[j].Created) })
	return st
}

// secLast is the last text the secretary said and how many of its
// replies came after seen.
func (h *Hub) secLast(id string, seen time.Time) (string, time.Time, int) {
	msgs, err := h.db.History(id)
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
func (h *Hub) secretaryAgent() string {
	agents := h.m.Agents()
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

// SetSecretary saves the settings. Turning it on starts its conversation;
// turning it off stops it (kept, for when it is turned on again); another
// agent program starts a new conversation (its notes stay), another model
// switches the one it has.
func (h *Hub) SetSecretary(ctx context.Context, s SecretarySettings) (SecretaryState, error) {
	h.sec.open.Lock()
	r := h.secRecord()
	prev := r.SecretarySettings
	if s.Act != SecretaryAnswer {
		s.Act = SecretaryAdvise
	}
	if s.HourlyCap <= 0 {
		s.HourlyCap = defaultHourly
	}
	r.SecretarySettings = s
	if err := h.putSecRecord(r); err != nil {
		h.sec.open.Unlock()
		return SecretaryState{}, err
	}
	h.sec.open.Unlock()
	switch {
	case !s.Enabled && r.Session != "":
		if meta, err := h.m.Session(r.Session); err == nil && live(meta.Status) {
			_ = h.m.Stop(ctx, r.Session)
		}
	case s.Enabled && r.Session != "" && s.Agent != "" && prev.Agent != "" && s.Agent != prev.Agent:
		if _, err := h.ResetSecretary(ctx); err != nil {
			return h.Secretary(), err
		}
	case s.Enabled:
		if _, err := h.OpenSecretary(ctx); err != nil {
			return h.Secretary(), err
		}
		if r.Session != "" && (s.Act != prev.Act || s.Control != prev.Control || s.Brief != prev.Brief || s.HourlyCap != prev.HourlyCap) {
			// The conversation runs on: tell it with its next message
			// (not a turn of its own, which would spend quota).
			h.sec.noteMu.Lock()
			h.sec.note = secretarySettingsNote(s)
			h.sec.noteMu.Unlock()
		}
		if s.Model != "" && s.Model != prev.Model && r.Session != "" {
			if meta, err := h.m.Session(r.Session); err == nil && meta.Model != s.Model {
				if _, err := h.m.SetConfig(ctx, r.Session, agentd.ConfigSetRequest{ID: "model", Value: s.Model}); err != nil {
					h.log.Warn("secretary model", "err", err)
				}
			}
		}
	}
	return h.Secretary(), nil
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
func (h *Hub) withSecretaryNote(id, text string) string {
	if id == "" || id != h.secRecord().Session || strings.HasPrefix(text, settingsHead) {
		return text
	}
	h.sec.noteMu.Lock()
	note := h.sec.note
	h.sec.note = ""
	h.sec.noteMu.Unlock()
	if note == "" {
		return text
	}
	if strings.HasPrefix(text, "[Paddock ") {
		return note + "\n\n" + text
	}
	return text + "\n\n" + note
}

func live(status string) bool {
	switch status {
	case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError, "":
		return false
	}
	return true
}

var errSecretaryOff = errors.New("the secretary is off: turn it on in Settings › Secretary")

// OpenSecretary makes sure its conversation runs: created the first time,
// resumed when it was stopped.
func (h *Hub) OpenSecretary(ctx context.Context) (SecretaryState, error) {
	h.sec.open.Lock()
	defer h.sec.open.Unlock()
	r := h.secRecord()
	if !r.Enabled {
		return h.Secretary(), errSecretaryOff
	}
	if r.Session != "" {
		meta, err := h.m.Session(r.Session)
		if err == nil {
			if !live(meta.Status) {
				if _, err := h.m.Resume(ctx, r.Session); err != nil {
					return h.Secretary(), err
				}
			}
			return h.Secretary(), nil
		}
	}
	id, err := h.startSecretary(ctx, r)
	if err != nil {
		return h.Secretary(), err
	}
	r.Session = id
	if err := h.putSecRecord(r); err != nil {
		return h.Secretary(), err
	}
	return h.Secretary(), nil
}

// ResetSecretary starts a fresh conversation; NOTES.md stays.
func (h *Hub) ResetSecretary(ctx context.Context) (SecretaryState, error) {
	h.sec.open.Lock()
	defer h.sec.open.Unlock()
	r := h.secRecord()
	if !r.Enabled {
		return h.Secretary(), errSecretaryOff
	}
	if r.Session != "" {
		if meta, err := h.m.Session(r.Session); err == nil && live(meta.Status) {
			_ = h.m.Stop(ctx, r.Session)
		}
		r.Earlier = append(r.Earlier, r.Session)
	}
	id, err := h.startSecretary(ctx, r)
	if err != nil {
		return h.Secretary(), err
	}
	r.Session, r.Seen = id, time.Now().UTC()
	if err := h.putSecRecord(r); err != nil {
		return h.Secretary(), err
	}
	return h.Secretary(), nil
}

// SecretarySeen marks what it said as read.
func (h *Hub) SecretarySeen() (SecretaryState, error) {
	h.sec.open.Lock()
	r := h.secRecord()
	r.Seen = time.Now().UTC()
	err := h.putSecRecord(r)
	h.sec.open.Unlock()
	return h.Secretary(), err
}

const notesHead = "# Notes\n\nThe secretary's memory: what the person prefers and the standing decisions they made.\n"

func (h *Hub) startSecretary(ctx context.Context, r secretaryRecord) (string, error) {
	dir := h.SecretaryDir()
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
		agent = h.secretaryAgent()
	}
	meta, err := h.m.Create(ctx, agentd.CreateRequest{Agent: agent, Model: r.Model, Dir: dir, Role: agentd.RoleSecretary,
		Title: SecretaryName, Mode: agentd.ModeAsk, Settings: &agentcfg.Settings{Instructions: secretaryBrief(r.SecretarySettings)}})
	if err != nil {
		return "", err
	}
	h.ensureRow(meta.ID)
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
- On an approval, give your advice with suggest (allow or reject, one short reason); the person takes it with one click.
- To make an answer standing, use propose_rule: the person confirms it. You never add rules yourself.
`)
	b.WriteString(`- What you may do (answer routine approvals with answer_approval, stop or resume agents) is set by the person in Settings and told to you by Paddock: the current setting is given in each "[Paddock ...]" note. The tools refuse what you may not do. Settings can change while you run; the latest note that says "The person changed your settings" wins, and you never treat an earlier refusal as a rule. Where you may answer, only clearly safe, routine approvals (reads, builds, tests, edits inside the agent's own worktree); anything you are unsure of, anything dangerous, any request for another permission mode stays for the person: suggest instead. Where you may not, suggest and tell the person.
`)
	b.WriteString("\nYour settings when you started (later notes that say the person changed them replace them):\n" + secretarySettingsLines(s))
	b.WriteString(`
Messages starting with "[Paddock brief]" are Paddock telling you what newly needs the person, or that your settings changed. Look into what matters, then leave a short note for the person (and suggestions on approvals where you have a view). If nothing needs them, reply with one short line. Never work on code yourself: you read and coordinate; the agents do the work.`)
	return b.String()
}

// ---- proposals ----

func (h *Hub) proposals() []RuleProposal {
	out := []RuleProposal{}
	if v, err := h.db.GetKV(proposalsKey); err == nil {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

func (h *Hub) putProposals(list []RuleProposal) error {
	b, _ := json.Marshal(list)
	return h.db.PutKV(proposalsKey, string(b))
}

// DecideProposal confirms a proposed rule (it becomes a rule) or dismisses
// it.
func (h *Hub) DecideProposal(id string, accept bool) (SecretaryState, error) {
	h.sec.open.Lock()
	defer h.sec.open.Unlock()
	list := h.proposals()
	i := -1
	for j, p := range list {
		if p.ID == id {
			i = j
		}
	}
	if i < 0 {
		return h.Secretary(), notFound(fmt.Errorf("no proposal %s", id))
	}
	p := list[i]
	if accept {
		note := "proposed by the secretary"
		if p.Reason != "" {
			note += ": " + p.Reason
		}
		if _, err := h.m.PutRule(store.Rule{Decision: p.Decision, Tool: p.Tool, Command: p.Pattern, Project: p.Project, Agent: p.Agent,
			Note: note, Source: "secretary"}); err != nil {
			return h.Secretary(), err
		}
	}
	list = append(list[:i], list[i+1:]...)
	err := h.putProposals(list)
	return h.Secretary(), err
}

// ---- the tools ----

func (h *Hub) secretaryCall(ctx context.Context, me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a struct {
		Session  string          `json:"session"`
		Limit    int             `json:"limit"`
		To       string          `json:"to"`
		Text     string          `json:"text"`
		Approval string          `json:"approval_id"`
		Decision string          `json:"decision"`
		Reason   string          `json:"reason"`
		Answers  map[string]any  `json:"answers"`
		Tool     string          `json:"tool"`
		Pattern  string          `json:"pattern"`
		Project  string          `json:"project"`
		Agent    string          `json:"agent"`
		Extra    json.RawMessage `json:"-"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return mcpbus.Errorf("bad arguments: %v", err), nil
	}
	cfg := h.secRecord()
	switch tool {
	case "overview":
		return jsonResult(h.overview(me.ID)), nil
	case "list_approvals":
		return jsonResult(h.secApprovals(me.ID)), nil
	case "read_messages":
		return h.secMessages(a.Limit)
	case "session_summary":
		return h.secSummary(me.ID, a.Session, a.Limit)
	case "send_message":
		return h.secSend(me, a.To, a.Text)
	case "suggest":
		return h.secSuggest(me.ID, a.Approval, a.Decision, a.Reason)
	case "answer_approval":
		if cfg.Act != SecretaryAnswer {
			return mcpbus.Errorf("refused: the person lets you advise only (Settings › Secretary); use suggest"), nil
		}
		return h.secAnswer(ctx, me.ID, a.Approval, a.Decision, a.Reason, a.Text, a.Answers)
	case "stop_session", "resume_session":
		if !cfg.Control {
			return mcpbus.Errorf("refused: the person has not let you stop or resume agents (Settings › Secretary); tell them instead"), nil
		}
		x, err := h.secTarget(me.ID, a.Session)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		if tool == "stop_session" {
			err = h.m.Stop(ctx, x.ID)
		} else {
			_, err = h.m.Resume(ctx, x.ID)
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
		return h.secPropose(a.Decision, a.Tool, a.Pattern, a.Project, a.Agent, a.Reason)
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

// OverviewAgent is one agent in overview.
type OverviewAgent struct {
	Session  string `json:"session"`
	Name     string `json:"name,omitempty"`
	Title    string `json:"title,omitempty"`
	Agent    string `json:"agent"`
	Model    string `json:"model,omitempty"`
	Status   string `json:"status"`
	Project  string `json:"project,omitempty"`
	Team     string `json:"team,omitempty"`
	Device   string `json:"device,omitempty"`
	Report   string `json:"report,omitempty"`
	Error    string `json:"error,omitempty"`
	Waiting  int    `json:"waiting_approvals,omitempty"`
	Turns    int    `json:"turns"`
	Updated  string `json:"updated"`
	Mode     string `json:"mode,omitempty"`
	Worktree bool   `json:"worktree,omitempty"`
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
func (h *Hub) secAgents(self string) []agentd.Meta {
	all, _ := h.m.Sessions()
	var out []agentd.Meta
	for _, m := range all {
		if m.ID == self || m.Role == agentd.RoleSecretary || m.Role == agentd.RoleAdvisor || m.SideOf != "" {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (h *Hub) overview(self string) Overview {
	ov := Overview{Now: time.Now().Format(time.RFC3339), Projects: []string{}, Agents: []OverviewAgent{}}
	waiting := map[string]int{}
	for _, a := range h.m.Approvals() {
		if a.Session == self {
			continue
		}
		waiting[a.Session]++
		ov.Approvals++
		if len(a.Danger) > 0 {
			ov.Dangerous++
		}
	}
	if msgs, err := h.db.Inbox(store.ToHuman, true); err == nil {
		ov.Unread = len(msgs)
	}
	metas := h.secAgents(self)
	sort.Slice(metas, func(i, j int) bool { return metas[i].Updated.After(metas[j].Updated) })
	projects := map[string]bool{}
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
			ov.Projects = append(ov.Projects, repo)
		}
		if i >= 60 {
			ov.More++
			continue
		}
		x := OverviewAgent{Session: m.ID, Title: m.Title, Agent: m.Agent, Model: m.Model, Status: m.Status, Project: filepath.Base(repo),
			Device: m.Node, Error: m.Error, Waiting: waiting[m.ID], Turns: m.Turns, Updated: m.Updated.Format(time.RFC3339),
			Mode: m.PermissionMode, Worktree: m.Worktree != ""}
		if row, err := h.db.Session(m.ID); err == nil {
			x.Name = row.Name
			if row.ReportStatus != "" {
				x.Report = row.ReportStatus + ": " + secClip(row.ReportSummary, 300)
			}
			if row.Team != "" {
				if _, ok := teams[row.Team]; !ok {
					t, _ := h.db.Team(row.Team)
					teams[row.Team] = firstNonEmpty(t.Name, row.Team)
				}
				x.Team = teams[row.Team]
			}
		}
		ov.Agents = append(ov.Agents, x)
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

func (h *Hub) secApprovals(self string) []SecApproval {
	out := []SecApproval{}
	h.sec.mu.Lock()
	sugg := map[string]SecretarySuggestion{}
	for k, v := range h.sec.sugg {
		sugg[k] = v
	}
	h.sec.mu.Unlock()
	for _, a := range h.m.Approvals() {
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

func (h *Hub) secMessages(limit int) (mcpbus.Result, error) {
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 100)
	msgs, err := h.db.Inbox(store.ToHuman, false)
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
		out = append(out, view{ID: m.ID, From: m.From, Name: firstNonEmpty(m.FromName, h.nameOf(m.From)), Text: secClip(m.Text, 2000),
			Unread: !m.Read, Time: m.Created.Format(time.RFC3339)})
	}
	return jsonResult(out), nil
}

// secTarget finds an agent the secretary names: a session id, a name or a
// title (never itself).
func (h *Hub) secTarget(self, who string) (store.Session, error) {
	t := strings.TrimSpace(strings.TrimPrefix(who, "@"))
	if t == "" {
		return store.Session{}, errors.New("say which agent (a session id or a name from overview)")
	}
	metas := h.secAgents(self)
	for _, m := range metas {
		if m.ID == t {
			return h.ensureRow(m.ID), nil
		}
	}
	var hits []store.Session
	for _, m := range metas {
		row := h.ensureRow(m.ID)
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

func (h *Hub) secSummary(self, who string, limit int) (mcpbus.Result, error) {
	x, err := h.secTarget(self, who)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	if limit <= 0 {
		limit = 12
	}
	limit = min(limit, 40)
	msgs, err := h.db.History(x.ID)
	if err != nil {
		return mcpbus.Result{}, err
	}
	if len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Conversation %s, agent %s, status %s.\n", nameOr(x), x.Agent, h.liveStatus(x))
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

func (h *Hub) secSend(me store.Session, to, text string) (mcpbus.Result, error) {
	if strings.TrimSpace(text) == "" {
		return mcpbus.Errorf("empty message"), nil
	}
	if isHuman(to) {
		return mcpbus.Errorf("you talk to the person in your own replies, not with send_message"), nil
	}
	x, err := h.secTarget(me.ID, to)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	msg, err := h.Send(store.BusMessage{Team: x.Team, From: me.ID, FromName: SecretaryName, To: x.ID, Kind: "message", Text: text}, []string{x.ID})
	if err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text(fmt.Sprintf("sent (message %d) to %s", msg.ID, nameOr(x))), nil
}

func (h *Hub) secFind(self, id string) (agentd.Approval, error) {
	for _, a := range h.m.Approvals() {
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

func (h *Hub) secSuggest(self, id, decision, reason string) (mcpbus.Result, error) {
	a, err := h.secFind(self, id)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	d, ok := normAllow(decision)
	if !ok {
		return mcpbus.Errorf("decision is allow or reject"), nil
	}
	h.sec.mu.Lock()
	h.sec.sugg[a.ID] = SecretarySuggestion{Approval: a.ID, Decision: d, Reason: secClip(reason, 300), Created: time.Now().UTC()}
	h.sec.mu.Unlock()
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

func (h *Hub) secAnswer(ctx context.Context, self, id, decision, reason, text string, answers map[string]any) (mcpbus.Result, error) {
	a, err := h.secFind(self, id)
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
	if err := h.m.AnswerWith(ctx, a.ID, req); err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	h.sec.mu.Lock()
	delete(h.sec.sugg, a.ID)
	h.sec.mu.Unlock()
	return mcpbus.Text(fmt.Sprintf("answered %s (%s) for the person; it shows as the secretary's answer", a.ID, d)), nil
}

func (h *Hub) secPropose(decision, tool, pattern, project, agent, reason string) (mcpbus.Result, error) {
	d, ok := normAllow(decision)
	if !ok {
		return mcpbus.Errorf("decision is allow or reject"), nil
	}
	if strings.TrimSpace(tool+pattern+project+agent) == "" {
		return mcpbus.Errorf("a rule needs at least a tool, a pattern, a project or an agent"), nil
	}
	h.sec.open.Lock()
	defer h.sec.open.Unlock()
	list := h.proposals()
	if len(list) >= 20 {
		return mcpbus.Errorf("20 proposals already wait for the person"), nil
	}
	p := RuleProposal{ID: store.NewID("rp_"), Decision: d, Tool: strings.TrimSpace(tool), Pattern: strings.TrimSpace(pattern),
		Project: strings.TrimSpace(project), Agent: strings.TrimSpace(agent), Reason: secClip(reason, 300), Created: time.Now().UTC()}
	if err := h.putProposals(append(list, p)); err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text("proposed (" + p.ID + "): the person sees it and confirms or dismisses it"), nil
}

// ---- briefing ----

func (s *secretary) briefsWithin(now time.Time, d time.Duration) int {
	n := 0
	for _, t := range s.briefs {
		if now.Sub(t) < d {
			n++
		}
	}
	return n
}

// attention is what needs the person now, by key: waiting approvals,
// unread messages to them, agents ended in error. The secretary's own
// requests and messages are never in it.
func (h *Hub) attention(self string) []briefItem {
	var out []briefItem
	for _, a := range h.m.Approvals() {
		if a.Session == self {
			continue
		}
		what := firstNonEmpty(a.Command, a.Title, a.Tool, a.Type)
		line := fmt.Sprintf("approval %s from %s: %s", a.ID, firstNonEmpty(a.Name, a.AgentName, a.Session), secClip(what, 200))
		if a.Type == agentd.ApprovalQuestion && a.Question != nil {
			line = fmt.Sprintf("question %s from %s: %s", a.ID, firstNonEmpty(a.Name, a.AgentName, a.Session), secClip(a.Question.Message, 200))
		}
		if a.Type == agentd.ApprovalMode && a.Mode != nil {
			line = fmt.Sprintf("mode request %s from %s: %s", a.ID, firstNonEmpty(a.Name, a.AgentName, a.Session), a.Mode.Mode)
		}
		if len(a.Danger) > 0 {
			line += " (flagged dangerous)"
		}
		out = append(out, briefItem{"a:" + a.ID, line})
	}
	if msgs, err := h.db.Inbox(store.ToHuman, true); err == nil {
		for _, m := range msgs {
			if m.From == self {
				continue
			}
			out = append(out, briefItem{fmt.Sprintf("m:%d", m.ID), fmt.Sprintf("message %d to the person from %s: %s", m.ID,
				firstNonEmpty(m.FromName, h.nameOf(m.From)), secClip(m.Text, 200))})
		}
	}
	for _, m := range h.secAgents(self) {
		if m.Status == agentd.StatusError {
			out = append(out, briefItem{"e:" + m.ID + "@" + m.Updated.Format(time.RFC3339Nano),
				fmt.Sprintf("agent %s (%s) ended in error: %s", firstNonEmpty(h.nameOf(m.ID), m.Title), m.ID, secClip(m.Error, 200))})
		}
	}
	return out
}

// briefLoop looks at what needs the person every tick and briefs the
// secretary.
func (h *Hub) briefLoop() {
	defer close(h.sec.stopped)
	t := time.NewTicker(h.sec.tick)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
		}
		h.briefOnce(time.Now())
	}
}

// briefOnce is one look; it returns whether a briefing was sent.
func (h *Hub) briefOnce(now time.Time) bool {
	r := h.secRecord()
	items := h.attention(r.Session)
	s := h.sec
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := map[string]bool{}
	for _, it := range items {
		cur[it.key] = true
	}
	first := s.known == nil
	on := r.Enabled && r.Brief && r.Session != ""
	if !first && on {
		for _, it := range items {
			if !s.known[it.key] {
				s.queued = append(s.queued, it)
			}
		}
	}
	s.known = cur
	if !on {
		s.queued = nil
		return false
	}
	// What is no longer waiting is not news any more.
	keep := s.queued[:0]
	for _, it := range s.queued {
		if cur[it.key] {
			keep = append(keep, it)
		}
	}
	s.queued = keep
	if len(s.queued) > 30 {
		s.queued = s.queued[len(s.queued)-30:]
	}
	if len(s.queued) == 0 || now.Sub(s.last) < s.debounce || s.briefsWithin(now, time.Hour) >= r.HourlyCap {
		return false
	}
	meta, err := h.m.Session(r.Session)
	if err != nil {
		return false
	}
	if meta.Status != agentd.StatusIdle {
		if !live(meta.Status) && meta.Status != agentd.StatusError {
			go func() { _, _ = h.m.Resume(context.Background(), r.Session) }()
		}
		return false
	}
	var b strings.Builder
	b.WriteString("[Paddock brief] New since the last brief:\n")
	for _, it := range s.queued {
		b.WriteString("- " + it.line + "\n")
	}
	b.WriteString("Leave the person a short note on what matters (and suggestions on approvals where you have a view).")
	if err := h.m.Prompt(context.Background(), r.Session, agentd.PromptRequest{Text: b.String()}); err != nil {
		h.log.Warn("secretary brief", "err", err)
		return false
	}
	s.queued, s.last = nil, now
	s.briefs = append(s.briefs, now)
	for len(s.briefs) > 0 && now.Sub(s.briefs[0]) >= time.Hour {
		s.briefs = s.briefs[1:]
	}
	return true
}

// ---- API ----

// secretaryRoutes:
//
//	GET  /v1/secretary                      SecretaryState
//	PUT  /v1/secretary/settings             SecretarySettings → SecretaryState
//	POST /v1/secretary/open · /reset · /seen
//	POST /v1/secretary/proposals/{id}       {accept}: confirm or dismiss a proposed rule
func (h *Hub) secretaryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/secretary", func(w http.ResponseWriter, r *http.Request) {
		reply(w, h.Secretary(), nil)
	})
	mux.HandleFunc("PUT /v1/secretary/settings", func(w http.ResponseWriter, r *http.Request) {
		var s SecretarySettings
		if !decode(w, r, &s) {
			return
		}
		st, err := h.SetSecretary(context.WithoutCancel(r.Context()), s)
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/open", func(w http.ResponseWriter, r *http.Request) {
		st, err := h.OpenSecretary(context.WithoutCancel(r.Context()))
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/reset", func(w http.ResponseWriter, r *http.Request) {
		st, err := h.ResetSecretary(context.WithoutCancel(r.Context()))
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/seen", func(w http.ResponseWriter, r *http.Request) {
		st, err := h.SecretarySeen()
		reply(w, st, err)
	})
	mux.HandleFunc("POST /v1/secretary/proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Accept bool `json:"accept"`
		}
		if !decode(w, r, &req) {
			return
		}
		st, err := h.DecideProposal(r.PathValue("id"), req.Accept)
		reply(w, st, err)
	})
}
