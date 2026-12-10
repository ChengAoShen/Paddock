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
// sub-agent sent there), the session's goal, and a review Codex ran as a
// turn. agentd's log tells the tasks and reviews as session updates
// (async_task_*, review_update) and the goal as its own "goal" event,
// which the conversation folds (fold.go).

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
	// ToolCall is the tool call that started it: a background sub-agent's
	// card (taskSub).
	ToolCall string `json:"tool_call,omitempty"`
	// CanStop: the agent stops it when asked (BackgroundOps).
	CanStop bool `json:"can_stop,omitempty"`
}

// Running reports whether the task goes on.
func (t BackgroundTask) Running() bool { return t.Status == TaskRunning || t.Status == TaskPaused }

// Goal is the session's goal (agentd's SessionGoal, its "goal" event): one
// sentence the agent works on until it is met. Every session can have
// one; By says who runs it: the program's own goal (Claude Code's and
// Codex's /goal) or Paddock's rounds (any other program). It is set,
// paused, resumed and stopped through BackgroundOps.ControlGoal (or "/goal …"
// sent as a message, which agentd takes as the same request).
type Goal struct {
	Objective string `json:"objective"`
	By        string `json:"by,omitempty"` // GoalByProgram | GoalByPaddock; "" until the agent is up
	// Status is a Goal* state: running, paused, done, stopped, failed.
	Status string `json:"state"`
	// Round and MaxRounds: Paddock's round and how many it runs before
	// it pauses (0 for a program's goal).
	Round     int       `json:"round,omitempty"`
	MaxRounds int       `json:"max_rounds,omitempty"`
	Started   time.Time `json:"started,omitzero"`
	Ended     time.Time `json:"ended,omitzero"`
	// Reason says why it paused or failed (a GoalReason*); Note is the
	// agent's own words (blocked) or the error.
	Reason string `json:"reason,omitempty"`
	Note   string `json:"note,omitempty"`
	// What the program reports it used on it (Codex through Paddock's
	// driver); TokenBudget is unused now (kept for the goal bar).
	TokensUsed  int64 `json:"tokens_used,omitempty"`
	TokenBudget int64 `json:"token_budget,omitempty"`
	Seconds     int64 `json:"seconds,omitempty"`
	// Check is the shell command that must exit 0, in the session's
	// folder, for the goal to be done once the agent says it is; Checking
	// while it runs; Checks counts its failures.
	Check    string `json:"check,omitempty"`
	Checking bool   `json:"checking,omitempty"`
	Checks   int    `json:"checks,omitempty"`
}

// Goal states (Goal.Status) and who runs it (Goal.By).
const (
	GoalRunning = "running"
	GoalPaused  = "paused"
	GoalDone    = "done"
	GoalStopped = "stopped"
	GoalFailed  = "failed"

	GoalByProgram = "program"
	GoalByPaddock = "paddock"
)

// Why a goal paused or failed (Goal.Reason).
const (
	GoalReasonRounds    = "rounds"    // Paddock's rounds ran out: Resume gives as many again
	GoalReasonCancelled = "cancelled" // its turn was stopped
	GoalReasonBlocked   = "blocked"   // the agent says it cannot go on (Note: why)
	GoalReasonError     = "error"     // its turn failed (Note: the error)
	GoalReasonRestart   = "restart"   // Paddock or the agent restarted
	GoalReasonLimited   = "limited"   // the program's own usage or budget limit
	// The agent stopped without saying the goal was met: Resume sets it
	// again, Stop ends it.
	GoalReasonUnconfirmed = "unconfirmed"
	// Its check kept failing after the agent said it was done (Note: how
	// it failed): Resume gives more rounds.
	GoalReasonCheck = "check"
)

// Goal actions (BackgroundOps.ControlGoal).
const (
	GoalSet    = "set"
	GoalPause  = "pause"
	GoalResume = "resume"
	GoalStop   = "stop" // a goal that has ended: takes it away
)

// Active reports whether the goal is running or paused (not ended).
func (g *Goal) Active() bool {
	return g != nil && (g.Status == GoalRunning || g.Status == GoalPaused)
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
	// Another agent's review (review.go): ID for Send back; By its name,
	// Program and Model what it runs, Reviewer its session; Verdict
	// approve or revise; Error why it failed. Sent: its findings went to
	// the author; Auto: a rule's review (they went by themselves), Round
	// of Rounds.
	ID       string `json:"id,omitempty"`
	By       string `json:"by,omitempty"`
	Program  string `json:"program,omitempty"`
	Model    string `json:"model,omitempty"`
	Reviewer string `json:"reviewer,omitempty"`
	Verdict  string `json:"verdict,omitempty"`
	Error    string `json:"error,omitempty"`
	Sent     bool   `json:"sent,omitempty"`
	Auto     bool   `json:"auto,omitempty"`
	Round    int    `json:"round,omitempty"`
	Rounds   int    `json:"rounds,omitempty"`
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
	// ControlGoal sets, pauses, resumes or stops the session's goal (a
	// Goal* action) at once, whatever the agent is doing, for any program:
	// agentd runs it as the program's own goal or as Paddock's rounds.
	// With GoalSet, check (at most one) is the goal's Check.
	ControlGoal(ctx context.Context, sessionID, action, objective string, check ...string) error
}

// GoalImages is a source that sets a goal with pictures, which go with the
// prompt that starts it.
type GoalImages interface {
	SetGoalWithImages(ctx context.Context, sessionID, objective, check string, images []ImageInput) error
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

func (l *Live) ControlGoal(ctx context.Context, id, action, objective string, check ...string) error {
	body := map[string]string{"action": action, "objective": objective}
	if c := strings.TrimSpace(strings.Join(check, "")); c != "" && action == GoalSet {
		body["check"] = c
	}
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/goal", body, nil)
	return oldHub(err)
}

func (l *Live) SetGoalWithImages(ctx context.Context, id, objective, check string, images []ImageInput) error {
	type img struct {
		Data string `json:"data"`
		Mime string `json:"mime_type"`
	}
	body := struct {
		Action    string `json:"action"`
		Objective string `json:"objective"`
		Check     string `json:"check,omitempty"`
		Images    []img  `json:"images,omitempty"`
	}{Action: GoalSet, Objective: objective, Check: strings.TrimSpace(check)}
	for _, im := range images {
		body.Images = append(body.Images, img{im.Data, im.Mime})
	}
	return oldHub(l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/goal", body, nil))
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
	ToolCallID  string `json:"toolCallId"`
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
	if u.ToolCallID != "" {
		bt.ToolCall = u.ToolCallID
	}
	if bt.Running() {
		c.taskSub(t, bt.ToolCall, "", "")
	}
	if bt.Title == "" {
		bt.Title = nonEmpty(bt.Command, "Background task")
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
		if c.taskSub(t, bt.ToolCall, u.State, bt.Summary) {
			// a background sub-agent's end is its card's, not a line
			c.trimTasks()
			return
		}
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
			// a background sub-agent went with its agent: its card stops
			c.taskSub(t, c.tasks[i].ToolCall, "stopped", "")
		}
	}
}

// goalEvent folds agentd's "goal" event in: the goal as it now is, or
// none. (The program's own goal_update agentd folds into it itself.)
func (c *conversation) goalEvent(raw json.RawMessage) {
	var g *Goal
	if json.Unmarshal(raw, &g) != nil || g == nil || g.Objective == "" {
		c.goal = nil
		return
	}
	c.goal = g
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
