package sample

import (
	"context"
	"fmt"
	"slices"
	"time"

	"paddock/app/client"
)

func seedAutoRules(s *mockState, now time.Time) {
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	m, h, day := time.Minute, time.Hour, 24*time.Hour
	codex := client.Member{Role: client.RoleLead, Program: "codex", Model: "gpt-6.2-sol", Device: "Studio Mac"}
	claude := client.Member{Role: client.RoleLead, Program: "claude", Model: "claude-sonnet-5-5", Device: "Studio Mac"}
	last := lastAt(now, 3).UTC()
	s.autoRules = []client.AutoRule{
		{ID: "ru-deps", Name: "Nightly dependency update", When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 3 * * *", TZ: "Asia/Shanghai"},
			Where:   client.AutoWhere{Shape: client.WorkflowSingle, Dir: "~/Projects/Paddock", Members: []client.Member{codex}, Permission: "auto-edit"},
			What:    client.AutoWhat{Do: client.DoTask, Text: "Update dependencies, run the tests, open a PR if they pass."},
			NextRun: client.NextCron("0 3 * * *", now), LastRun: last, LastRunID: "rr-deps-3", LastStatus: client.StatusDone, Runs: 3, Created: ago(12 * day)},
		{ID: "ru-ci", Name: "Fix CI when main fails", When: client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"ci_failed"}, Branch: "main"},
			Where:   client.AutoWhere{Shape: client.WorkflowSingle, Dir: "~/Projects/platform", Members: []client.Member{claude}, Permission: "auto-edit"},
			What:    client.AutoWhat{Do: client.DoTask, Text: "CI failed on main. Find the cause in the log, fix it, push a branch and open a PR."},
			LastRun: ago(26 * h), LastRunID: "rr-ci-2", LastStatus: client.StatusDone, Runs: 2, Created: ago(5 * day)},
		{ID: "ru-pr", Name: "Follow PR #218 to merge", When: client.AutoWhen{Kind: client.WhenWatch, Source: "pr", Repo: "you/paddock", PR: 218},
			Where:   client.AutoWhere{Shape: client.WorkflowSingle, Dir: "~/Projects/Paddock", Members: []client.Member{claude}, Permission: "auto-edit"},
			What:    client.AutoWhat{Do: client.DoTask, Text: "Answer review comments and fix CI until it is merged."},
			LastRun: ago(35 * m), LastRunID: "rr-pr-1", LastStatus: client.StatusRunning, Runs: 1, Created: ago(95 * m)},
		{ID: "ru-handoff", Name: "Backend done → security review", When: client.AutoWhen{Kind: client.WhenDone, Place: "a-backend"},
			Where: client.AutoWhere{Place: "a-review"}, What: client.AutoWhat{Do: client.DoHandoff, Text: "Review the change for security problems before it is merged."},
			LastRun: ago(2 * h), LastRunID: "rr-ho-1", LastStatus: client.StatusError, LastError: "Security review was busy with another turn", Runs: 1, Created: ago(3 * day)},
		{ID: "ru-goal", Name: "Keep main green", When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 9 * * 1-5", TZ: "Asia/Shanghai"},
			Where: client.AutoWhere{Place: "a-flaky"}, What: client.AutoWhat{Do: client.DoGoal, Text: "The quota polling test passes 200 runs in a row"},
			Disabled: true, Created: ago(8 * day)},
	}
	s.autoRuns = []client.AutoRuleRun{
		{ID: "rr-pr-1", Rule: "ru-pr", Kind: client.WorkflowSingle, TaskID: "t-watch-pr", Session: "a-watch-pr", Status: client.StatusRunning, Summary: "CI check \"test\" failed on PR #218", Started: ago(35 * m)},
		{ID: "rr-ho-1", Rule: "ru-handoff", Kind: "place", TaskID: "t-passkey", Session: "a-review", Status: client.StatusError, Summary: "Security review was busy with another turn", Started: ago(2 * h), Ended: ago(2 * h)},
		{ID: "rr-deps-3", Rule: "ru-deps", Kind: client.WorkflowSingle, TaskID: "t-docs", Session: "a-docs", Status: client.StatusDone, Summary: "PR #231: 6 packages updated, tests pass", Started: last, Ended: last.Add(14 * m)},
		{ID: "rr-ci-2", Rule: "ru-ci", Kind: client.WorkflowSingle, TaskID: "t-ci", Session: "a-ci", Status: client.StatusDone, Summary: "PR #57: pin the arm64 runner image", Started: ago(26 * h), Ended: ago(25*h + 40*m)},
		{ID: "rr-deps-2", Rule: "ru-deps", Kind: client.WorkflowSingle, Status: client.StatusDone, Summary: "Nothing to update", Started: last.Add(-day), Ended: last.Add(-day + 9*m)},
		{ID: "rr-ci-1", Rule: "ru-ci", Kind: client.WorkflowSingle, Status: client.StatusDone, Summary: "Flaky test retried; passed", Started: ago(3 * day), Ended: ago(3*day - 12*m)},
		{ID: "rr-deps-1", Rule: "ru-deps", Kind: client.WorkflowSingle, Status: client.StatusError, Summary: "vite 7 breaks the build; left a note in the PR", Started: last.Add(-2 * day), Ended: last.Add(-2*day + 21*m)},
	}
}

func (m *Mock) AutoRules(ctx context.Context) ([]client.AutoRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.st.autoRules), nil
}

func (m *Mock) autoRuleLocked(id string) *client.AutoRule {
	for i := range m.st.autoRules {
		if m.st.autoRules[i].ID == id {
			return &m.st.autoRules[i]
		}
	}
	return nil
}

func (m *Mock) SaveAutoRule(ctx context.Context, r client.AutoRule) (*client.AutoRule, error) {
	if r.When.Kind == "" {
		return nil, fmt.Errorf("say when the rule starts")
	}
	if r.What.Do != client.DoReview && r.What.Do != client.DoHandoff && r.What.Text == "" {
		return nil, fmt.Errorf("say what to do: the task or the goal")
	}
	if r.Where.Place == "" && r.Where.Dir == "" {
		return nil, fmt.Errorf("give a folder (or a project) or a place")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if r.Name == "" {
		r.Name = firstLine(r.What.Text, 50)
	}
	r.NextRun = time.Time{}
	if r.When.Kind == client.WhenSchedule {
		r.NextRun = client.NextCron(r.When.Cron, now)
	}
	if old := m.autoRuleLocked(r.ID); old != nil {
		r.Created, r.LastRun, r.LastRunID, r.LastStatus, r.Runs = old.Created, old.LastRun, old.LastRunID, old.LastStatus, old.Runs
		*old = r
		return &r, nil
	}
	m.tick++
	r.ID, r.Created = fmt.Sprintf("ru-%d", m.tick), now
	m.st.autoRules = append(m.st.autoRules, r)
	return &r, nil
}

func (m *Mock) DeleteAutoRule(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.autoRules = slices.DeleteFunc(m.st.autoRules, func(r client.AutoRule) bool { return r.ID == id })
	return nil
}

func (m *Mock) EnableAutoRule(ctx context.Context, id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.autoRuleLocked(id)
	if r == nil {
		return fmt.Errorf("no rule %s", id)
	}
	r.Disabled = !on
	if on {
		r.Ended = ""
	}
	return nil
}

// RunAutoRule records a run that is done at once (the mock starts no
// agents for it).
func (m *Mock) RunAutoRule(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.autoRuleLocked(id)
	if r == nil {
		return fmt.Errorf("no rule %s", id)
	}
	now := time.Now().UTC()
	if r.What.Do == client.DoReview {
		// A review starts no run: its card comes in the agent's
		// conversation.
		in := client.ReviewInput{What: client.ReviewUncommitted, By: client.ReviewBy{Self: true}}
		if r.What.Review != nil {
			in = *r.What.Review
		}
		r.LastRun, r.LastError = now, ""
		r.Runs++
		place := r.Where.Place
		m.mu.Unlock()
		err := m.Review(ctx, place, in)
		m.mu.Lock()
		return err
	}
	m.tick++
	run := client.AutoRuleRun{ID: fmt.Sprintf("rr-%d", m.tick), Rule: id, Kind: client.WorkflowSingle, Session: r.Where.Place, Status: client.StatusDone, Summary: "Run by hand", Started: now, Ended: now}
	m.st.autoRuns = append([]client.AutoRuleRun{run}, m.st.autoRuns...)
	r.LastRun, r.LastRunID, r.LastStatus, r.LastError = now, run.ID, client.StatusDone, ""
	r.Runs++
	return nil
}

func (m *Mock) AutoRuleRuns(ctx context.Context, id string) ([]client.AutoRuleRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := map[string]string{}
	for _, r := range m.st.autoRules {
		names[r.ID] = r.Name
	}
	var out []client.AutoRuleRun
	for _, r := range m.st.autoRuns {
		if id == "" || r.Rule == id {
			r.RuleName = names[r.Rule]
			out = append(out, r)
		}
	}
	return out, nil
}
