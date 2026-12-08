package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Background tasks, goals and reviews: what an agent keeps running past
// the tool call that started it (a command put in the background, a
// sub-agent sent there), the goal Codex keeps pursuing over turns, and a
// review Codex ran as a turn. agentd's log tells all three as session
// updates (async_task_*, goal_update, review_update), which the
// conversation folds (fold.go).

// Background task statuses.
const (
	TaskRunning = "running"
	TaskPaused  = "paused"
	TaskDone    = "done"
	TaskFailed  = "failed"
	TaskStopped = "stopped"
)

// BackgroundTask is one of a session's background tasks.
type BackgroundTask struct {
	ID string `json:"id"`
	// Title is what it does, in the agent's words; Command its command
	// line when it is a shell's.
	Title   string    `json:"title"`
	Command string    `json:"command,omitempty"`
	Type    string    `json:"type,omitempty"` // shell, agent, monitor…
	Status  string    `json:"status"`         // running | paused | done | failed | stopped
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	// Output is its last lines, when the agent tells them; Summary how it
	// ended, in the agent's words.
	Output  string `json:"output,omitempty"`
	Summary string `json:"summary,omitempty"`
	// CanStop: the agent stops it when asked (BackgroundOps).
	CanStop bool `json:"can_stop,omitempty"`
}

// Running reports whether the task goes on.
func (t BackgroundTask) Running() bool { return t.Status == TaskRunning || t.Status == TaskPaused }

// Goal is the objective Codex keeps pursuing over turns (its goal mode).
type Goal struct {
	Objective string `json:"objective"`
	// Status is active, paused, blocked, usageLimited, budgetLimited or
	// complete.
	Status      string `json:"status"`
	TokensUsed  int64  `json:"tokens_used,omitempty"`
	TokenBudget int64  `json:"token_budget,omitempty"`
	Seconds     int64  `json:"seconds,omitempty"` // time spent on it
}

// Review is a code review the agent ran (Codex's /review): an item of
// kind "review" carries it.
type Review struct {
	// Target is what was reviewed, as the agent says it ("current
	// changes", "changes against main").
	Target string `json:"target,omitempty"`
	// Running until it is done; Text is its overall explanation.
	Running  bool            `json:"running,omitempty"`
	Text     string          `json:"text,omitempty"`
	Findings []ReviewFinding `json:"findings,omitempty"`
}

// ReviewFinding is one finding of a review: in File, lines Start to End.
type ReviewFinding struct {
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	File     string `json:"file,omitempty"`
	Start    int    `json:"start,omitempty"`
	End      int    `json:"end,omitempty"`
	Priority string `json:"priority,omitempty"` // P0…P3
}

// BackgroundOps are the background tasks and goals of sources that have
// them.
type BackgroundOps interface {
	// StopBackground asks the agent to stop one of the session's
	// background tasks.
	StopBackground(ctx context.Context, sessionID, taskID string) error
	// ControlGoal sets, pauses, resumes or clears the session's goal at
	// once (action set, pause, resume, clear), whatever the agent is doing:
	// agents that take a goal request (Paddock's Codex driver, the Codex ACP
	// adapter). Others are sent /goal as a message instead.
	ControlGoal(ctx context.Context, sessionID, action, objective string) error
}

// Commands of Codex's that Paddock's menus send as messages, to Paddock's
// Codex driver and the Codex ACP adapter alike.
const (
	CmdReview       = "review"        // the uncommitted changes, or what follows
	CmdReviewBranch = "review-branch" // the changes against a branch
	CmdReviewCommit = "review-commit" // one commit
	CmdGoal         = "goal"          // <objective> | pause | resume | clear
)

// HasCommand reports whether the agent lists the command name.
func HasCommand(cmds []Command, name string) bool {
	for _, c := range cmds {
		if strings.TrimPrefix(c.Name, "/") == name {
			return true
		}
	}
	return false
}

func (l *Live) StopBackground(ctx context.Context, id, tid string) error {
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/tasks/"+url.PathEscape(tid)+"/stop", struct{}{}, nil)
	return oldHub(err)
}

func (l *Live) ControlGoal(ctx context.Context, id, action, objective string) error {
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/goal", map[string]string{"action": action, "objective": objective}, nil)
	return oldHub(err)
}

// oldHub is err, or ErrOldHub when the Hub has no such route.
func oldHub(err error) error {
	if err != nil && (strings.Contains(err.Error(), "405") || strings.Contains(err.Error(), "404 Not Found")) {
		return ErrOldHub
	}
	return err
}

var _ BackgroundOps = (*Live)(nil)

// ── folding ─────────────────────────────────────────────────

// asyncTask is an async_task_* update.
type asyncTask struct {
	ID          string `json:"asyncTaskId"`
	Name        string `json:"name"`
	TaskType    string `json:"taskType"`
	Description string `json:"description"`
	CanStop     *bool  `json:"canStop"`
	State       string `json:"state"`
	Summary     string `json:"summary"`
	Command     string `json:"command"`
	Output      string `json:"output"`
}

// maxEndedTasks is how many ended tasks the conversation keeps listing.
const maxEndedTasks = 20

// task folds an async task update in; a task that ends says so in a quiet
// line of the conversation.
func (c *conversation) task(t time.Time, kind string, raw json.RawMessage) {
	var u asyncTask
	if json.Unmarshal(raw, &u) != nil || u.ID == "" {
		return
	}
	i := -1
	for j := range c.tasks {
		if c.tasks[j].ID == u.ID {
			i = j
		}
	}
	if i < 0 {
		if kind == "async_task_progress" {
			return // of a task not announced
		}
		c.tasks = append(c.tasks, BackgroundTask{ID: u.ID, Status: TaskRunning, Started: t})
		i = len(c.tasks) - 1
	}
	bt := &c.tasks[i]
	switch {
	case u.Name != "":
		bt.Title = u.Name
	case bt.Title == "":
		bt.Title = u.Description
	}
	if u.Command != "" {
		bt.Command = u.Command
	}
	if u.TaskType != "" {
		bt.Type = u.TaskType
	}
	if u.CanStop != nil {
		bt.CanStop = *u.CanStop
	}
	if u.Output != "" {
		bt.Output = u.Output
	}
	if u.Summary != "" {
		bt.Summary = u.Summary
	}
	if bt.Title == "" {
		bt.Title = firstNonEmpty(bt.Command, "Background task")
	}
	if kind != "async_task_state_update" || u.State == "" {
		return
	}
	was := bt.Running()
	switch u.State {
	case "completed":
		bt.Status = TaskDone
	case "failed":
		bt.Status = TaskFailed
	case "stopped":
		bt.Status = TaskStopped
	case "paused":
		bt.Status = TaskPaused
	default:
		bt.Status = TaskRunning
	}
	if was && !bt.Running() {
		bt.Ended = t
		c.note(t, taskEndText(bt.Status)+bt.Title, Note{Kind: "task", Severity: taskSeverity(bt.Status), Title: bt.Title, Detail: bt.Status})
		c.trimTasks()
	}
}

// taskEndText begins the line of a task that ended.
func taskEndText(status string) string {
	switch status {
	case TaskFailed:
		return "Background task failed: "
	case TaskStopped:
		return "Background task stopped: "
	}
	return "Background task finished: "
}

func taskSeverity(status string) string {
	if status == TaskFailed {
		return "warning"
	}
	return "info"
}

// trimTasks lets the oldest ended tasks go past maxEndedTasks.
func (c *conversation) trimTasks() {
	ended := 0
	for _, t := range c.tasks {
		if !t.Running() {
			ended++
		}
	}
	for i := 0; i < len(c.tasks) && ended > maxEndedTasks; {
		if !c.tasks[i].Running() {
			c.tasks = append(c.tasks[:i], c.tasks[i+1:]...)
			ended--
			continue
		}
		i++
	}
}

// tasksGone: the agent restarted or stopped, and its tasks with it.
func (c *conversation) tasksGone(t time.Time) {
	for i := range c.tasks {
		if c.tasks[i].Running() {
			c.tasks[i].Status, c.tasks[i].Ended = TaskStopped, t
		}
	}
}

// goalUpdate folds a goal_update in: the goal as it now is, or none.
func (c *conversation) goalUpdate(raw json.RawMessage) {
	var u struct {
		Goal *struct {
			Objective   string `json:"objective"`
			Status      string `json:"status"`
			TokenBudget int64  `json:"tokenBudget"`
			TokensUsed  int64  `json:"tokensUsed"`
			Seconds     int64  `json:"timeUsedSeconds"`
		} `json:"goal"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	if g := u.Goal; g != nil && g.Objective != "" {
		c.goal = &Goal{Objective: g.Objective, Status: g.Status, TokensUsed: g.TokensUsed, TokenBudget: g.TokenBudget, Seconds: g.Seconds}
	} else {
		c.goal = nil
	}
}

// reviewUpdate folds a review_update in: a review card, running until its
// findings come.
func (c *conversation) reviewUpdate(t time.Time, raw json.RawMessage) {
	var u struct {
		ID       string          `json:"id"`
		Status   string          `json:"status"`
		Target   string          `json:"target"`
		Text     string          `json:"text"`
		Findings []ReviewFinding `json:"findings"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	r := &Review{Target: u.Target, Running: u.Status != "completed", Text: u.Text, Findings: u.Findings}
	id := "review-" + u.ID
	if it := c.byID(id); it != nil && it.Review != nil {
		if r.Target == "" {
			r.Target = it.Review.Target
		}
		it.Review, it.Text = r, reviewText(r)
		return
	}
	c.add(Item{ID: id, Kind: "review", Time: t, Review: r, Text: reviewText(r)})
}

// reviewText is a review as text, for what reads the items as text.
func reviewText(r *Review) string {
	var b strings.Builder
	b.WriteString("Review")
	if r.Target != "" {
		b.WriteString(" of " + r.Target)
	}
	if r.Text != "" {
		b.WriteString(": " + r.Text)
	}
	for _, f := range r.Findings {
		b.WriteString("\n- " + f.Title)
		if f.File != "" {
			b.WriteString(" (" + f.File + ")")
		}
	}
	return b.String()
}
