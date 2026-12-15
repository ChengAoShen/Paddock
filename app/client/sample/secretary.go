package sample

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"paddock/app/client"
)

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
	mockSecParts     = "已处理\n- Security review was only waiting for Backend's handlers, which are in: I told it to start.\n- Variant C stopped on the pricing page: I read its log, Kimi Code's weekly limit ran out.\n\n待你确认\n- Retry Variant C on another account: the slider works, the FAQ is left.\n- A rule: allow `go test ./...` in ~/code/web.\n\n需要你\n- Two agents are blocked on you: Frontend's `npm install` (I suggest allowing it) and Backend's deletion of test data (flagged dangerous: yours alone)."
	mockRetryWhy     = "It stopped on Kimi Code's weekly limit, not on its work; Claude Max has room."
	// The central control's sample: goals, and a team it proposes.
	mockGoalPasskey       = "Passkey sign-in ships on web"
	mockGoalPasskeyCheck  = "go test ./auth/... passes and the button works in Safari"
	mockGoalPasskeyUpdate = "Backend's endpoints are done; Lead is merging and wiring the button. On time."
	mockGoalBackendDone   = "Register and login endpoints with tests; all green."
	mockGoalDocs          = "Write the API docs for the release"
	mockTeamTask          = "Write the API reference for the auth and billing endpoints from the code, with an example each."
	mockTeamWhy           = "The docs goal is due in 3 hours and nobody is on it. Claude Max has the most room; Codex for the second writer."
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
	mockSecParts:          "已处理\n- 安全审查只是在等后端的处理函数，现在已合入：我已通知它开始。\n- 方案 C 在定价页停了：我看了记录，是 Kimi Code 的周额度用完了。\n\n待你确认\n- 换个账号重试方案 C：滑块能用，常见问题还没做。\n- 一条规则：在 ~/code/web 里允许 `go test ./...`。\n\n需要你\n- 有两个 Agent 在等你：前端的 `npm install`（我建议允许），后端删除测试数据（标为危险，只能你定）。",
	mockRetryWhy:          "它停在 Kimi Code 的周额度上，不是工作本身的问题；Claude Max 还有余量。",
	mockGoalPasskey:       "网页版上线通行密钥登录",
	mockGoalPasskeyCheck:  "go test ./auth/... 通过，Safari 里按钮能用",
	mockGoalPasskeyUpdate: "后端的接口做完了；主控在合并并接按钮。能按时完成。",
	mockGoalBackendDone:   "注册和登录接口加测试，全部通过。",
	mockGoalDocs:          "写好这次发布的 API 文档",
	"Docs":                "文档",
	mockTeamTask:          "根据代码写出认证和计费接口的 API 参考，每个接口一个例子。",
	mockTeamWhy:           "文档目标 3 小时后到期，还没人做。Claude Max 余量最多；第二位写手用 Codex。",
	"Go on with the FAQ section; the slider is done.": "接着做常见问题部分；滑块已经做好。",
	"Blocks the passkey work":                         "挡着通行密钥的工作",
	"Here is what I see: {0} agents working, {1} waiting on you, {2} approvals pending, {3} stopped with an error.":                                                         "我看到的情况：{0} 个 Agent 在工作，{1} 个在等你，{2} 项审批待处理，{3} 个因错误停止。",
	"Approvals waiting: {0}. The routine ones carry my suggestion; take it with one click. The dangerous ones stay yours.":                                                  "待处理审批 {0} 项。例行的我都附上了建议，一键照办即可；危险的仍由你决定。",
	"Status: the passkey team is halfway (Backend's endpoints done, Frontend wiring the button), the pricing variants are in and B is the pick, CI waits for build-server.": "进展：通行密钥团队过半（后端接口完成，前端在接按钮），定价页方案都已交付、选 B，CI 迁移在等 build-server 空出来。",
}

func init() {
	client.AddZh(mockSecretaryZh)
}

// mockSecretary is the sample's Secretary Bot: on with its exchange when on.
func mockSecretary(on bool, now time.Time) (*client.Secretary, *client.SessionDetail) {
	s := &client.Secretary{SecretarySettings: client.SecretarySettings{Enabled: on, Agent: "claude", Model: "claude-sonnet-5-5", Act: client.SecretaryAdvise, Brief: true, HourlyCap: 20},
		AgentName: "Claude Code", Dir: "~/.paddock/secretary", Notes: "~/.paddock/secretary/NOTES.md", NotesPreview: client.Zh(mockNotes)}
	s.Grants = client.GrantSet{}.With("review", 5) // a standing grant: reviews, up to 5 a day
	if !on {
		return s, nil
	}
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	s.Session, s.Status = MockSecretaryID, string(client.StatusIdle)
	a := client.Agent{ID: MockSecretaryID, TaskID: MockSecretaryID, Name: client.Zh("Secretary Bot"), NameSource: "system", Role: client.RoleSecretary, Program: "claude",
		ProgramName: "Claude Code", Icon: "claudecode", Model: s.Model, ModelIcon: client.IconFor(s.Model), Device: "Studio Mac",
		Mode: "ask", Status: client.StatusIdle, Dir: s.Dir, Turns: 2, Started: ago(3 * time.Hour), Updated: ago(1 * time.Minute)}
	tool := func(id, title string, t time.Duration) client.Item {
		return client.Item{ID: id, Kind: "tool", Time: ago(t), Tool: &client.ToolCall{ID: id, Title: title, Kind: "other", Status: "completed"}, Duration: 1}
	}
	withInput := func(it client.Item, in string) client.Item { it.Tool.Input = in; return it }
	items := []client.Item{
		{ID: "sec-1", Kind: "user", Time: ago(9 * time.Minute), Text: client.Zh(mockBrief)},
		tool("sec-2", "paddock · overview", 9*time.Minute),
		tool("sec-3", "paddock · list_approvals", 9*time.Minute),
		tool("sec-4", "paddock · suggest", 8*time.Minute),
		{ID: "sec-5", Kind: "agent", Time: ago(8 * time.Minute), Text: client.Zh(mockSecBrief)},
		{ID: "sec-6", Kind: "user", Time: ago(3 * time.Minute), Text: client.Zh(mockSecAsk)},
		tool("sec-7", "paddock · overview", 3*time.Minute),
		tool("sec-8", "paddock · read_messages", 3*time.Minute),
		withInput(tool("sec-9", "paddock · send_message", 2*time.Minute), `{"to":"`+client.Zh("Security review")+`"}`),
		{ID: "sec-10", Kind: "agent", Time: ago(2 * time.Minute), Text: client.Zh(mockSecBlocked) + "\n\n> " + client.Zh(mockSecSent)},
		tool("sec-11", "paddock · propose_rule", 1*time.Minute),
		tool("sec-12", "paddock · propose_retry", 1*time.Minute),
		{ID: "sec-13", Kind: "agent", Time: ago(1 * time.Minute), Text: client.Zh(mockSecParts)},
	}
	d := &client.SessionDetail{Agent: a, Task: client.Task{ID: MockSecretaryID, Title: client.Zh("Secretary Bot"), Status: client.StatusIdle, Created: a.Started, Updated: a.Updated},
		Team: []client.Agent{a}, Items: items}
	s.Last, s.LastTime, s.Unread = client.Zh(mockSecParts), ago(1*time.Minute), 2
	s.Briefs = 1
	s.Proposals = []client.ApprovalRuleProposal{{ID: "rp-1", Decision: "allow", Tool: "Bash", Pattern: "go test ./...", Project: "~/code/web",
		Reason: client.Zh(mockProposalWhy), Created: ago(1 * time.Minute)}}
	// A plan proposed for an agent that is there, in 我的时区.
	tomorrow := time.Now().In(mustZone("Asia/Shanghai")).AddDate(0, 0, 1)
	s.PlanProposals = []client.PlanProposal{{ID: "pp-1", Op: "create", Kind: "rule", Title: client.Zh("Morning CI check"), Cron: "0 9 * * *",
		TZ: "Asia/Shanghai", Project: "web", Agent: client.Zh("Backend"), AgentID: "a-backend",
		At:     time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 9, 0, 0, 0, tomorrow.Location()),
		Reason: client.Zh("You asked for a daily look at CI."), Created: ago(1 * time.Minute)}}
	s.WorkProposals = []client.WorkProposal{{ID: "wp-1", Kind: "retry", Steps: []client.WorkStep{{Action: "retry", Session: "a-pv-kimi", Target: client.Zh("Variant C"),
		Text: client.Zh("Go on with the FAQ section; the slider is done.")}}, Reason: client.Zh(mockRetryWhy), Created: ago(1 * time.Minute)}}
	// A goal it drives, with a team on it, and a team it proposes for
	// another (秘书总控).
	s.Goals = []client.SecretaryGoal{
		{ID: "sg-1", Title: client.Zh(mockGoalPasskey), Check: client.Zh(mockGoalPasskeyCheck), Deadline: now.Add(26 * time.Hour).UTC().Truncate(time.Hour),
			Project: "web", ProjectName: "web", Status: client.GoalActive, By: "person", Update: client.Zh(mockGoalPasskeyUpdate),
			Work: []client.GoalWork{
				{Session: "a-lead", Team: "t-passkey", Name: client.Zh("Lead"), TaskID: "t3", Status: "running", Report: "working"},
				{Session: "a-backend", Team: "t-passkey", Name: client.Zh("Backend"), TaskID: "t4", Status: "idle", Report: "done", Summary: client.Zh(mockGoalBackendDone)},
			}, Created: ago(30 * time.Hour), Updated: ago(4 * time.Minute)},
		{ID: "sg-2", Title: client.Zh(mockGoalDocs), Deadline: now.Add(3 * time.Hour).UTC().Truncate(time.Minute), Project: "web", ProjectName: "web",
			Status: client.GoalActive, By: "person", Risk: client.GoalSoon, Work: []client.GoalWork{}, Created: ago(20 * time.Hour), Updated: ago(2 * time.Minute)},
	}
	s.WorkProposals = append(s.WorkProposals, client.WorkProposal{ID: "wp-2", Kind: "team", Goal: "sg-2", Steps: []client.WorkStep{{Action: "team",
		Team: &client.TeamPlan{Project: "web", ProjectName: "web", Title: client.Zh(mockGoalDocs), Template: "lead_workers",
			Lead:    client.TeamPlanSeat{Agent: "claude", Model: "claude-sonnet-5-5"},
			Workers: []client.TeamPlanSeat{{Agent: "codex", Model: "gpt-5.5", Name: client.Zh("Docs")}},
			Task:    client.Zh(mockTeamTask)}}}, Reason: client.Zh(mockTeamWhy), Created: ago(1 * time.Minute)})
	s.Granted = []client.GrantedAction{{At: ago(12 * time.Minute), Proposal: "wp-0", Kinds: []string{"review"}, Units: 1,
		What: "review " + client.Zh("Backend"), Outcome: "under a standing grant; confirmed; done: review " + client.Zh("Backend")}}
	s.GrantsUsed = map[string]int{"review": 1}
	s.Marks = []client.QueueMark{{Item: "approval:ap-1", Level: "now", Note: client.Zh("Blocks the passkey work")}}
	s.LastHandled = &client.LastHandled{What: "message " + client.Zh("Security review"), Outcome: "the person did it (message)", At: ago(20 * time.Minute)}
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
			m.st.ws.Approvals[i].Suggestion = &client.SecretarySuggestion{Decision: decision, Reason: reason, Created: time.Now().UTC()}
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
	m.notify(client.Change{Kind: "workspace"})
}

// SetSecretaryBilling says how the sample's pool pays for the Bot ("key":
// API keys only, so its settings say what it costs).
func (m *Mock) SetSecretaryBilling(billing string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.ws.Secretary != nil {
		m.st.ws.Secretary.Billing = billing
	}
	m.notify(client.Change{Kind: "workspace"})
}

func (m *Mock) setSecretaryLocked(on bool) {
	if !on {
		if m.st.ws.Secretary != nil {
			m.st.ws.Secretary.Enabled = false
			m.st.ws.Secretary.Status = string(client.StatusStopped)
		}
		return
	}
	if d := m.st.sessions[MockSecretaryID]; d != nil && m.st.ws.Secretary != nil && m.st.ws.Secretary.Session != "" {
		m.st.ws.Secretary.Enabled, m.st.ws.Secretary.Status = true, string(client.StatusIdle)
		return
	}
	s, d := mockSecretary(true, time.Now())
	if old := m.st.ws.Secretary; old != nil && old.Agent != "" {
		s.SecretarySettings = old.SecretarySettings
		s.Enabled = true
	}
	m.st.ws.Secretary = s
	m.st.sessions[MockSecretaryID] = d
	m.suggestLocked("ap-1", "allow", client.Zh(mockSuggestAllow))
	m.suggestLocked("ap-6", "reject", client.Zh(mockSuggestDeny))
}

func (m *Mock) secretaryCopyLocked() *client.Secretary {
	if m.st.ws.Secretary == nil {
		return nil
	}
	s := *m.st.ws.Secretary
	s.Proposals = append([]client.ApprovalRuleProposal(nil), s.Proposals...)
	s.PlanProposals = append([]client.PlanProposal(nil), s.PlanProposals...)
	s.WorkProposals = append([]client.WorkProposal(nil), s.WorkProposals...)
	s.Marks = append([]client.QueueMark(nil), s.Marks...)
	s.Goals = append([]client.SecretaryGoal(nil), s.Goals...)
	return &s
}

var errMockSecretaryOff = fmt.Errorf("Secretary Bot is off: turn it on in Settings › Secretary Bot")

func (m *Mock) OpenSecretary(ctx context.Context) (*client.Secretary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.ws.Secretary == nil || !m.st.ws.Secretary.Enabled {
		return m.secretaryCopyLocked(), errMockSecretaryOff
	}
	m.st.ws.Secretary.Status = string(client.StatusIdle)
	m.notify(client.Change{Kind: "workspace"})
	return m.secretaryCopyLocked(), nil
}

func (m *Mock) ResetSecretary(ctx context.Context) (*client.Secretary, error) {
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
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: MockSecretaryID})
	return m.secretaryCopyLocked(), nil
}

func (m *Mock) SaveSecretary(ctx context.Context, in client.SecretarySettings) (*client.Secretary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.Act != client.SecretaryAnswer {
		in.Act = client.SecretaryAdvise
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
		d.Agent.Model, d.Agent.ModelIcon = in.Model, client.IconFor(in.Model)
	}
	m.notify(client.Change{Kind: "workspace"})
	return m.secretaryCopyLocked(), nil
}

func (m *Mock) SecretarySeen(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.st.ws.Secretary; s != nil && s.Unread > 0 {
		s.Unread = 0
		m.notify(client.Change{Kind: "workspace"})
	}
	return nil
}

// decidePlanProposal: a confirm makes the event (a rule proposal's
// effect is not modelled), a cancel drops the card.
func (m *Mock) decidePlanProposal(id string, accept bool) error {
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
			m.events = append(m.events, client.Deadline{ID: fmt.Sprintf("ev_sec_%d", len(m.events)+1), Title: p.Title, DeadlineAt: p.At,
				SessionID: p.AgentID, Status: "pending", StartPolicy: "before_deadline", BufferMinutes: 60, Created: time.Now().UTC()})
		}
		s.PlanProposals = append(s.PlanProposals[:i], s.PlanProposals[i+1:]...)
		m.notify(client.Change{Kind: "workspace"})
		return nil
	}
	return fmt.Errorf("no plan proposal %s", id)
}

func (m *Mock) decideProposal(id string, accept bool) error {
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
			m.st.rules = append(m.st.rules, client.ApprovalRule{ID: fmt.Sprintf("r-sec-%d", len(m.st.rules)+1), Decision: p.Decision, Tool: p.Tool, Pattern: p.Pattern,
				Project: p.Project, Note: p.Reason, Created: time.Now().UTC()})
		}
		s.Proposals = append(s.Proposals[:i], s.Proposals[i+1:]...)
		m.notify(client.Change{Kind: "workspace"})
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
		case client.StatusRunning:
			working++
		case client.StatusWaiting:
			waiting++
		case client.StatusError:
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
		reply = client.Zh(mockSecBlocked)
	case has("approv", "allow", "审批", "允许"):
		reply = fill(client.Zh("Approvals waiting: {0}. The routine ones carry my suggestion; take it with one click. The dangerous ones stay yours."), len(w.Approvals))
	case has("status", "progress", "going on", "进展", "情况", "怎么样"):
		reply = client.Zh("Status: the passkey team is halfway (Backend's endpoints done, Frontend wiring the button), the pricing variants are in and B is the pick, CI waits for build-server.")
	default:
		reply = fill(client.Zh("Here is what I see: {0} agents working, {1} waiting on you, {2} approvals pending, {3} stopped with an error."), working, waiting, len(w.Approvals), failed)
	}
	m.addItemLocked(id, client.Item{Kind: "tool", Tool: &client.ToolCall{ID: fmt.Sprintf("sec-t%d", len(m.st.sessions[id].Items)), Title: "paddock · overview", Kind: "other", Status: "completed"}, Duration: 1})
	m.addItemLocked(id, client.Item{Kind: "agent", Text: reply})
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
	s.Actions = []client.SecretaryAction{{ID: fmt.Sprintf("sa-mock-%d", time.Now().UnixNano()), Action: "approval", ApprovalIDs: []string{"ap-1"}, Decision: "allow",
		Reason: client.Zh(mockSuggestAllow), Created: s.LastTime.Add(-time.Second)}}
	m.notify(client.Change{Kind: "workspace"})
}

func (m *Mock) CompleteSecretaryAction(_ context.Context, id, outcome string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.st.ws.Secretary; s != nil {
		for i, card := range s.Actions {
			if card.ID == id {
				s.Actions = append([]client.SecretaryAction(nil), s.Actions...)
				s.Actions[i].Outcome = outcome
				m.notify(client.Change{Kind: "workspace"})
				return nil
			}
		}
	}
	return client.ErrUnsupported
}

func mustZone(n string) *time.Location {
	if l, err := time.LoadLocation(n); err == nil {
		return l
	}
	return time.UTC
}

// decideWorkProposal: a confirm of the sample's retry sends nothing (the
// sample runs no agent); either way the card goes.
func (m *Mock) decideWorkProposal(id string, accept bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st.ws.Secretary
	if s == nil {
		return fmt.Errorf("no proposal %s", id)
	}
	for i, p := range s.WorkProposals {
		if p.ID == id {
			s.WorkProposals = append(s.WorkProposals[:i], s.WorkProposals[i+1:]...)
			outcome := "dismissed by the person"
			if accept {
				outcome = "confirmed"
			}
			s.LastHandled = &client.LastHandled{What: p.Kind, Outcome: outcome, At: time.Now().UTC()}
			m.notify(client.Change{Kind: "workspace"})
			return nil
		}
	}
	return fmt.Errorf("no proposal %s", id)
}

// AddGoal gives the sample's client.Secretary a goal.
func (m *Mock) AddGoal(ctx context.Context, in client.GoalInput) (*client.SecretaryGoal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st.ws.Secretary
	if s == nil || !s.Enabled {
		return nil, errMockSecretaryOff
	}
	title := strings.TrimSpace(in.Title)
	g := client.SecretaryGoal{ID: fmt.Sprintf("sg-%d", len(s.Goals)+1), Title: title, Check: in.Check, Deadline: in.Deadline, Project: in.Project,
		Status: client.GoalActive, By: "person", Work: []client.GoalWork{}, Created: time.Now().UTC(), Updated: time.Now().UTC()}
	for _, t := range m.st.ws.Tasks {
		if t.ID == in.Task {
			g.Title = cmp.Or(g.Title, t.Title)
			g.Project = cmp.Or(g.Project, t.ProjectID)
			g.Work = append(g.Work, client.GoalWork{Team: t.ID, Session: t.Lead, Name: t.Title})
		}
	}
	if g.Title == "" {
		return nil, fmt.Errorf("say what the goal is")
	}
	g.ProjectName = g.Project
	s.Goals = append([]client.SecretaryGoal{g}, s.Goals...)
	m.notify(client.Change{Kind: "workspace"})
	return &g, nil
}

// PatchGoal changes the status of one of the sample's goals.
func (m *Mock) PatchGoal(ctx context.Context, id string, p client.GoalPatch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.st.ws.Secretary; s != nil {
		for i := range s.Goals {
			if s.Goals[i].ID == id {
				if p.Status != "" {
					s.Goals[i].Status = p.Status
				}
				m.notify(client.Change{Kind: "workspace"})
				return nil
			}
		}
	}
	return fmt.Errorf("no goal %s", id)
}

// Unsnooze drops the sample's snooze on item.
func (m *Mock) Unsnooze(ctx context.Context, item string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.st.ws.Secretary; s != nil {
		for i := range s.Marks {
			if s.Marks[i].Item == item {
				s.Marks[i].Snoozed = time.Time{}
			}
		}
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

var mockConfirmOptions = []client.ApprovalOption{{ID: "confirm", Name: "Confirm", Kind: "allow_once"}, {ID: "dismiss", Name: "Dismiss", Kind: "reject_once"}}

// proposalItemsLocked are the sample Secretary's proposals as queue items.
func (m *Mock) proposalItemsLocked(s *client.Secretary) []client.Approval {
	if s == nil || !s.Enabled {
		return nil
	}
	var out []client.Approval
	add := func(p client.Proposal, title string) {
		p.WhoApproves = "person"
		p.ProposedBy = cmp.Or(p.ProposedBy, client.ProposedBySecretary)
		out = append(out, client.Approval{ID: "proposal-" + p.Type + "-" + p.ID, Kind: "confirm", Agent: "Secretary", Title: title,
			Reason: p.Reason(), Options: mockConfirmOptions, Created: p.Created, Proposal: &p})
	}
	for _, r := range s.Proposals {
		add(client.Proposal{ID: r.ID, Type: client.ProposalRule, Created: r.Created, Rule: &r}, "Rule: "+r.Decision+" "+strings.TrimSpace(r.Tool+" "+r.Pattern))
	}
	for _, x := range s.PlanProposals {
		add(client.Proposal{ID: x.ID, Type: client.ProposalPlan, ProposedBy: x.ProposedBy, Created: x.Created, Plan: &x}, "Plan: "+x.Op+" "+x.Title)
	}
	for _, w := range s.WorkProposals {
		add(client.Proposal{ID: w.ID, Type: client.ProposalWork, Created: w.Created, Work: &w}, "Work: "+w.Kind)
	}
	return out
}

// answerProposal answers one of the sample's proposal items.
func (m *Mock) answerProposal(in client.AnswerInput) error {
	rest := strings.TrimPrefix(in.ID, "proposal-")
	typ, id, _ := strings.Cut(rest, "-")
	accept := in.Decision == client.DecisionConfirm || strings.HasPrefix(in.Decision, "allow")
	switch typ {
	case client.ProposalRule:
		return m.decideProposal(id, accept)
	case client.ProposalPlan:
		return m.decidePlanProposal(id, accept)
	case client.ProposalWork:
		return m.decideWorkProposal(id, accept)
	}
	return fmt.Errorf("no pending approval %s", in.ID)
}

// ProposeEvent: the sample applies a confirmed quick card at once (as the
// Hub does); unconfirmed it waits among the Secretary's plan proposals.
func (m *Mock) ProposeEvent(ctx context.Context, ev client.Deadline, confirm bool) (string, error) {
	if confirm {
		_, err := m.CreateDeadline(ctx, ev)
		return "", err
	}
	return m.queueQuick(client.PlanProposal{Op: "create", Kind: "event", Title: ev.Title, At: ev.DeadlineAt, Project: ev.ProjectID})
}

// ProposeAutoRule: as ProposeEvent, for an automatic rule.
func (m *Mock) ProposeAutoRule(ctx context.Context, r client.AutoRule, confirm bool) (string, error) {
	if confirm {
		_, err := m.SaveAutoRule(ctx, r)
		return "", err
	}
	return m.queueQuick(client.PlanProposal{Op: "create", Kind: "rule", Title: r.Name, Cron: r.When.Cron})
}

func (m *Mock) queueQuick(p client.PlanProposal) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st.ws.Secretary
	if s == nil {
		return "", client.ErrUnsupported
	}
	p.ID, p.Created, p.ProposedBy = fmt.Sprintf("pq-%d", time.Now().UnixNano()), time.Now().UTC(), client.ProposedByPersonQuick
	s.PlanProposals = append(s.PlanProposals, p)
	m.notify(client.Change{Kind: "workspace"})
	return "proposal-plan-" + p.ID, nil
}
