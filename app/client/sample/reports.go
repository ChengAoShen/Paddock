package sample

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"paddock/app/client"
)

// Reports are the sample's reports to the person: one a task, from its
// lead (a teammate's goes to its lead, 0.0.23): the passkey task's lead
// (blocked), the pricing task's (done) and the flaky test's (done).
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

func (m *Mock) AnswerReport(ctx context.Context, id, comment string) error {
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
		{ID: "t22", SessionID: "a-lead", Agent: client.Zh("Lead"), Program: "claude", Icon: "claudecode",
			TaskID: "t-passkey", Task: client.Zh("Passkey sign-in for the web app"), Project: "web",
			By: "you", Outcome: client.ReportBlocked, Time: ago(4 * m), Latest: true,
			Brief: &client.ReportBrief{Asked: client.Zh("Add passkey sign-in to the web app"), Result: client.Zh("The passkey button is on /signin, light and dark."),
				How: client.Zh("One new module and the sign-in page; checked in Safari and Chrome."), Next: client.Zh("Decide what browsers without WebAuthn get.")},
			Lines: []string{client.Zh("The passkey button is on /signin, light and dark."), client.Zh("Waiting for your answer: what should browsers without WebAuthn get?")},
			Files: []client.ReportFile{{Path: "web/src/pages/signin.tsx", Added: 82, Removed: 3}, {Path: "web/src/auth/passkey.ts", Added: 79, Removed: 2}},
			Deliverables: []client.ReportDeliverable{{ID: "d-shot", Title: client.Zh("Sign-in with passkey (screenshot)"), Path: "screenshots/signin.png"},
				{ID: "d-proto", Title: client.Zh("Sign-in prototype"), Path: "prototype/signin.html"}}},
		{ID: "t12", SessionID: "a-pv-claude", Agent: client.Zh("Variant A"), Program: "claude", Icon: "claudecode",
			TaskID: "t-pricing", Task: client.Zh("Pricing page: three variants, pick the best"), Project: "web",
			By: "you", Outcome: client.ReportDone, Time: ago(9 * m), Latest: true,
			Lines: []string{client.Zh("Variant B is in screenshots/pricing-b.png; table and FAQ on one page.")},
			Files: []client.ReportFile{{Path: "web/src/pages/pricing-b.tsx", Added: 91, Removed: 6}, {Path: "web/src/pages/pricing.css", Added: 85, Removed: 4}}},
		{ID: "s-a-retry", SessionID: "a-retry", Agent: client.Zh("Lead"), Program: "codex", Icon: "codex",
			TaskID: "t-retry", Task: client.Zh("Add retries to the quota poller"), Project: "paddock", By: "you", Outcome: client.ReportReplied, Time: ago(30 * m), Latest: true,
			Brief: &client.ReportBrief{Asked: client.Zh("Retry the quota poll when it fails"), Result: client.Zh("poll() now retries three times with backoff."),
				How: client.Zh("The whole loop shares one deadline; its tests pass."), Next: client.Zh("Say whether a 401 should be retried too.")},
			Summary: client.Zh("poll() now retries three times with backoff.\n\n- The whole loop shares one deadline.\n- `go test ./internal/quota` passes.\n\nShould a 401 be retried too?"),
			Files:   []client.ReportFile{{Path: "internal/quota/poll.go", Added: 34, Removed: 5}}},
		{ID: "t4", SessionID: "a-flaky", Agent: client.Zh("Lead"), Program: "codex", Icon: "codex",
			TaskID: "t-flaky", Task: client.Zh("Fix the flaky quota polling test"), Project: "paddock", By: "you", Outcome: client.ReportDone, Time: ago(120 * m), Latest: true,
			Lines: []string{client.Zh("The quota poll test raced two polls on one map; a mutex guards it now and go test -race passes 200 runs.")},
			Files: []client.ReportFile{{Path: "internal/quota/poll.go", Added: 76, Removed: 1}, {Path: "internal/quota/poll_test.go", Added: 91, Removed: 6}}},
	}
}
