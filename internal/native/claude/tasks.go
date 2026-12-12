package claude

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/subagent"
)

// Background tasks: a command Claude Code runs in the background (Bash
// with run_in_background, or one moved there with Ctrl+B) or a sub-agent
// sent there goes on after its tool call returns. Claude Code tells of
// them in system messages, as the Agent SDK documents them:
//
//	task_started              {task_id, tool_use_id, description, task_type, is_backgrounded}
//	task_updated              {task_id, patch: {status, is_backgrounded, description, error}}
//	task_progress             {task_id, description, summary}
//	task_notification         {task_id, status: completed|failed|stopped, summary}
//	background_tasks_changed  {tasks: [{task_id, task_type, description, ambient}]}
//
// and answers the control requests stop_task {task_id} and
// get_task_output {task_id} (the end of a shell task's output). The
// session tells them as ACP's async task updates (acp/tasks.go): a task
// is announced once it is in the background, its output's last lines
// follow while it runs (read every few seconds), and its end comes with
// Claude Code's summary.

// taskPoll is how often a running shell task's output is read.
var taskPoll = 2 * time.Second

// outputLines is how many of a task's last lines are told.
const outputLines = 12

// bgTask is a task Claude Code told of.
type bgTask struct {
	id, toolUse, kind, desc string
	background, ambient     bool
	announced               bool
	state                   string // acp.TaskRunning until it ends
	output                  string // the output last told
}

// taskLine is what a task's system message carries.
type taskLine struct {
	TaskID       string `json:"task_id"`
	ToolUseID    string `json:"tool_use_id"`
	Description  string `json:"description"`
	TaskType     string `json:"task_type"`
	Backgrounded *bool  `json:"is_backgrounded"`
	Ambient      bool   `json:"ambient"`
	Status       string `json:"status"`
	Summary      string `json:"summary"`
	Patch        struct {
		Status       string `json:"status"`
		Backgrounded *bool  `json:"is_backgrounded"`
		Description  string `json:"description"`
		Error        string `json:"error"`
	} `json:"patch"`
	Tasks []struct {
		TaskID      string `json:"task_id"`
		TaskType    string `json:"task_type"`
		Description string `json:"description"`
		Ambient     bool   `json:"ambient"`
	} `json:"tasks"`
}

// taskEvent folds one of the task system messages in; raw is the line.
func (s *session) taskEvent(subtype string, raw []byte) {
	var l taskLine
	if json.Unmarshal(raw, &l) != nil {
		return
	}
	switch subtype {
	case "task_started":
		s.mu.Lock()
		t := s.taskLocked(l.TaskID)
		late := t.announced && t.toolUse == "" && l.ToolUseID != ""
		t.toolUse, t.kind, t.ambient = firstOf(l.ToolUseID, t.toolUse), firstOf(l.TaskType, t.kind), l.Ambient
		t.desc = firstOf(l.Description, t.desc)
		if l.Backgrounded != nil {
			t.background = *l.Backgrounded
		}
		cmd := s.commandLocked(t)
		s.mu.Unlock()
		if late {
			// The level announced it first (as Claude Code sends them): its
			// tool call and command follow.
			f := map[string]any{"toolCallId": t.toolUse}
			if cmd != "" {
				f["command"] = cmd
			}
			s.taskProgress(t, f)
		}
		s.announce(t)
	case "task_updated":
		s.mu.Lock()
		t := s.taskLocked(l.TaskID)
		if b := l.Patch.Backgrounded; b != nil {
			t.background = *b
		}
		changed := l.Patch.Description != "" && l.Patch.Description != t.desc
		t.desc = firstOf(l.Patch.Description, t.desc)
		s.mu.Unlock()
		s.announce(t)
		if st := taskState(l.Patch.Status); acp.TaskEnded(st) {
			s.endTask(t, st, l.Patch.Error)
		} else if changed {
			s.taskProgress(t, map[string]any{"name": t.desc, "description": t.desc})
		}
	case "task_progress":
		s.mu.Lock()
		t := s.tasks[l.TaskID]
		s.mu.Unlock()
		if t != nil && l.Summary != "" {
			s.taskProgress(t, map[string]any{"summary": l.Summary})
		}
	case "task_notification":
		s.mu.Lock()
		t := s.tasks[l.TaskID]
		late := t != nil && t.announced && t.toolUse == "" && l.ToolUseID != ""
		if t != nil {
			t.toolUse = firstOf(l.ToolUseID, t.toolUse)
		}
		s.mu.Unlock()
		if late {
			s.taskProgress(t, map[string]any{"toolCallId": l.ToolUseID})
		}
		if t != nil {
			s.endTask(t, taskState(l.Status), l.Summary)
		}
	case "background_tasks_changed":
		// The level: every task in the background now. One not known yet
		// (a process this session re-initialized) is announced; one that left
		// it without its own end ends a moment later, unless its end comes.
		live := map[string]bool{}
		for _, e := range l.Tasks {
			live[e.TaskID] = true
			s.mu.Lock()
			t := s.taskLocked(e.TaskID)
			t.kind, t.desc, t.ambient, t.background = firstOf(t.kind, e.TaskType), firstOf(t.desc, e.Description), e.Ambient, true
			s.mu.Unlock()
			s.announce(t)
		}
		s.mu.Lock()
		var gone []*bgTask
		for id, t := range s.tasks {
			if !live[id] && t.announced && t.state == acp.TaskRunning {
				gone = append(gone, t)
			}
		}
		s.mu.Unlock()
		for _, t := range gone {
			time.AfterFunc(time.Second, func() { s.endTask(t, acp.TaskStopped, "") })
		}
	}
}

// backgroundAgentResult associates the launch with its task even when
// Claude omits task_started or sends it without a tool_use_id.
func (s *session) backgroundAgentResult(toolUse string, content []acp.ToolCallContent) {
	for _, block := range content {
		if block.Content == nil || !subagent.Launched(block.Content.Text) {
			continue
		}
		_, tail, ok := strings.Cut(block.Content.Text, "agentId:")
		fields := strings.Fields(tail)
		if !ok || len(fields) == 0 {
			continue
		}
		id := strings.Trim(fields[0], "`.,")
		if id == "" {
			continue
		}
		s.mu.Lock()
		t := s.taskLocked(id)
		late := t.announced && t.toolUse == ""
		t.toolUse = firstOf(t.toolUse, toolUse)
		t.kind, t.background = "local_agent", true
		s.mu.Unlock()
		if late {
			s.taskProgress(t, map[string]any{"toolCallId": toolUse, "taskType": "agent"})
		}
		s.announce(t)
		return
	}
}

// taskLocked is the task id, made when new; the caller holds s.mu.
func (s *session) taskLocked(id string) *bgTask {
	if s.tasks == nil {
		s.tasks = map[string]*bgTask{}
	}
	t := s.tasks[id]
	if t == nil {
		t = &bgTask{id: id, state: acp.TaskRunning}
		s.tasks[id] = t
	}
	return t
}

// taskState is Claude Code's status as an ACP task state.
func taskState(status string) string {
	switch status {
	case "pending", "running":
		return acp.TaskRunning
	case "paused":
		return acp.TaskPaused
	case "completed":
		return acp.TaskCompleted
	case "failed":
		return acp.TaskFailed
	case "killed", "stopped", "cancelled":
		return acp.TaskStopped
	}
	return ""
}

// friendlyType names Claude Code's task types as the adapters do.
func friendlyType(kind string) string {
	switch kind {
	case "local_bash":
		return "shell"
	case "local_agent":
		return "agent"
	case "local_workflow":
		return "workflow"
	case "":
		return "task"
	}
	return strings.TrimPrefix(kind, "local_")
}

// announce tells a task once it is in the background (a task of the
// foreground is its tool call's business), with its command when it is a
// shell's; housekeeping (ambient) tasks are not told.
func (s *session) announce(t *bgTask) {
	s.mu.Lock()
	if t.announced || !t.background || t.ambient || t.id == "" || acp.TaskEnded(t.state) {
		s.mu.Unlock()
		return
	}
	t.announced = true
	cmd := s.commandLocked(t)
	name := firstOf(t.desc, cmd, "Background task")
	shell := t.kind == "local_bash"
	s.mu.Unlock()
	u := map[string]any{"sessionUpdate": acp.UpdateAsyncTaskSpawned, "asyncTaskId": t.id, "name": name,
		"taskType": friendlyType(t.kind), "canStop": true}
	if t.desc != "" {
		u["description"] = t.desc
	}
	if t.toolUse != "" {
		u["toolCallId"] = t.toolUse
	}
	if cmd != "" {
		u["command"] = cmd
	}
	s.a.update(s.id, u)
	if shell {
		s.pollOutput()
	}
}

// commandLocked is the command line of a shell task's tool call; the
// caller holds s.mu.
func (s *session) commandLocked(t *bgTask) string {
	tu := s.tools[t.toolUse]
	if tu == nil {
		return ""
	}
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(tu.input, &in)
	return in.Command
}

// taskProgress tells what changed of a running task.
func (s *session) taskProgress(t *bgTask, fields map[string]any) {
	s.mu.Lock()
	ok := t.announced && !acp.TaskEnded(t.state)
	s.mu.Unlock()
	if !ok {
		return
	}
	u := map[string]any{"sessionUpdate": acp.UpdateAsyncTaskProgress, "asyncTaskId": t.id}
	for k, v := range fields {
		u[k] = v
	}
	s.a.update(s.id, u)
}

// endTask tells a task's end, once; a shell's output is read a last time
// first (off the read loop, which answers the request).
func (s *session) endTask(t *bgTask, state, summary string) {
	if state == "" {
		state = acp.TaskCompleted
	}
	s.mu.Lock()
	if acp.TaskEnded(t.state) {
		s.mu.Unlock()
		return
	}
	t.state = state
	announced, shell, p := t.announced, t.kind == "local_bash", s.p
	toolUse, agent := t.toolUse, t.kind == "local_agent"
	s.mu.Unlock()
	if !announced {
		return
	}
	send := func(output string) {
		u := map[string]any{"sessionUpdate": acp.UpdateAsyncTaskState, "asyncTaskId": t.id, "state": state}
		if agent && toolUse != "" {
			u["toolCallId"] = toolUse
		}
		if summary != "" {
			u["summary"] = summary
		}
		if output != "" {
			u["output"] = output
		}
		s.a.update(s.id, u)
	}
	alive := p != nil
	if alive {
		select {
		case <-p.exited:
			alive = false
		default:
		}
	}
	if !shell || !alive {
		send("")
		return
	}
	go func() {
		out, _ := s.readOutput(t)
		send(out)
	}()
}

// readOutput reads the last lines of a shell task's output; "" when they
// are what was told before.
func (s *session) readOutput(t *bgTask) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := s.control(ctx, map[string]any{"subtype": "get_task_output", "task_id": t.id})
	if err != nil {
		return "", err
	}
	var r struct {
		Output string `json:"output"`
	}
	_ = json.Unmarshal(resp, &r)
	out := acp.TailLines(r.Output, outputLines)
	s.mu.Lock()
	defer s.mu.Unlock()
	if out == t.output {
		return "", nil
	}
	t.output = out
	return out, nil
}

// pollOutput reads the running shell tasks' output every few seconds,
// while there are any (one poller a session).
func (s *session) pollOutput() {
	s.mu.Lock()
	if s.polling {
		s.mu.Unlock()
		return
	}
	s.polling = true
	s.mu.Unlock()
	go func() {
		for {
			time.Sleep(taskPoll)
			s.mu.Lock()
			var running []*bgTask
			for _, t := range s.tasks {
				if t.announced && t.state == acp.TaskRunning && t.kind == "local_bash" {
					running = append(running, t)
				}
			}
			p := s.p
			if len(running) == 0 {
				s.polling = false
			}
			s.mu.Unlock()
			if len(running) == 0 {
				return
			}
			select {
			case <-p.exited:
				s.mu.Lock()
				s.polling = false
				s.mu.Unlock()
				return
			default:
			}
			for _, t := range running {
				if out, err := s.readOutput(t); err == nil && out != "" {
					s.taskProgress(t, map[string]any{"output": out})
				}
			}
		}
	}()
}

// stopTask asks Claude Code to stop a background task (stop_task); its
// end comes as its task_notification.
func (s *session) stopTask(ctx context.Context, id string) (bool, error) {
	s.mu.Lock()
	t := s.tasks[id]
	p := s.p
	s.mu.Unlock()
	if t == nil || acp.TaskEnded(t.state) || p == nil {
		return false, nil
	}
	select {
	case <-p.exited:
		return false, nil
	default:
	}
	if _, err := s.control(ctx, map[string]any{"subtype": "stop_task", "task_id": id}); err != nil {
		return false, err
	}
	return true, nil
}

// tasksGone ends the tasks of a claude that exited: they went with it.
func (s *session) tasksGone() {
	s.mu.Lock()
	var running []*bgTask
	for _, t := range s.tasks {
		if !acp.TaskEnded(t.state) {
			running = append(running, t)
		}
	}
	s.mu.Unlock()
	for _, t := range running {
		s.endTask(t, acp.TaskStopped, "")
	}
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}
