package client

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// What the board's Graph draws under an agent besides its teammates: its
// background tasks (a command put in the background; a background
// sub-agent only when the Hub has no row of it) while they run and for a
// short while after, and the sub-agents its program ran that are over
// (EndedSubs). The sidebar and
// the lists show neither: these are for the Graph only.

// BgTaskLinger is how long an ended background task stays on the Graph.
const BgTaskLinger = 2 * time.Minute

// bgPrefix starts a background task's placeholder id: "bg:<session>:<task>".
const bgPrefix = "bg:"

// BackgroundAgents are the workspace's background tasks as small
// placeholder agents (BgTask set, RoleSubagent) under the agent that runs
// them: running ones, and ended ones for BgTaskLinger after they ended.
func BackgroundAgents(w *Workspace, now time.Time) []Agent {
	if w == nil || len(w.BgTasks) == 0 {
		return nil
	}
	byID := map[string]*Agent{}
	for i := range w.Agents {
		byID[w.Agents[i].ID] = &w.Agents[i]
	}
	// A background sub-agent's record is its row in the Hub's store (a
	// sub-agent "<parent>:<call>"): its task is not drawn a second time.
	subs := map[string]bool{}
	for _, list := range [][]Agent{w.Agents, w.EndedSubs} {
		for _, a := range list {
			if a.Role == RoleSubagent {
				subs[a.ID] = true
			}
		}
	}
	var out []Agent
	for sid, ts := range w.BgTasks {
		p := byID[sid]
		if p == nil {
			continue
		}
		for _, t := range ts {
			if !t.Running() && (t.Ended.IsZero() || now.Sub(t.Ended) > BgTaskLinger) {
				continue
			}
			if t.ToolCall != "" && subs[sid+":"+t.ToolCall] {
				continue
			}
			st := StatusRunning
			switch t.Status {
			case TaskPaused:
				st = StatusIdle
			case TaskDone:
				st = StatusDone
			case TaskFailed:
				st = StatusError
			case TaskStopped:
				st = StatusStopped
			}
			out = append(out, Agent{ID: bgPrefix + sid + ":" + t.ID, TaskID: p.TaskID, ParentID: sid, Name: nonEmpty(t.Title, t.Command, t.Type),
				Role: RoleSubagent, Program: p.Program, ProgramName: p.ProgramName, Icon: p.Icon, Device: p.Device, Status: st,
				Activity: LastLine(nonEmpty(t.Output, t.Summary)), TaskDesc: t.Command, BgTask: t.ID, BgCanStop: t.CanStop && t.Running(),
				Ended: !t.Running(), Started: t.Started, Updated: nonZero(t.Ended, t.Started)})
		}
	}
	return out
}

func nonZero(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// BgTaskOf splits a background task placeholder's id into its session
// and task ("", "" for any other id).
func BgTaskOf(id string) (session, task string) {
	rest, ok := strings.CutPrefix(id, bgPrefix)
	if !ok {
		return "", ""
	}
	i := strings.LastIndexByte(rest, ':')
	if i < 0 {
		return "", ""
	}
	return rest[:i], rest[i+1:]
}

// LastLine is the last line of text that is not blank.
func LastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// ── Live ────────────────────────────────────────────────────

// bgCache keeps each Live's last background tasks per session, so a task
// that just ended still shows for a while after its session's count of
// running ones went to 0.
var bgCache sync.Map // *Live → *bgState

type bgState struct {
	mu    sync.Mutex
	tasks map[string][]BackgroundTask
}

// backgroundTasks reads the background tasks of the sessions running some
// (and of those that ran some lately), at most 16 at a time.
func (l *Live) backgroundTasks(ctx context.Context, sessions []AgentdMeta) map[string][]BackgroundTask {
	v, _ := bgCache.LoadOrStore(l, &bgState{tasks: map[string][]BackgroundTask{}})
	st := v.(*bgState)
	now := time.Now()
	st.mu.Lock()
	var want []string
	for _, s := range sessions {
		recent := false
		for _, t := range st.tasks[s.ID] {
			recent = recent || t.Running() || !t.Ended.IsZero() && now.Sub(t.Ended) < BgTaskLinger
		}
		if s.Background > 0 || recent {
			want = append(want, s.ID)
		} else {
			delete(st.tasks, s.ID)
		}
	}
	st.mu.Unlock()
	if len(want) > 16 {
		want = want[:16]
	}
	var wg sync.WaitGroup
	for _, id := range want {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var ts []BackgroundTask
			if err := l.agentd.doNew(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id)+"/tasks", nil, &ts); err != nil {
				return
			}
			st.mu.Lock()
			st.tasks[id] = ts
			st.mu.Unlock()
		}()
	}
	wg.Wait()
	out := map[string][]BackgroundTask{}
	st.mu.Lock()
	for _, id := range want {
		if ts := st.tasks[id]; len(ts) > 0 {
			out[id] = append([]BackgroundTask(nil), ts...)
		}
	}
	st.mu.Unlock()
	return out
}
