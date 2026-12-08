package client

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// The secretary (秘书): one standing conversation per Hub with an agent
// that oversees every team for the person (internal/team secretary.go).
// Its conversation is an ordinary session (Session works for it), of no
// team and in no list; Workspace.Secretary says how it is.

// What the secretary may do (Secretary.Act).
const (
	SecretaryAdvise = "advise" // suggestions only
	SecretaryAnswer = "answer" // and answer routine approvals and questions
)

// SecretarySettings are Settings › Secretary.
type SecretarySettings struct {
	Enabled bool `json:"enabled"`
	// Agent is the agent program, Model its model ("" its default).
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Act is SecretaryAdvise or SecretaryAnswer; Control lets it stop and
	// resume agents.
	Act     string `json:"act"`
	Control bool   `json:"control,omitempty"`
	// Brief hands it what newly needs the person, at most HourlyCap
	// times an hour.
	Brief     bool `json:"brief"`
	HourlyCap int  `json:"hourly_cap"`
	// Lang is the app's language: it answers in it.
	Lang string `json:"lang,omitempty"`
}

// Secretary is how the secretary is.
type Secretary struct {
	SecretarySettings
	// Session is its conversation ("" before it first starts), Status that
	// session's.
	Session   string `json:"session,omitempty"`
	Status    string `json:"status,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
	// Notes is its NOTES.md (its memory), in its folder Dir.
	Dir   string `json:"dir,omitempty"`
	Notes string `json:"notes,omitempty"`
	// Last is the last thing it said, at LastTime; Unread how many of its
	// replies the person has not seen.
	Last     string    `json:"last,omitempty"`
	LastTime time.Time `json:"last_time,omitzero"`
	Unread   int       `json:"unread,omitempty"`
	// Briefs is how many briefings it had this hour.
	Briefs    int            `json:"briefs,omitempty"`
	Proposals []RuleProposal `json:"proposals,omitempty"`
}

// SecretarySuggestion is the secretary's advice on an approval.
type SecretarySuggestion struct {
	Decision string    `json:"decision"` // allow | reject
	Reason   string    `json:"reason,omitempty"`
	Created  time.Time `json:"created"`
}

// RuleProposal is a standing rule the secretary proposes, for the person to
// confirm or dismiss.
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

// Running says whether its conversation is up.
func (s *Secretary) Running() bool {
	if s == nil || s.Session == "" {
		return false
	}
	switch s.Status {
	case "stopped", "exited", "error", "":
		return false
	}
	return true
}

// SecretaryOps are what a source with a secretary does.
type SecretaryOps interface {
	// OpenSecretary makes sure its conversation runs (created the first
	// time, resumed when stopped); it fails while the secretary is off.
	OpenSecretary(ctx context.Context) (*Secretary, error)
	// ResetSecretary starts a fresh conversation; its notes stay.
	ResetSecretary(ctx context.Context) (*Secretary, error)
	// SaveSecretary saves the settings: on starts it, off stops it.
	SaveSecretary(ctx context.Context, s SecretarySettings) (*Secretary, error)
	// SecretarySeen marks what it said as read.
	SecretarySeen(ctx context.Context) error
	// DecideProposal confirms a proposed rule (it becomes a rule) or
	// dismisses it.
	DecideProposal(ctx context.Context, id string, accept bool) error
}

// ---- Live ----

// secretaryWire is GET /v1/secretary.
type secretaryWire struct {
	Secretary
	Suggestions []struct {
		Approval string    `json:"approval"`
		Decision string    `json:"decision"`
		Reason   string    `json:"reason"`
		Created  time.Time `json:"created"`
	} `json:"suggestions"`
}

func (s *secretaryWire) suggestions() map[string]*SecretarySuggestion {
	out := map[string]*SecretarySuggestion{}
	for _, x := range s.Suggestions {
		out[x.Approval] = &SecretarySuggestion{Decision: x.Decision, Reason: x.Reason, Created: x.Created}
	}
	return out
}

func (a *Agentd) secretary(ctx context.Context) (*secretaryWire, error) {
	var out secretaryWire
	if err := a.do(ctx, "GET", "/v1/secretary", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// applySecretary puts the Hub's secretary in w and its suggestions on the
// approvals.
func applySecretary(w *Workspace, sw *secretaryWire) {
	if sw == nil {
		return
	}
	s := sw.Secretary
	w.Secretary = &s
	sugg := sw.suggestions()
	for i := range w.Approvals {
		if x, ok := sugg[w.Approvals[i].ID]; ok {
			w.Approvals[i].Suggestion = x
		}
	}
}

func (l *Live) secretaryCall(ctx context.Context, method, path string, body any) (*Secretary, error) {
	var out secretaryWire
	if err := l.agentd.do(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	l.wake()
	s := out.Secretary
	return &s, nil
}

func (l *Live) OpenSecretary(ctx context.Context) (*Secretary, error) {
	return l.secretaryCall(ctx, "POST", "/v1/secretary/open", nil)
}

func (l *Live) ResetSecretary(ctx context.Context) (*Secretary, error) {
	return l.secretaryCall(ctx, "POST", "/v1/secretary/reset", nil)
}

func (l *Live) SaveSecretary(ctx context.Context, s SecretarySettings) (*Secretary, error) {
	return l.secretaryCall(ctx, "PUT", "/v1/secretary/settings", s)
}

func (l *Live) SecretarySeen(ctx context.Context) error {
	_, err := l.secretaryCall(ctx, "POST", "/v1/secretary/seen", nil)
	return err
}

func (l *Live) DecideProposal(ctx context.Context, id string, accept bool) error {
	_, err := l.secretaryCall(ctx, "POST", "/v1/secretary/proposals/"+id, map[string]bool{"accept": accept})
	return err
}

// secretaryAgent is the secretary's conversation as an Agent, for its page
// (it is in no list, so not among the workspace's agents).
func (l *Live) secretaryAgent(ctx context.Context, w *Workspace, id string) (Agent, bool) {
	if w.Secretary == nil || w.Secretary.Session != id {
		return Agent{}, false
	}
	s, err := l.agentd.Session(ctx, id)
	if err != nil {
		return Agent{}, false
	}
	name := s.AgentName
	icon := s.Icon
	for _, p := range w.Programs {
		if p.ID == s.Agent {
			name, icon = nonEmpty(name, p.Name), nonEmpty(icon, p.Icon)
		}
	}
	st := mapStatus(s.Status)
	return Agent{ID: s.ID, TaskID: s.ID, Name: "Secretary", NameSource: "system", Role: RoleSecretary, Program: s.Agent,
		ProgramName: nonEmpty(name, s.Agent), Icon: icon, Model: s.Model, ModelIcon: IconFor(s.Model), Device: l.machine(),
		Effort: s.Effort, Driver: s.Driver, Direct: !s.Gateway, Only: s.Only, Mode: s.PermissionMode, Status: st, Dir: s.Dir,
		Turns: s.Turns, Started: s.Created, Updated: s.Updated, AutoCompact: s.AutoCompact}, true
}

// ---- Mock ----

// MockSecretaryID is the sample secretary's session.
const MockSecretaryID = "secretary"

// MockSecretaryEnv, set to "1", starts the sample with its secretary on
// and its canned exchange (for screenshots and the store's pictures);
// without it the sample's secretary is off, as a new Hub's is.
const MockSecretaryEnv = "PADDOCK_MOCK_SECRETARY"

func init() {
	for k, v := range map[string]string{
		" (by the secretary)": "（秘书代答）",
		"Secretary":           "秘书",
		"What's going on?":    "现在什么情况？",
		mockBrief:             mockBriefZh,
		mockSecretaryReply:    mockSecretaryReplyZh,
		mockSecretaryAnswer:   mockSecretaryAnswerZh,
		mockSuggestReason:     "计划里写明的固定版本依赖，只装在它自己的工作树里。",
		mockProposalReason:    "后端每轮都要跑测试，每次都问你没有必要。",
		"Noted. I'll keep an eye on it and tell you when something needs you.": "好的。我会盯着，有需要你的事再告诉你。",
	} {
		mockZh[k] = v
	}
}

const (
	mockBrief   = "[Paddock brief] New since the last brief:\n- approval ap-1 from Frontend: npm install @simplewebauthn/browser@13\n- approval ap-6 from Backend: rm -rf internal/auth/testdata/legacy (flagged dangerous)\n- message m9 to the person from Lead: Should passkeys be required for admins, or optional?"
	mockBriefZh = "[Paddock brief] 自上次简报以来新增：\n- 审批 ap-1，来自 前端：npm install @simplewebauthn/browser@13\n- 审批 ap-6，来自 后端：rm -rf internal/auth/testdata/legacy（标为危险）\n- 消息 m9，主管 发给你：管理员必须用通行密钥，还是可选？"

	mockSecretaryReply   = "**3 things need you:**\n\n1. **Backend** wants to delete the old login fixtures (`rm -rf internal/auth/testdata/legacy`). The guard flags it: yours to decide.\n2. **Frontend** asks how /signin should fall back without WebAuthn.\n3. **Lead** asks whether passkeys are required for admins.\n\nFrontend's `npm install` is routine: I suggest allowing it."
	mockSecretaryReplyZh = "**有 3 件事等你：**\n\n1. **后端**想删掉旧的登录测试数据（`rm -rf internal/auth/testdata/legacy`）。被安全守卫标为危险，需要你来定。\n2. **前端**问浏览器不支持 WebAuthn 时 /signin 怎么兜底。\n3. **主管**问管理员是否必须使用通行密钥。\n\n前端的 `npm install` 是例行操作，我建议允许。"

	mockSecretaryAnswer   = "The passkey team is halfway: Backend finished the challenge endpoints, Frontend is wiring the button, Review waits for both. The pricing variants are done; B is the pick. Nothing failed today."
	mockSecretaryAnswerZh = "通行密钥团队过半：后端的挑战接口已完成，前端在接按钮，审查在等两边。定价页三个方案已完成，选 B。今天没有失败的任务。"

	mockSuggestReason  = "A pinned dependency from the plan, installed in its own worktree."
	mockProposalReason = "Backend runs the tests every turn; asking each time adds nothing."
)

// mockSecretary is the sample's secretary: on with its exchange when on.
func mockSecretary(on bool, now time.Time) (*Secretary, *SessionDetail) {
	s := &Secretary{SecretarySettings: SecretarySettings{Enabled: on, Agent: "claude", Model: "claude-sonnet-4-6", Act: SecretaryAdvise, Brief: true, HourlyCap: 20},
		AgentName: "Claude Code", Dir: "~/.config/paddock/secretary", Notes: "~/.config/paddock/secretary/NOTES.md"}
	if !on {
		return s, nil
	}
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	s.Session, s.Status = MockSecretaryID, string(StatusIdle)
	a := Agent{ID: MockSecretaryID, TaskID: MockSecretaryID, Name: zh("Secretary"), NameSource: "system", Role: RoleSecretary, Program: "claude",
		ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-sonnet-4-6", ModelIcon: IconFor("claude-sonnet-4-6"), Device: "Studio Mac",
		Mode: "ask", Status: StatusIdle, Dir: s.Dir, Turns: 2, Started: ago(3 * time.Hour), Updated: ago(1 * time.Minute)}
	tool := func(id, title string, t time.Duration) Item {
		return Item{ID: id, Kind: "tool", Time: ago(t), Tool: &ToolCall{ID: id, Title: title, Kind: "other", Status: "completed"}}
	}
	items := []Item{
		{ID: "sec-1", Kind: "user", Time: ago(2 * time.Hour), Text: zh("What's going on?")},
		tool("sec-2", "paddock · overview", 2*time.Hour),
		{ID: "sec-3", Kind: "agent", Time: ago(2 * time.Hour), Text: zh(mockSecretaryAnswer)},
		{ID: "sec-4", Kind: "user", Time: ago(2 * time.Minute), Text: zh(mockBrief)},
		tool("sec-5", "paddock · list_approvals", 2*time.Minute),
		tool("sec-6", "paddock · suggest", 1*time.Minute),
		{ID: "sec-7", Kind: "agent", Time: ago(1 * time.Minute), Text: zh(mockSecretaryReply)},
	}
	d := &SessionDetail{Agent: a, Task: Task{ID: MockSecretaryID, Title: zh("Secretary"), Status: StatusIdle, Created: a.Started, Updated: a.Updated},
		Team: []Agent{a}, Items: items}
	s.Last, s.LastTime, s.Unread = zh(mockSecretaryReply), ago(1*time.Minute), 1
	s.Briefs = 1
	s.Proposals = []RuleProposal{{ID: "rp-1", Decision: "allow", Tool: "Bash", Pattern: "go test ./...", Project: "~/code/web",
		Reason: zh(mockProposalReason), Created: ago(1 * time.Minute)}}
	return s, d
}

// seedSecretaryLocked puts the sample's secretary in, on when the
// environment says so.
func (m *Mock) seedSecretaryLocked(now time.Time) {
	s, d := mockSecretary(os.Getenv(MockSecretaryEnv) == "1", now)
	m.st.ws.Secretary = s
	if d != nil {
		m.st.sessions[MockSecretaryID] = d
		m.suggestLocked("ap-1", "allow", zh(mockSuggestReason))
	}
}

func (m *Mock) suggestLocked(approval, decision, reason string) {
	for i := range m.st.ws.Approvals {
		if m.st.ws.Approvals[i].ID == approval {
			m.st.ws.Approvals[i].Suggestion = &SecretarySuggestion{Decision: decision, Reason: reason, Created: time.Now().UTC()}
		}
	}
}

// SetSecretary turns the sample's secretary on (with its canned exchange)
// or off, as a test or a screenshot wants it.
func (m *Mock) SetSecretary(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setSecretaryLocked(on)
	m.notify(Change{Kind: "workspace"})
}

func (m *Mock) setSecretaryLocked(on bool) {
	if !on {
		if m.st.ws.Secretary != nil {
			m.st.ws.Secretary.Enabled = false
			m.st.ws.Secretary.Status = string(StatusStopped)
		}
		return
	}
	if d := m.st.sessions[MockSecretaryID]; d != nil && m.st.ws.Secretary != nil && m.st.ws.Secretary.Session != "" {
		m.st.ws.Secretary.Enabled, m.st.ws.Secretary.Status = true, string(StatusIdle)
		return
	}
	s, d := mockSecretary(true, time.Now())
	if old := m.st.ws.Secretary; old != nil {
		s.SecretarySettings = old.SecretarySettings
		s.Enabled = true
	}
	m.st.ws.Secretary = s
	m.st.sessions[MockSecretaryID] = d
	m.suggestLocked("ap-1", "allow", zh(mockSuggestReason))
}

func (m *Mock) secretaryCopyLocked() *Secretary {
	if m.st.ws.Secretary == nil {
		return nil
	}
	s := *m.st.ws.Secretary
	return &s
}

func (m *Mock) OpenSecretary(ctx context.Context) (*Secretary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.ws.Secretary == nil || !m.st.ws.Secretary.Enabled {
		return m.secretaryCopyLocked(), fmt.Errorf("the secretary is off: turn it on in Settings › Secretary")
	}
	m.st.ws.Secretary.Status = string(StatusIdle)
	m.notify(Change{Kind: "workspace"})
	return m.secretaryCopyLocked(), nil
}

func (m *Mock) ResetSecretary(ctx context.Context) (*Secretary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st.ws.Secretary
	if s == nil || !s.Enabled {
		return m.secretaryCopyLocked(), fmt.Errorf("the secretary is off: turn it on in Settings › Secretary")
	}
	if d := m.st.sessions[MockSecretaryID]; d != nil {
		d.Items = nil
		d.Agent.Turns = 0
	}
	s.Last, s.LastTime, s.Unread = "", time.Time{}, 0
	m.notify(Change{Kind: "workspace"})
	m.notify(Change{Kind: "session", SessionID: MockSecretaryID})
	return m.secretaryCopyLocked(), nil
}

func (m *Mock) SaveSecretary(ctx context.Context, in SecretarySettings) (*Secretary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.Act != SecretaryAnswer {
		in.Act = SecretaryAdvise
	}
	if in.HourlyCap <= 0 {
		in.HourlyCap = 20
	}
	if m.st.ws.Secretary == nil {
		m.st.ws.Secretary, _ = mockSecretary(false, time.Now())
	}
	was := m.st.ws.Secretary.Enabled
	m.st.ws.Secretary.SecretarySettings = in
	if in.Enabled != was || in.Enabled {
		m.setSecretaryLocked(in.Enabled)
		m.st.ws.Secretary.SecretarySettings = in
	}
	if d := m.st.sessions[MockSecretaryID]; d != nil && in.Model != "" {
		d.Agent.Model, d.Agent.ModelIcon = in.Model, IconFor(in.Model)
	}
	m.notify(Change{Kind: "workspace"})
	return m.secretaryCopyLocked(), nil
}

func (m *Mock) SecretarySeen(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.st.ws.Secretary; s != nil && s.Unread > 0 {
		s.Unread = 0
		m.notify(Change{Kind: "workspace"})
	}
	return nil
}

func (m *Mock) DecideProposal(ctx context.Context, id string, accept bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st.ws.Secretary
	if s == nil {
		return fmt.Errorf("no proposal %s", id)
	}
	for i, p := range s.Proposals {
		if p.ID != id {
			continue
		}
		if accept {
			m.st.rules = append(m.st.rules, Rule{ID: fmt.Sprintf("r-sec-%d", len(m.st.rules)+1), Decision: p.Decision, Tool: p.Tool, Pattern: p.Pattern,
				Project: p.Project, Note: p.Reason, Created: time.Now().UTC()})
		}
		s.Proposals = append(s.Proposals[:i], s.Proposals[i+1:]...)
		m.notify(Change{Kind: "workspace"})
		return nil
	}
	return fmt.Errorf("no proposal %s", id)
}

// secretaryReplyLocked is the sample secretary's answer to a message.
func (m *Mock) secretaryReplyLocked(id, text string) {
	reply := zh("Noted. I'll keep an eye on it and tell you when something needs you.")
	if t := strings.ToLower(text); strings.Contains(t, "going on") || strings.Contains(text, "情况") || strings.Contains(text, "怎么样") {
		reply = zh(mockSecretaryAnswer)
	}
	m.addItemLocked(id, Item{Kind: "agent", Text: reply})
	if s := m.st.ws.Secretary; s != nil {
		s.Last, s.LastTime = reply, time.Now().UTC()
		s.Unread++
	}
}
