package codex

import (
	"context"
	"strconv"
	"strings"
	"time"

	"paddock/internal/acp"
)

// Background terminals: a command Codex leaves running when its turn ends
// (unified exec keeps the process, item/commandExecution goes on without
// an item/completed) runs in the background until it exits, when its
// item/completed comes, however long after. thread/backgroundTerminals/list
// lists them and thread/backgroundTerminals/terminate {threadId, processId}
// stops one (experimental: initialize asks for experimentalApi). The
// session tells them as ACP's async task updates (acp/tasks.go), the item
// id as the task's id: announced when the turn ends with the command still
// running (or the list has one not known), its output's last lines as they
// come, and its end with its exit code.

// outputLines is how many of a task's last lines are told; outputEvery how
// often its output is told at most while it runs.
const (
	outputLines = 12
	outputEvery = time.Second
)

// bgTerm is a command running in the background.
type bgTerm struct {
	item, process, command string
	state                  string // acp.TaskRunning until it ends
	out                    string // its output so far (the end of it)
	told                   time.Time
	stopping               bool
}

// noteExec notes a command that started, and ends the background task
// of one that completed.
func (s *session) noteExec(method string, it threadItem) {
	if it.Type != "commandExecution" || it.ID == "" {
		return
	}
	s.mu.Lock()
	if s.execs == nil {
		s.execs = map[string]threadItem{}
	}
	if method == "item/started" {
		s.execs[it.ID] = it
		s.mu.Unlock()
		return
	}
	delete(s.execs, it.ID)
	t := s.terms[it.ID]
	s.mu.Unlock()
	if t != nil {
		s.termEnded(t, it)
	}
}

// detach makes the commands still running at the end of a turn background
// tasks, then asks Codex for its list (off the read loop).
func (s *session) detach() {
	s.mu.Lock()
	var left []threadItem
	for _, it := range s.execs {
		if it.ProcessID != "" && s.terms[it.ID] == nil {
			left = append(left, it)
		}
	}
	s.mu.Unlock()
	for _, it := range left {
		s.spawnTerm(it.ID, it.ProcessID, it.Command)
	}
	go s.syncTerms()
}

// syncTerms announces the background terminals Codex lists that are not
// known yet (a resumed thread's, say).
func (s *session) syncTerms() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var res struct {
		Data []struct {
			ItemID    string `json:"itemId"`
			ProcessID string `json:"processId"`
			Command   string `json:"command"`
		} `json:"data"`
	}
	if err := s.server().call(ctx, "thread/backgroundTerminals/list", map[string]any{"threadId": s.id}, &res); err != nil {
		return // a Codex without the experimental API: the turn's own are told
	}
	for _, t := range res.Data {
		s.mu.Lock()
		known := s.terms[t.ItemID] != nil
		s.mu.Unlock()
		if !known && t.ItemID != "" {
			s.spawnTerm(t.ItemID, t.ProcessID, t.Command)
		}
	}
}

// spawnTerm announces a background terminal.
func (s *session) spawnTerm(item, process, command string) {
	s.mu.Lock()
	if s.terms == nil {
		s.terms = map[string]*bgTerm{}
	}
	if s.terms[item] != nil {
		s.mu.Unlock()
		return
	}
	s.terms[item] = &bgTerm{item: item, process: process, command: command, state: acp.TaskRunning}
	s.mu.Unlock()
	name := strings.TrimPrefix(runTitle(command), "Run ")
	s.update(map[string]any{"sessionUpdate": acp.UpdateAsyncTaskSpawned, "asyncTaskId": item, "name": name,
		"taskType": "shell", "canStop": true, "toolCallId": item, "command": name})
}

// termOutput adds output of a command; a background one tells its last
// lines, once a second at most.
func (s *session) termOutput(item, delta string) {
	s.mu.Lock()
	t := s.terms[item]
	if t == nil || acp.TaskEnded(t.state) {
		s.mu.Unlock()
		return
	}
	t.out += delta
	if len(t.out) > 16<<10 {
		t.out = t.out[len(t.out)-8<<10:]
	}
	if time.Since(t.told) < outputEvery {
		s.mu.Unlock()
		return
	}
	t.told = time.Now()
	out := acp.TailLines(t.out, outputLines)
	s.mu.Unlock()
	s.update(map[string]any{"sessionUpdate": acp.UpdateAsyncTaskProgress, "asyncTaskId": item, "output": out})
}

// termEnded tells a background command's end: completed when it exited
// 0, stopped when Paddock stopped it, failed otherwise.
func (s *session) termEnded(t *bgTerm, it threadItem) {
	s.mu.Lock()
	if acp.TaskEnded(t.state) {
		s.mu.Unlock()
		return
	}
	state := acp.TaskCompleted
	switch {
	case t.stopping:
		state = acp.TaskStopped
	case it.Status != "completed" || (it.ExitCode != nil && *it.ExitCode != 0):
		state = acp.TaskFailed
	}
	t.state = state
	out := t.out
	if it.AggregatedOutput != nil {
		out = *it.AggregatedOutput
	}
	s.mu.Unlock()
	u := map[string]any{"sessionUpdate": acp.UpdateAsyncTaskState, "asyncTaskId": t.item, "state": state}
	if o := acp.TailLines(out, outputLines); o != "" {
		u["output"] = o
	}
	if it.ExitCode != nil && state != acp.TaskStopped {
		u["summary"] = "exit code " + strconv.Itoa(*it.ExitCode)
	}
	s.update(u)
}

// stopTerm terminates a background command; its item/completed ends it
// (as stopped), or, if none comes, a moment later.
func (s *session) stopTerm(ctx context.Context, id string) (bool, error) {
	s.mu.Lock()
	t := s.terms[id]
	if t == nil || acp.TaskEnded(t.state) {
		s.mu.Unlock()
		return false, nil
	}
	process := t.process
	t.stopping = true // its item/completed may come before the answer
	s.mu.Unlock()
	var res struct {
		Terminated bool `json:"terminated"`
	}
	err := s.server().call(ctx, "thread/backgroundTerminals/terminate", map[string]any{"threadId": s.id, "processId": process}, &res)
	if err != nil || !res.Terminated {
		s.mu.Lock()
		t.stopping = false
		s.mu.Unlock()
		return false, err
	}
	time.AfterFunc(3*time.Second, func() { s.termEnded(t, threadItem{Status: "failed"}) })
	return true, nil
}
