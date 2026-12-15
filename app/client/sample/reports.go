package sample

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"paddock/app/client"
)

// Reports are the sample's reports: three agents of the passkey task
// (done, blocked, failed), the pricing variant and the flaky test.
func (m *Mock) Reports(ctx context.Context, limit int) ([]client.Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.reports == nil {
		m.st.reports = sampleReports(time.Now())
	}
	out := append([]client.Report(nil), m.st.reports...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Mock) AcceptReport(ctx context.Context, id string) error {
	return m.setReport(id, func(r *client.Report) error {
		if r.Outcome != client.ReportDone {
			return fmt.Errorf("only a done report is accepted")
		}
		r.State, r.StateAt = client.ReportAccepted, time.Now()
		return nil
	})
}

func (m *Mock) SendBackReport(ctx context.Context, id, comment string) error {
	if strings.TrimSpace(comment) == "" {
		return fmt.Errorf("say what is to change")
	}
	return m.setReport(id, func(r *client.Report) error {
		r.State, r.StateAt, r.Comment = client.ReportSentBack, time.Now(), strings.TrimSpace(comment)
		return nil
	})
}

func (m *Mock) setReport(id string, f func(r *client.Report) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.reports == nil {
		m.st.reports = sampleReports(time.Now())
	}
	for i := range m.st.reports {
		if m.st.reports[i].ID == id {
			if err := f(&m.st.reports[i]); err != nil {
				return err
			}
			m.notify(client.Change{Kind: "workspace"})
			return nil
		}
	}
	return fmt.Errorf("no report %s", id)
}

func sampleReports(now time.Time) []client.Report {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	m := time.Minute
	return []client.Report{
		{ID: "t21", SessionID: "a-backend", Agent: client.Zh("Backend"), Program: "codex", Icon: "codex", Model: "gpt-6-sol",
			TaskID: "t-passkey", Task: client.Zh("Passkey sign-in for the web app"), Assignment: client.Zh("Add BeginLogin/FinishLogin in internal/auth with discoverable credentials. Contract in docs/auth.md §4."), Project: "web",
			By: "a-lead", ByName: client.Zh("Lead"), Outcome: client.ReportDone, Time: ago(6 * m), Latest: true, Branch: "paddock/backend-passkey",
			Lines: []string{client.Zh("BeginLogin and FinishLogin are in internal/auth, with discoverable credentials."),
				client.Zh("Challenges expire after 5 minutes and are used once."), client.Zh("go test ./internal/auth passes; timings are in the deliverables.")},
			Files: []client.ReportFile{{Path: "internal/auth/passkey.go", Added: 82, Removed: 3}, {Path: "internal/auth/passkey_test.go", Added: 97, Removed: 1},
				{Path: "internal/auth/store.go", Added: 76, Removed: 1}, {Path: "docs/auth.md", Added: 46, Removed: 5}},
			Deliverables: []client.ReportDeliverable{{ID: "d-timings", Title: client.Zh("Sign-in timings"), Path: "bench/signin-timings.csv"}}},
		{ID: "t22", SessionID: "a-frontend", Agent: client.Zh("Frontend"), Program: "antigravity", Icon: "antigravity",
			TaskID: "t-passkey", Task: client.Zh("Passkey sign-in for the web app"), Assignment: client.Zh("Passkey button on /signin, password as the fallback."), Project: "web",
			By: "a-lead", ByName: client.Zh("Lead"), Outcome: client.ReportBlocked, Time: ago(4 * m), Latest: true,
			Lines: []string{client.Zh("The passkey button is on /signin, light and dark."), client.Zh("Waiting for your answer: what should browsers without WebAuthn get?")},
			Files: []client.ReportFile{{Path: "web/src/pages/signin.tsx", Added: 82, Removed: 3}, {Path: "web/src/auth/passkey.ts", Added: 79, Removed: 2}},
			Deliverables: []client.ReportDeliverable{{ID: "d-shot", Title: client.Zh("Sign-in with passkey (screenshot)"), Path: "screenshots/signin.png"},
				{ID: "d-proto", Title: client.Zh("Sign-in prototype"), Path: "prototype/signin.html"}}},
		{ID: "t13", SessionID: "a-pv-kimi", Agent: client.Zh("Variant C"), Program: "kimi", Icon: "kimi",
			TaskID: "t-pricing", Task: client.Zh("Pricing page: three variants, pick the best"), Assignment: client.Zh("Variant C: a single plan with a usage slider."), Project: "web",
			By: "a-pv-claude", ByName: client.Zh("Variant A"), Outcome: client.ReportFailed, Time: ago(12 * m), Latest: true,
			Lines: []string{client.Zh("Stopped halfway: the Kimi Code account reached its weekly limit."), client.Zh("The slider works; the FAQ section is not done.")},
			Files: []client.ReportFile{{Path: "web/src/pages/pricing-c.tsx", Added: 91, Removed: 6}}},
		{ID: "t12", SessionID: "a-pv-agy", Agent: client.Zh("Variant B"), Program: "antigravity", Icon: "antigravity",
			TaskID: "t-pricing", Task: client.Zh("Pricing page: three variants, pick the best"), Assignment: client.Zh("Variant B: a three-column table with yearly pricing first."), Project: "web",
			By: "a-pv-claude", ByName: client.Zh("Variant A"), Outcome: client.ReportDone, Time: ago(9 * m), Latest: true,
			Lines: []string{client.Zh("Variant B is in screenshots/pricing-b.png; table and FAQ on one page.")},
			Files: []client.ReportFile{{Path: "web/src/pages/pricing-b.tsx", Added: 91, Removed: 6}, {Path: "web/src/pages/pricing.css", Added: 85, Removed: 4}}},
		{ID: "t4", SessionID: "a-flaky", Agent: client.Zh("Lead"), Program: "codex", Icon: "codex",
			TaskID: "t-flaky", Task: client.Zh("Fix the flaky quota polling test"), Project: "paddock", By: "you", Outcome: client.ReportDone, Time: ago(120 * m), Latest: true,
			State: client.ReportAccepted, StateAt: ago(100 * m),
			Lines: []string{client.Zh("The quota poll test raced two polls on one map; a mutex guards it now and go test -race passes 200 runs.")},
			Files: []client.ReportFile{{Path: "internal/quota/poll.go", Added: 76, Removed: 1}, {Path: "internal/quota/poll_test.go", Added: 91, Removed: 6}}},
	}
}
