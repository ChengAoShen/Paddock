package nui

import (
	"context"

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
	Asleep  bool // its program is stopped (asleep or stopped)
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

// StopTurn ends an agent's turn; its program keeps running.
func (a *App) StopTurn(id string) {
	a.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, "cancel") }, nil)
}

// CloseItems adds the close items to a menu, in their order. Stop needs
// full permission; Archive and Delete ask first (the node dialogs).
func (a *App) CloseItems(m *Menu, n TreeNode) {
	w := a.Workspace()
	st := CloseStateOf(w, n)
	m.Item(T("Stop this turn")).ID("stop-turn").Icon("stop").Tooltip(T("The turn ends; its program keeps running")).
		Disabled(!Can(w, "full") || !st.Working).OnClick(func() { a.StopTurn(n.ID) })
	a.KeepItems(m, n)
}

// KeepItems are Archive and Delete, for a menu beside a Stop button.
func (a *App) KeepItems(m *Menu, n TreeNode) {
	// No Wake or Put to sleep: the Hub stops an idle agent's program on
	// its own, and a message brings the conversation back.
	if n.Archived {
		m.Item(T("Restore from archive")).ID("unarchive").Icon("unarchive").OnClick(func() {
			a.Do(func(ctx context.Context, s client.Source) error {
				cv, ok := s.(client.WorkspaceAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return cv.Archive(ctx, n.ID, false)
			}, nil)
		})
	} else {
		m.Item(T("Archive")).ID("archive").Icon("archive").OnClick(func() { a.OpenNodeDialog(n, "archive") })
	}
	m.Item(T("Delete…")).ID("delete").Icon("trash").Danger().OnClick(func() { a.OpenNodeDialog(n, "delete") })
}
