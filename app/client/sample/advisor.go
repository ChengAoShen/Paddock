package sample

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"paddock/app/client"
)

// addAdvisorLocked puts an advisor beside the task's lead.
func (m *Mock) addAdvisorLocked(t *client.Task, spec client.AdvisorSpec, now time.Time) *client.Agent {
	prog := nonEmpty(spec.Program, "claude")
	model := nonEmpty(spec.Model, map[string]string{"claude": "claude-opus-5-5", "codex": "gpt-6.2-sol"}[prog])
	def := client.DefaultAdvisorSpec()
	if spec.Cap <= 0 {
		spec.Cap = def.Cap
	}
	if spec.Rounds <= 0 {
		spec.Rounds = def.Rounds
	}
	id := t.ID + "-adv"
	a := client.Agent{ID: id, TaskID: t.ID, ParentID: t.Lead, Name: client.Zh("Advisor"), NameSource: "system", Role: client.RoleAdvisor, Program: prog,
		ProgramName: nonEmpty(client.KnownProgramName(prog), prog), Icon: client.IconFor(prog), Model: model, ModelIcon: client.IconFor(model), Device: "Studio Mac",
		Mode: "plan", Status: client.StatusIdle, Started: now, Updated: now}
	if prog == "claude" {
		a.Icon = "claudecode"
	}
	m.st.ws.Agents = append(m.st.ws.Agents, a)
	m.st.sessions[id] = &client.SessionDetail{Agent: a, Task: *t, Models: []client.ModelOption{{Value: model, Name: model}}}
	t.Advisor = &client.TaskAdvisor{Session: id, Program: prog, Model: model, Status: client.StatusIdle, ReviewPlan: spec.ReviewPlan, ReviewDone: spec.ReviewDone,
		Cap: spec.Cap, Rounds: spec.Rounds}
	return &m.st.ws.Agents[len(m.st.ws.Agents)-1]
}

func (m *Mock) AddAdvisor(ctx context.Context, taskID string, spec client.AdvisorSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil {
		return fmt.Errorf("no task %s", taskID)
	}
	if t.Advisor != nil {
		return errors.New("the team has an advisor")
	}
	m.addAdvisorLocked(t, spec, time.Now().UTC().Truncate(time.Second))
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) SetAdvisor(ctx context.Context, taskID string, spec client.AdvisorSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil || t.Advisor == nil {
		return errors.New("the team has no advisor")
	}
	a := t.Advisor
	a.ReviewPlan, a.ReviewDone = spec.ReviewPlan, spec.ReviewDone
	if spec.Cap > 0 {
		a.Cap = spec.Cap
	}
	if spec.Rounds > 0 {
		a.Rounds = spec.Rounds
	}
	if spec.Model != "" {
		a.Model = spec.Model
		if ag := m.agentLocked(a.Session); ag != nil {
			ag.Model, ag.ModelIcon = spec.Model, client.IconFor(spec.Model)
		}
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) RemoveAdvisor(ctx context.Context, taskID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil || t.Advisor == nil {
		return errors.New("the team has no advisor")
	}
	id := t.Advisor.Session
	t.Advisor = nil
	for i, a := range m.st.ws.Agents {
		if a.ID == id {
			m.st.ws.Agents = append(m.st.ws.Agents[:i], m.st.ws.Agents[i+1:]...)
			break
		}
	}
	delete(m.st.sessions, id)
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

// AskAdvisor on the mock answers after the usual delay with a canned line,
// as a notice in the conversation asked from.
func (m *Mock) AskAdvisor(ctx context.Context, taskID, sessionID, question string) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("ask a question")
	}
	m.mu.Lock()
	t := m.taskLocked(taskID)
	if t == nil || t.Advisor == nil {
		m.mu.Unlock()
		return errors.New("the team has no advisor")
	}
	model := t.Advisor.Model
	if sessionID == "" {
		sessionID = t.Lead
	}
	m.mu.Unlock()
	go func() {
		select {
		case <-time.After(m.delay):
		case <-m.closed:
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		answer := client.Zh(mockAdvisorAnswer)
		m.addItemLocked(sessionID, client.Item{Kind: "notice", Text: "The advisor answered",
			Note: &client.Note{Kind: client.NoteAdvisorAnswer, Severity: "info", Title: question, Detail: answer, Agent: model}})
		m.advisorLocked(taskID).Consults++
		m.notify(client.Change{Kind: "session", SessionID: sessionID})
		m.notify(client.Change{Kind: "workspace"})
	}()
	return nil
}

// advisorLocked is the advisor of a task the caller knows has one.
func (m *Mock) advisorLocked(taskID string) *client.TaskAdvisor {
	if t := m.taskLocked(taskID); t != nil && t.Advisor != nil {
		return t.Advisor
	}
	return &client.TaskAdvisor{}
}

// The canned exchange, in English; mockAdvisorZh has its Chinese.
const (
	mockAdvTask     = "Add retries with backoff to the quota poller. A poll must still finish within 2 s."
	mockAdvPlan     = "Plan: wrap `poll()` in a retry loop (3 tries, 200 ms backoff doubling), keep the 2 s budget with a context deadline, add a table test."
	mockAdvQuestion = "Is a retry loop inside poll() the right place, given the 2 s budget?"
	mockAdvContext  = "poll() is called every 30 s by the scheduler; the HTTP client has a 1.5 s timeout."
	mockAdvAnswer1  = "Yes, inside `poll()`, but the budget is the whole loop's: derive one context with a 2 s deadline and give each try what is left, not 1.5 s each. Three tries at 1.5 s would take 4.5 s.\n\nDo not retry on 4xx: only on timeouts and 5xx."
	mockAdvHeld     = "The loop retries on every error, 401 included: a revoked token would be tried three times each poll. Retry only on timeouts and 5xx, and add a test case for 401."
	mockAdvApprove  = "Retries are limited to timeouts and 5xx, the deadline covers the loop, the 401 case is tested. Good to go."
	mockAdvSummary  = "Retries with backoff in poll(), one 2 s deadline for the loop; table test for 200, 503, timeout and 401."
	mockAdvDone     = "Done. `poll()` retries timeouts and 5xx up to 3 times inside one 2 s deadline; 4xx fail at once. The advisor approved the result."
	// mockAdvisorAnswer is the sample advisor's answer to the person.
	mockAdvisorAnswer = "The change is sound. One thing to watch: the scheduler's 30 s tick can overlap a slow poll; a mutex around poll() would make that explicit."
)

var mockAdvisorZh = map[string]string{
	"Add retries to the quota poller": "给额度轮询加上重试",
	"Advisor":                         "顾问",
	mockAdvTask:                       "给额度轮询加上带退避的重试。每次轮询仍须在 2 秒内结束。",
	mockAdvPlan:                       "计划：在 `poll()` 里包一层重试（最多 3 次，退避 200 毫秒起翻倍），用 context 截止时间守住 2 秒预算，再加一个表驱动测试。",
	mockAdvQuestion:                   "考虑到 2 秒预算，把重试循环放在 poll() 里合适吗？",
	mockAdvContext:                    "调度器每 30 秒调用一次 poll()；HTTP 客户端超时 1.5 秒。",
	mockAdvAnswer1:                    "合适，放在 `poll()` 里，但预算是整个循环的：派生一个 2 秒截止的 context，每次尝试只用剩下的时间，而不是每次 1.5 秒。三次各 1.5 秒会用掉 4.5 秒。\n\n4xx 不要重试：只重试超时和 5xx。",
	mockAdvHeld:                       "循环对所有错误都重试，包括 401：令牌被吊销后，每次轮询都会白试三次。只重试超时和 5xx，并给 401 加一个测试用例。",
	mockAdvApprove:                    "重试只限超时和 5xx，截止时间覆盖整个循环，401 有测试。可以了。",
	mockAdvSummary:                    "poll() 加了带退避的重试，整个循环共用 2 秒截止；表驱动测试覆盖 200、503、超时和 401。",
	mockAdvDone:                       "完成。`poll()` 在同一个 2 秒截止时间内对超时和 5xx 最多重试 3 次；4xx 立即失败。顾问已认可结果。",
	mockAdvisorAnswer:                 "改动没问题。要留意一点：调度器 30 秒一次的触发可能和一次慢轮询重叠；在 poll() 外加一把互斥锁会更明确。",
}

func init() {
	client.AddZh(mockAdvisorZh)
}

// seedAdvisor adds the sample's team with an advisor.
func seedAdvisor(s *mockState, now time.Time) {
	// Earlier in the day than the other sample tasks: it sorts after them.
	ago := func(d time.Duration) time.Time { return now.Add(-4*time.Hour - d).UTC().Truncate(time.Second) }
	m := time.Minute
	t := client.Task{ID: "t-retry", ProjectID: "paddock", Title: "Add retries to the quota poller", Status: client.StatusDone, Branch: "paddock/quota-retries",
		Template: client.TemplateAdvised, Lead: "a-retry", Progress: 1, Created: ago(70 * m), Updated: ago(44 * m),
		Advisor: &client.TaskAdvisor{Session: "a-retry-adv", Program: "claude", Model: "claude-opus-5-5", Status: client.StatusIdle, ReviewDone: true, Cap: 5, Rounds: 2, Consults: 3}}
	lead := client.Agent{ID: "a-retry", TaskID: t.ID, Name: "Lead", Role: client.RoleLead, Program: "codex", ProgramName: "Codex", Icon: "codex",
		Model: "gpt-6-luna", ModelIcon: "openai", Device: "Studio Mac", Status: client.StatusDone, Activity: client.Zh(mockAdvSummary),
		Branch: t.Branch, Turns: 2, TokensIn: 61_000, TokensOut: 7_400, Started: ago(70 * m), Updated: ago(44 * m),
		Timeline: []client.Span{{Start: ago(70 * m), End: ago(66 * m), Kind: "think", Label: "Plan"}, {Start: ago(66 * m), End: ago(52 * m), Kind: "edit", Label: "Retries"},
			{Start: ago(52 * m), End: ago(44 * m), Kind: "edit", Label: "Fix"}}}
	adv := client.Agent{ID: "a-retry-adv", TaskID: t.ID, ParentID: lead.ID, Name: "Advisor", NameSource: "system", Role: client.RoleAdvisor, Program: "claude",
		ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-opus-5-5", ModelIcon: "claude", Device: "Studio Mac", Mode: "plan",
		Status: client.StatusIdle, Turns: 3, TokensIn: 48_000, TokensOut: 2_900, CostUSD: 0.91, Started: ago(69 * m), Updated: ago(45 * m)}
	s.ws.Tasks = append(s.ws.Tasks, t)
	s.ws.Agents = append(s.ws.Agents, lead, adv)

	call := func(id, title, in, out string, at time.Duration) client.Item {
		return client.Item{ID: id, Kind: "tool", Time: ago(at), Tool: &client.ToolCall{ID: id, Title: title, Kind: "other", Status: "completed", Input: in, Output: out}, Duration: 9}
	}
	q := `{"question":"` + client.Zh(mockAdvQuestion) + `","context":"` + client.Zh(mockAdvContext) + `"}`
	held := "[Paddock advisor] Held: the advisor asked for changes before this is reported done (review 1 of 2).\n\nAdvisor (claude-opus-5-5):\n\n" + client.Zh(mockAdvHeld) + "\n\nVERDICT: revise\n\nRevise, then call report(status=\"done\") again."
	items := []client.Item{
		{ID: "rt-1", Kind: "user", Time: ago(70 * m), Text: client.Zh(mockAdvTask)},
		{ID: "rt-2", Kind: "agent", Time: ago(68 * m), Text: client.Zh(mockAdvPlan)},
		call("rt-3", "paddock · consult", q, "Advisor (claude-opus-5-5):\n\n"+client.Zh(mockAdvAnswer1), 67*m),
		{ID: "rt-4", Kind: "tool", Time: ago(60 * m), Tool: &client.ToolCall{ID: "rt-4", Title: "Edit internal/quota/poll.go", Kind: "edit", Status: "completed", Locations: []string{"internal/quota/poll.go"}}, Duration: 3},
		{ID: "rt-5", Kind: "tool", Time: ago(55 * m), Tool: &client.ToolCall{ID: "rt-5", Title: "Run go test ./internal/quota/...", Kind: "execute", Status: "completed", Input: "go test ./internal/quota/...", Output: "ok  \tpaddock/internal/quota\t0.318s"}, Duration: 4},
		call("rt-6", "paddock · report", `{"status":"done","summary":"`+client.Zh(mockAdvSummary)+`"}`, held, 53*m),
		{ID: "rt-7", Kind: "notice", Time: ago(53 * m), Text: "The advisor asked for changes",
			Note: &client.Note{Kind: client.NoteAdvisorHeld, Severity: "warning", Detail: client.Zh(mockAdvHeld), Agent: "claude-opus-5-5"}},
		{ID: "rt-8", Kind: "tool", Time: ago(50 * m), Tool: &client.ToolCall{ID: "rt-8", Title: "Edit internal/quota/poll.go", Kind: "edit", Status: "completed", Locations: []string{"internal/quota/poll.go"}}, Duration: 2},
		{ID: "rt-9", Kind: "tool", Time: ago(48 * m), Tool: &client.ToolCall{ID: "rt-9", Title: "Run go test ./internal/quota/...", Kind: "execute", Status: "completed", Input: "go test ./internal/quota/...", Output: "ok  \tpaddock/internal/quota\t0.342s"}, Duration: 4},
		call("rt-10", "paddock · report", `{"status":"done","summary":"`+client.Zh(mockAdvSummary)+`"}`, "Reported done to you. The advisor reviewed it: approve.", 45*m),
		{ID: "rt-11", Kind: "agent", Time: ago(44 * m), Text: client.Zh(mockAdvDone)},
	}
	s.sessions[lead.ID] = &client.SessionDetail{Agent: lead, Task: t, Team: []client.Agent{lead, adv}, Items: items,
		Models: []client.ModelOption{{Value: "gpt-6-luna", Name: "gpt-6-luna"}},
		Files:  []client.ChangedFile{{Path: "internal/quota/poll.go", Added: 41, Removed: 6, Status: "modified"}, {Path: "internal/quota/poll_test.go", Added: 58, Status: "added"}}}

	consult := func(id, kind, body string, at time.Duration) client.Item {
		head := "[Paddock consult] c-" + id + " — \"Lead\" (codex / gpt-6-luna) asks for your advice.\n\n## The task\n\n" + client.Zh(mockAdvTask) + "\n\n## Question\n\n"
		if kind == "review" {
			head = "[Paddock consult] c-" + id + " — \"Lead\" (codex / gpt-6-luna) reports its task done; Paddock asks you to review the result first.\n\n## The task\n\n" + client.Zh(mockAdvTask) + "\n\n## Question\n\n"
		}
		return client.Item{ID: "ra-" + id, Kind: "user", Time: ago(at), Text: head + body}
	}
	review := "Review this result against the task: is the task done, and done right? The agent reports it done with this summary:\n\n" + client.Zh(mockAdvSummary)
	s.sessions[adv.ID] = &client.SessionDetail{Agent: adv, Task: t, Team: []client.Agent{lead, adv},
		Models: []client.ModelOption{{Value: "claude-opus-5-5", Name: "Claude Opus 5.5"}},
		Items: []client.Item{
			consult("1", "consult", client.Zh(mockAdvQuestion), 67*m),
			{ID: "ra-2", Kind: "agent", Time: ago(67 * m), Text: client.Zh(mockAdvAnswer1)},
			consult("3", "review", review, 53*m),
			{ID: "ra-4", Kind: "agent", Time: ago(53 * m), Text: client.Zh(mockAdvHeld) + "\n\nVERDICT: revise"},
			consult("5", "review", review, 45*m),
			{ID: "ra-6", Kind: "agent", Time: ago(45 * m), Text: client.Zh(mockAdvApprove) + "\n\nVERDICT: approve"},
		}}
}
