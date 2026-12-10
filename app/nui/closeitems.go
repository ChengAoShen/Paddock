package nui

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The four ways to close an agent, the same words and order wherever an
// agent has a menu (the sidebar's rows, the Graph's cards and the
// conversation's ⋯):
//
//	Stop this turn — the turn ends; its program keeps running
//	Put to sleep   — its program stops; the conversation and branch stay
//	                 (a message, or Wake, brings it back)
//	Archive        — out of the lists, kept
//	Delete…        — gone, after a question
//
// An agent asleep (or stopped) has Wake where Put to sleep is.

// CloseState is what an agent's close items offer.
type CloseState struct {
	Working bool // a turn runs: "Stop this turn"
	Asleep  bool // its program is stopped: "Wake"
	CanStop bool // its program can be stopped from here (not a sub-agent, history or handed off)
}

// CloseStateOf reads a node's close state, from the workspace's agent when
// it has it (a row of the lists knows less).
func CloseStateOf(w *client.Workspace, n TreeNode) CloseState {
	st := CloseState{Asleep: n.Resumable, CanStop: n.Role != client.RoleSubagent && n.Role != client.RoleHistory && n.HandedTo == "" && !n.Archived}
	var ag *client.Agent
	if w != nil {
		for i := range w.Agents {
			if w.Agents[i].ID == n.ID {
				ag = &w.Agents[i]
			}
		}
	}
	if ag != nil {
		st.Working = Working(*ag)
		st.Asleep = Sleeping(*ag)
	}
	return st
}

// Working says whether an agent's turn is running (or waiting on the
// person, or queued to start): "Stop this turn" ends it.
func Working(a client.Agent) bool {
	switch a.Status {
	case client.StatusRunning, client.StatusStarting, client.StatusWaiting, client.StatusQueued:
		return true
	}
	return false
}

// Sleeping says whether an agent's program is stopped with its
// conversation kept: put to sleep (by hand or by the Hub when idle), or
// stopped. A handed-off one is over, not asleep.
func Sleeping(a client.Agent) bool {
	if a.HandedTo != "" || a.Draft || a.Planned || a.BgTask != "" || a.Ended {
		return false
	}
	return a.Asleep || a.Status == client.StatusStopped
}

// SleepText is "Put to sleep", the second of the close items.
func SleepText() string { return T("Put to sleep") }

// SleepTip says what Put to sleep does.
func SleepTip() string {
	return T("Its program stops; the conversation and branch stay. A message wakes it.")
}

// StopTurn ends an agent's turn; its program keeps running.
func (a *App) StopTurn(id string) {
	a.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, "cancel") }, nil)
}

// SleepAgent puts an agent to sleep: a team member resting idle is
// dismissed as its lead would (the Hub tells the lead what it leaves
// unmerged); any other agent's program is stopped. Both keep the
// conversation and the branch.
func (a *App) SleepAgent(id string) {
	w := a.Workspace()
	var ag *client.Agent
	if w != nil {
		for i := range w.Agents {
			if w.Agents[i].ID == id {
				ag = &w.Agents[i]
			}
		}
	}
	member := ag != nil && ag.TaskID != "" && ag.ParentID != "" && ag.Role != client.RoleLead && ag.Role != client.RoleSubagent &&
		ag.Role != client.RoleAdvisor && ag.Status == client.StatusIdle && a.CanReclaimMembers()
	if member {
		a.ReclaimMembers(ag.TaskID, id)
		return
	}
	a.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, "stop") }, nil)
}

// CloseItems adds the four close items to a menu, in their order; icons
// draws them as the sidebar's rows (MenuLine). Stop and sleep need full
// permission; Archive and Delete ask first (the node dialogs).
func (a *App) CloseItems(m *ui.Menu, n TreeNode, icons bool) {
	w := a.Workspace()
	st := CloseStateOf(w, n)
	full := Can(w, "full")
	item := func(id, icon, label, hint string, disabled bool) *ui.MenuItem {
		it := m.Item(label).ID(id).Disabled(disabled)
		if hint != "" {
			it.Tooltip(hint)
		}
		if icons {
			MenuLine(it, icon, label, "")
		}
		return it
	}
	if item("stop-turn", "stop", T("Stop this turn"), T("The turn ends; its program keeps running"), !full || !st.Working).Chosen() {
		a.StopTurn(n.ID)
	}
	if st.Asleep {
		if item("wake", "play", T("Wake"), T("Start its program again where it left off"), !full || n.Archived || n.HandedTo != "").Chosen() {
			a.ResumeNode(n.ID)
		}
	} else if item("sleep", "moon", SleepText(), SleepTip(), !full || !st.CanStop).Chosen() {
		a.SleepAgent(n.ID)
	}
	if n.Archived {
		if item("unarchive", "unarchive", T("Restore from archive"), "", false).Chosen() {
			id := n.ID
			a.Do(func(ctx context.Context, s client.Source) error {
				cv, ok := s.(client.Conversations)
				if !ok {
					return client.ErrUnsupported
				}
				return cv.Archive(ctx, id, false)
			}, nil)
		}
	} else if item("archive", "archive", T("Archive"), "", false).Chosen() {
		a.OpenNodeDialog(n, "archive")
	}
	if item("delete", "trash", T("Delete…"), "", false).Danger().Chosen() {
		a.OpenNodeDialog(n, "delete")
	}
}
