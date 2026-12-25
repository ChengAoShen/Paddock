// Package client is the app's typed data layer: the workspace the pages
// show (tasks, teams of agents, approvals, quotas, devices…) and the
// actions they take, behind Source. Three sources implement it:
//
//   - Mock, a realistic sample team, so every screen renders without a
//     backend;
//   - Live, this machine's gateway (/paddock/status) and agentd (/v1/…);
//   - Hub, a remote Hub reached through a pluggable transport (the relay),
//     which today wraps Live with the transport's HTTP client.
//
// The types are what the pages receive through MyGo's typed IPC: their
// JSON names are the TypeScript client's.
package client

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/agentcfg"
)

// Workspace is everything the board and the resource pages show.
type Workspace struct {
	Source string  `json:"source"` // mock | live | hub
	Hub    HubInfo `json:"hub"`
	// Cached: the workspace as this device last kept it (on opening, until
	// the Hub answers); Updated is when it was read.
	Cached bool `json:"cached,omitempty"`
	// Here is the name of the machine the app runs on, without ".local":
	// the Hub's own with this machine as the source, another one's when
	// this machine joined another machine's Hub.
	Here      string     `json:"here,omitempty"`
	Projects  []Project  `json:"projects"`
	Tasks     []Task     `json:"tasks"`
	Agents    []Agent    `json:"agents"`
	Approvals []Approval `json:"approvals"`
	// Routed are the requests an agent handles, not the person: a
	// teammate's, answered by the agent that delegated to it (RoutedTo),
	// from the Hub's one queue. Kept apart, so nothing counting what waits
	// for the person counts them; the person may still answer them.
	Routed []Approval `json:"routed,omitempty"`
	// Attention is the Hub's unified "Needs You" triage queue (ONLY the four
	// boss-decision classes: approval, blocked, deadline_risk, review).
	Attention []AttentionItem `json:"attention,omitempty"`
	Messages  []TeamMessage   `json:"messages"`
	Accounts  []Account       `json:"accounts"`
	// OwnLogins are the agents' own default sign-ins the pool reads (the
	// user's own Claude Code and Codex logins): who each is, whether it
	// is in the pool, a change of person there lately.
	OwnLogins []OwnLogin   `json:"own_logins,omitempty"`
	Groups    []Group      `json:"groups"`
	RouteLog  []RouteEntry `json:"route_log"`
	// Flow is the requests routed lately, counted by path, for the
	// Routing page's flow (nil from a gateway that does not count them).
	Flow *Flow `json:"flow,omitempty"`
	// Failover is when the gateway moves a request to another account:
	// "on" on any failure, "quota" only when one runs out, "off" never.
	Failover string `json:"failover,omitempty"`
	// Mask: the gateway masks secrets before they reach a vendor
	// (Settings › Privacy); nil when it does not say (not answering).
	Mask         *bool         `json:"mask,omitempty"`
	Programs     []Program     `json:"programs"`
	Devices      []Device      `json:"devices"`
	Library      []LibraryItem `json:"library"`
	Deliverables []Deliverable `json:"deliverables"`
	CostUSD      float64       `json:"cost_usd"`
	CostCNY      float64       `json:"cost_cny"`
	// Notices explain what a source cannot show (an API missing, a
	// service down), for the pages to say so instead of showing nothing.
	Notices []string  `json:"notices,omitempty"`
	Updated time.Time `json:"updated"`
	// Defaults are each agent program's defaults, by program id.
	Defaults map[string]AgentDefault `json:"defaults"`
	// Models are what agents can ask the gateway for, groups first.
	Models []ModelInfo `json:"models"`
	// Workflows are the schedules, triggers, watches and loops (workflows.go).
	Workflows []WorkflowInfo `json:"workflows,omitempty"`
	// Events are the deadline-backed scheduled events (domain45.go).
	Events []Deadline `json:"events,omitempty"`
	// MyZone is 我的时区, the person's time zone on the Hub (zone.go): new
	// rules and events default to it; "" from a Hub without it.
	MyZone string `json:"my_zone,omitempty"`
	// Secretary is the Hub's secretary (secretary.go); nil when the Hub
	// has none to offer.
	Secretary *Secretary `json:"secretary,omitempty"`
	// SignIns are the agent sign-ins found on the network's other
	// machines, in the pool or not (PoolOffers: those not).
	SignIns []MachineSignIn `json:"signins,omitempty"`
	// Drafts are the agents set up on the Graph and not launched (drafts.go).
	Drafts []Draft `json:"drafts,omitempty"`
	// BgTasks are the background tasks of the sessions running some (and
	// of those that ran some lately), by session; EndedSubs the sub-agents
	// agents' programs ran that are over. The Graph draws both under their
	// agent (graphkids.go); no list shows them.
	BgTasks   map[string][]BackgroundTask `json:"bg_tasks,omitempty"`
	EndedSubs []Agent                     `json:"ended_subs,omitempty"`
	// Snapshot is the Hub's snapshot this workspace was read with (nil from
	// a Hub without one, and from the mock: snapshot.go). Not encoded: its
	// Built changes every read and the watcher hashes the workspace.
	Snapshot *Snapshot `json:"-"`
	// Counts are the members' states and the items waiting (agents.Count),
	// the one source of the sidebar's, tray's and Overview's numbers.
	Counts Counts `json:"counts"`
}

// HubInfo is the workspace's Hub and how the client reaches it.
type HubInfo struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	Link      string `json:"link"` // local | lan | tailscale | relay
	Online    bool   `json:"online"`
	Gateway   bool   `json:"gateway"` // the gateway answers
	Agentd    bool   `json:"agentd"`  // agentd answers
	Encrypted bool   `json:"encrypted"`
	// Perm is what this device may do on the Hub: view | approve | full.
	// The pages hide what it may not.
	Perm string `json:"perm"`
	// Release is the Paddock release the Hub runs (0.0.6, "dev"); "" when
	// it does not say (older than 0.0.6). Build is "app" or "cli".
	Release string `json:"release,omitempty"`
	Build   string `json:"build,omitempty"`
	// OldRouting: a Hub this machine joined whose gateway has no routing
	// routes (it is from before them): the routing page only shows.
	OldRouting bool `json:"old_routing,omitempty"`
	// RelayLimit: the Hub's relay room passed its daily share of relayed
	// messages (the relay is shared by every Paddock user); devices should
	// reach the Hub directly where they can.
	RelayLimit bool `json:"relay_limit,omitempty"`
}

// Project is a repository.
type Project struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Branch string `json:"branch,omitempty"`
	// Gone: its folder is no longer on its machine. It is listed while
	// something in it is at work; nothing new starts in it.
	Gone bool `json:"gone,omitempty"`
	// Away: its folder is on a disk that is not connected now. It stays
	// listed (it comes back with the disk); nothing new starts in it.
	Away bool `json:"away,omitempty"`
}

// NoNewWork: nothing new starts in the project, its folder is not there.
func (p Project) NoNewWork() bool { return p.Gone || p.Away }

// Task is one thing to get done, by a team of one or more agents.
type Task struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
	Status    Status `json:"status"`
	// State is the task's state (agents.TaskState): the Hub's snapshot's,
	// else derived the same way (states.go). Status is it in older words.
	State    State     `json:"state,omitempty"`
	Branch   string    `json:"branch,omitempty"`
	Template string    `json:"template,omitempty"` // solo | lead-workers | variants
	Lead     string    `json:"lead,omitempty"`     // the lead agent's session id
	Progress float64   `json:"progress"`           // 0..1
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
	// Badges are the workflow marks of the tree, as icon keys: loop,
	// schedule, trigger, watch; Workflow is its WorkflowInfo id.
	Badges   []string `json:"badges,omitempty"`
	Workflow string   `json:"workflow,omitempty"`
	// Machines are the machines the team's agents run on, the Hub first
	// (for the board's machine marks, regions and cross-machine edges).
	Machines []Machine `json:"machines,omitempty"`
	// Planned are the teammates a lead-workers team was set up with, as
	// the team's roster has them: the lead starts them when it hands out
	// work (see StillPlanned for those that still have not started).
	Planned []PlannedMember `json:"planned,omitempty"`
	// Advisor is the team's advisor, when it has one (advisor.go).
	Advisor *TaskAdvisor `json:"advisor,omitempty"`
	// Reviews are its review rules (review.go).
	Reviews []ReviewRule `json:"reviews,omitempty"`
	// AutoMerge is the team's own auto-merge setting; nil follows the Hub's.
	AutoMerge *bool `json:"auto_merge,omitempty"`
	// snapID is the task's id in the Hub's snapshot (a team's store task,
	// not the team id this Task carries; states.go), teamDone the team's
	// status says done (TaskState's done, as the Hub reads it).
	snapID   string
	teamDone bool
}

// Role is an agent's place in its team.
type Role string

const (
	RoleLead     Role = "lead"
	RoleWorker   Role = "worker"
	RoleReviewer Role = "reviewer"
	RoleSubagent Role = "subagent"
	// RoleSecretary is the Hub's secretary: a conversation of its own, of
	// no team, in no list (secretary.go).
	RoleSecretary Role = "secretary"
	// RoleAdvisor is a team's advisor (advisor.go): it reads and advises,
	// never takes tasks or changes anything.
	RoleAdvisor Role = "advisor"
	// RoleHistory is a conversation handed off to another (HandedTo): hand-off
	// history below the one that took its work over, no lead or teammate.
	RoleHistory Role = "history"
)

// IsBot: the role is a Bot's (the secretary, an advisor): a session with
// its own grants on the Hub (agentd grants.go). A Bot never asks the
// person, is never stopped for being idle, owns no worktree to clean up,
// and is never counted as a teammate.
func (r Role) IsBot() bool { return r == RoleSecretary || r == RoleAdvisor }

// NotInTeamStatus: the agent is never counted as a member of its team
// (a Bot, a program's own sub-agent).
func (a Agent) NotInTeamStatus() bool { return a.Role.IsBot() || a.Role == RoleSubagent }

// Agent is an agent session: a program with a model on a device, maybe a
// sub-agent of another.
type Agent struct {
	ID       string `json:"id"`
	TaskID   string `json:"task_id"`
	ParentID string `json:"parent_id,omitempty"`
	// Origin is the session this one was forked from, at the conversation
	// item OriginItem: the conversation is a tree that branches there.
	Origin     string `json:"origin,omitempty"`
	OriginItem string `json:"origin_item,omitempty"`
	SplitFrom  string `json:"split_from,omitempty"` // the node its tree was split out of (CONCEPTS-愿景-2026-11 (git history) §5.4)
	// HandedTo is the session that took this one's work over when it was
	// handed off to another agent (HandedToName that agent's name): this one
	// is over, and Resume is not offered for it.
	HandedTo     string `json:"handed_to,omitempty"`
	HandedToName string `json:"handed_to_name,omitempty"`
	SplitAt      string `json:"split_at,omitempty"`     // split off its parent at this item (CONCEPTS-愿景-2026-11 (git history) §5.1): a split edge
	Name         string `json:"name"`                   // its role name: 后端, 测试, 代码审查 (CONCEPTS-愿景-2026-11 (git history) §3)
	NameSource   string `json:"name_source,omitempty"`  // user | delegate | auto | fallback
	DelegatedBy  string `json:"delegated_by,omitempty"` // the agent that delegated it
	TaskDesc     string `json:"task_desc,omitempty"`    // what it was asked to do
	Role         Role   `json:"role"`
	Program      string `json:"program"` // agent id: claude, codex, antigravity…
	ProgramName  string `json:"program_name"`
	Icon         string `json:"icon"` // LobeHub icon key of the program
	Model        string `json:"model,omitempty"`
	ModelIcon    string `json:"model_icon,omitempty"`
	Device       string `json:"device"`
	Offline      bool   `json:"offline,omitempty"` // its node is disconnected
	// Planned marks a placeholder (PlannedAgents): a teammate the team
	// was set up with that the lead has not started. It has no session
	// and is in no workspace list, only drawn in a team's tree.
	Planned bool `json:"planned,omitempty"`
	// Draft marks a draft agent (DraftAgents): set up on the Graph, not
	// launched; its ID is the draft's. No session, in no list.
	Draft bool `json:"draft,omitempty"`
	// BgTask is the background task a placeholder of the Graph stands for
	// (BackgroundAgents: ParentID is the agent that runs it); BgCanStop:
	// it runs and its agent stops it when asked. Ended: a background task
	// or a sub-agent that is over, drawn faint.
	BgTask    string `json:"bg_task,omitempty"`
	BgCanStop bool   `json:"bg_can_stop,omitempty"`
	Ended     bool   `json:"ended,omitempty"`
	Effort    string `json:"effort,omitempty"`
	Driver    string `json:"driver,omitempty"` // "native": Paddock's driver of Program (Claude Code, Codex); "" an ACP command (an older Hub's Claude Code or Codex adapter too)
	Direct    bool   `json:"direct,omitempty"` // straight to the vendor, not the gateway
	// Only: through the gateway, but on that vendor's own accounts alone
	// ("claude", "codex"): the agent's own sign-ins, switching between
	// them. Neither Direct nor Only: the quota pool.
	Only string `json:"only,omitempty"`
	// StartedAs is the Claude account a Claude Code session began on
	// (Claude Code keeps its conversation to it); SignedInAs the one
	// signed in now, when that is another.
	StartedAs  string `json:"started_as,omitempty"`
	SignedInAs string `json:"signed_in_as,omitempty"`
	// Mode is the permission mode: ask (every step), edits (edits allowed),
	// plan (read only) or bypass; ModeUntil ends a time-boxed bypass.
	Mode      string    `json:"mode,omitempty"`
	ModeUntil time.Time `json:"mode_until,omitzero"`
	// PlanOver is, under the plan switch (Mode "plan"), the mode it goes
	// back to when it is turned off.
	PlanOver string `json:"plan_over,omitempty"`
	Status   Status `json:"status"`
	// State is what the person sees (agents.StateOf), Waiting the items it
	// has waiting for the person (agents.ItemsOf): the Hub's snapshot's,
	// else derived the same way (states.go). Dots, badges and counts read
	// these; Status is the program's, for what acts on it.
	State   State `json:"state,omitempty"`
	Waiting int   `json:"waiting,omitempty"`
	// Background: the agent's turn is over (Status Idle) but a background
	// task of it still runs: it reads "Running in the background".
	Background bool `json:"background,omitempty"`
	// Asleep: stopped by the Hub after it was idle a while (a finished
	// team member): its conversation stays and a message wakes it.
	Asleep bool `json:"asleep,omitempty"`
	// Browser is the agents' browser for the conversation: "" none,
	// BrowserReady (its tools are added when its agent first uses it, or
	// by hand: TeamAPI.AttachBrowser), BrowserOn (they are added).
	Browser string `json:"browser,omitempty"`
	// ReportStatus is a team member's last report: done, failed, blocked
	// or working ("" before its first).
	ReportStatus string `json:"report_status,omitempty"`
	// ReportSummary is that report's summary, in the agent's words.
	ReportSummary string `json:"report_summary,omitempty"`
	// Step is what it does now: its latest tool call's title (the Hub's,
	// never its prompt); "" when unknown (summary.go StepOf).
	Step string `json:"step,omitempty"`
	// Merge is what Paddock did with a finished member's branch: merged
	// into its lead's, or waiting to be merged by hand (housekeep.go).
	Merge    *MemberMerge `json:"merge,omitempty"`
	Activity string       `json:"activity,omitempty"` // what it is doing now
	// Outage is set while the agent cannot go on by itself: its program
	// ended on its own (disconnected) or its model ran out of allowance
	// (exhausted). It stays in its place, to resume or hand off.
	Outage *Outage `json:"outage,omitempty"`
	// Error is why the agent failed to start or ended by itself (its
	// session's error, the program's own words), "" otherwise: shown in
	// a conversation that has nothing else to show.
	Error string `json:"error,omitempty"`
	// View is "terminal" while the session shows its agent's own TUI
	// (terminal mode); "" in conversation mode.
	View   string `json:"view,omitempty"`
	Branch string `json:"branch,omitempty"`
	Dir    string `json:"dir,omitempty"`
	// Worktree: it works in a worktree of its own (archive, delete, pin
	// in its ⋯).
	Worktree  bool  `json:"worktree,omitempty"`
	Turns     int   `json:"turns"`
	TokensIn  int64 `json:"tokens_in"`
	TokensOut int64 `json:"tokens_out"`
	// TokensCached is the part of TokensIn read from the cache,
	// TokensCacheWrite the part written to it.
	TokensCached     int64 `json:"tokens_cached,omitempty"`
	TokensCacheWrite int64 `json:"tokens_cache_write,omitempty"`
	// ContextUsed of ContextSize tokens fill the model's window; Size 0
	// when unknown.
	ContextUsed int64   `json:"context_used,omitempty"`
	ContextSize int64   `json:"context_size,omitempty"`
	CostUSD     float64 `json:"cost_usd"`
	// AutoCompact is set while Paddock itself compacts the session's
	// context between turns (its program has no threshold of its own).
	AutoCompact *AutoCompact `json:"auto_compact,omitempty"`
	Started     time.Time    `json:"started"`
	Updated     time.Time    `json:"updated"`
	// Timeline is the agent's activity over time, for the timeline view.
	Timeline []Span `json:"timeline,omitempty"`
	// History is its status changes lately, oldest first (from the Hub;
	// nil from one that does not keep them): the timeline's working,
	// waiting and idle stretches (summary.go StateSpans).
	History []StatusMark `json:"history,omitempty"`
	// Iteration is the round of a loop this agent runs (from 1); a loop's
	// rounds chain through ParentID.
	Iteration int `json:"iteration,omitempty"`
}

// StatusMark is one change of an agent's status: from T on, it was S.
type StatusMark struct {
	T time.Time `json:"t"`
	S Status    `json:"s"`
}

// Span is a stretch of one kind of activity.
type Span struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end,omitzero"` // zero: still going
	Kind  string    `json:"kind"`         // think | tool | edit | wait | message
	Label string    `json:"label,omitempty"`
}

// Approval is a permission request waiting for a person.
type Approval struct {
	ID        string           `json:"id"`
	SessionID string           `json:"session_id"`
	TaskID    string           `json:"task_id,omitempty"`
	Agent     string           `json:"agent"`
	Icon      string           `json:"icon"`
	Kind      string           `json:"kind"` // execute | edit | read | fetch | delete | other | mode
	Title     string           `json:"title"`
	Command   string           `json:"command,omitempty"`
	Files     []ChangedFile    `json:"files,omitempty"`
	Diff      string           `json:"diff,omitempty"`
	Options   []ApprovalOption `json:"options"`
	Created   time.Time        `json:"created"`
	// Tool is the tool asked for (Bash, Edit, WebFetch…); Dir where it runs.
	Tool string `json:"tool,omitempty"`
	Dir  string `json:"dir,omitempty"`
	// ReadOnly: it only reads; Danger: it always asks, whatever the rules
	// and the mode (rm -rf, force push, writes outside the worktree…).
	ReadOnly bool `json:"read_only,omitempty"`
	Danger   bool `json:"danger,omitempty"`
	// A mode request (Kind "mode"): the agent asks for Mode for Minutes,
	// because of Reason.
	Mode    string `json:"mode,omitempty"`
	Minutes int    `json:"minutes,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// A question (Kind "question"): the agent asks the person (Claude
	// Code's AskUserQuestion, an ACP elicitation) and waits for answers.
	Questions []Question `json:"questions,omitempty"`
	// A workflow limit (Kind "workflow_limit"): a run reached Limit and
	// waits for a person to continue or stop it.
	Limit *LimitInfo `json:"limit,omitempty"`
	// Suggestion is the secretary's advice on it, when it gave one.
	Suggestion *SecretarySuggestion `json:"suggestion,omitempty"`
	// Escalated: an agent it was routed to left it to the person.
	Escalated bool `json:"escalated,omitempty"`
	// RoutedTo is the agent (session id, named RoutedToName) that
	// answers it instead of the person (Workspace.Routed).
	RoutedTo     string `json:"routed_to,omitempty"`
	RoutedToName string `json:"routed_to_name,omitempty"`
	// Proposal is a confirm item's proposal (Kind "confirm"): what it
	// does, who proposed it, why (proposals.go).
	Proposal *Proposal `json:"proposal,omitempty"`
}

// Batchable: "Allow all" may answer it. Only a plain permission request
// that is not dangerous; never a mode request, a question or a workflow
// limit (the Hub checks the same for a list of ids).
func (a Approval) Batchable() bool {
	switch a.Kind {
	case "mode", "switch_mode", "question", "continue", "workflow_limit", "confirm":
		return false
	}
	return !a.Danger && a.Limit == nil && len(a.Questions) == 0
}

// Question is one question an agent asks: choose one or several options,
// or write an answer (Free), or both.
type Question struct {
	ID      string           `json:"id"`
	Header  string           `json:"header,omitempty"` // a short label, e.g. "Fallback"
	Text    string           `json:"text"`
	Options []QuestionOption `json:"options,omitempty"`
	Multi   bool             `json:"multi,omitempty"`
	Free    bool             `json:"free,omitempty"`
	// Closed: only its options answer it, never words of one's own (a
	// permission request's choices); with none it can only be skipped
	// (a question of Claude Code's the bridge couldn't read options in).
	Closed bool `json:"closed,omitempty"`
}

// QuestionOption is one choice of a question.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// AnswerInput answers an approval. Decision: allow_once | allow_always |
// reject_once or an agent's option id. Scope, for allow_always: command |
// pattern | tool | dir | session. Reason, for a rejection, goes to the agent.
type AnswerInput struct {
	ID       string `json:"id"`
	Decision string `json:"decision"`
	Scope    string `json:"scope,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Answers to a question card: question id → the chosen labels, or
	// the text written.
	Answers map[string][]string `json:"answers,omitempty"`
}

// ApprovalRule is a standing answer: approvals matching it are answered without
// asking. Empty fields match anything. Dangerous operations always ask.
type ApprovalRule struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision"`          // allow | deny
	Agent    string    `json:"agent,omitempty"`   // program id
	Project  string    `json:"project,omitempty"` // repo or directory
	Device   string    `json:"device,omitempty"`
	Session  string    `json:"session,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Pattern  string    `json:"pattern,omitempty"` // command glob, e.g. "go test *"
	Dir      string    `json:"dir,omitempty"`
	Note     string    `json:"note,omitempty"`
	Uses     int       `json:"uses"`
	Created  time.Time `json:"created"`
	// What a Hub's rule may also say (kept as is when the rule is edited):
	// Team and Task it is limited to, the tool Kind (read, edit, execute,
	// fetch…), the URL host of a fetch; Source is how it was made (always,
	// manual, api) and Approval the request an "always" came from.
	Team     string    `json:"team,omitempty"`
	Task     string    `json:"task,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	URL      string    `json:"url,omitempty"`
	Source   string    `json:"source,omitempty"`
	Approval string    `json:"approval,omitempty"`
	LastUsed time.Time `json:"last_used,omitzero"`
	Updated  time.Time `json:"updated,omitzero"`
}

// ApprovalOption is one answer to an approval.
type ApprovalOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
}

// TeamMessage is a message on the team bus.
type TeamMessage struct {
	ID     string    `json:"id"`
	TaskID string    `json:"task_id"`
	From   string    `json:"from"` // agent id, or "you"
	To     string    `json:"to"`   // agent id, "team" or "you"
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
	// Kind is the bus message's kind: message, task (a delegation),
	// report, share…; Report a report's status (done, failed, blocked).
	Kind   string `json:"kind,omitempty"`
	Report string `json:"report,omitempty"`
	// Attachments are the files sent with it.
	Attachments []Attachment `json:"attachments,omitempty"`
	// FromDevice and ToDevice name the machines of its ends (the Hub by
	// its host name); CrossMachine: it went over the network.
	FromDevice   string `json:"from_device,omitempty"`
	ToDevice     string `json:"to_device,omitempty"`
	CrossMachine bool   `json:"cross_machine,omitempty"`
}

// Program is an agent program on a device.
type Program struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	Device    string `json:"device"`
	Version   string `json:"version,omitempty"`
	Latest    string `json:"latest,omitempty"`
	Installed bool   `json:"installed"`
	ACP       string `json:"acp"`    // native (its own ACP, or Paddock's driver) | adapter | none
	Wiring    string `json:"wiring"` // direct | gateway | unwired
	Model     string `json:"model,omitempty"`
	Install   string `json:"install,omitempty"` // the command it takes
	// Tunable says which working settings Paddock can give it; Reported
	// what it offered when a session of it last ran (nil until one has).
	Tunable  AgentCaps      `json:"tunable,omitzero"`
	Reported *AgentReported `json:"reported,omitempty"`
	// UserDefaultMode is the mode the person's own Claude Code defaults to
	// when it is not the plain one (offered, never inherited).
	UserDefaultMode string `json:"user_default_mode,omitempty"`
	// NoMCP: its sessions get no MCP servers (it refuses them), so no team
	// tools; GatewayOnly: wired to the pool but not run as a session here;
	// SignIn: its own sign-in that sessions need even through the pool.
	NoMCP bool `json:"no_mcp,omitempty"`
	// NoAsk: it changes files without asking, whatever the mode.
	NoAsk       bool   `json:"no_ask,omitempty"`
	GatewayOnly bool   `json:"gateway_only,omitempty"`
	SignIn      string `json:"sign_in,omitempty"`
	// Can is what it was seen doing under Paddock; nil when never run.
	Can *ProgramCan `json:"can,omitempty"`
	// MinVersion is the oldest version sessions run on, "" when none is
	// known; OutOfDate says whether the installed Version is older.
	MinVersion string `json:"min_version,omitempty"`
}

// OutOfDate says whether the installed version is older than the minimum
// sessions run on (an unknown version never is).
func (p Program) OutOfDate() bool {
	if !p.Installed || p.MinVersion == "" || p.Version == "" {
		return false
	}
	c, ok := agentcfg.CompareVersions(p.Version, p.MinVersion)
	return ok && c < 0
}

// ProgramCan is what a program does under Paddock, with the version it
// was run at (agentcfg.Can).
type ProgramCan struct {
	Verified    string `json:"verified"`
	Sessions    bool   `json:"sessions,omitempty"`
	Approvals   bool   `json:"approvals,omitempty"`
	Diffs       bool   `json:"diffs,omitempty"`
	ModelSwitch bool   `json:"model_switch,omitempty"`
	TeamTools   bool   `json:"team_tools,omitempty"`
	LibraryMCP  bool   `json:"library_mcp,omitempty"`
	Skills      bool   `json:"skills,omitempty"`
	EditsAsk    bool   `json:"edits_ask,omitempty"` // asks before edits in auto-allow-edits mode too
}

// Device is a machine of the workspace.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"` // hub | ssh | node | phone | desktop
	OS       string    `json:"os"`
	Online   bool      `json:"online"`
	Agentd   string    `json:"agentd,omitempty"`     // its build
	Release  string    `json:"release,omitempty"`    // the Paddock release it runs, "" when it does not say
	Load     float64   `json:"load"`                 // 0..1
	Mem      float64   `json:"mem,omitempty"`        // memory in use, 0..1, when the node reports it
	Latency  int       `json:"latency_ms,omitempty"` // round trip from the Hub, ms
	Agents   int       `json:"agents"`
	Address  string    `json:"address,omitempty"`
	LastSeen time.Time `json:"last_seen,omitzero"`
	This     bool      `json:"this,omitempty"`
	// Paired devices (phones, laptops) have a permission and can be
	// revoked.
	Perm    string `json:"perm,omitempty"`
	Route   string `json:"route,omitempty"`
	Revoked bool   `json:"revoked,omitempty"`
	// PairedFrom names the paired device that made its pairing code over
	// its link ("" when the Hub's own machine made it).
	PairedFrom string `json:"paired_from,omitempty"`
	// Nodes: connecting while the Hub reaches it, why it failed, whether
	// its agentd is older than the Hub's, which agent programs it has.
	Status   string   `json:"status,omitempty"`
	Error    string   `json:"error,omitempty"`
	Outdated bool     `json:"outdated,omitempty"`
	Programs []string `json:"programs,omitempty"`
	// Installs: every agent program the machine reports, installed or
	// not, with its version (Programs keeps the installed ids). Empty for
	// a machine that has not reported: its programs are unknown.
	Installs []DeviceProgram `json:"installs,omitempty"`
}

// DeviceProgram is an agent program as one machine has it.
type DeviceProgram struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
}

// LibraryItem is an instruction file, MCP server, skill or sub-agent
// definition synced to agents.
type LibraryItem struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"` // instructions | mcp | skill | subagent
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Targets     []string `json:"targets"` // program ids it syncs to
	// Missed are the programs here it did not reach, and why (own: one of
	// their own by that name is kept; unsupported: no place for it;
	// off: the server is switched off for it; pending: not synced yet).
	Missed []LibraryMiss `json:"missed,omitempty"`
	// NeedsKey are the variables an MCP server wants that have no value on
	// the Hub.
	NeedsKey []string  `json:"needs_key,omitempty"`
	Updated  time.Time `json:"updated"`
	// From is where it was installed from the catalog; nil otherwise.
	From *LibrarySource `json:"from,omitempty"`
}

// LibrarySource is a library item's catalog entry: the item's id, its
// repository and the commit installed, and the licence and risk notes as
// they were when it was installed.
type LibrarySource struct {
	Catalog string `json:"catalog"`
	Repo    string `json:"repo,omitempty"`
	Commit  string `json:"commit,omitempty"`
	License string `json:"license,omitempty"`
	Risk    string `json:"risk,omitempty"`
}

// LibraryMiss is a program a library item did not reach.
type LibraryMiss struct {
	Agent string `json:"agent"`
	Why   string `json:"why"`
}

// How a message sent while the agent works is delivered.
const (
	DeliverQueue     = "queue"     // after the running turn and what already waits
	DeliverSteer     = "steer"     // into the running turn, read at its next step (SessionDetail.Steer)
	DeliverInterrupt = "interrupt" // the turn stops and the message runs next; the queue stays
)

// FileInput is a file sent with a message: its name and base64 data.
type FileInput struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// NewTask is a new task as the "＋ New" menu and the Graph's drafts
// submit it.
type NewTask struct {
	Title       string       `json:"title"`
	Prompt      string       `json:"prompt"`
	Images      []ImageInput `json:"images,omitempty"`
	ProjectPath string       `json:"project_path"`
	Branch      string       `json:"branch,omitempty"`
	Template    string       `json:"template"` // solo | lead-workers | variants | executor-advisor
	Members     []Member     `json:"members"`
	Permission  string       `json:"permission"` // ask | auto-edit | full-auto
	// Advisor gives the team an advisor (advisor.go): the executor-advisor
	// template always has one, the others when the person adds it.
	Advisor *AdvisorSpec `json:"advisor,omitempty"`
	// Review is the rule "when done, X reviews" on its agents (review.go).
	Review *ReviewRuleInput `json:"review,omitempty"`
}

// Member is one agent of a new team.
type Member struct {
	Name    string `json:"name,omitempty"` // "" the Hub names it
	Mode    string `json:"mode,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Direct  bool   `json:"direct,omitempty"`
	Role    Role   `json:"role"`
	Program string `json:"program"`
	Model   string `json:"model"`
	Device  string `json:"device"`
}

// Change tells that something changed: the workspace, or one session.
type Change struct {
	Kind      string `json:"kind"` // workspace | session
	SessionID string `json:"session_id,omitempty"`
	// Workspace is the workspace just read that showed the change, when
	// the source has one: the listener uses it rather than read again.
	Workspace *Workspace `json:"-"`
}

// WatchHash is what tells two workspace reads apart: equal when nothing
// the pages show changed (clocks and heartbeats aside).
func WatchHash(w *Workspace) [32]byte { return workspaceWatchHash(w) }

// ErrUnsupported is returned for actions a source cannot take.
var ErrUnsupported = errors.New("not supported by this data source")

// Source is where the workspace comes from and where actions go.
type Source interface {
	// Kind is "mock", "live" or "hub".
	Kind() string
	Workspace(ctx context.Context) (*Workspace, error)
	Session(ctx context.Context, id string) (*SessionDetail, error)
	// Diff returns the patch from checkpoint n to now.
	Diff(ctx context.Context, sessionID string, n int) (string, error)
	Prompt(ctx context.Context, sessionID string, in PromptInput) error
	Answer(ctx context.Context, approvalID, decision string) error
	CreateTask(ctx context.Context, t NewTask) (*Task, error)
	// Control cancels the turn (the messages waiting stay, paused), stops
	// or resumes a session.
	Control(ctx context.Context, sessionID, action string) error
	Restore(ctx context.Context, sessionID string, n int) error
	// Unqueue takes back a message still waiting for its turn.
	Unqueue(ctx context.Context, sessionID, queueID string) error
	// File returns an attachment or deliverable's bytes and type.
	File(ctx context.Context, ref string) (mime string, data []byte, err error)
	// Changes delivers changes until ctx ends.
	Changes(ctx context.Context) <-chan Change
	Close() error
}

// ScaledFiles is a Source that can read an image attachment scaled down
// to side pixels on its longer edge (a thumbnail): over the relay a
// screenshot shown small is then read small, not whole. The result is
// still scaled on decode: an older Hub sends the original.
type ScaledFiles interface {
	ScaledFile(ctx context.Context, ref string, side int) (mime string, data []byte, err error)
}

// ForkInput is a fork of a session: a new session from its history, in a
// new worktree, optionally with another agent or model.
type ForkInput struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Name   string `json:"name,omitempty"`
	// At forks at the conversation as it was then (an item's time); zero
	// forks at its end.
	At time.Time `json:"at,omitzero"`
	// Start forks at its first message, its task: a version of its work
	// (the task again, from the files it started with). Role names it
	// ("version").
	Start bool   `json:"start,omitempty"`
	Role  string `json:"role,omitempty"`
}

// HandoffInput hands a session over to another agent.
type HandoffInput struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	How   string `json:"how,omitempty"` // full | summary | history (a copy, seeded with the transcript)
	Note  string `json:"note,omitempty"`
}

// FileMime is a file's type by its name, else by its bytes.
func FileMime(name string, b []byte) string {
	if m := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); m != "" {
		m, _, _ = strings.Cut(m, ";")
		return m
	}
	return http.DetectContentType(b)
}
