package acp

import (
	"context"
	"encoding/json"
	"strings"
)

// Background tasks: work an agent keeps running past the tool call that
// started it (a command run in the background, a sub-agent sent there).
// The updates and the stop request are the extension the Claude Code and
// Codex ACP adapters ship ("async tasks"), which Paddock's own drivers
// speak as well: a task is announced once (async_task_spawned), may tell
// more as it runs (async_task_progress: only the fields that changed) and
// ends with its state (async_task_state_update). _session/async_task/stop
// asks the agent to stop one.
const (
	UpdateAsyncTaskSpawned  = "async_task_spawned"
	UpdateAsyncTaskProgress = "async_task_progress"
	UpdateAsyncTaskState    = "async_task_state_update"
	AsyncTaskStopMethod     = "_session/async_task/stop"
)

// Background task states. Running and paused go on; the others end it.
const (
	TaskRunning   = "running"
	TaskPaused    = "paused"
	TaskCompleted = "completed"
	TaskFailed    = "failed"
	TaskStopped   = "stopped"
)

// TaskEnded reports whether a task in state has ended.
func TaskEnded(state string) bool {
	return state == TaskCompleted || state == TaskFailed || state == TaskStopped
}

// AsyncTask is what an async_task_* update says of a task: in a spawn its
// name and kind, in progress what changed, in a state update its state.
// Command and Output are Paddock's own: the command line of a shell task
// and the end of what it wrote (its last lines), as the drivers know them.
type AsyncTask struct {
	ID          string `json:"asyncTaskId"`
	Name        string `json:"name,omitempty"`
	TaskType    string `json:"taskType,omitempty"` // shell, agent, monitor, workflow…
	Description string `json:"description,omitempty"`
	CanStop     *bool  `json:"canStop,omitempty"`
	ToolCallID  string `json:"toolCallId,omitempty"`
	State       string `json:"state,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Command     string `json:"command,omitempty"`
	Output      string `json:"output,omitempty"`
}

// AsyncTaskStopRequest is _session/async_task/stop's params.
type AsyncTaskStopRequest struct {
	SessionID   string `json:"sessionId"`
	AsyncTaskID string `json:"asyncTaskId"`
}

// AsyncTaskStopResponse says whether the task was stopped (false: it had
// ended, or the agent does not know it).
type AsyncTaskStopResponse struct {
	Stopped bool `json:"stopped"`
}

// StopAsyncTask asks the agent to stop one of the session's background
// tasks. An agent without the extension answers method not found.
func (c *Client) StopAsyncTask(ctx context.Context, sessionID, taskID string) (bool, error) {
	var res AsyncTaskStopResponse
	if err := c.call(ctx, AsyncTaskStopMethod, AsyncTaskStopRequest{SessionID: sessionID, AsyncTaskID: taskID}, &res); err != nil {
		return false, err
	}
	return res.Stopped, nil
}

// TailLines is the last n lines of s (a task's output, as a panel shows
// it), without the line end it ends with.
func TailLines(s string, n int) string {
	s = strings.TrimRight(s, "\r\n")
	if s == "" {
		return ""
	}
	i := len(s)
	for k := 0; k < n; k++ {
		j := strings.LastIndexByte(s[:i], '\n')
		if j < 0 {
			return s
		}
		i = j
	}
	return s[i+1:]
}

// Goals (Codex's goal mode): an objective the agent keeps pursuing over
// turns until it is complete, paused or cleared. GoalMethod is the
// request codex-acp takes to control one ({sessionId, action, objective},
// action set, pause, resume or clear), which Paddock's Codex driver takes
// too; UpdateGoal is Paddock's update with the goal as it now is (Goal nil:
// cleared).
const (
	GoalMethod = "_session/goal"
	UpdateGoal = "goal_update"
)

// Goal is a session's goal. Status is active, paused, blocked,
// usageLimited, budgetLimited or complete.
type Goal struct {
	Objective   string `json:"objective"`
	Status      string `json:"status"`
	TokenBudget *int64 `json:"tokenBudget,omitempty"`
	TokensUsed  int64  `json:"tokensUsed,omitempty"`
	TimeUsed    int64  `json:"timeUsedSeconds,omitempty"`
}

// GoalRequest is GoalMethod's params.
type GoalRequest struct {
	SessionID string `json:"sessionId"`
	Action    string `json:"action"`
	Objective string `json:"objective,omitempty"`
}

// ControlGoal sets, pauses, resumes or clears the session's goal.
func (c *Client) ControlGoal(ctx context.Context, sessionID, action, objective string) error {
	var res json.RawMessage
	return c.call(ctx, GoalMethod, GoalRequest{SessionID: sessionID, Action: action, Objective: objective}, &res)
}

// UpdateReview is Paddock's update for a code review the agent ran as a
// turn (Codex's review/start): started with its target, completed with
// what it found.
const UpdateReview = "review_update"

// Review is a review_update's payload.
type Review struct {
	ID     string `json:"id"`
	Status string `json:"status"` // started | completed
	// Target is what was reviewed, in words ("Uncommitted changes",
	// "Changes against main", "Commit 1a2b3c4").
	Target string `json:"target,omitempty"`
	// Text is the review's overall explanation; Findings what it found.
	Text     string          `json:"text,omitempty"`
	Findings []ReviewFinding `json:"findings,omitempty"`
}

// ReviewFinding is one finding of a review: in File (as the agent names
// it), lines Start to End (0 when it names none).
type ReviewFinding struct {
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	File     string `json:"file,omitempty"`
	Start    int    `json:"start,omitempty"`
	End      int    `json:"end,omitempty"`
	Priority string `json:"priority,omitempty"` // P0…P3, when the title says
}
