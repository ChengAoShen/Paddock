package client

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// The sample's Secretary Bot (secretary.go): off, as a new Hub's is,
// unless PADDOCK_MOCK_SECRETARY=1 or SetSecretary(true) (the web demo and
// the store's pictures) turn it on with a canned conversation about the
// sample's own teams: its brief, what is blocked, a message it sent to
// unblock an agent, a proposed rule, and its advice on two approvals.

// MockSecretaryID is the sample secretary's session.
const MockSecretaryID = "secretary"

// MockSecretaryEnv, set to "1", starts the sample with its Secretary Bot
// on.
const MockSecretaryEnv = "PADDOCK_MOCK_SECRETARY"

// The canned exchange, in English; mockSecretaryZh has its Chinese.
const (
	mockBrief        = "[Paddock brief] New since the last brief:\n- 5 reports from Backend (Passkey sign-in for the web app)\n- approval ap-2 from Backend: Edit internal/auth/passkey.go\n- approval ap-6 from Backend: rm -rf internal/auth/testdata/legacy (flagged dangerous)\n- approval ap-1 from Frontend: npm install @simplewebauthn/browser@13"
	mockSecBrief     = "**The passkey sign-in project:** the Backend team sent 5 reports. I confirmed 4. One needs your sign-off: Backend's edit of `internal/auth/passkey.go`, which adds the challenge expiry check (approval waiting, with its diff).\n\nBackend also wants to delete the old login fixtures; the guard flags it, so that one is yours alone."
	mockSecAsk       = "What is blocked right now?"
	mockSecBlocked   = "Two agents are blocked:\n\n- **Frontend** waits for you to allow `npm install @simplewebauthn/browser@13`. The plan pins that version; I suggest allowing it.\n- **Variant C** stopped on the pricing page: Kimi Code's weekly limit ran out, so it is queued until the quota resets.\n\n**Security review** was only waiting for Backend's handlers, which are in: I told it to start."
	mockSecSent      = "Sent to Security review: \"Backend's WebAuthn handlers have landed on paddock/passkey-signin. You can start the replay and expiry review now.\""
	mockSuggestAllow = "The plan pins this version; it installs inside Frontend's own worktree."
	mockSuggestDeny  = "It deletes fixtures other tests may still read. I will not advise allowing this: look at it yourself."
	mockProposalWhy  = "Backend runs the tests after every edit; asking each time adds nothing."
	mockNotes        = "# Notes\n\n- Prefers short answers, the most important first.\n- Passkeys: optional for users, required for admins (decided Dec 3).\n- Never allow deletions under testdata without asking."
	mockSecNoted     = "Noted. I'll keep an eye on it and tell you when something needs you."
)

var mockSecretaryZh = map[string]string{
	"Secretary Bot":       "秘书 Bot",
	" (by Secretary Bot)": "（秘书 Bot 代答）",
	mockBrief:             "[Paddock brief] 自上次简报以来新增：\n- 后端发来 5 份报告（网页版通行密钥登录）\n- 审批 ap-2，来自 后端：编辑 internal/auth/passkey.go\n- 审批 ap-6，来自 后端：rm -rf internal/auth/testdata/legacy（标为危险）\n- 审批 ap-1，来自 前端：npm install @simplewebauthn/browser@13",
	mockSecBrief:          "**通行密钥登录项目：**后端团队发来 5 份报告，我核对了 4 份。有 1 项需要你签字：后端对 `internal/auth/passkey.go` 的修改，加上了挑战过期检查（审批在等你，附带改动）。\n\n后端还想删掉旧的登录测试数据；安全守卫标为危险，只能由你决定。",
	mockSecAsk:            "现在有什么卡住了？",
	mockSecBlocked:        "有两个 Agent 卡住了：\n\n- **前端**在等你允许 `npm install @simplewebauthn/browser@13`。计划里锁定了这个版本，我建议允许。\n- **方案 C**（定价页）停了：Kimi Code 的周额度用完，排队等额度恢复。\n\n**安全审查**只是在等后端的处理函数，现在已经合入：我已经通知它开始。",
	mockSecSent:           "已发给安全审查：“后端的 WebAuthn 处理函数已合入 paddock/passkey-signin，可以开始审查重放保护和过期逻辑了。”",
	mockSuggestAllow:      "计划里锁定了这个版本，只装在前端自己的工作树里。",
	mockSuggestDeny:       "它会删掉其他测试可能还在读的测试数据。我不建议允许：请你亲自看一下。",
	mockProposalWhy:       "后端每次改动后都跑测试，每次都问你没有意义。",
	mockNotes:             "# 笔记\n\n- 喜欢简短的回答，最重要的放前面。\n- 通行密钥：普通用户可选，管理员必须（12 月 3 日定）。\n- testdata 下的删除一律先问。",
	mockSecNoted:          "好的。我会盯着，有需要你的事再告诉你。",
	"Here is what I see: {0} agents working, {1} waiting on you, {2} approvals pending, {3} stopped with an error.":                                                         "我看到的情况：{0} 个 Agent 在工作，{1} 个在等你，{2} 项审批待处理，{3} 个因错误停止。",
	"Approvals waiting: {0}. The routine ones carry my suggestion; take it with one click. The dangerous ones stay yours.":                                                  "待处理审批 {0} 项。例行的我都附上了建议，一键照办即可；危险的仍由你决定。",
	"Status: the passkey team is halfway (Backend's endpoints done, Frontend wiring the button), the pricing variants are in and B is the pick, CI waits for build-server.": "进展：通行密钥团队过半（后端接口完成，前端在接按钮），定价页方案都已交付、选 B，CI 迁移在等 build-server 空出来。",
}

func init() {
	for k, v := range mockSecretaryZh {
		mockZh[k] = v
	}
}

// mockSecretary is the sample's Secretary Bot: on with its exchange when on.
func mockSecretary(on bool, now time.Time) (*Secretary, *SessionDetail) {
	s := &Secretary{SecretarySettings: SecretarySettings{Enabled: on, Agent: "claude", Model: "claude-sonnet-5-5", Act: SecretaryAdvise, Brief: true, HourlyCap: 20},
		AgentName: "Claude Code", Dir: "~/.paddock/secretary", Notes: "~/.paddock/secretary/NOTES.md", NotesPreview: zh(mockNotes)}
	if !on {
		return s, nil
	}
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	s.Session, s.Status = MockSecretaryID, string(StatusIdle)
	a := Agent{ID: MockSecretaryID, TaskID: MockSecretaryID, Name: zh("Secretary Bot"), NameSource: "system", Role: RoleSecretary, Program: "claude",
		ProgramName: "Claude Code", Icon: "claudecode", Model: s.Model, ModelIcon: IconFor(s.Model), Device: "Studio Mac",
		Mode: "ask", Status: StatusIdle, Dir: s.Dir, Turns: 2, Started: ago(3 * time.Hour), Updated: ago(1 * time.Minute)}
	tool := func(id, title string, t time.Duration) Item {
		return Item{ID: id, Kind: "tool", Time: ago(t), Tool: &ToolCall{ID: id, Title: title, Kind: "other", Status: "completed"}, Duration: 1}
	}
	withInput := func(it Item, in string) Item { it.Tool.Input = in; return it }
	items := []Item{
		{ID: "sec-1", Kind: "user", Time: ago(9 * time.Minute), Text: zh(mockBrief)},
		tool("sec-2", "paddock · overview", 9*time.Minute),
		tool("sec-3", "paddock · list_approvals", 9*time.Minute),
		tool("sec-4", "paddock · suggest", 8*time.Minute),
		{ID: "sec-5", Kind: "agent", Time: ago(8 * time.Minute), Text: zh(mockSecBrief)},
		{ID: "sec-6", Kind: "user", Time: ago(3 * time.Minute), Text: zh(mockSecAsk)},
		tool("sec-7", "paddock · overview", 3*time.Minute),
		tool("sec-8", "paddock · read_messages", 3*time.Minute),
		withInput(tool("sec-9", "paddock · send_message", 2*time.Minute), `{"to":"`+zh("Security review")+`"}`),
		{ID: "sec-10", Kind: "agent", Time: ago(2 * time.Minute), Text: zh(mockSecBlocked) + "\n\n> " + zh(mockSecSent)},
		tool("sec-11", "paddock · propose_rule", 1*time.Minute),
	}
	d := &SessionDetail{Agent: a, Task: Task{ID: MockSecretaryID, Title: zh("Secretary Bot"), Status: StatusIdle, Created: a.Started, Updated: a.Updated},
		Team: []Agent{a}, Items: items}
	s.Last, s.LastTime, s.Unread = zh(mockSecBlocked), ago(2*time.Minute), 2
	s.Briefs = 1
	s.Proposals = []RuleProposal{{ID: "rp-1", Decision: "allow", Tool: "Bash", Pattern: "go test ./...", Project: "~/code/web",
		Reason: zh(mockProposalWhy), Created: ago(1 * time.Minute)}}
	// A plan proposed for an agent that is there, in 我的时区.
	tomorrow := time.Now().In(mustZone("Asia/Shanghai")).AddDate(0, 0, 1)
	s.PlanProposals = []PlanProposal{{ID: "pp-1", Op: "create", Kind: "rule", Title: zh("Morning CI check"), Cron: "0 9 * * *",
		TZ: "Asia/Shanghai", Project: "web", Agent: zh("Backend"), AgentID: "a-backend",
		At:     time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 9, 0, 0, 0, tomorrow.Location()),
		Reason: zh("You asked for a daily look at CI."), Created: ago(1 * time.Minute)}}
	return s, d
}

// seedSecretaryLocked puts the sample's secretary in, on when the
// environment says so.
func (m *Mock) seedSecretaryLocked(now time.Time) {
	m.st.ws.Secretary, _ = mockSecretary(false, now)
	if os.Getenv(MockSecretaryEnv) == "1" {
		m.setSecretaryLocked(true)
	}
}

func (m *Mock) suggestLocked(approval, decision, reason string) {
	for i := range m.st.ws.Approvals {
		if m.st.ws.Approvals[i].ID == approval {
			m.st.ws.Approvals[i].Suggestion = &SecretarySuggestion{Decision: decision, Reason: reason, Created: time.Now().UTC()}
		}
	}
}

// SetSecretary turns the sample's Secretary Bot on (with its canned
// conversation and suggestions) or off: the web demo and screenshots turn
// it on.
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
	if old := m.st.ws.Secretary; old != nil && old.Agent != "" {
		s.SecretarySettings = old.SecretarySettings
		s.Enabled = true
	}
	m.st.ws.Secretary = s
	m.st.sessions[MockSecretaryID] = d
	m.suggestLocked("ap-1", "allow", zh(mockSuggestAllow))
	m.suggestLocked("ap-6", "reject", zh(mockSuggestDeny))
}

func (m *Mock) secretaryCopyLocked() *Secretary {
	if m.st.ws.Secretary == nil {
		return nil
	}
	s := *m.st.ws.Secretary
	s.Proposals = append([]RuleProposal(nil), s.Proposals...)
	s.PlanProposals = append([]PlanProposal(nil), s.PlanProposals...)
	return &s
}

var errMockSecretaryOff = fmt.Errorf("Secretary Bot is off: turn it on in Settings › Secretary Bot")

func (m *Mock) OpenSecretary(ctx context.Context) (*Secretary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.ws.Secretary == nil || !m.st.ws.Secretary.Enabled {
		return m.secretaryCopyLocked(), errMockSecretaryOff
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
		return m.secretaryCopyLocked(), errMockSecretaryOff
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
	m.st.ws.Secretary.SecretarySettings = in
	m.setSecretaryLocked(in.Enabled)
	m.st.ws.Secretary.SecretarySettings = in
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

// DecidePlanProposal: a confirm makes the event (a rule proposal's
// effect is not modelled), a cancel drops the card.
func (m *Mock) DecidePlanProposal(ctx context.Context, id string, accept bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st.ws.Secretary
	if s == nil {
		return fmt.Errorf("no plan proposal %s", id)
	}
	for i, p := range s.PlanProposals {
		if p.ID != id {
			continue
		}
		if accept && p.Stale {
			return fmt.Errorf("这个计划在提议后被改过，请让秘书重新提议")
		}
		if accept && p.Kind == "event" && p.Op == "create" {
			m.events = append(m.events, Event{ID: fmt.Sprintf("ev_sec_%d", len(m.events)+1), Title: p.Title, DeadlineAt: p.At,
				SessionID: p.AgentID, Status: "pending", StartPolicy: "before_deadline", BufferMinutes: 60, Created: time.Now().UTC()})
		}
		s.PlanProposals = append(s.PlanProposals[:i], s.PlanProposals[i+1:]...)
		m.notify(Change{Kind: "workspace"})
		return nil
	}
	return fmt.Errorf("no plan proposal %s", id)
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

// fill replaces {0}, {1}… in a (translated) text.
func fill(s string, args ...any) string {
	for i, a := range args {
		s = strings.ReplaceAll(s, fmt.Sprintf("{%d}", i), fmt.Sprint(a))
	}
	return s
}

// secretaryReplyLocked is the sample Secretary Bot's answer: what is
// blocked, what waits for approval, the status, or what it sees, counted
// from the sample as it is now.
func (m *Mock) secretaryReplyLocked(id, text string) {
	w := &m.st.ws
	working, waiting, failed := 0, 0, 0
	for _, a := range w.Agents {
		switch a.Status {
		case StatusRunning:
			working++
		case StatusWaiting:
			waiting++
		case StatusError:
			failed++
		}
	}
	t := strings.ToLower(text)
	has := func(words ...string) bool {
		for _, x := range words {
			if strings.Contains(t, x) {
				return true
			}
		}
		return false
	}
	var reply string
	switch {
	case has("block", "stuck", "卡"):
		reply = zh(mockSecBlocked)
	case has("approv", "allow", "审批", "允许"):
		reply = fill(zh("Approvals waiting: {0}. The routine ones carry my suggestion; take it with one click. The dangerous ones stay yours."), len(w.Approvals))
	case has("status", "progress", "going on", "进展", "情况", "怎么样"):
		reply = zh("Status: the passkey team is halfway (Backend's endpoints done, Frontend wiring the button), the pricing variants are in and B is the pick, CI waits for build-server.")
	default:
		reply = fill(zh("Here is what I see: {0} agents working, {1} waiting on you, {2} approvals pending, {3} stopped with an error."), working, waiting, len(w.Approvals), failed)
	}
	m.addItemLocked(id, Item{Kind: "tool", Tool: &ToolCall{ID: fmt.Sprintf("sec-t%d", len(m.st.sessions[id].Items)), Title: "paddock · overview", Kind: "other", Status: "completed"}, Duration: 1})
	m.addItemLocked(id, Item{Kind: "agent", Text: reply})
	if s := m.st.ws.Secretary; s != nil {
		s.Last, s.LastTime = reply, time.Now().UTC()
		s.Unread++
	}
}

// SetSecretaryActionSample adds an approval suggestion to the sample conversation.
func (m *Mock) SetSecretaryActionSample() {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st.ws.Secretary
	if s == nil || s.Session == "" {
		return
	}
	s.Actions = []SecretaryAction{{ID: fmt.Sprintf("sa-mock-%d", time.Now().UnixNano()), Action: "approval", ApprovalIDs: []string{"ap-1"}, Decision: "allow",
		Reason: zh(mockSuggestAllow), Created: s.LastTime.Add(-time.Second)}}
	m.notify(Change{Kind: "workspace"})
}

func (m *Mock) CompleteSecretaryAction(_ context.Context, id, outcome string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.st.ws.Secretary; s != nil {
		for i, card := range s.Actions {
			if card.ID == id {
				s.Actions = append([]SecretaryAction(nil), s.Actions...)
				s.Actions[i].Outcome = outcome
				m.notify(Change{Kind: "workspace"})
				return nil
			}
		}
	}
	return ErrUnsupported
}

func mustZone(n string) *time.Location {
	if l, err := time.LoadLocation(n); err == nil {
		return l
	}
	return time.UTC
}
