package team

import (
	"context"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// bgGrace is how long a background sub-agent's row stays as it is before
// the reconcile may end it: its task's updates may still be on their way.
const bgGrace = time.Minute

// reconcileBackground ends the background sub-agents still marked
// running whose task no longer runs: their agent's process ended or
// restarted (an older Hub never stopped them then), or the task's end
// never reached the Hub. Their agent's own list of background tasks is
// the truth: a task listed as ended takes its status; one not listed at
// all, or an agent that no longer runs, stops the sub-agent. It returns
// the ids it ended.
func (h *Hub) reconcileBackground(ctx context.Context, now time.Time) []string {
	all, err := h.db.AllSessions()
	if err != nil {
		return nil
	}
	tasks := map[string][]agentd.BackgroundTask{} // per parent, read once
	var ended []string
	for _, k := range all {
		if k.Kind != store.KindSubagent || k.Origin != "background" || k.Status != "running" || k.Parent == "" {
			continue
		}
		if now.Sub(k.Updated) < bgGrace {
			continue
		}
		list, ok := tasks[k.Parent]
		if !ok {
			meta, err := h.m.Session(k.Parent)
			switch {
			case err != nil:
				list = nil // its agent is gone
			case meta.Offline:
				continue // its machine is away: it may still run there
			case meta.Status == agentd.StatusStopped || meta.Status == agentd.StatusExited || meta.Status == agentd.StatusError:
				list = nil
			default:
				l, err := h.m.Tasks(ctx, k.Parent)
				if err != nil {
					continue
				}
				list = l
			}
			tasks[k.Parent] = list
		}
		call := k.ToolCall
		if call == "" {
			call = strings.TrimPrefix(k.ID, k.Parent+":")
		}
		status := "stopped"
		for _, t := range list {
			if t.ToolCall != call {
				continue
			}
			switch t.Status {
			case agentd.TaskRunning, agentd.TaskPaused:
				status = ""
			case agentd.TaskDone:
				status = "done"
			case agentd.TaskFailed:
				status = "error"
			}
			if t.Summary != "" && status != "" {
				summary := FirstLine(t.Summary, 400)
				_, _ = h.db.UpdateSession(k.ID, func(x *store.Session) {
					if x.ReportSummary == "" {
						x.ReportSummary = summary
					}
				})
			}
		}
		if status == "" {
			continue
		}
		x, err := h.db.UpdateSession(k.ID, func(x *store.Session) {
			if x.Status == "running" {
				x.Status = status
			}
		})
		if err != nil || x.Status != status {
			continue
		}
		h.TeamEvent(k.Team, "subagent", map[string]string{"session": k.ID, "parent": k.Parent, "name": k.Name, "title": k.Title, "status": status})
		ended = append(ended, k.ID)
	}
	return ended
}
