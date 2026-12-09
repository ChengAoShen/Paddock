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
	Source string  `json:"source"` // mock | live | hub
	Hub    HubInfo `json:"hub"`
	// Here is the name of the machine the app runs on, without ".local":
	// the Hub's own with this machine as the source, another one's when
	// this machine joined another machine's Hub.
	Here      string        `json:"here,omitempty"`
	Projects  []Project     `json:"projects"`
	Tasks     []Task        `json:"tasks"`
	Agents    []Agent       `json:"agents"`
	Approvals []Approval    `json:"approvals"`
	Messages  []TeamMessage `json:"messages"`
	Accounts  []Account     `json:"accounts"`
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
	Failover     string        `json:"failover,omitempty"`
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
	// Secretary is the Hub's secretary (secretary.go); nil when the Hub
	// has none to offer.
	Secretary *Secretary `json:"secretary,omitempty"`
	// SignIns are the agent sign-ins found on the network's other
	// machines, in the pool or not (PoolOffers: those not).
	SignIns []MachineSignIn `json:"signins,omitempty"`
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
	SplitFrom  string `json:"split_from,omitempty"` // the node its tree was split out of (CONCEPTS.md §5.4)
	// HandedTo is the session that took this one's work over when it was
	// handed off to another agent (HandedToName that agent's name): this one
	// is over, and Resume is not offered for it.
	HandedTo     string `json:"handed_to,omitempty"`
	HandedToName string `json:"handed_to_name,omitempty"`
	SplitAt      string `json:"split_at,omitempty"`     // split off its parent at this item (CONCEPTS.md §5.1): a split edge
	Name         string `json:"name"`                   // its role name: 后端, 测试, 代码审查 (CONCEPTS.md §3)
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
	Planned bool   `json:"planned,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Driver  string `json:"driver,omitempty"` // "native": Paddock's built-in driver for Program, else its ACP adapter
	Direct  bool   `json:"direct,omitempty"` // straight to the vendor, not the gateway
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
	Status    Status    `json:"status"`
	// Asleep: stopped by the Hub after it was idle a while (a finished
	// team member): its conversation stays and a message wakes it.
	Asleep bool `json:"asleep,omitempty"`
	// ReportStatus is a team member's last report: done, failed, blocked
	// or working ("" before its first).
	ReportStatus string `json:"report_status,omitempty"`
	Activity     string `json:"activity,omitempty"` // what it is doing now
	// View is "terminal" while the session shows its agent's own TUI
	// (terminal mode); "" in conversation mode.
	View      string `json:"view,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Dir       string `json:"dir,omitempty"`
	Turns     int    `json:"turns"`
	TokensIn  int64  `json:"tokens_in"`
	TokensOut int64  `json:"tokens_out"`
	// TokensCached is the part of TokensIn read from the cache.
	TokensCached int64 `json:"tokens_cached,omitempty"`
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
	// Iteration is the round of a loop this agent runs (from 1); a loop's
	// rounds chain through ParentID.
	Iteration int `json:"iteration,omitempty"`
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

// Rule is a standing answer: approvals matching it are answered without
// asking. Empty fields match anything. Dangerous operations always ask.
type Rule struct {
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

// FileFinder is what a source does to complete an "@file" in a message: it
// lists the files of a session's worktree (git's ignored ones left out)
// that match q, best first. A source without it offers no files.
type FileFinder interface {
	SessionFiles(ctx context.Context, sessionID, q string) ([]string, error)
}

// Approver is what a source does beyond Source.Answer: scoped and batch
// answers, standing rules and permission modes. A source without it gets
// fallbacks (one answer at a time; rules and modes unsupported).
type Approver interface {
	AnswerWith(ctx context.Context, in AnswerInput) error
	AnswerBatch(ctx context.Context, ids []string, decision string) error
	Rules(ctx context.Context) ([]Rule, error)
	SaveRule(ctx context.Context, r Rule) (*Rule, error)
	DeleteRule(ctx context.Context, id string) error
	// SetMode switches a session's permission mode live; minutes > 0
	// time-boxes it (bypass), after which it returns to the agent's default.
	SetMode(ctx context.Context, sessionID, mode string, minutes int) error
	// RevokeMode ends a time-boxed mode now (back to the mode before it),
	// or, when the mode is not time-boxed, returns the session to ask.
	RevokeMode(ctx context.Context, sessionID string) error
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
	// Attachments are the files sent with it.
	Attachments []Attachment `json:"attachments,omitempty"`
	// FromDevice and ToDevice name the machines of its ends (the Hub by
	// its host name); CrossMachine: it went over the network.
	FromDevice   string `json:"from_device,omitempty"`
	ToDevice     string `json:"to_device,omitempty"`
	CrossMachine bool   `json:"cross_machine,omitempty"`
}

// Account is one subscription or key in the pool.
type Account struct {
	ID string `json:"id"`
	// Mask is an API-key account's masked key ("sk-…1234"), which its
	// Label no longer is: the name is the provider's (NameAccounts).
	Mask      string `json:"mask,omitempty"`
	Provider  string `json:"provider"`
	Kind      string `json:"kind,omitempty"`      // the provider's kind (claude, codex…)
	Strategy  string `json:"strategy,omitempty"`  // how its provider's accounts take turns
	Editable  bool   `json:"editable,omitempty"`  // an API key Paddock added: its key changes, it can go
	Removable bool   `json:"removable,omitempty"` // signed in through Paddock: signing out removes it
	// Own: the agent's own default sign-in (Claude Code's, Codex's), the
	// one your own agents and Paddock's direct sessions use too.
	Own bool `json:"own,omitempty"`
	// Key is who a signed-in account is, hashed (MachineSignIn.Key);
	// Machine is the machine its sign-in was copied from ("" for one
	// signed in on the Hub).
	Key       string        `json:"key,omitempty"`
	Machine   string        `json:"machine,omitempty"`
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
	// What the plan offers beyond its models: the models whose 1M context
	// it includes (Long) or has on usage credits (LongCredits), and those
	// with fast mode, which FastNote qualifies (on usage credits).
	Long        []string `json:"long,omitempty"`
	LongCredits []string `json:"long_credits,omitempty"`
	Fast        []string `json:"fast,omitempty"`
	FastNote    string   `json:"fast_note,omitempty"`
	// How a Claude account's latest run actually ran: RunMode is
	// "interactive" or "print" (claude -p, which uses more of the plan),
	// RunWhy why, RunVersion the Claude Code that ran, and RunNote a line
	// to show when it fell back to -p ("" for none).
	RunMode    string `json:"run_mode,omitempty"`
	RunWhy     string `json:"run_why,omitempty"`
	RunVersion string `json:"run_version,omitempty"`
	RunNote    string `json:"run_note,omitempty"`
	// Sessions are the Paddock sessions on this account now (their last
	// request was answered by it, lately).
	Sessions []string `json:"sessions,omitempty"`
}

// PoolUse is what a session used of one pool account (the gateway's
// estimate: its requests' part of what the account served in each window).
type PoolUse struct {
	Account   string      `json:"account"` // provider · label
	Requests  int         `json:"requests"`
	TokensIn  int64       `json:"tokens_in"`
	TokensOut int64       `json:"tokens_out"`
	CostUSD   float64     `json:"cost_usd,omitempty"`
	Windows   []PoolShare `json:"windows,omitempty"`
}

// PoolShare is a session's share of one window of an account: Share
// percent of the whole window, which is Used percent full.
type PoolShare struct {
	Kind    string    `json:"kind"`            // 5h | day | week | month
	Scope   string    `json:"scope,omitempty"` // Opus, Sonnet… for a model's own window
	Used    float64   `json:"used_percent"`
	Share   float64   `json:"share_percent"`
	ResetAt time.Time `json:"reset_at,omitzero"`
}

// QuotaWindow is one limit of an account.
type QuotaWindow struct {
	Kind        string    `json:"kind"`            // 5h | day | week | month | balance
	Scope       string    `json:"scope,omitempty"` // what it limits, when not everything: Opus, Sonnet…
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
	// Tiers make the group route by difficulty (internal/config.Tiers).
	Tiers *Tiers `json:"tiers,omitempty"`
	// Fallback is tried after every member is used up or failing.
	Fallback string `json:"fallback,omitempty"`
	// Auto: an automatic group's pin, kept in front of its ranking.
	Auto bool `json:"auto,omitempty"`
	// Automatic: one of the gateway's automatic groups (auto, best,
	// balanced, fast), computed from the pool; Customised: the person
	// pinned a model or tier of it, which reset undoes.
	Automatic  bool `json:"automatic,omitempty"`
	Customised bool `json:"customised,omitempty"`
	// Picks are what the group serves first now, by tier for a
	// difficulty-routed group (light, standard, heavy), else under "".
	Picks map[string]string `json:"picks,omitempty"`
	// TierFallback: per tier, what serves it when it is not the tier's own
	// ref (one that serves nothing now); English.
	TierFallback map[string]string `json:"tier_fallback,omitempty"`
}

// Tiers are a difficulty-routed group's refs per tier ("group/<id>" or
// "provider/model"); HeavyTokens is the context size that alone counts
// as heavy (0: the gateway's default).
type Tiers struct {
	Light       string `json:"light,omitempty"`
	Standard    string `json:"standard,omitempty"`
	Heavy       string `json:"heavy,omitempty"`
	HeavyTokens int    `json:"heavy_tokens,omitempty"`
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
	// Tier is the difficulty a tiered group scored the request (light,
	// standard, heavy), with why.
	Tier       string `json:"tier,omitempty"`
	TierReason string `json:"tier_reason,omitempty"`
	// Decision says in plain words why a request through an automatic
	// group went where it went.
	Decision string `json:"decision,omitempty"`
	// Mask is the masked key of an API-key account that Account names by
	// its provider.
	Mask string `json:"mask,omitempty"`
	// Session is the Paddock session that asked; Provider, Upstream and
	// AccountID where it went (Account is the label shown).
	Session   string  `json:"session,omitempty"`
	Provider  string  `json:"provider,omitempty"`
	Upstream  string  `json:"upstream,omitempty"`
	AccountID string  `json:"account_id,omitempty"`
	Tokens    int64   `json:"tokens,omitempty"`
	CostUSD   float64 `json:"cost_usd,omitempty"`
	// Reason, TierReason and Decision as the gateway's codes, for the
	// page to say in the UI language (nil from a gateway that sends none).
	ReasonCodes  []ReasonCode  `json:"reason_codes,omitempty"`
	TierCodes    []ReasonCode  `json:"tier_codes,omitempty"`
	DecisionCode *DecisionCode `json:"decision_code,omitempty"`
}

// ReasonCode is one of the gateway's reasons as a code with its
// parameters (internal/gateway/reasons.go).
type ReasonCode struct {
	Code string   `json:"code"`
	Args []string `json:"args,omitempty"`
}

// Arg is the i-th parameter, "" when there is none.
func (c ReasonCode) Arg(i int) string {
	if i < len(c.Args) {
		return c.Args[i]
	}
	return ""
}

// DecisionCode is an automatic group's decision as codes: the automatic
// group it was routed as, the model and account it went to, and why that
// account.
type DecisionCode struct {
	Group   string     `json:"group"`
	Model   string     `json:"model"`
	Account string     `json:"account,omitempty"`
	Why     ReasonCode `json:"why"`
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
	// Native: Paddock has a driver of the agent's own protocol (Claude
	// Code's stream-json, Codex's app-server), chosen per agent instead
	// of the ACP adapter (AgentDefault.Driver).
	Native bool `json:"native,omitempty"`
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
	// pending: not synced yet).
	Missed  []LibraryMiss `json:"missed,omitempty"`
	Updated time.Time     `json:"updated"`
}

// LibraryMiss is a program a library item did not reach.
type LibraryMiss struct {
	Agent string `json:"agent"`
	Why   string `json:"why"`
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
	Version   int       `json:"version"` // its latest version's number: how many it has
	Size      int64     `json:"size"`
	Created   time.Time `json:"created"`
	// AgentTitle is the agent's own title, when Title is a name the
	// person gave it in Paddock (the file keeps its name).
	AgentTitle string `json:"agent_title,omitempty"`
	// Presented: an agent presented it (the formal deliverables); the
	// rest are files a tool wrote, a tool's images, a turn's changes.
	Presented bool `json:"presented,omitempty"`
	// Type groups it for the page's filter: doc | code | image | data |
	// web | other ("" : from Kind and Path, DeliverableType).
	Type string `json:"type,omitempty"`
	// Device is the machine its file is on ("" or the Hub's name: the
	// Hub's machine). Missing: the file is gone (the Hub's copy shows).
	Device  string `json:"device,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	// Hidden: removed from the list (the file stays).
	Hidden bool `json:"hidden,omitempty"`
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
	// Options are the settings the agent itself reports (effort, fast
	// mode…), as they now are; Modes its own session modes and AgentMode
	// the one it is in.
	Options   []ConfigOption `json:"options,omitempty"`
	Modes     []ModeOption   `json:"modes,omitempty"`
	AgentMode string         `json:"agent_mode,omitempty"`
	Busy      bool           `json:"busy"` // a turn is running
	// Queue is the messages sent during a turn, waiting for their own.
	// QueuePaused: they wait for the user, who stopped the turn (Resume,
	// or the next message sent, lets them go on).
	Queue       []QueuedPrompt `json:"queue,omitempty"`
	QueuePaused bool           `json:"queue_paused,omitempty"`
	// Steer: the agent takes a message for the turn that is running
	// (DeliverSteer); one that cannot reads new messages between turns.
	Steer bool `json:"steer,omitempty"`
	// Account is what the gateway last answered this session with
	// ("provider · account"); empty when unknown or direct.
	Account string `json:"account,omitempty"`
	// PoolUse is what the session used of each pool account, with its
	// share of each account's windows; empty when direct or unknown.
	PoolUse []PoolUse `json:"pool_use,omitempty"`
	// SignIn is set while a Claude Code session is under another sign-in
	// than it began on and has been held, or refused, for it.
	SignIn *SignInHold `json:"sign_in,omitempty"`
	// Allowance is set while the session waits for allowance: no pool
	// account can serve its model until Until, when it goes on by itself.
	Allowance *AllowanceWait `json:"allowance,omitempty"`
	// Tasks are what the agent runs in the background (the last ended ones
	// too); Goal the session's goal, running, paused or how it ended,
	// whichever program runs it (background.go).
	Tasks []BackgroundTask `json:"tasks,omitempty"`
	Goal  *Goal            `json:"goal,omitempty"`
}

// SignInHold is a Claude Code session held because the conversation
// began on another account than the one signed in now: Claude Code sends
// nothing of it from another sign-in. Its prompts wait (Retry sends them).
type SignInHold struct {
	// Refused: Claude Code refused a turn (Message is its words); else the
	// session was resumed under another sign-in and nothing was sent yet.
	Refused   bool   `json:"refused,omitempty"`
	Message   string `json:"message,omitempty"`
	StartedAs string `json:"started_as,omitempty"`
	Now       string `json:"now,omitempty"`
	Held      bool   `json:"held,omitempty"` // its prompts wait for the user
	Prompt    string `json:"prompt,omitempty"`
}

// QueuedPrompt is a message waiting for the running turn to end.
type QueuedPrompt struct {
	ID     string    `json:"id"`
	Text   string    `json:"text,omitempty"`
	Images int       `json:"images,omitempty"`
	Files  int       `json:"files,omitempty"`
	Time   time.Time `json:"time"`
}

// Item is one entry of a conversation.
type Item struct {
	ID     string       `json:"id"`
	Kind   string       `json:"kind"` // user | agent | thought | tool | subagent | deliverable | permission | notice | error | checkpoint | review
	Time   time.Time    `json:"time"`
	Text   string       `json:"text,omitempty"`
	Images []Attachment `json:"images,omitempty"` // of a user's or an agent's message
	Files  []string     `json:"files,omitempty"`  // names of the files a user message attached
	// Steered: a user message sent while the agent worked and read by the
	// turn that was running.
	Steered bool `json:"steered,omitempty"`
	// Goal: a user message the session's goal sent, not the person
	// ("/goal …" to the program, or a round of Paddock's).
	Goal bool `json:"goal,omitempty"`
	// Resumed: the message Paddock sent when the model's allowance came
	// back ("continue where you left off"), not the person's: it begins
	// the work that goes on, so the wait before it is no work.
	Resumed bool `json:"resumed,omitempty"`
	// Detail is more about a line, for its tooltip (what a checkpoint
	// was taken before).
	Detail string `json:"detail,omitempty"`
	// Quiet: a line that needs no attention (a permission a rule or the
	// mode answered by itself); the page shows it faint.
	Quiet       bool         `json:"quiet,omitempty"`
	Tool        *ToolCall    `json:"tool,omitempty"`
	Sub         *SubAgentRef `json:"sub,omitempty"`
	Review      *Review      `json:"review,omitempty"`      // a review's findings (background.go)
	Deliverable string       `json:"deliverable,omitempty"` // its id
	Approval    string       `json:"approval,omitempty"`    // its id, while pending
	Duration    float64      `json:"duration,omitempty"`    // seconds, of thoughts and tool calls
	// Note makes a notice a quiet line the page words itself; Text says
	// the same in English, for what reads the items as text.
	Note *Note `json:"note,omitempty"`
}

// AutoCompact is Paddock's own auto-compaction of a session
// (agentd.AutoCompact): between turns, once the context is At of the
// window (a share, 0.8) or Tokens full, it runs Command.
type AutoCompact struct {
	At      float64 `json:"at,omitempty"`
	Tokens  int64   `json:"tokens,omitempty"`
	Command string  `json:"command"`
}

// Percent is the share of a window of size at which it compacts, 0 when
// unknown.
func (a *AutoCompact) Percent(size int64) int {
	switch {
	case a == nil:
		return 0
	case a.At > 0:
		return int(a.At*100 + .5)
	case a.Tokens > 0 && size > 0:
		return int(float64(a.Tokens)*100/float64(size) + .5)
	}
	return 0
}

// Note is something that happened around the conversation, told in a
// quiet line of it: the context was compacted, the agent retries a
// request or nears a limit (a notice), its mode, model or title changed.
type Note struct {
	Kind string `json:"kind"` // compaction | notice | mode | model | model_refused | title | task
	// Severity is a notice's: info, warning or error.
	Severity string `json:"severity,omitempty"`
	// Title is a notice's title; else the mode, model or title changed
	// to; the model asked for, when the agent could not be put on it
	// (model_refused).
	Title string `json:"title,omitempty"`
	// Detail is a notice's description, a compaction's summary, the model
	// a refused agent runs instead ("" its own default).
	Detail string `json:"detail,omitempty"`
	// Agent names the agent of a model_refused note.
	Agent string `json:"agent,omitempty"`
	// A compaction: Running until it is done, the context's tokens before
	// and after when the agent tells them.
	Running bool  `json:"running,omitempty"`
	Before  int64 `json:"before,omitempty"`
	After   int64 `json:"after,omitempty"`
	// Percent: Paddock ran the compaction itself, the context being that
	// full (a share of the window; 0 when not its own).
	Percent int `json:"percent,omitempty"`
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
	// Images are the images in its result (a screenshot, a chart).
	Images []Attachment `json:"images,omitempty"`
	// more: Output is more of a running tool's output, to add (fold.go);
	// term: the ACP terminal whose output it shows.
	more bool
	term string
}

// SubAgentRef is a sub-agent the agent started, folded in its conversation.
type SubAgentRef struct {
	SessionID string `json:"session_id"`
	// ToolCall is the tool call that runs a sub-agent inside its parent's
	// session: the Hub names that sub-agent "<parent>:<tool call>".
	ToolCall string  `json:"tool_call,omitempty"`
	Name     string  `json:"name"`
	Task     string  `json:"task"`
	Status   Status  `json:"status"`
	Duration float64 `json:"duration"` // seconds
	Summary  string  `json:"summary,omitempty"`
	Tools    int     `json:"tools"`
	// Steps are the tool calls of a sub-agent that runs inside its
	// parent's session (Claude Code's Task/Agent tool), which has no
	// session of its own to open: SessionID is empty then.
	Steps []*ToolCall `json:"steps,omitempty"`
	// Message is the sub-agent's latest message, Final its last (a Markdown
	// text; Summary is its first words). Live is what it did or said last,
	// of LiveKind tool, message or thought: the card's line while it is closed.
	Message  string `json:"message,omitempty"`
	Final    string `json:"final,omitempty"`
	Live     string `json:"live,omitempty"`
	LiveKind string `json:"live_kind,omitempty"`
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

// CompactCommand is the name (without the slash) of the command among cmds
// that compacts the agent's context: compact, else compress, else
// summarize; "" when it lists none. "Compact now" sends it, and so does
// Paddock's own auto-compaction (agentcfg.CompactCommand is the same rule).
func CompactCommand(cmds []Command) string {
	for _, want := range []string{"compact", "compress", "summarize"} {
		for _, c := range cmds {
			if strings.TrimPrefix(c.Name, "/") == want {
				return want
			}
		}
	}
	return ""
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
	// Files are other files picked or dropped: the agent gets them under
	// .paddock/attachments in its directory.
	Files []FileInput `json:"files,omitempty"`
	// Paths are files of the session's worktree (relative paths, from
	// SessionFiles) that agentd attaches as they are.
	Paths []string `json:"paths,omitempty"`
	// Delivery is how the message reaches an agent that is working (a
	// Deliver constant; empty queues it).
	Delivery string `json:"delivery,omitempty"`
	// ID is the client's id for the message (a-z0-9_-, optional): sent
	// again with it after an error, the Hub does not take it twice.
	ID string `json:"id,omitempty"`
}

// How a message sent while the agent works is delivered.
const (
	DeliverQueue     = "queue"     // after the running turn and what already waits
	DeliverSteer     = "steer"     // into the running turn, read at its next step (SessionDetail.Steer)
	DeliverInterrupt = "interrupt" // the turn stops and the message runs next; the queue stays
)

// QueueOps is what a source does with the messages waiting for their turn
// beyond Source.Unqueue.
type QueueOps interface {
	// SendQueued sends a waiting message now: delivery is DeliverSteer or
	// DeliverInterrupt; empty steers when the agent can and interrupts
	// otherwise.
	SendQueued(ctx context.Context, sessionID, queueID, delivery string) error
	// MoveQueued moves a waiting message to position to (0 goes next).
	MoveQueued(ctx context.Context, sessionID, queueID string, to int) error
	// ResumeQueue lets a paused queue go on.
	ResumeQueue(ctx context.Context, sessionID string) error
}

// FileInput is a file sent with a message: its name and base64 data.
type FileInput struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// NewTask is what the new-task page submits.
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

// ErrOldHub is returned for what a newer Hub can do and this one cannot
// yet: its Paddock is older than this app's.
var ErrOldHub = errors.New("this Hub's Paddock is older than this app and cannot do this yet: update Paddock on the Hub")

// ErrOldHubPairing: the Hub this computer joined cannot make a pairing
// code (or manage its devices) for it: its Paddock predates that.
var ErrOldHubPairing = errors.New("this Hub's Paddock is too old to pair from here: pair on the Hub itself or update it")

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
}

// HandoffInput hands a session over to another agent.
type HandoffInput struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	How   string `json:"how,omitempty"` // full | summary | history (a copy, seeded with the transcript)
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
	// RewindTo undoes the conversation back to before one user message,
	// given as the page's item (its id; its time for the stored message).
	RewindTo(ctx context.Context, sessionID, itemID string, at time.Time) error
	// Merge asks the task's lead to merge sessions' branches.
	Merge(ctx context.Context, taskID string, sessions []string) (string, error)
	// SendTeam posts the human's message on a task's bus ("" is the lead),
	// with files attached (images or any file, 32 MB each at most): agentd
	// stores them as attachments and copies them into each recipient's
	// directory.
	SendTeam(ctx context.Context, taskID, to, text string, files ...FileInput) error
	// StopTask stops every member of a task.
	StopTask(ctx context.Context, taskID string) error
}

// fileMime is a file's type by its name, else by its bytes.
func fileMime(name string, b []byte) string {
	if m := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); m != "" {
		m, _, _ = strings.Cut(m, ";")
		return m
	}
	return http.DetectContentType(b)
}
