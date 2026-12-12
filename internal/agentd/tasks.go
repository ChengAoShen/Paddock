package agentd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"paddock/internal/acp"
)

// Background tasks: what the agent keeps running past the tool call that
// started it (a command put in the background, a sub-agent sent there),
// as its async task updates tell them (acp/tasks.go). The session keeps
// the current list (and the last ended ones) while its agent runs; the
// updates themselves are in its log, where clients fold the same list.
// A task can be stopped where the agent says it can (canStop).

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
	// line when it is a shell's; Type the agent's kind (shell, agent…).
	Title   string    `json:"title"`
	Command string    `json:"command,omitempty"`
	Type    string    `json:"type,omitempty"`
	Status  string    `json:"status"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	// Output is the last lines it wrote, when the agent tells them;
	// Summary how it ended, in the agent's words.
	Output  string `json:"output,omitempty"`
	Summary string `json:"summary,omitempty"`
	// ToolCall is the tool call that started it; CanStop: the agent stops
	// it when asked (POST .../tasks/{tid}/stop).
	ToolCall string `json:"tool_call,omitempty"`
	CanStop  bool   `json:"can_stop,omitempty"`
}

// maxEndedTasks is how many ended tasks a session keeps listing.
const maxEndedTasks = 20

// taskStatus is an ACP task state as a BackgroundTask status.
func taskStatus(state string) string {
	switch state {
	case acp.TaskCompleted:
		return TaskDone
	case acp.TaskFailed:
		return TaskFailed
	case acp.TaskStopped:
		return TaskStopped
	case acp.TaskPaused:
		return TaskPaused
	}
	return TaskRunning
}

// noteTask folds an async task update into the session's list.
func (s *Session) noteTask(kind string, u *acp.AsyncTask) {
	if u == nil || u.ID == "" {
		return
	}
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	var t *BackgroundTask
	for i := range s.tasks {
		if s.tasks[i].ID == u.ID {
			t = &s.tasks[i]
		}
	}
	if t == nil {
		if kind != acp.UpdateAsyncTaskSpawned && kind != acp.UpdateAsyncTaskState {
			return // progress of a task not announced
		}
		s.tasks = append(s.tasks, BackgroundTask{ID: u.ID, Status: TaskRunning, Started: now})
		t = &s.tasks[len(s.tasks)-1]
	}
	if u.Name != "" {
		t.Title = u.Name
	} else if t.Title == "" {
		t.Title = u.Description
	}
	if u.Command != "" {
		t.Command = u.Command
	}
	if u.TaskType != "" {
		t.Type = u.TaskType
	}
	if u.ToolCallID != "" {
		t.ToolCall = u.ToolCallID
	}
	if u.CanStop != nil {
		t.CanStop = *u.CanStop
	}
	if u.Output != "" {
		t.Output = u.Output
	}
	if u.Summary != "" {
		t.Summary = u.Summary
	}
	if kind == acp.UpdateAsyncTaskState && u.State != "" {
		was := t.Status
		t.Status = taskStatus(u.State)
		if acp.TaskEnded(u.State) && t.Ended.IsZero() {
			t.Ended = now
			if was == TaskRunning && (u.State == acp.TaskCompleted || u.State == acp.TaskFailed) {
				s.wakeAfterTaskLocked(*t)
			}
		}
	}
	if t.Title == "" {
		t.Title = firstNonEmptyStr(t.Command, "Background task")
	}
	s.trimTasksLocked()
}

// tasksRunningLocked: a background task of the session goes on. The
// caller holds s.mu.
func (s *Session) tasksRunningLocked() bool { return s.tasksRunningCountLocked() > 0 }

// tasksRunningCountLocked is how many background tasks go on.
func (s *Session) tasksRunningCountLocked() int {
	n := 0
	for _, t := range s.tasks {
		if t.Status == TaskRunning || t.Status == TaskPaused {
			n++
		}
	}
	return n
}

// wakeAfter is how long after a background task ends the agent is left
// to go on by itself before Paddock tells it.
var wakeAfter = 5 * time.Second

// wakeAfterTaskLocked tells the agent a background task of its ended, if
// it is idle wakeAfter later: an agent that said it waits for the task
// ("it wakes me when CI is done") had ended its turn, and nothing else
// would start the next. A task the person stopped, or the agent going on
// by itself, sends nothing. The caller holds s.mu.
func (s *Session) wakeAfterTaskLocked(t BackgroundTask) {
	title := firstNonEmptyStr(t.Title, t.Command, "Background task")
	text := fmt.Sprintf("[Paddock] Your background task %q has ended (%s).", title, t.Status)
	if sum := strings.TrimSpace(t.Summary); sum != "" {
		text += "\n\n" + sum
	}
	text += "\n\nGo on with what you were waiting for it to do."
	time.AfterFunc(wakeAfter, func() {
		s.mu.Lock()
		busy := s.tasksRunningLocked()
		s.mu.Unlock()
		if busy {
			return // others still run: the last one's end tells it
		}
		_ = s.enqueueIfIdle(PromptRecord{Text: text, Origin: OriginTask})
	})
}

// trimTasksLocked lets the oldest ended tasks go past maxEndedTasks.
func (s *Session) trimTasksLocked() {
	ended := 0
	for _, t := range s.tasks {
		if !t.Ended.IsZero() {
			ended++
		}
	}
	for i := 0; i < len(s.tasks) && ended > maxEndedTasks; {
		if !s.tasks[i].Ended.IsZero() {
			s.tasks = append(s.tasks[:i], s.tasks[i+1:]...)
			ended--
			continue
		}
		i++
	}
}

// Tasks is the session's background tasks, oldest first.
func (s *Session) Tasks() []BackgroundTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]BackgroundTask{}, s.tasks...)
}

// stopTask asks the agent to stop one of its background tasks.
func (s *Session) stopTask(ctx context.Context, tid string) error {
	s.mu.Lock()
	c, sid := s.client, s.meta.ACPSession
	var t *BackgroundTask
	for i := range s.tasks {
		if s.tasks[i].ID == tid {
			t = &s.tasks[i]
		}
	}
	known, running, canStop := t != nil, t != nil && t.Ended.IsZero(), t != nil && t.CanStop
	s.mu.Unlock()
	switch {
	case !known:
		return &httpError{http.StatusNotFound, fmt.Errorf("no background task %s", tid)}
	case !running:
		return nil // it has ended already
	case !canStop || c == nil:
		return errors.New("the agent cannot stop this task")
	}
	stopped, err := c.StopAsyncTask(ctx, sid, tid)
	if acp.IsCode(err, acp.CodeMethodNotFound) {
		return errors.New("the agent cannot stop its background tasks")
	}
	if err == nil && !stopped {
		return nil // it ended meanwhile; its end comes as an update
	}
	return err
}

// Tasks lists a session's background tasks: none for a session whose
// agent is not running (they ended with it).
func (m *Manager) Tasks(ctx context.Context, id string) ([]BackgroundTask, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return nil, err
		}
		var out []BackgroundTask
		err = api.Do(ctx, http.MethodGet, "/v1/sessions/"+local+"/tasks", nil, &out)
		return out, err
	}
	if s := m.get(id); s != nil {
		return s.Tasks(), nil
	}
	if _, err := m.store.Load(id); err != nil {
		return nil, fmt.Errorf("no session %s", id)
	}
	return []BackgroundTask{}, nil
}

// StopTask stops one of a session's background tasks.
func (m *Manager) StopTask(ctx context.Context, id, tid string) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, http.MethodPost, "tasks/"+tid+"/stop", struct{}{})
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.stopTask(ctx, tid)
}
