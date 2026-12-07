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
	"time"
)

// Status is the state of a task or an agent, always shown with a label.
type Status string

const (
	StatusQueued   Status = "queued"
	StatusStarting Status = "starting"
	StatusRunning  Status = "running"
	StatusWaiting  Status = "waiting" // for an approval
	StatusIdle     Status = "idle"
	StatusDone     Status = "done"
	StatusError    Status = "error"
	StatusStopped  Status = "stopped"
)

// Workspace is everything the board and the resource pages show.
type Workspace struct {
	Source       string        `json:"source"` // mock | live | hub
	Hub          HubInfo       `json:"hub"`
	Projects     []Project     `json:"projects"`
	Tasks        []Task        `json:"tasks"`
	Agents       []Agent       `json:"agents"`
	Approvals    []Approval    `json:"approvals"`
	Messages     []TeamMessage `json:"messages"`
	Accounts     []Account     `json:"accounts"`
	Groups       []Group       `json:"groups"`
	RouteLog     []RouteEntry  `json:"route_log"`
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
}

// Project is a repository.
type Project struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Branch string `json:"branch,omitempty"`
}

// Task is one thing to get done, by a team of one or more agents.
type Task struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Title     string    `json:"title"`
	Status    Status    `json:"status"`
	Branch    string    `json:"branch,omitempty"`
	Template  string    `json:"template,omitempty"` // solo | lead-workers | variants
	Lead      string    `json:"lead,omitempty"`     // the lead agent's session id
	Progress  float64   `json:"progress"`           // 0..1
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

// Role is an agent's place in its team.
type Role string

const (
	RoleLead     Role = "lead"
	RoleWorker   Role = "worker"
	RoleReviewer Role = "reviewer"
	RoleSubagent Role = "subagent"
)

// Agent is an agent session: a program with a model on a device, maybe a
// sub-agent of another.
type Agent struct {
	ID          string    `json:"id"`
	TaskID      string    `json:"task_id"`
	ParentID    string    `json:"parent_id,omitempty"`
	Name        string    `json:"name"` // e.g. "Lead", "Backend", "Explore"
	Role        Role      `json:"role"`
	Program     string    `json:"program"` // agent id: claude, codex, antigravity…
	ProgramName string    `json:"program_name"`
	Icon        string    `json:"icon"` // LobeHub icon key of the program
	Model       string    `json:"model,omitempty"`
	ModelIcon   string    `json:"model_icon,omitempty"`
	Device      string    `json:"device"`
	Offline     bool      `json:"offline,omitempty"` // its node is disconnected
	Effort      string    `json:"effort,omitempty"`
	Direct      bool      `json:"direct,omitempty"` // straight to the vendor, not the gateway
	Status      Status    `json:"status"`
	Activity    string    `json:"activity,omitempty"` // what it is doing now
	Branch      string    `json:"branch,omitempty"`
	Dir         string    `json:"dir,omitempty"`
	Turns       int       `json:"turns"`
	TokensIn    int64     `json:"tokens_in"`
	TokensOut   int64     `json:"tokens_out"`
	CostUSD     float64   `json:"cost_usd"`
	Started     time.Time `json:"started"`
	Updated     time.Time `json:"updated"`
	// Timeline is the agent's activity over time, for the timeline view.
	Timeline []Span `json:"timeline,omitempty"`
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
	Kind      string           `json:"kind"` // execute | edit | fetch | delete | other
	Title     string           `json:"title"`
	Command   string           `json:"command,omitempty"`
	Files     []ChangedFile    `json:"files,omitempty"`
	Diff      string           `json:"diff,omitempty"`
	Options   []ApprovalOption `json:"options"`
	Created   time.Time        `json:"created"`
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
}

// Account is one subscription or key in the pool.
type Account struct {
	ID        string        `json:"id"`
	Provider  string        `json:"provider"`
	Label     string        `json:"label"`
	Plan      string        `json:"plan,omitempty"`
	Icon      string        `json:"icon"`
	Category  string        `json:"category"` // subscription | coding-plan | payg | local
	Windows   []QuotaWindow `json:"windows"`
	RestUntil time.Time     `json:"rest_until,omitzero"`
	RestWhy   string        `json:"rest_why,omitempty"`
	Requests  int64         `json:"requests"`
	TokensIn  int64         `json:"tokens_in"`
	TokensOut int64         `json:"tokens_out"`
	CostUSD   float64       `json:"cost_usd"`
	CostCNY   float64       `json:"cost_cny"`
	Error     string        `json:"error,omitempty"`
}

// QuotaWindow is one limit of an account.
type QuotaWindow struct {
	Kind        string    `json:"kind"` // 5h | day | week | month | balance
	UsedPercent float64   `json:"used_percent"`
	ResetAt     time.Time `json:"reset_at,omitzero"`
	Used        float64   `json:"used,omitempty"`
	Limit       float64   `json:"limit,omitempty"`
	Balance     float64   `json:"balance,omitempty"`
	Currency    string    `json:"currency,omitempty"`
}

// Group is a routing group of the gateway.
type Group struct {
	ID       string   `json:"id"`
	Strategy string   `json:"strategy"`
	Models   []string `json:"models"`
}

// RouteEntry is one routing decision of the gateway.
type RouteEntry struct {
	Time    time.Time `json:"time"`
	Model   string    `json:"model"`
	Group   string    `json:"group,omitempty"`
	Account string    `json:"account"`
	Icon    string    `json:"icon"`
	Reason  string    `json:"reason"`
	Status  int       `json:"status"`
	Latency int       `json:"latency_ms"`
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
	ACP       string `json:"acp"`    // native | adapter | none
	Wiring    string `json:"wiring"` // direct | gateway | unwired
	Model     string `json:"model,omitempty"`
	Install   string `json:"install,omitempty"` // the command it takes
}

// Device is a machine of the workspace.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"` // hub | ssh | node | phone | desktop
	OS       string    `json:"os"`
	Online   bool      `json:"online"`
	Agentd   string    `json:"agentd,omitempty"` // its version
	Load     float64   `json:"load"`             // 0..1
	Agents   int       `json:"agents"`
	Address  string    `json:"address,omitempty"`
	LastSeen time.Time `json:"last_seen,omitzero"`
	This     bool      `json:"this,omitempty"`
	// Paired devices (phones, laptops) have a permission and can be
	// revoked.
	Perm    string `json:"perm,omitempty"`
	Route   string `json:"route,omitempty"`
	Revoked bool   `json:"revoked,omitempty"`
	// Nodes: connecting while the Hub reaches it, why it failed, whether
	// its agentd is older than the Hub's, which agent programs it has.
	Status   string   `json:"status,omitempty"`
	Error    string   `json:"error,omitempty"`
	Outdated bool     `json:"outdated,omitempty"`
	Programs []string `json:"programs,omitempty"`
}

// LibraryItem is an instruction file, MCP server, skill or sub-agent
// definition synced to agents.
type LibraryItem struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"` // instructions | mcp | skill | subagent
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Targets     []string  `json:"targets"` // program ids it syncs to
	Updated     time.Time `json:"updated"`
}

// Deliverable is something an agent presented: an image, a PDF, a report…
type Deliverable struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	SessionID string    `json:"session_id"`
	Agent     string    `json:"agent"`
	Icon      string    `json:"icon"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind"` // image | pdf | markdown | code | diff | html
	Path      string    `json:"path"`
	Mime      string    `json:"mime"`
	Version   int       `json:"version"`
	Size      int64     `json:"size"`
	Created   time.Time `json:"created"`
}

// ChangedFile is a file an agent changed.
type ChangedFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Status  string `json:"status"` // modified | added | deleted
}

// SessionDetail is one agent session in full.
type SessionDetail struct {
	Agent       Agent         `json:"agent"`
	Task        Task          `json:"task"`
	Team        []Agent       `json:"team"`
	Items       []Item        `json:"items"`
	Plan        []PlanEntry   `json:"plan"`
	Files       []ChangedFile `json:"files"`
	Checkpoints []Checkpoint  `json:"checkpoints"`
	Commands    []Command     `json:"commands"`
	Models      []ModelOption `json:"models"`
	Busy        bool          `json:"busy"` // a turn is running
}

// Item is one entry of a conversation.
type Item struct {
	ID          string       `json:"id"`
	Kind        string       `json:"kind"` // user | agent | thought | tool | subagent | deliverable | permission | notice | error | checkpoint
	Time        time.Time    `json:"time"`
	Text        string       `json:"text,omitempty"`
	Images      []Attachment `json:"images,omitempty"`
	Tool        *ToolCall    `json:"tool,omitempty"`
	Sub         *SubAgentRef `json:"sub,omitempty"`
	Deliverable string       `json:"deliverable,omitempty"` // its id
	Approval    string       `json:"approval,omitempty"`    // its id, while pending
	Duration    float64      `json:"duration,omitempty"`    // seconds, of thoughts
}

// Attachment is an image or file sent with a message.
type Attachment struct {
	Hash string `json:"hash,omitempty"`
	Mime string `json:"mime"`
	URL  string `json:"url"` // where the page loads it
}

// ToolCall is a tool the agent ran.
type ToolCall struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Kind      string   `json:"kind"`   // read | edit | execute | search | fetch | think | other
	Status    string   `json:"status"` // pending | in_progress | completed | failed
	Input     string   `json:"input,omitempty"`
	Output    string   `json:"output,omitempty"`
	Locations []string `json:"locations,omitempty"`
	Diff      string   `json:"diff,omitempty"` // unified diff of an edit
}

// SubAgentRef is a sub-agent the agent started, folded in its conversation.
type SubAgentRef struct {
	SessionID string  `json:"session_id"`
	Name      string  `json:"name"`
	Task      string  `json:"task"`
	Status    Status  `json:"status"`
	Duration  float64 `json:"duration"` // seconds
	Summary   string  `json:"summary,omitempty"`
	Tools     int     `json:"tools"`
}

// PlanEntry is an item of the agent's plan.
type PlanEntry struct {
	Content string `json:"content"`
	Status  string `json:"status"` // pending | in_progress | completed
}

// Checkpoint is a snapshot of the session's files after a turn.
type Checkpoint struct {
	N       int       `json:"n"`
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
	Commit  string    `json:"commit,omitempty"`
}

// Command is a slash command the agent offers.
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ModelOption is a model the session can switch to.
type ModelOption struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// ImageInput is an image pasted into the composer, base64 encoded.
type ImageInput struct {
	Data string `json:"data"`
	Mime string `json:"mime"`
}

// PromptInput is a message to an agent.
type PromptInput struct {
	Text   string       `json:"text"`
	Images []ImageInput `json:"images,omitempty"`
}

// NewTask is what the new-task page submits.
type NewTask struct {
	Title       string       `json:"title"`
	Prompt      string       `json:"prompt"`
	Images      []ImageInput `json:"images,omitempty"`
	ProjectPath string       `json:"project_path"`
	Branch      string       `json:"branch,omitempty"`
	Template    string       `json:"template"` // solo | lead-workers | variants
	Members     []Member     `json:"members"`
	Permission  string       `json:"permission"` // ask | auto-edit | full-auto
}

// Member is one agent of a new team.
type Member struct {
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
}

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
	// Control cancels the turn, stops or resumes a session.
	Control(ctx context.Context, sessionID, action string) error
	Restore(ctx context.Context, sessionID string, n int) error
	// File returns an attachment or deliverable's bytes and type.
	File(ctx context.Context, ref string) (mime string, data []byte, err error)
	// Changes delivers changes until ctx ends.
	Changes(ctx context.Context) <-chan Change
	Close() error
}

// ForkInput is a fork of a session: a new session from its history, in a
// new worktree, optionally with another agent or model.
type ForkInput struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Name   string `json:"name,omitempty"`
}

// HandoffInput hands a session over to another agent.
type HandoffInput struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	How   string `json:"how,omitempty"` // full | summary
	Note  string `json:"note,omitempty"`
}

// TeamOps are the conversation and team operations of sources with a
// team layer.
type TeamOps interface {
	// Fork returns the new session's id.
	Fork(ctx context.Context, sessionID string, in ForkInput) (string, error)
	// Handoff returns the new session's id; the old one stops.
	Handoff(ctx context.Context, sessionID string, in HandoffInput) (string, error)
	// Rewind undoes the session's last turn: files and conversation.
	Rewind(ctx context.Context, sessionID string) error
	// Merge asks the task's lead to merge sessions' branches.
	Merge(ctx context.Context, taskID string, sessions []string) (string, error)
	// SendTeam posts the human's message on a task's bus ("" is the lead).
	SendTeam(ctx context.Context, taskID, to, text string) error
	// StopTask stops every member of a task.
	StopTask(ctx context.Context, taskID string) error
}
