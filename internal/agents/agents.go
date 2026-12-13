// Package agents is the one model of an agent and the one derivation of
// its state: Project → Task → Agent. The Hub builds it from agentd and
// store, the App reads it; both call the same functions here, so the
// sidebar, board, overview, tray and the secretary's tools cannot
// disagree (docs/DESIGN-代码结构.md, B1).
//
// Like internal/subagent it imports no paddock package: anything can use
// it, it uses nothing.
package agents

import "time"

// Role is what an agent is for on its task.
type Role string

const (
	RoleLead     Role = "lead"
	RoleWorker   Role = "worker"
	RoleReviewer Role = "reviewer"
	RoleHelper   Role = "helper"   // a sub-agent the program opened itself
	RoleResident Role = "resident" // long-lived: advisor, secretary
	RoleSide     Role = "side"     // a side thread off a conversation
	RoleHistory  Role = "history"  // a past conversation, read only
)

// Life is how long an agent lives.
type Life string

const (
	LifeTask     Life = "task"     // ends with its task
	LifeResident Life = "resident" // stays
)

// State is what the person sees for an agent or a task.
type State string

const (
	Starting State = "starting"
	Running  State = "running"
	NeedsYou State = "needs_you"
	Idle     State = "idle"
	Done     State = "done"
	Error    State = "error"
	Stopped  State = "stopped"
)

// Agent is one agent, whatever it runs and wherever it lives.
type Agent struct {
	ID, Task, Project, Parent string // Parent: who opened it
	Role                      Role
	Life                      Life
	Name, Program, Model      string
	Device                    string
	Dir, Worktree, Branch     string
	State                     State
	Waiting                   int    // items waiting for the person: approvals, questions, acceptance
	Background                int    // background tasks still running (State stays idle; see Working)
	Doing                     string // one line: what it is doing
	Since                     time.Time
}

// Task is a piece of work a lead and its team carry out.
type Task struct {
	ID, Project, Title string
	Lead               string
	State              State
	Step, Of           int
	Since              time.Time
}

// Project is a repository or folder tasks belong to.
type Project struct{ ID, Name, Repo string }
