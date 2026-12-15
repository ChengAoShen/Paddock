package sample

import (
	"fmt"
	"time"

	"paddock/app/client"
)

// seed builds the sample workspace around now.
func seed(now time.Time) *mockState {
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	in := func(d time.Duration) time.Time { return now.Add(d).UTC().Truncate(time.Second) }
	m := time.Minute

	s := &mockState{sessions: map[string]*client.SessionDetail{}}
	s.rules = []client.ApprovalRule{
		{ID: "r-1", Decision: "allow", Agent: "claude", Tool: "Bash", Pattern: "go test *", Uses: 14, Created: ago(3 * 24 * time.Hour)},
		{ID: "r-2", Decision: "allow", Tool: "Read", Note: "Reading files is always fine", Uses: 212, Created: ago(9 * 24 * time.Hour)},
		{ID: "r-3", Decision: "allow", Agent: "codex", Project: "web", Tool: "Bash", Pattern: "npm run *", Uses: 6, Created: ago(26 * time.Hour)},
		{ID: "r-4", Decision: "deny", Tool: "Bash", Pattern: "git push --force*", Note: "Never force-push", Created: ago(12 * 24 * time.Hour)},
		{ID: "r-5", Decision: "allow", Device: "build-server", Dir: "/srv/ci", Uses: 31, Created: ago(5 * 24 * time.Hour)},
	}
	w := &s.ws
	w.Source = "mock"
	w.Hub = client.HubInfo{Name: "Studio Mac", Address: "studio.local", Link: "local", Online: true, Gateway: true, Agentd: true, Encrypted: true, Perm: "full"}
	w.Here = "Studio Mac"

	w.Projects = []client.Project{
		{ID: "web", Name: "Paddock", Path: "~/Projects/Paddock", Branch: "main"},
		{ID: "paddock", Name: "Research", Path: "~/Projects/research", Branch: "main"},
		{ID: "infra", Name: "Platform", Path: "~/Projects/platform", Branch: "main"},
	}

	w.Tasks = []client.Task{
		{ID: "t-passkey", ProjectID: "web", Title: "Passkey sign-in for the web app", Status: client.StatusWaiting, Branch: "paddock/passkey-signin",
			Template: "lead-workers", Lead: "a-lead", Progress: 0.58, Created: ago(52 * m), Updated: ago(1 * m)},
		{ID: "t-pricing", ProjectID: "web", Title: "Pricing page: three variants, pick the best", Status: client.StatusRunning, Branch: "paddock/pricing",
			Template: "variants", Lead: "a-pv-claude", Progress: 0.4, Created: ago(31 * m), Updated: ago(2 * m)},
		{ID: "t-flaky", ProjectID: "paddock", Title: "Fix the flaky quota polling test", Status: client.StatusDone, Branch: "paddock/flaky-quota",
			Template: "solo", Lead: "a-flaky", Progress: 1, Created: ago(3 * time.Hour), Updated: ago(2 * time.Hour)},
		{ID: "t-docs", ProjectID: "paddock", Title: "Document the pool's quota windows", Status: client.StatusStopped,
			Template: "solo", Lead: "a-docs", Progress: 0, Created: ago(150 * m), Updated: ago(140 * m)},
		{ID: "t-ci", ProjectID: "infra", Title: "Move CI to arm64 runners", Status: client.StatusQueued, Branch: "paddock/ci-arm64",
			Template: "solo", Lead: "a-ci", Progress: 0, Created: ago(6 * m), Updated: ago(6 * m)},
	}

	span := func(start, end time.Duration, kind, label string) client.Span {
		sp := client.Span{Start: ago(start), Kind: kind, Label: label}
		if end > 0 {
			sp.End = ago(end)
		}
		return sp
	}
	w.Agents = []client.Agent{
		{ID: "a-lead", TaskID: "t-passkey", Name: "Lead", Role: client.RoleLead, Program: "claude", ProgramName: "Claude Code", Icon: "claudecode",
			Model: "claude-opus-5-5", ModelIcon: "claude", Device: "Studio Mac", Status: client.StatusRunning, Activity: "Reviewing Backend's WebAuthn handlers",
			Branch: "paddock/passkey-signin", Turns: 9, TokensIn: 412_000, TokensOut: 38_400, ContextUsed: 124_000, ContextSize: 200_000, CostUSD: 4.12, Started: ago(52 * m), Updated: ago(1 * m),
			Timeline: []client.Span{span(52*m, 47*m, "think", "Plan"), span(47*m, 41*m, "tool", "Explore codebase"), span(41*m, 38*m, "message", "Delegate"),
				span(38*m, 20*m, "wait", "Workers"), span(20*m, 12*m, "tool", "Review"), span(12*m, 0, "think", "Review handlers")}},
		{ID: "a-explore", TaskID: "t-passkey", ParentID: "a-lead", Name: "Explore", Role: client.RoleSubagent, Program: "claude", ProgramName: "Claude Code", Icon: "claudecode",
			Model: "claude-haiku-5-5", ModelIcon: "claude", Device: "Studio Mac", Status: client.StatusDone, Activity: "Mapped auth flow (14 files)",
			Turns: 1, TokensIn: 96_000, TokensOut: 4_100, CostUSD: 0.11, Started: ago(47 * m), Updated: ago(41 * m),
			Timeline: []client.Span{span(47*m, 41*m, "tool", "Read 14 files")}},
		{ID: "a-tests", TaskID: "t-passkey", ParentID: "a-lead", Name: "Test runner", Role: client.RoleSubagent, Program: "claude", ProgramName: "Claude Code", Icon: "claudecode",
			Model: "claude-haiku-5-5", ModelIcon: "claude", Device: "Studio Mac", Status: client.StatusRunning, Activity: "go test ./internal/auth/...",
			Turns: 2, TokensIn: 31_000, TokensOut: 2_200, CostUSD: 0.04, Started: ago(9 * m), Updated: ago(1 * m),
			Timeline: []client.Span{span(9*m, 0, "tool", "Run tests")}},
		{ID: "a-backend", TaskID: "t-passkey", ParentID: "a-lead", Name: "Backend", Role: client.RoleWorker, Program: "codex", ProgramName: "Codex", Icon: "codex",
			Direct: true, Account: &client.SessionAccount{Kind: "codex", Key: "codex/pro", Label: "ChatGPT Pro"},
			Model: "gpt-6.2-sol", ModelIcon: "openai", Device: "Studio Mac", Status: client.StatusWaiting, Activity: "Wants to edit internal/auth/passkey.go",
			Branch: "paddock/passkey-signin/backend", Turns: 6, TokensIn: 288_000, TokensOut: 41_900, ContextUsed: 372_000, ContextSize: 400_000, CostUSD: 0, Started: ago(40 * m), Updated: ago(2 * m),
			Timeline: []client.Span{span(40*m, 33*m, "think", "Design"), span(33*m, 14*m, "edit", "Handlers"), span(14*m, 6*m, "tool", "Tests"), span(6*m, 2*m, "edit", "Credential store"), span(2*m, 0, "wait", "Approval")}},
		{ID: "a-frontend", TaskID: "t-passkey", ParentID: "a-lead", Name: "Frontend", Role: client.RoleWorker, Program: "antigravity", ProgramName: "Antigravity CLI", Icon: "antigravity",
			Model: "gemini-3.1-pro", ModelIcon: "gemini", Device: "Studio Mac", Status: client.StatusWaiting, Activity: "Wants to run npm install",
			Branch: "paddock/passkey-signin/frontend", Turns: 5, TokensIn: 190_000, TokensOut: 27_300, CostUSD: 0, Started: ago(39 * m), Updated: ago(1 * m),
			Timeline: []client.Span{span(39*m, 30*m, "think", "Read design"), span(30*m, 11*m, "edit", "Sign-in form"), span(11*m, 4*m, "tool", "Screenshot"), span(4*m, 0, "wait", "Approval")}},
		{ID: "a-review", TaskID: "t-passkey", ParentID: "a-lead", Name: "Security review", Role: client.RoleReviewer, Program: "opencode", ProgramName: "OpenCode", Icon: "opencode",
			Model: "glm-5.3", ModelIcon: "zhipu", Device: "build-server", Direct: true, Status: client.StatusIdle, Activity: "Waiting for the handlers to land",
			Turns: 1, TokensIn: 22_000, TokensOut: 1_800, CostUSD: 0, Started: ago(35 * m), Updated: ago(25 * m),
			// OpenCode has no threshold of its own: Paddock compacts it between turns.
			ContextUsed: 168_000, ContextSize: 200_000, AutoCompact: &client.AutoCompact{At: .8, Command: "compact"},
			Timeline: []client.Span{span(35*m, 25*m, "think", "Threat model")}},

		{ID: "a-pv-claude", TaskID: "t-pricing", Name: "Variant A", Role: client.RoleLead, Program: "claude", ProgramName: "Claude Code", Icon: "claudecode",
			Model: "claude-sonnet-5-5", ModelIcon: "claude", Device: "Studio Mac", Status: client.StatusRunning, Activity: "Comparing the three variants", Mode: "ask",
			Branch: "paddock/pricing/a", Turns: 4, TokensIn: 120_000, TokensOut: 18_000, CostUSD: 1.02, Started: ago(31 * m), Updated: ago(1 * m),
			Timeline: []client.Span{span(31*m, 12*m, "edit", "Variant A"), span(12*m, 0, "think", "Compare")}},
		{ID: "a-pv-agy", TaskID: "t-pricing", Name: "Variant B", Role: client.RoleWorker, ParentID: "a-pv-claude", Program: "antigravity", ProgramName: "Antigravity CLI", Icon: "antigravity",
			Model: "gemini-3.1-pro", ModelIcon: "gemini", Device: "Studio Mac", Status: client.StatusDone, Activity: "Delivered variant B",
			Branch: "paddock/pricing/b", Turns: 3, TokensIn: 98_000, TokensOut: 21_000, Started: ago(30 * m), Updated: ago(9 * m),
			Timeline: []client.Span{span(30*m, 9*m, "edit", "Variant B")}},
		{ID: "a-pv-kimi", TaskID: "t-pricing", Name: "Variant C", Role: client.RoleWorker, ParentID: "a-pv-claude", Program: "kimi", ProgramName: "Kimi CLI", Icon: "kimi",
			Model: "kimi-k3", ModelIcon: "kimi", Device: "Studio Mac", Status: client.StatusError, Activity: "Kimi Code weekly limit reached; switched to queue",
			Branch: "paddock/pricing/c", Turns: 2, TokensIn: 64_000, TokensOut: 9_000, Started: ago(30 * m), Updated: ago(14 * m),
			Timeline: []client.Span{span(30*m, 14*m, "edit", "Variant C")}},

		{ID: "a-flaky", TaskID: "t-flaky", Name: "Lead", Role: client.RoleLead, Program: "codex", ProgramName: "Codex", Icon: "codex",
			Model: "gpt-6-luna", ModelIcon: "openai", Device: "Studio Mac", Status: client.StatusDone, Activity: "Fixed: guarded concurrent polls with a mutex",
			Branch: "paddock/flaky-quota", Turns: 3, TokensIn: 54_000, TokensOut: 6_100, Started: ago(3 * time.Hour), Updated: ago(2 * time.Hour),
			Timeline: []client.Span{span(180*m, 170*m, "think", "Reproduce"), span(170*m, 125*m, "edit", "Fix"), span(125*m, 120*m, "tool", "go test -race")}},
		// Its agent ended (the app was quit): it waits to be resumed, by Resume or a message.
		{ID: "a-docs", TaskID: "t-docs", Name: "Lead", Role: client.RoleLead, Program: "codex", ProgramName: "Codex", Icon: "codex",
			Model: "gpt-6-luna", ModelIcon: "openai", Device: "Studio Mac", Status: client.StatusStopped, Activity: "Stopped",
			Turns: 2, TokensIn: 12_000, TokensOut: 1_900, Started: ago(150 * m), Updated: ago(140 * m)},
		{ID: "a-ci", TaskID: "t-ci", Name: "Lead", Role: client.RoleLead, Program: "opencode", ProgramName: "OpenCode", Icon: "opencode",
			Model: "deepseek-v4-pro", ModelIcon: "deepseek", Device: "build-server", Status: client.StatusQueued, Activity: "Queued until build-server is free",
			Started: ago(6 * m), Updated: ago(6 * m)},
	}
	// The agents' browser is the Studio Mac's: its conversations may use
	// it, and the frontend's has (for its screenshot).
	for i := range w.Agents {
		if x := &w.Agents[i]; x.Device == "Studio Mac" && x.Role != client.RoleSubagent {
			x.Browser = client.BrowserReady
			if x.ID == "a-frontend" {
				x.Browser = client.BrowserOn
			}
		}
	}

	passkeyDiff := `--- a/internal/auth/passkey.go
+++ b/internal/auth/passkey.go
@@ -12,8 +12,24 @@ import (
 // Passkeys stores WebAuthn credentials per user.
 type Passkeys struct {
-	db *sql.DB
+	db      *sql.DB
+	rp      webauthn.RelyingParty
+	timeout time.Duration
 }

+// BeginLogin starts a discoverable login and returns the challenge.
+func (p *Passkeys) BeginLogin(ctx context.Context) (*Challenge, error) {
+	ch, err := p.rp.NewChallenge(ctx, webauthn.Discoverable)
+	if err != nil {
+		return nil, fmt.Errorf("passkey: challenge: %w", err)
+	}
+	return &Challenge{ID: ch.ID, Options: ch.Options, Expires: time.Now().Add(p.timeout)}, nil
+}
+
+// FinishLogin verifies the assertion and returns the user it signs in.
+func (p *Passkeys) FinishLogin(ctx context.Context, id string, resp []byte) (*User, error) {
+	cred, err := p.rp.Verify(ctx, id, resp)
+	if err != nil {
+		return nil, ErrBadAssertion
+	}
+	return p.userFor(ctx, cred)
+}
`
	for i := range w.Agents {
		a := &w.Agents[i]
		switch a.ID {
		case "a-review", "a-explore":
			a.Mode = "plan"
		case "a-tests", "a-flaky":
			a.Mode = "edits"
		case "a-pv-agy":
			a.Mode, a.ModeUntil = "bypass", in(22*m)
		default:
			a.Mode = "ask"
		}
	}
	// What the members reported and what became of their branches.
	for i := range w.Agents {
		a := &w.Agents[i]
		switch a.ID {
		case "a-flaky":
			a.ReportStatus, a.ReportSummary = "done", "The quota poll test raced two polls on one map; a mutex guards it now and go test -race passes 200 runs."
		case "a-pv-agy":
			a.ReportStatus, a.ReportSummary = "done", "Variant B is in screenshots/pricing-b.png; table and FAQ on one page."
			a.Merge = &client.MemberMerge{State: client.MergeMerged, Branch: "paddock/pricing/b", IntoBranch: "paddock/pricing/a", Time: ago(9 * m)}
		}
		a.History = historyFromSpans(*a, now)
	}
	w.Approvals = []client.Approval{
		{ID: "ap-1", SessionID: "a-frontend", TaskID: "t-passkey", Agent: "Antigravity CLI · Frontend", Icon: "antigravity", Kind: "execute", Tool: "Bash", Dir: "~/code/web",
			Title: "Run npm install", Command: "npm install @simplewebauthn/browser@13", Created: ago(1 * m), Options: stdOptions()},
		{ID: "ap-4", SessionID: "a-frontend", TaskID: "t-passkey", Agent: "Antigravity CLI · Frontend", Icon: "antigravity", Kind: "read", Tool: "Bash", Dir: "~/code/web", ReadOnly: true,
			Title: "List the sign-in components", Command: "ls src/routes/signin", Created: ago(1*m + 20*time.Second), Options: stdOptions()},
		{ID: "ap-2", SessionID: "a-backend", TaskID: "t-passkey", Agent: "Codex · Backend", Icon: "codex", Kind: "edit", Tool: "Edit", Dir: "~/code/web",
			Title: "Edit internal/auth/passkey.go", Files: []client.ChangedFile{{Path: "internal/auth/passkey.go", Added: 18, Removed: 1, Status: "modified"}},
			Diff: passkeyDiff, Created: ago(2 * m), Options: []client.ApprovalOption{
				{ID: "approved", Name: "Yes", Kind: "allow_once"},
				{ID: "approved_for_session", Name: "Yes, and don't ask again this session", Kind: "allow_always"},
				{ID: "abort", Name: "No, and tell Codex what to do differently", Kind: "reject_once"},
			}},
		{ID: "ap-5", SessionID: "a-backend", TaskID: "t-passkey", Agent: "Codex · Backend", Icon: "codex", Kind: "read", Tool: "Bash", Dir: "~/code/web", ReadOnly: true,
			Title: "Search for session cookie helpers", Command: "rg -n \"SetCookie\" internal/", Created: ago(2*m + 30*time.Second), Options: stdOptions()},
		{ID: "ap-6", SessionID: "a-backend", TaskID: "t-passkey", Agent: "Codex · Backend", Icon: "codex", Kind: "delete", Tool: "Bash", Dir: "~/code/web", Danger: true,
			Title: "Remove the old login fixtures", Command: "rm -rf internal/auth/testdata/legacy", Created: ago(3 * m), Options: stdOptions()},
		{ID: "ap-8", SessionID: "a-frontend", TaskID: "t-passkey", Agent: "Antigravity CLI · Frontend", Icon: "antigravity", Kind: "question",
			Title: "Two questions about the sign-in form", Created: ago(1*m + 40*time.Second), Questions: []client.Question{
				{ID: "q1", Header: "Fallback", Text: "When the browser has no WebAuthn, what should /signin offer?", Options: []client.QuestionOption{
					{Label: "Password form only", Description: "What we have today"}, {Label: "Magic link by email", Description: "Needs the mailer"}, {Label: "Both"}}, Free: true},
				{ID: "q2", Header: "Browsers", Text: "Which browsers should I test the passkey button in?", Multi: true, Options: []client.QuestionOption{
					{Label: "Safari"}, {Label: "Chrome"}, {Label: "Firefox"}, {Label: "Edge"}}},
			}, Options: []client.ApprovalOption{{ID: "reject", Name: "Skip", Kind: "reject_once"}}},
		{ID: "ap-3", SessionID: "a-pv-claude", TaskID: "t-pricing", Agent: "Claude Code · Variant A", Icon: "claudecode", Kind: "fetch", Tool: "WebFetch",
			Title: "Fetch stripe.com/pricing for reference", Command: "GET https://stripe.com/pricing", Created: ago(4 * m), Options: stdOptions()},
		{ID: "ap-7", SessionID: "a-pv-claude", TaskID: "t-pricing", Agent: "Claude Code · Variant A", Icon: "claudecode", Kind: "mode", Mode: "bypass", Minutes: 30,
			Title: "Switch to bypass for 30 minutes", Reason: "Generating 40 screenshot variants means ~200 file writes and dev-server restarts inside the worktree; asking for each would stall the comparison.",
			Created: ago(5 * m), Options: stdOptions()},
	}
	// A teammate's request its delegator (the lead) handles: not the
	// person's, shown apart.
	w.Routed = []client.Approval{
		{ID: "ap-r1", SessionID: "a-review", TaskID: "t-passkey", Agent: "Claude Code · Review", Icon: "claudecode", Kind: "execute", Tool: "Bash", Dir: "~/code/web",
			Title: "Run the auth tests", Command: "go test ./internal/auth/...", Created: ago(40 * time.Second), Options: stdOptions(),
			RoutedTo: "a-lead", RoutedToName: "Lead"},
	}

	msg := func(id, task, from, to, text string, t time.Duration) client.TeamMessage {
		return client.TeamMessage{ID: id, TaskID: task, From: from, To: to, Text: text, Time: ago(t)}
	}
	// The bus's kinds: a delegation is a "task", a report says its status.
	task := func(mm client.TeamMessage) client.TeamMessage { mm.Kind = "task"; return mm }
	report := func(mm client.TeamMessage, st string) client.TeamMessage {
		mm.Kind, mm.Report = "report", st
		return mm
	}
	w.Messages = []client.TeamMessage{
		msg("m1", "t-passkey", "you", "a-lead", "Add passkey sign-in next to the password form. Keep the password path working.", 52*m),
		task(msg("m2", "t-passkey", "a-lead", "a-backend", "Backend: add BeginLogin/FinishLogin in internal/auth with discoverable credentials. Contract in docs/auth.md §4.", 41*m)),
		task(msg("m3", "t-passkey", "a-lead", "a-frontend", "Frontend: passkey button on /signin using the challenge endpoint; fall back to password if the browser has no WebAuthn.", 41*m)),
		msg("m4", "t-passkey", "a-frontend", "a-backend", "Which JSON shape does /auth/passkey/begin return? I'm assuming {challengeId, options}.", 28*m),
		msg("m5", "t-passkey", "a-backend", "a-frontend", "Yes: {challengeId, options, expires}. options is the standard PublicKeyCredentialRequestOptions JSON.", 27*m),
		task(msg("m6", "t-passkey", "a-lead", "a-review", "Security review: please check replay protection and challenge expiry once Backend lands.", 25*m)),
		msg("m7", "t-passkey", "a-frontend", "team", "Sign-in screenshot attached to Deliverables, light and dark.", 11*m),
		msg("m8", "t-pricing", "a-pv-claude", "team", "Variant B is the cleanest; C failed on quota. I'll merge B's table with A's FAQ.", 3*m),
		msg("m9", "t-passkey", "a-lead", "you", "Backend and Frontend are both waiting on your approval. Should passkeys be required for admins, or optional?", 4*m),
		task(msg("m10", "t-pricing", "a-pv-claude", "a-pv-agy", "Variant B: a three-column table with yearly pricing first.", 30*m)),
		task(msg("m11", "t-pricing", "a-pv-claude", "a-pv-kimi", "Variant C: a single plan with a usage slider.", 30*m)),
		report(msg("m12", "t-pricing", "a-pv-agy", "a-pv-claude", "Report (done): Variant B is in screenshots/pricing-b.png; table and FAQ on one page.", 9*m), "done"),
		report(msg("m13", "t-flaky", "a-flaky", "you", "Report (done): The quota poll test raced two polls on one map; a mutex guards it now and go test -race passes 200 runs.", 120*m), "done"),
	}

	w.Accounts = []client.Account{
		{ID: "codex/pro", Provider: "codex", Label: "ChatGPT Pro", Plan: "Pro", Icon: "openai", Category: "subscription",
			Windows:  []client.QuotaWindow{{Kind: "5h", UsedPercent: 62, ResetAt: in(97 * m)}, {Kind: "week", UsedPercent: 38, ResetAt: in(3*24*time.Hour + 5*time.Hour)}},
			Requests: 1840, TokensIn: 21_400_000, TokensOut: 1_320_000, CostUSD: 96.4, CostCNY: 694, Sessions: []string{"a-backend", "a-flaky"}},
		{ID: "claude/max", Provider: "claude", Label: "Claude Max", Plan: "Max 20×", Icon: "claude", Category: "subscription", Own: true,
			Windows:  []client.QuotaWindow{{Kind: "5h", UsedPercent: 81, ResetAt: in(41 * m)}, {Kind: "week", UsedPercent: 54, ResetAt: in(4*24*time.Hour + 2*time.Hour)}},
			Requests: 2210, TokensIn: 30_900_000, TokensOut: 1_980_000, CostUSD: 151.2, CostCNY: 1089, Sessions: []string{"a-lead"},
			Long: []string{"claude-opus-4-6"}, LongCredits: []string{"claude-sonnet-4-6"}, Fast: []string{"claude-opus-5-5", "claude-fable-5-2"}, FastNote: "usage credits"},
		{ID: "claude/team", Provider: "claude", Label: "dev@studio.dev", Plan: "Team", Icon: "claude", Category: "subscription",
			Windows:  []client.QuotaWindow{{Kind: "5h", UsedPercent: 12, ResetAt: in(3*time.Hour + 20*m)}, {Kind: "week", UsedPercent: 86, ResetAt: in(2*24*time.Hour + 6*time.Hour)}},
			Requests: 120, TokensIn: 1_900_000, TokensOut: 90_000, CostUSD: 8.4, CostCNY: 60},
		{ID: "copilot/pro-plus", Provider: "copilot", Label: "GitHub Copilot", Plan: "Pro+", Icon: "githubcopilot", Category: "subscription",
			Windows:  []client.QuotaWindow{{Kind: "month", UsedPercent: 47, Used: 705, Limit: 1500, ResetAt: in(19 * 24 * time.Hour)}},
			Requests: 705, TokensIn: 6_100_000, TokensOut: 410_000, CostUSD: 28.2, CostCNY: 203},
		{ID: "zhipu/coding", Provider: "zhipu-coding", Label: "GLM Coding Plan", Plan: "Pro", Icon: "zhipu", Category: "coding-plan",
			Windows:  []client.QuotaWindow{{Kind: "5h", UsedPercent: 23, ResetAt: in(3*time.Hour + 12*m)}, {Kind: "week", UsedPercent: 12, ResetAt: in(5 * 24 * time.Hour)}},
			Requests: 412, TokensIn: 5_800_000, TokensOut: 300_000, CostUSD: 3.1, CostCNY: 22.3},
		{ID: "minimax/token-plan", Provider: "minimax", Label: "MiniMax Token Plan", Plan: "Plus", Icon: "minimax", Category: "coding-plan",
			Windows:  []client.QuotaWindow{{Kind: "5h", UsedPercent: 9, ResetAt: in(4 * time.Hour)}, {Kind: "week", UsedPercent: 31, ResetAt: in(2 * 24 * time.Hour)}},
			Requests: 230, TokensIn: 2_900_000, TokensOut: 160_000, CostUSD: 1.4, CostCNY: 10.1},
		{ID: "hunyuan/token-plan", Provider: "hunyuan", Label: "Hunyuan TokenHub", Plan: "Token Plan", Icon: "hunyuan", Category: "coding-plan",
			Windows:  []client.QuotaWindow{{Kind: "month", UsedPercent: 12, Used: 6_000_000, Limit: 50_000_000, ResetAt: in(24 * 24 * time.Hour)}},
			Requests: 88, TokensIn: 5_400_000, TokensOut: 600_000, CostUSD: 0.9, CostCNY: 6.5},
		{ID: "kimi/code", Provider: "kimi-code", Label: "Kimi Code", Plan: "Membership", Icon: "kimi", Category: "coding-plan",
			Windows:   []client.QuotaWindow{{Kind: "week", UsedPercent: 100, ResetAt: in(26 * time.Hour)}},
			RestUntil: in(26 * time.Hour), RestWhy: "weekly limit reached", Requests: 610, TokensIn: 9_200_000, TokensOut: 700_000, CostUSD: 4.6, CostCNY: 33},
		{ID: "deepseek/api", Provider: "deepseek", Label: "DeepSeek API", Icon: "deepseek", Editable: true, Category: "payg",
			Windows:  []client.QuotaWindow{{Kind: "balance", Balance: 86.4, Currency: "CNY"}},
			Requests: 1290, TokensIn: 14_000_000, TokensOut: 900_000, CostUSD: 4.9, CostCNY: 35.3},
		{ID: "ollama/local", Provider: "ollama", Label: "Ollama", Plan: "qwen3-coder:30b", Icon: "ollama", Category: "local",
			Requests: 57, TokensIn: 410_000, TokensOut: 52_000},
	}
	// This machine's own logins: Claude Code's in the pool (claude/max),
	// Codex's and Antigravity's found but kept out, Codex's lately
	// another person.
	w.OwnLogins = []client.OwnLogin{
		{Provider: "claude", Kind: "claude", Account: "claude/max", Label: "Claude Max", Pooled: true},
		{Provider: "codex", Kind: "codex", Account: "codex/own", Label: "me@example.com", Was: "work@example.com", Changed: ago(2 * time.Hour)},
		{Provider: "antigravity", Kind: "antigravity", Account: "antigravity/own", Label: "me@gmail.com"},
	}
	for _, a := range w.Accounts {
		w.CostUSD += a.CostUSD
		w.CostCNY += a.CostCNY
	}
	// Who the next direct conversation of each vendor uses (0.0.22).
	w.Direct = []client.DirectPick{
		{Kind: "claude", AutoSwitch: true, Next: "claude/max", Accounts: []client.DirectAccount{
			{Provider: "claude", ID: "max", Label: "Claude Max", Own: true, Used: 81, Reset: in(41 * m), Usable: true},
			{Provider: "claude", ID: "team", Label: "dev@studio.dev", Used: 86, Reset: in(3*time.Hour + 20*m), Usable: true}}},
		{Kind: "codex", AutoSwitch: true, Next: "codex/pro", Accounts: []client.DirectAccount{
			{Provider: "codex", ID: "pro", Label: "ChatGPT Pro", Used: 62, Reset: in(97 * m), Usable: true}}},
	}

	w.Groups = mockGroups()
	w.RouteLog = mockRouteLog(now)
	w.Flow = mockFlow(now)

	w.Programs = []client.Program{
		{ID: "claude", Name: "Claude Code", Icon: "claudecode", Device: "Studio Mac", Version: "2.0.41", Latest: "2.0.43", Installed: true, ACP: "native", Wiring: "direct", Model: "claude-opus-5-5", Install: "npm i -g @anthropic-ai/claude-code", Can: &client.ProgramCan{Verified: "2.1.340", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true}},
		{ID: "codex", Name: "Codex", Icon: "codex", Device: "Studio Mac", Version: "0.63.0", Latest: "0.63.0", Installed: true, ACP: "native", Wiring: "gateway", Model: "group/coding", Install: "npm i -g @openai/codex", Can: &client.ProgramCan{Verified: "0.172.0", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true}},
		{ID: "antigravity", Name: "Antigravity CLI", Icon: "antigravity", Device: "Studio Mac", Version: "1.4.2", Latest: "1.4.2", Installed: true, ACP: "native", Wiring: "direct", Model: "gemini-3.1-pro", Install: "brew install google/tap/agy"},
		{ID: "opencode", Name: "OpenCode", Icon: "opencode", Device: "build-server", Version: "1.0.92", Latest: "1.0.98", Installed: true, ACP: "native", Wiring: "gateway", Model: "group/cheap", Install: "npm i -g opencode-ai", Can: &client.ProgramCan{Verified: "2.4.6", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true}},
		{ID: "kimi", Name: "Kimi CLI", Icon: "kimi", Device: "Studio Mac", Version: "0.58", Latest: "0.58", Installed: true, ACP: "native", Wiring: "direct", Model: "kimi-k3", Install: "uv tool install kimi-cli", Can: &client.ProgramCan{Verified: "2.9.1", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true}},
		{ID: "qwen", Name: "Qwen Code", Icon: "qwen", Device: "Studio Mac", Installed: false, ACP: "native", Wiring: "unwired", Install: "npm i -g @qwen-code/qwen-code"},
		{ID: "copilot", Name: "GitHub Copilot CLI", Icon: "githubcopilot", Device: "Studio Mac", Version: "1.0.3", Latest: "1.0.3", Installed: true, ACP: "native", Wiring: "gateway", Model: "gpt-6.2-sol", Install: "npm i -g @github/copilot", Can: &client.ProgramCan{Verified: "1.0.123", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true}},
		{ID: "goose", Name: "Goose", Icon: "goose", Device: "Studio Mac", Version: "1.8.0", Latest: "1.8.0", Installed: true, ACP: "native", Wiring: "gateway", Model: "gpt-6.2-sol", Install: "brew install block-goose-cli", Can: &client.ProgramCan{Verified: "1.62.0", Sessions: true, Approvals: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true}},
		{ID: "pi", Name: "Pi", Icon: "pi", Device: "Studio Mac", Version: "1.8.0", Latest: "1.8.0", Installed: true, ACP: "adapter", Wiring: "gateway", Model: "group/coding", Install: "npm install -g @earendil-works/pi-coding-agent pi-acp", Can: &client.ProgramCan{Verified: "1.8.0", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, Skills: true, EditsAsk: true}},
		{ID: "gemini", Name: "Gemini CLI (legacy)", Icon: "geminicli", Device: "Studio Mac", Version: "0.17.1", Latest: "0.18.0", Installed: true, ACP: "native", Wiring: "gateway", Model: "group/coding", Install: "npm i -g @google/gemini-cli"},
		// What the programs' matrix found: own sign-in, gateway only, no MCP.
		{ID: "droid", Name: "Factory Droid", Icon: "factory", Device: "Studio Mac", Version: "1.30.0", Latest: "1.30.0", Installed: true, ACP: "native", Wiring: "gateway", Install: "npm install -g droid", SignIn: "a Factory account (run droid once and sign in)"},
		{ID: "openclaw", Name: "OpenClaw", Icon: "openclaw", Device: "Studio Mac", Version: "2026.12.5", Latest: "2026.12.5", Installed: true, ACP: "native", Wiring: "gateway", Install: "npm install -g openclaw", GatewayOnly: true},
		{ID: "codewhale", Name: "Codewhale", Icon: "deepseek", Device: "Studio Mac", Version: "0.10.4", Latest: "0.10.4", Installed: true, ACP: "native", Wiring: "gateway", Install: "npm install -g codewhale", NoMCP: true, Can: &client.ProgramCan{Verified: "0.10.4", Sessions: true, Approvals: true, LibraryMCP: true}},
	}

	w.Defaults = map[string]client.AgentDefault{
		"claude":      {Model: "claude-opus-5-5", Mode: "acceptEdits", Effort: "high"},
		"codex":       {Model: "gpt-6.2-sol", Mode: "auto", Effort: "medium"},
		"antigravity": {Model: "gemini-3.1-pro", Mode: "default"},
		"opencode":    {Model: "group/cheap", Device: "build-server", Compact: &client.CompactDefault{At: .8}},
		"kimi":        {Model: "kimi-k3"},
	}
	for i := range w.Programs {
		p := &w.Programs[i]
		p.Tunable, p.Reported = mockCaps(p.ID), mockReported(p.ID)
		if d, ok := w.Defaults[p.ID]; ok && p.Installed {
			p.Model = d.Model
		}
		if p.Installed {
			p.Wiring = "gateway"
		}
	}
	w.Models = client.ModelList(mockModelIDs, w.Groups)

	w.Devices = []client.Device{
		{ID: "studio", Name: "Studio Mac", Kind: "hub", OS: "macOS 27.2", Online: true, Agentd: "0.3.0", Release: "0.0.5", Load: 0.46, Agents: 8, Address: "studio.local", This: true, LastSeen: now},
		{ID: "build", Name: "build-server", Kind: "ssh", OS: "Ubuntu 26.04", Online: true, Agentd: "0.3.0", Release: "0.0.5", Load: 0.21, Agents: 2, Address: "build.tail1234.ts.net", LastSeen: ago(5 * time.Second)},
		{ID: "gpu", Name: "gpu-workstation", Kind: "node", OS: "Windows 11", Online: false, Agentd: "0.2.9", Address: "relay", LastSeen: ago(3 * time.Hour)},
		{ID: "iphone", Name: "iPhone", Kind: "phone", OS: "iOS 27.2", Online: true, LastSeen: ago(30 * time.Second), Perm: "approve", Route: "relay"},
		{ID: "laptop", Name: "MacBook Air", Kind: "desktop", OS: "macOS 27.2", Online: false, LastSeen: ago(26 * time.Hour), Perm: "full", Route: "lan"},
	}

	// What each machine has: the Hub what Programs says, the build server
	// fewer and older, the offline workstation nothing known.
	for _, p := range w.Programs {
		w.Devices[0].Installs = append(w.Devices[0].Installs, client.DeviceProgram{ID: p.ID, Name: p.Name, Installed: p.Installed, Version: p.Version})
		if p.Installed {
			w.Devices[0].Programs = append(w.Devices[0].Programs, p.ID)
		}
		on := map[string]string{"claude": "2.0.41", "codex": "0.61.2", "opencode": "1.0.92"}
		v, ok := on[p.ID]
		w.Devices[1].Installs = append(w.Devices[1].Installs, client.DeviceProgram{ID: p.ID, Name: p.Name, Installed: ok, Version: v})
		if ok {
			w.Devices[1].Programs = append(w.Devices[1].Programs, p.ID)
		}
	}

	w.Library = []client.LibraryItem{
		{ID: "l-style", Kind: "instructions", Name: "House style", Description: "Go and TypeScript conventions, commit messages, review checklist.", Targets: []string{"claude", "codex", "antigravity", "opencode"}, Updated: ago(26 * time.Hour)},
		{ID: "l-paddock", Kind: "instructions", Name: "Team etiquette", Description: "How to use the paddock tools: report, share, ask before large refactors.", Targets: []string{"claude", "codex", "antigravity", "opencode", "kimi"}, Updated: ago(3 * time.Hour)},
		{ID: "l-github", Kind: "mcp", Name: "github", Description: "GitHub MCP server: issues, PRs, checks.", Targets: []string{"claude", "codex", "opencode"}, Missed: []client.LibraryMiss{{Agent: "goose", Why: "own"}}, Updated: ago(4 * 24 * time.Hour),
			From: &client.LibrarySource{Catalog: "mcp:github/github-mcp-server", Repo: "github/github-mcp-server", License: "Open licence: MIT"}},
		{ID: "l-pg", Kind: "mcp", Name: "postgres (read-only)", Description: "Staging database, read-only role.", Targets: []string{"claude", "codex"}, Updated: ago(9 * 24 * time.Hour)},
		{ID: "l-notes", Kind: "skill", Name: "release-notes", Description: "Writes release notes from merged branches.", Targets: []string{"claude", "kimi", "opencode"}, Missed: []client.LibraryMiss{{Agent: "codewhale", Why: "unsupported"}}, Updated: ago(2 * 24 * time.Hour)},
		{ID: "l-skill-humanizer", Kind: "skill", Name: "humanizer", Description: "Rewrites text so it no longer sounds machine-written.", Targets: []string{"claude", "codex", "opencode", "kimi"}, Updated: ago(12 * 24 * time.Hour),
			From: &client.LibrarySource{Catalog: "skill:blader/humanizer", Repo: "blader/humanizer", Commit: "5d1e0c94b7a3f2e8c6d4a1b9e7f3c2d1a0b8e6f4", License: "Open licence: MIT"}},
		{ID: "l-sec", Kind: "subagent", Name: "security-reviewer", Description: "Reviews auth and crypto changes; never edits.", Targets: []string{"claude", "opencode"}, Updated: ago(30 * time.Hour)},
	}

	// What agents presented, then a file gone from disk (the Hub's copy
	// shows), then what tools wrote by themselves (the page's 其他文件).
	w.Deliverables = []client.Deliverable{
		{ID: "d-shot", TaskID: "t-passkey", SessionID: "a-frontend", Agent: "Frontend", Icon: "antigravity", Title: "Sign-in with passkey (screenshot)", Kind: "image", Path: "screenshots/signin.png", Mime: "image/png", Version: 2, Created: ago(11 * m), Presented: true},
		{ID: "d-proto", TaskID: "t-passkey", SessionID: "a-frontend", Agent: "Frontend", Icon: "antigravity", Title: "Sign-in prototype", Kind: "html", Path: "prototype/signin.html", Mime: "text/html", Version: 1, Created: ago(10 * m), Presented: true},
		{ID: "d-threat", TaskID: "t-passkey", SessionID: "a-review", Agent: "Security review", Icon: "opencode", Title: "Passkey threat model", Kind: "pdf", Path: "docs/threat-model.pdf", Mime: "application/pdf", Version: 1, Created: ago(25 * m), Presented: true, Device: "build-server"},
		{ID: "d-notes", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Design notes", Kind: "markdown", Path: "docs/passkey-design.md", Mime: "text/markdown", Version: 3, Created: ago(18 * m), Presented: true},
		{ID: "d-timings", TaskID: "t-passkey", SessionID: "a-backend", Agent: "Backend", Icon: "codex", Title: "Sign-in timings", Kind: "code", Path: "bench/signin-timings.csv", Mime: "text/csv", Version: 1, Created: ago(6 * m), Presented: true},
		{ID: "d-code", TaskID: "t-flaky", SessionID: "a-flaky", Agent: "Lead", Icon: "codex", Title: "poll.go (fixed)", Kind: "code", Path: "internal/pool/poll.go", Mime: "text/x-go", Version: 1, Created: ago(2 * time.Hour), Presented: true},
		{ID: "d-pricing", TaskID: "t-pricing", SessionID: "a-pv-agy", Agent: "Variant B", Icon: "antigravity", Title: "Pricing variant B", Kind: "image", Path: "screenshots/pricing-b.png", Mime: "image/png", Version: 1, Created: ago(9 * m), Presented: true},
		{ID: "d-rollout", TaskID: "t-passkey", SessionID: "a-lead", Agent: "Lead", Icon: "claudecode", Title: "Rollout checklist", Kind: "markdown", Path: "docs/rollout.md", Mime: "text/markdown", Version: 2, Created: ago(32 * m), Presented: true, Missing: true},
		{ID: "d-toolshot", TaskID: "t-passkey", SessionID: "a-frontend", Agent: "Frontend", Icon: "antigravity", Title: "Screenshot", Kind: "image", Mime: "image/png", Version: 1, Created: ago(12 * m)},
		{ID: "d-scratch", TaskID: "t-passkey", SessionID: "a-backend", Agent: "Backend", Icon: "codex", Title: "webauthn-notes.txt", Kind: "code", Path: "tmp/webauthn-notes.txt", Mime: "text/plain", Version: 1, Created: ago(15 * m)},
	}
	for i := range w.Deliverables {
		w.Deliverables[i].Size = int64(len(mockFile(w.Deliverables[i].ID)))
	}

	// A fork of the lead, from its plan: the same task by one agent alone.
	w.Agents = append(w.Agents, client.Agent{ID: "a-lead-solo", TaskID: "t-passkey", ParentID: "a-lead", Origin: "a-lead", OriginItem: "a-lead-5",
		Name: "Fork · solo", Role: client.RoleWorker, Program: "codex", ProgramName: "Codex", Icon: "codex", Model: "gpt-6.2-sol", ModelIcon: "openai",
		Device: "Studio Mac", Status: client.StatusIdle, Activity: "Tried it alone: handlers + form in one branch", Mode: "edits",
		Branch: "paddock/passkey-solo", Turns: 3, TokensIn: 120_000, TokensOut: 9_800, CostUSD: 0.94, Started: ago(40 * m), Updated: ago(22 * m)})
	for _, a := range w.Agents {
		s.sessions[a.ID] = s.buildSession(a, now, passkeyDiff)
	}
	// A fork's conversation is its origin's up to the fork point, then its own.
	for _, a := range w.Agents {
		o := s.sessions[a.Origin]
		if o == nil {
			continue
		}
		d := s.sessions[a.ID]
		var shared []client.Item
		for _, it := range o.Items {
			shared = append(shared, it)
			if it.ID == a.OriginItem {
				break
			}
		}
		own := []client.Item{
			{ID: a.ID + "-f1", Kind: "user", Time: ago(40 * m), Text: "Do it without splitting: one agent, handlers and form together, then compare with the team's branch."},
			{ID: a.ID + "-f2", Kind: "tool", Time: ago(31 * m), Tool: &client.ToolCall{ID: a.ID + "-t1", Title: "Edit internal/auth/passkey.go, web/src/routes/signin/+page.svelte", Kind: "edit", Status: "completed"}},
			{ID: a.ID + "-f3", Kind: "agent", Time: ago(22 * m), Text: "Done in one branch (paddock/passkey-solo): 164 lines across 4 files, tests pass. It skips the security pass the team is doing."},
		}
		d.Items = append(shared, own...)
		d.Busy = false
	}
	return s
}

func stdOptions() []client.ApprovalOption {
	return []client.ApprovalOption{
		{ID: "allow", Name: "Allow", Kind: "allow_once"},
		{ID: "always", Name: "Always allow", Kind: "allow_always"},
		{ID: "reject", Name: "Deny", Kind: "reject_once"},
	}
}

// buildSession makes a believable conversation for an agent.
func (s *mockState) buildSession(a client.Agent, now time.Time, passkeyDiff string) *client.SessionDetail {
	w := &s.ws
	d := &client.SessionDetail{Agent: a, Models: []client.ModelOption{{Value: a.Model, Name: a.Model}}}
	for _, t := range w.Tasks {
		if t.ID == a.TaskID {
			d.Task = t
		}
	}
	for _, o := range w.Agents {
		if o.TaskID == a.TaskID {
			d.Team = append(d.Team, o)
		}
	}
	at := func(min float64) time.Time {
		return now.Add(-time.Duration(min * float64(time.Minute))).UTC().Truncate(time.Second)
	}
	n := 0
	add := func(it client.Item) {
		n++
		it.ID = fmt.Sprintf("%s-%d", a.ID, n)
		d.Items = append(d.Items, it)
	}
	d.Commands = []client.Command{{Name: "compact", Description: "Summarize the conversation to free context"}, {Name: "review", Description: "Review the current diff"},
		{Name: "btw", Description: "Side question without derailing the task"}, {Name: "model", Description: "Switch model"}}
	switch a.ID {
	case "a-lead":
		d.Models = []client.ModelOption{{Value: "claude-opus-5-5", Name: "Claude Opus 5.5"}, {Value: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5"}, {Value: "group/coding", Name: "group/coding (pool)"}}
		add(client.Item{Kind: "user", Time: at(52), Text: "Add passkey sign-in next to the password form on /signin. Keep the password path working. Design attached.",
			Images: []client.Attachment{{Hash: "mock-design", Mime: "image/png", URL: "att:mock-design"}}})
		add(client.Item{Kind: "thought", Time: at(51.8), Duration: 14, Text: "The user wants WebAuthn discoverable credentials. The backend lives in internal/auth (Go), the web client in web/src/routes/signin. " +
			"I should map the current auth flow first, then split: backend handlers to Codex, the form to Antigravity (it did the design system), and ask OpenCode on the build server for a security pass."})
		add(client.Item{Kind: "tool", Time: at(51), Tool: &client.ToolCall{ID: "tc1", Title: "Read docs/auth.md", Kind: "read", Status: "completed", Locations: []string{"docs/auth.md"}, Output: "312 lines"}})
		add(client.Item{Kind: "subagent", Time: at(47), Sub: &client.SubAgentRef{ToolCall: "a-explore", Name: "Explore", Task: "Map the sign-in flow: routes, handlers, session cookies, tests", Status: client.StatusDone, Duration: 371, Tools: 23,
			Steps: []*client.ToolCall{
				{ID: "e1", Title: "Search \"signin\" in web/src", Kind: "search", Status: "completed"},
				{ID: "e2", Title: "Read web/src/routes/signin/+page.svelte", Kind: "read", Status: "completed", Locations: []string{"web/src/routes/signin/+page.svelte"}},
				{ID: "e3", Title: "Read internal/auth/handlers.go", Kind: "read", Status: "completed", Locations: []string{"internal/auth/handlers.go"}},
				{ID: "e4", Title: "Search \"sessions.Create\"", Kind: "search", Status: "completed"},
				{ID: "e5", Title: "Read internal/auth/sessions.go", Kind: "read", Status: "completed", Locations: []string{"internal/auth/sessions.go"}},
			},
			Summary: "Sign-in goes web/src/routes/signin → POST /auth/login (internal/auth/handlers.go) → sessions.Create. 14 files touched by auth; no WebAuthn code yet. Tests in internal/auth/*_test.go use an in-memory store.",
			Final:   "Sign-in goes `web/src/routes/signin` → `POST /auth/login` (`internal/auth/handlers.go`) → `sessions.Create`.\n\n- 14 files touched by auth; no WebAuthn code yet\n- Tests in `internal/auth/*_test.go` use an in-memory store",
			Message: "Mapped the flow; writing it up.", Live: "Read internal/auth/sessions.go", LiveKind: "tool"}})
		// A Codex-style sub-agent, still working (its steps come from its own
		// thread; its words are its latest message), and one an agent that
		// is neither Claude nor Codex spawned, which tells only its result.
		add(client.Item{Kind: "subagent", Time: at(46), Sub: &client.SubAgentRef{Name: "gpt-6.2-sol", Task: client.Zh("Review internal/auth for replay and expiry gaps"), Status: client.StatusRunning, Duration: 94, Tools: 3,
			Steps: []*client.ToolCall{
				{ID: "c1", Title: "Run git diff main -- internal/auth", Kind: "execute", Status: "completed", Input: "git diff main -- internal/auth", Output: " internal/auth/passkey.go | 88 ++++\n 1 file changed, 88 insertions(+)"},
				{ID: "c2", Title: "Read internal/auth/passkey.go", Kind: "read", Status: "completed", Locations: []string{"internal/auth/passkey.go"}, Output: "package auth …"},
				{ID: "c3", Title: "Search \"expires\" in internal/auth", Kind: "search", Status: "in_progress"},
			},
			Message: client.Zh("The challenge is stored without an expiry; FinishLogin never checks one."), Live: client.Zh("The challenge is stored without an expiry; FinishLogin never checks one."), LiveKind: "message"}})
		add(client.Item{Kind: "subagent", Time: at(45), Sub: &client.SubAgentRef{Name: "Reviewer", Task: client.Zh("Check the CSS for the new passkey button"), Status: client.StatusDone, Duration: 41,
			Summary: "The button reuses .btn-primary; no new colors. One missing focus ring on .passkey-btn:focus-visible.",
			Final:   "The button reuses `.btn-primary`; no new colors.\n\n- Missing focus ring on `.passkey-btn:focus-visible`\n- Dark mode contrast is fine"}})
		add(client.Item{Kind: "agent", Time: at(42), Text: "Here's the plan. I'll split it across the team:\n\n1. **Backend (Codex)** – `BeginLogin` / `FinishLogin` with discoverable credentials, a credential table, and handlers at `/auth/passkey/*`.\n2. **Frontend (Antigravity)** – a \"Sign in with a passkey\" button on `/signin`, falling back to the password form.\n3. **Security review (OpenCode on build-server)** – replay protection, challenge expiry, origin checks.\n\nI'll review each piece and run the tests before asking you to merge."})
		// Paddock's delegate tool starts sessions of their own: cards that open them.
		add(client.Item{Kind: "subagent", Time: at(41), Sub: &client.SubAgentRef{SessionID: "a-backend", Name: "Backend", Task: client.Zh("BeginLogin/FinishLogin + handlers, contract docs/auth.md §4"), Status: client.StatusRunning}})
		add(client.Item{Kind: "subagent", Time: at(41), Sub: &client.SubAgentRef{SessionID: "a-frontend", Name: "Frontend", Task: client.Zh("passkey button on /signin with fallback"), Status: client.StatusRunning}})
		add(client.Item{Kind: "deliverable", Time: at(18), Deliverable: "d-notes", Text: "Design notes v3"})
		add(client.Item{Kind: "notice", Time: at(15), Text: "Context compacted", Note: &client.Note{Kind: "compaction", Before: 452000, After: 38000}})
		add(client.Item{Kind: "tool", Time: at(12), Tool: &client.ToolCall{ID: "tc4", Title: "Search \"challenge\" in internal/auth", Kind: "search", Status: "completed", Output: "internal/auth/passkey.go:21\ninternal/auth/passkey_test.go:14\ninternal/auth/handlers.go:88"}})
		add(client.Item{Kind: "subagent", Time: at(9), Sub: &client.SubAgentRef{SessionID: "a-tests", Name: "Test runner", Task: "Run go test ./internal/auth/... and report failures", Status: client.StatusRunning, Duration: 520, Tools: 4}})
		add(client.Item{Kind: "deliverable", Time: at(11), Deliverable: "d-shot", Text: "Frontend shared a screenshot"})
		add(client.Item{Kind: "notice", Time: at(3), Text: "Retrying the request · attempt 2 of 10 · in 4s · overloaded",
			Note: &client.Note{Kind: "notice", Severity: "warning", Title: "Retrying the request", Detail: "attempt 2 of 10 · in 4s · overloaded"}})
		add(client.Item{Kind: "notice", Time: at(2.5), Text: "Background task finished: Run the auth tests",
			Note: &client.Note{Kind: "task", Severity: "info", Title: client.Zh("Run the auth tests"), Detail: client.TaskDone}})
		add(client.Item{Kind: "tool", Time: at(2), Tool: &client.ToolCall{ID: "tc5", Title: "Run go vet ./internal/auth/...", Kind: "execute", Status: "in_progress", Input: "go vet ./internal/auth/...",
			Output: "# paddock/web/internal/auth\ninternal/auth/passkey.go:88:2: unreachable code"}})
		add(client.Item{Kind: "agent", Time: at(1), Text: "Backend's handlers look right. One issue: `FinishLogin` doesn't check that the challenge hasn't expired before verifying. I've asked Codex to add the check; it's waiting for your approval to edit `passkey.go`."})
		d.Plan = []client.PlanEntry{{Content: "Map the current sign-in flow", Status: "completed"}, {Content: "Delegate backend and frontend", Status: "completed"},
			{Content: "Review WebAuthn handlers", Status: "in_progress"}, {Content: "Run the auth test suite", Status: "in_progress"}, {Content: "Security review sign-off", Status: "pending"}, {Content: "Merge into main", Status: "pending"}}
		d.Files = []client.ChangedFile{{Path: "docs/passkey-design.md", Added: 64, Removed: 0, Status: "added"}, {Path: "internal/auth/passkey.go", Added: 112, Removed: 4, Status: "modified"},
			{Path: "internal/auth/handlers.go", Added: 38, Removed: 2, Status: "modified"}, {Path: "web/src/routes/signin/+page.svelte", Added: 57, Removed: 9, Status: "modified"}, {Path: "web/src/lib/passkey.ts", Added: 81, Removed: 0, Status: "added"}}
		d.Checkpoints = []client.Checkpoint{{N: 1, Time: at(50), Message: "before turn 1"}, {N: 2, Time: at(42), Message: "plan written"}, {N: 3, Time: at(18), Message: "design notes v3"}, {N: 4, Time: at(2), Message: "after review"}}
		// What Claude Code runs in the background: the dev server, still
		// going, and the test run that finished.
		d.Tasks = []client.BackgroundTask{
			{ID: "bg-dev", Title: client.Zh("Start the web dev server"), Command: "npm run dev", Type: "shell", Status: client.TaskRunning, Started: at(30), CanStop: true,
				Output: "  VITE v6.2.0  ready in 412 ms\n\n  ➜  Local:   http://localhost:5173/\n  ➜  Network: use --host to expose\n  page reload src/routes/signin/+page.svelte"},
			{ID: "bg-test", Title: client.Zh("Run the auth tests"), Command: "go test ./internal/auth/...", Type: "shell", Status: client.TaskDone, Started: at(6), Ended: at(2.5), CanStop: true,
				Output: "ok  \tpaddock/web/internal/auth\t0.412s", Summary: "exit code 0"},
		}
		d.Busy = true
	case "a-explore":
		// A sub-agent Claude Code ran for the lead (its Task tool): its own
		// conversation, as the Hub reads it from Claude Code's transcript.
		add(client.Item{Kind: "user", Time: at(47), Text: "Map the sign-in flow: routes, handlers, session cookies, tests. Report the files involved and where a passkey path would plug in. Do not edit anything."})
		add(client.Item{Kind: "thought", Time: at(46.9), Duration: 4, Text: client.Zh("Start from the web route, follow the POST to its handler, then the session store. Tests last.")})
		add(client.Item{Kind: "tool", Time: at(46.8), Tool: &client.ToolCall{ID: "e1", Title: "Search \"signin\" in web/src", Kind: "search", Status: "completed",
			Output: "web/src/routes/signin/+page.svelte:3\nweb/src/routes/signin/+page.server.ts:12\nweb/src/lib/api.ts:41"}})
		add(client.Item{Kind: "tool", Time: at(46.5), Tool: &client.ToolCall{ID: "e2", Title: "Read web/src/routes/signin/+page.svelte", Kind: "read", Status: "completed", Locations: []string{"web/src/routes/signin/+page.svelte"}, Output: "118 lines"}})
		add(client.Item{Kind: "agent", Time: at(46), Text: client.Zh("The form posts to `/auth/login`. Following it to the Go side.")})
		add(client.Item{Kind: "tool", Time: at(45.6), Tool: &client.ToolCall{ID: "e3", Title: "Read internal/auth/handlers.go", Kind: "read", Status: "completed", Locations: []string{"internal/auth/handlers.go"}, Output: "204 lines"}})
		add(client.Item{Kind: "tool", Time: at(44.9), Tool: &client.ToolCall{ID: "e4", Title: "Search \"sessions.Create\"", Kind: "search", Status: "completed",
			Output: "internal/auth/handlers.go:97\ninternal/auth/sessions.go:31"}})
		add(client.Item{Kind: "tool", Time: at(44.2), Tool: &client.ToolCall{ID: "e5", Title: "Read internal/auth/sessions.go", Kind: "read", Status: "completed", Locations: []string{"internal/auth/sessions.go"}, Output: "88 lines"}})
		add(client.Item{Kind: "tool", Time: at(43), Tool: &client.ToolCall{ID: "e6", Title: "Run go test ./internal/auth/... -run Login -v", Kind: "execute", Status: "completed", Input: "go test ./internal/auth/... -run Login -v",
			Output: "=== RUN   TestLogin\n--- PASS: TestLogin (0.01s)\n=== RUN   TestLoginBadPassword\n--- PASS: TestLoginBadPassword (0.00s)\nok  \tpaddock/web/internal/auth\t0.214s"}})
		add(client.Item{Kind: "agent", Time: at(41), Text: "Sign-in goes `web/src/routes/signin` → `POST /auth/login` (`internal/auth/handlers.go`) → `sessions.Create`.\n\n" +
			"- 14 files touched by auth; no WebAuthn code yet\n- Tests in `internal/auth/*_test.go` use an in-memory store\n- A passkey path fits beside `login` in `handlers.go`: begin and finish handlers that end in the same `sessions.Create`"})
		d.Busy = false
	case "a-backend":
		add(client.Item{Kind: "user", Time: at(41), Text: "From Lead: add BeginLogin/FinishLogin in internal/auth with discoverable credentials. Contract in docs/auth.md §4."})
		add(client.Item{Kind: "thought", Time: at(40.5), Duration: 9, Text: "Need a relying party config, a credentials table, and two handlers. Reuse sessions.Create after FinishLogin."})
		add(client.Item{Kind: "tool", Time: at(33), Tool: &client.ToolCall{ID: "b1", Title: "Edit internal/auth/handlers.go", Kind: "edit", Status: "completed", Locations: []string{"internal/auth/handlers.go"},
			Diff: "--- a/internal/auth/handlers.go\n+++ b/internal/auth/handlers.go\n@@ -84,6 +84,10 @@\n \tmux.HandleFunc(\"POST /auth/login\", h.login)\n+\tmux.HandleFunc(\"POST /auth/passkey/begin\", h.passkeyBegin)\n+\tmux.HandleFunc(\"POST /auth/passkey/finish\", h.passkeyFinish)\n \tmux.HandleFunc(\"POST /auth/logout\", h.logout)\n"}})
		add(client.Item{Kind: "tool", Time: at(14), Tool: &client.ToolCall{ID: "b2", Title: "Run go test ./internal/auth/...", Kind: "execute", Status: "completed", Input: "go test ./internal/auth/...", Output: "ok  \tpaddock/web/internal/auth\t0.412s"}})
		add(client.Item{Kind: "agent", Time: at(6), Text: "Handlers and the credential store are in. Lead asked for an expiry check in FinishLogin; editing passkey.go now."})
		add(client.Item{Kind: "permission", Time: at(2), Text: "Edit internal/auth/passkey.go", Approval: "ap-2", Tool: &client.ToolCall{ID: "b3", Title: "Edit internal/auth/passkey.go", Kind: "edit", Status: "pending", Diff: passkeyDiff}})
		d.Files = []client.ChangedFile{{Path: "internal/auth/passkey.go", Added: 112, Removed: 4, Status: "modified"}, {Path: "internal/auth/handlers.go", Added: 38, Removed: 2, Status: "modified"}, {Path: "internal/auth/store.sql", Added: 12, Removed: 0, Status: "added"}}
		d.Checkpoints = []client.Checkpoint{{N: 1, Time: at(40), Message: "before turn 1"}, {N: 2, Time: at(14), Message: "handlers"}, {N: 3, Time: at(6), Message: "credential store"}}
		d.Plan = []client.PlanEntry{{Content: "Relying party config", Status: "completed"}, {Content: "Credential table", Status: "completed"}, {Content: "Begin/finish handlers", Status: "completed"}, {Content: "Challenge expiry check", Status: "in_progress"}}
		d.Commands = append(d.Commands, mockCodexCommands...) // Codex's own
		d.Busy = true
	case "a-frontend":
		add(client.Item{Kind: "user", Time: at(41), Text: "From Lead: passkey button on /signin using the challenge endpoint; fall back to password if the browser has no WebAuthn."})
		add(client.Item{Kind: "tool", Time: at(30), Tool: &client.ToolCall{ID: "f1", Title: "Edit web/src/routes/signin/+page.svelte", Kind: "edit", Status: "completed", Locations: []string{"web/src/routes/signin/+page.svelte"}}})
		add(client.Item{Kind: "tool", Time: at(11), Tool: &client.ToolCall{ID: "f2", Title: "paddock · screenshot http://localhost:5173/signin", Kind: "fetch", Status: "completed",
			Images: []client.Attachment{{Hash: "mock-design", Mime: "image/png", URL: "att:mock-design"}}}})
		add(client.Item{Kind: "deliverable", Time: at(11), Deliverable: "d-shot"})
		// A message that names an image file: the picture follows it.
		add(client.Item{Kind: "agent", Time: at(10), Text: "The button is in. Here is the sign-in screen with it: ![Sign-in screen](screenshots/signin.png)"})
		add(client.Item{Kind: "deliverable", Time: at(10), Deliverable: "d-shot"})
		add(client.Item{Kind: "permission", Time: at(1), Text: "Run npm install", Approval: "ap-1", Tool: &client.ToolCall{ID: "f3", Title: "npm install @simplewebauthn/browser@13", Kind: "execute", Status: "pending", Input: "npm install @simplewebauthn/browser@13"}})
		d.Files = []client.ChangedFile{{Path: "web/src/routes/signin/+page.svelte", Added: 57, Removed: 9, Status: "modified"}, {Path: "web/src/lib/passkey.ts", Added: 81, Removed: 0, Status: "added"}}
		d.Checkpoints = []client.Checkpoint{{N: 1, Time: at(39), Message: "before turn 1"}, {N: 2, Time: at(11), Message: "form done"}}
		d.Busy = true
	default:
		add(client.Item{Kind: "user", Time: a.Started, Text: d.Task.Title})
		if a.Status != client.StatusQueued {
			add(client.Item{Kind: "thought", Time: a.Started.Add(20 * time.Second), Duration: 6, Text: "Reading the relevant code before changing anything."})
			add(client.Item{Kind: "tool", Time: a.Started.Add(time.Minute), Tool: &client.ToolCall{ID: a.ID + "-t", Title: "Read the relevant files", Kind: "read", Status: "completed", Output: "6 files"}})
			add(client.Item{Kind: "agent", Time: a.Updated, Text: a.Activity + "."})
		}
		if a.Status == client.StatusError {
			add(client.Item{Kind: "error", Time: a.Updated, Text: "Kimi Code: weekly limit reached (resets in 26 h). Paddock queued this agent; switch its model to continue now."})
		}
		if a.Status == client.StatusDone {
			d.Checkpoints = []client.Checkpoint{{N: 1, Time: a.Started, Message: "before turn 1"}, {N: 2, Time: a.Updated, Message: "done"}}
		}
		if a.ID == "a-flaky" {
			// Codex reviewed its fix, and keeps a goal (paused, the fix done).
			d.Commands = append(d.Commands, mockCodexCommands...)
			add(client.Item{Kind: "user", Time: a.Updated.Add(time.Minute), Text: "/review"})
			r := mockReview()
			add(client.Item{Kind: "review", Time: a.Updated.Add(2 * time.Minute), Review: r, Text: client.ReviewText(r)})
			d.Files = []client.ChangedFile{{Path: "internal/pool/poll.go", Added: 14, Removed: 6, Status: "modified"}}
			d.Goal = &client.Goal{Objective: client.Zh("The quota polling test passes 200 runs in a row"), By: client.GoalByProgram, Status: client.GoalPaused, Started: time.Now().Add(-40 * time.Minute), TokensUsed: 182_000, Seconds: 1460}
		}
		d.Busy = a.Status == client.StatusRunning
	}
	return d
}

// historyFromSpans is the status history the Hub would have kept for a
// sample agent (agentd history.go): running through its activity, waiting
// while it waits for the person, idle between, then its status now.
func historyFromSpans(a client.Agent, now time.Time) []client.StatusMark {
	var h []client.StatusMark
	mark := func(t time.Time, s client.Status) {
		if n := len(h); n > 0 && h[n-1].S == s {
			return
		}
		if n := len(h); n > 0 && !t.After(h[n-1].T) {
			h[n-1].S = s
			return
		}
		h = append(h, client.StatusMark{T: t, S: s})
	}
	if a.Started.IsZero() {
		return nil
	}
	mark(a.Started, client.StatusStarting)
	var last time.Time
	for _, sp := range a.Timeline {
		if !last.IsZero() && sp.Start.After(last.Add(30*time.Second)) {
			mark(last, client.StatusIdle)
		}
		s := client.StatusRunning
		if sp.Kind == "wait" {
			s = client.StatusWaiting
			if sp.Label == "Workers" {
				s = client.StatusIdle // a lead waiting on its team
			}
		}
		mark(sp.Start, s)
		last = sp.End
		if last.IsZero() {
			last = now
		}
	}
	switch a.Status {
	case client.StatusRunning, client.StatusWaiting, client.StatusStarting:
		if last.IsZero() || !last.Before(now.Add(-time.Second)) {
			if len(a.Timeline) == 0 {
				mark(a.Started, a.Status)
			}
			break
		}
		mark(last, a.Status)
	case client.StatusQueued:
		mark(a.Started, client.StatusIdle)
	default:
		end := a.Updated
		if !last.IsZero() && last.After(end) {
			end = last
		}
		st := client.StatusIdle
		if a.Status == client.StatusStopped || a.Status == client.StatusError {
			st = a.Status
		}
		mark(end, st)
	}
	return h
}
