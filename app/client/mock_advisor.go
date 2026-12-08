package client

import "time"

// The sample's team with an advisor (advisor.go): Codex on its small
// model does the work, Claude Opus advises. In the executor's
// conversation: a consultation before it starts, a done report the
// advisor held, the fix, and the report going through.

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
	for k, v := range mockAdvisorZh {
		mockZh[k] = v
	}
}

// seedAdvisor adds the sample's team with an advisor.
func seedAdvisor(s *mockState, now time.Time) {
	// Earlier in the day than the other sample tasks: it sorts after them.
	ago := func(d time.Duration) time.Time { return now.Add(-4*time.Hour - d).UTC().Truncate(time.Second) }
	m := time.Minute
	t := Task{ID: "t-retry", ProjectID: "paddock", Title: "Add retries to the quota poller", Status: StatusDone, Branch: "paddock/quota-retries",
		Template: TemplateAdvised, Lead: "a-retry", Progress: 1, Created: ago(70 * m), Updated: ago(44 * m),
		Advisor: &TaskAdvisor{Session: "a-retry-adv", Program: "claude", Model: "claude-opus-5-5", Status: StatusIdle, ReviewDone: true, Cap: 5, Rounds: 2, Consults: 3}}
	lead := Agent{ID: "a-retry", TaskID: t.ID, Name: "Lead", Role: RoleLead, Program: "codex", ProgramName: "Codex", Icon: "codex",
		Model: "gpt-6-luna", ModelIcon: "openai", Device: "Studio Mac", Status: StatusDone, Activity: zh(mockAdvSummary),
		Branch: t.Branch, Turns: 2, TokensIn: 61_000, TokensOut: 7_400, Started: ago(70 * m), Updated: ago(44 * m),
		Timeline: []Span{{Start: ago(70 * m), End: ago(66 * m), Kind: "think", Label: "Plan"}, {Start: ago(66 * m), End: ago(52 * m), Kind: "edit", Label: "Retries"},
			{Start: ago(52 * m), End: ago(44 * m), Kind: "edit", Label: "Fix"}}}
	adv := Agent{ID: "a-retry-adv", TaskID: t.ID, ParentID: lead.ID, Name: "Advisor", NameSource: "system", Role: RoleAdvisor, Program: "claude",
		ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-opus-5-5", ModelIcon: "claude", Device: "Studio Mac", Mode: "plan",
		Status: StatusIdle, Turns: 3, TokensIn: 48_000, TokensOut: 2_900, CostUSD: 0.91, Started: ago(69 * m), Updated: ago(45 * m)}
	s.ws.Tasks = append(s.ws.Tasks, t)
	s.ws.Agents = append(s.ws.Agents, lead, adv)

	call := func(id, title, in, out string, at time.Duration) Item {
		return Item{ID: id, Kind: "tool", Time: ago(at), Tool: &ToolCall{ID: id, Title: title, Kind: "other", Status: "completed", Input: in, Output: out}, Duration: 9}
	}
	q := `{"question":"` + zh(mockAdvQuestion) + `","context":"` + zh(mockAdvContext) + `"}`
	held := "[Paddock advisor] Held: the advisor asked for changes before this is reported done (review 1 of 2).\n\nAdvisor (claude-opus-5-5):\n\n" + zh(mockAdvHeld) + "\n\nVERDICT: revise\n\nRevise, then call report(status=\"done\") again."
	items := []Item{
		{ID: "rt-1", Kind: "user", Time: ago(70 * m), Text: zh(mockAdvTask)},
		{ID: "rt-2", Kind: "agent", Time: ago(68 * m), Text: zh(mockAdvPlan)},
		call("rt-3", "paddock · consult", q, "Advisor (claude-opus-5-5):\n\n"+zh(mockAdvAnswer1), 67*m),
		{ID: "rt-4", Kind: "tool", Time: ago(60 * m), Tool: &ToolCall{ID: "rt-4", Title: "Edit internal/quota/poll.go", Kind: "edit", Status: "completed", Locations: []string{"internal/quota/poll.go"}}, Duration: 3},
		{ID: "rt-5", Kind: "tool", Time: ago(55 * m), Tool: &ToolCall{ID: "rt-5", Title: "Run go test ./internal/quota/...", Kind: "execute", Status: "completed", Input: "go test ./internal/quota/...", Output: "ok  \tpaddock/internal/quota\t0.318s"}, Duration: 4},
		call("rt-6", "paddock · report", `{"status":"done","summary":"`+zh(mockAdvSummary)+`"}`, held, 53*m),
		{ID: "rt-7", Kind: "notice", Time: ago(53 * m), Text: "The advisor asked for changes",
			Note: &Note{Kind: NoteAdvisorHeld, Severity: "warning", Detail: zh(mockAdvHeld), Agent: "claude-opus-5-5"}},
		{ID: "rt-8", Kind: "tool", Time: ago(50 * m), Tool: &ToolCall{ID: "rt-8", Title: "Edit internal/quota/poll.go", Kind: "edit", Status: "completed", Locations: []string{"internal/quota/poll.go"}}, Duration: 2},
		{ID: "rt-9", Kind: "tool", Time: ago(48 * m), Tool: &ToolCall{ID: "rt-9", Title: "Run go test ./internal/quota/...", Kind: "execute", Status: "completed", Input: "go test ./internal/quota/...", Output: "ok  \tpaddock/internal/quota\t0.342s"}, Duration: 4},
		call("rt-10", "paddock · report", `{"status":"done","summary":"`+zh(mockAdvSummary)+`"}`, "Reported done to you. The advisor reviewed it: approve.", 45*m),
		{ID: "rt-11", Kind: "agent", Time: ago(44 * m), Text: zh(mockAdvDone)},
	}
	s.sessions[lead.ID] = &SessionDetail{Agent: lead, Task: t, Team: []Agent{lead, adv}, Items: items,
		Models: []ModelOption{{Value: "gpt-6-luna", Name: "gpt-6-luna"}},
		Files:  []ChangedFile{{Path: "internal/quota/poll.go", Added: 41, Removed: 6, Status: "modified"}, {Path: "internal/quota/poll_test.go", Added: 58, Status: "added"}}}

	consult := func(id, kind, body string, at time.Duration) Item {
		head := "[Paddock consult] c-" + id + " — \"Lead\" (codex / gpt-6-luna) asks for your advice.\n\n## The task\n\n" + zh(mockAdvTask) + "\n\n## Question\n\n"
		if kind == "review" {
			head = "[Paddock consult] c-" + id + " — \"Lead\" (codex / gpt-6-luna) reports its task done; Paddock asks you to review the result first.\n\n## The task\n\n" + zh(mockAdvTask) + "\n\n## Question\n\n"
		}
		return Item{ID: "ra-" + id, Kind: "user", Time: ago(at), Text: head + body}
	}
	review := "Review this result against the task: is the task done, and done right? The agent reports it done with this summary:\n\n" + zh(mockAdvSummary)
	s.sessions[adv.ID] = &SessionDetail{Agent: adv, Task: t, Team: []Agent{lead, adv},
		Models: []ModelOption{{Value: "claude-opus-5-5", Name: "Claude Opus 5.5"}},
		Items: []Item{
			consult("1", "consult", zh(mockAdvQuestion), 67*m),
			{ID: "ra-2", Kind: "agent", Time: ago(67 * m), Text: zh(mockAdvAnswer1)},
			consult("3", "review", review, 53*m),
			{ID: "ra-4", Kind: "agent", Time: ago(53 * m), Text: zh(mockAdvHeld) + "\n\nVERDICT: revise"},
			consult("5", "review", review, 45*m),
			{ID: "ra-6", Kind: "agent", Time: ago(45 * m), Text: zh(mockAdvApprove) + "\n\nVERDICT: approve"},
		}}
}
