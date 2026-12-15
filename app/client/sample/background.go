package sample

import (
	"context"
	"fmt"
	"strings"
	"time"

	"paddock/app/client"
)

// mockCodexCommands are the sample Codex's own commands beyond review.
var mockCodexCommands = []client.Command{
	{Name: client.CmdReviewBranch, Description: "Review the changes against a base branch"},
	{Name: client.CmdReviewCommit, Description: "Review a commit"},
	{Name: client.CmdGoal, Description: "Set a goal for Codex to keep pursuing (pause, resume, clear)"},
}

// mockReview is the review the sample's Codex ran of its fix.
func mockReview() *client.Review {
	return &client.Review{Target: "current changes", Text: client.Zh("Two issues in the polling fix."), Findings: []client.ReviewFinding{
		{Title: client.Zh("Stop the ticker when the poller exits"), File: "internal/pool/poll.go", Start: 42, End: 48, Priority: "P1",
			Body: client.Zh("The ticker started in run is never stopped, so each restart of the poller leaks one and the test's goroutine count grows.")},
		{Title: client.Zh("Read the clock through pool.Now"), File: "internal/pool/poll_test.go", Start: 17, End: 17, Priority: "P2",
			Body: client.Zh("The test sleeps on the wall clock while the poller reads pool.Now; move the test's clock instead of sleeping.")},
	}}
}

func (m *Mock) StopBackground(ctx context.Context, id, tid string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	for i := range d.Tasks {
		t := &d.Tasks[i]
		if t.ID != tid {
			continue
		}
		if !t.Running() {
			return nil
		}
		if !t.CanStop {
			return fmt.Errorf("the agent cannot stop this task")
		}
		t.Status, t.Ended = client.TaskStopped, time.Now().UTC()
		m.addItemLocked(id, client.Item{Kind: "notice", Text: client.TaskEndText(client.TaskStopped) + t.Title, Note: &client.Note{Kind: "task", Severity: "info", Title: t.Title, Detail: client.TaskStopped}})
		m.notify(client.Change{Kind: "session", SessionID: id})
		return nil
	}
	return fmt.Errorf("no background task %s", tid)
}

func (m *Mock) ControlGoal(ctx context.Context, id, action, objective string, check ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	if err := m.goalLocked(d, action, objective); err != nil {
		return err
	}
	if c := strings.TrimSpace(strings.Join(check, "")); c != "" && action == client.GoalSet && d.Goal != nil {
		d.Goal.Check = c
	}
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}

func (m *Mock) SetGoalWithImages(ctx context.Context, id, objective, check string, images []client.ImageInput) error {
	if err := m.ControlGoal(ctx, id, client.GoalSet, objective, check); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.goalImages == nil {
		m.goalImages = map[string]int{}
	}
	m.goalImages[id] = len(images)
	return nil
}

// GoalImageCount is how many pictures the session's goal was set with.
func (m *Mock) GoalImageCount(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.goalImages[id]
}

// goalLocked sets, pauses, resumes or stops a sample session's goal, as
// agentd does: the program's own for Claude Code and Codex, Paddock's
// rounds for the others; stopping one that has ended takes it away.
func (m *Mock) goalLocked(d *client.SessionDetail, action, objective string) error {
	switch action {
	case client.GoalSet:
		if strings.TrimSpace(objective) == "" {
			return fmt.Errorf("a goal needs an objective")
		}
		g := &client.Goal{Objective: strings.TrimSpace(objective), By: client.GoalByProgram, Status: client.GoalRunning, Started: time.Now().UTC()}
		if p := d.Agent.Program; p != "claude" && p != "codex" {
			g.By, g.Round, g.MaxRounds = client.GoalByPaddock, 1, 10
		}
		d.Goal = g
		return nil
	case client.GoalPause, client.GoalResume, client.GoalStop, "clear":
	default:
		return fmt.Errorf("unknown goal action %q", action)
	}
	if d.Goal == nil {
		return fmt.Errorf("no goal is set")
	}
	g := *d.Goal
	switch {
	case action == client.GoalPause && g.Status == client.GoalRunning:
		g.Status = client.GoalPaused
	case action == client.GoalResume && g.Status != client.GoalRunning:
		g.Status, g.Reason, g.Ended = client.GoalRunning, "", time.Time{}
	case action != client.GoalPause && action != client.GoalResume && g.Active():
		g.Status, g.Ended = client.GoalStopped, time.Now().UTC()
	case action != client.GoalPause && action != client.GoalResume:
		d.Goal = nil
		return nil
	}
	d.Goal = &g
	return nil
}

// mockCommandLocked answers a turn that is one of Codex's commands, as the
// sample's Codex does: a review card, or the goal changed. false for any
// other message.
func (m *Mock) mockCommandLocked(id string, d *client.SessionDetail, text string) bool {
	name, rest, ok := strings.Cut(strings.TrimSpace(text), " ")
	if !ok {
		name = strings.TrimSpace(text)
	}
	rest = strings.TrimSpace(rest)
	switch name {
	case "/" + client.CmdReview, "/" + client.CmdReviewBranch, "/" + client.CmdReviewCommit:
		r := mockReview()
		switch {
		case name == "/"+client.CmdReviewBranch:
			r.Target = "changes against " + rest
		case name == "/"+client.CmdReviewCommit:
			r.Target = "commit " + rest
		case rest != "":
			r.Target = rest
		}
		m.addItemLocked(id, client.Item{Kind: "review", Review: r, Text: client.ReviewText(r)})
		return true
	case "/" + client.CmdGoal:
		if rest == "" {
			return false
		}
		action, objective := strings.ToLower(rest), ""
		switch action {
		case client.GoalPause, client.GoalResume, client.GoalStop, "clear":
		default:
			action, objective = client.GoalSet, rest
		}
		if m.goalLocked(d, action, objective) == nil && (action == client.GoalSet || action == client.GoalResume) {
			m.addItemLocked(id, client.Item{Kind: "agent", Text: client.Zh("Working toward the goal.")})
		}
		return true
	}
	return false
}
