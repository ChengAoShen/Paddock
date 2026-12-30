package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The team layer's wire types (PLAN-旧版 (git history) §9, internal/team/api.go),
// mirrored rather than imported so a Hub across the relay speaks the same
// JSON without the client linking the server.

// TeamStatus is GET /v1/teams/{id}: the team and its members.
type TeamStatus struct {
	ID           string       `json:"id"`
	Task         string       `json:"task,omitempty"`
	Name         string       `json:"name,omitempty"`
	Template     string       `json:"template"`
	Lead         string       `json:"lead,omitempty"`
	Status       string       `json:"status"`
	Created      time.Time    `json:"created"`
	Updated      time.Time    `json:"updated"`
	TaskInfo     *TeamTask    `json:"task_info,omitempty"`
	State        string       `json:"state"` // working, waiting, attention, done, idle
	Members      []TeamMember `json:"members"`
	Messages     int          `json:"messages"`
	UnreadForYou int          `json:"unread_for_you"`
	Deliverables int          `json:"deliverables"`
	Approvals    int          `json:"approvals"`
	// Settings holds "workflow" for a workflow's tree (WorkflowTag).
	Settings json.RawMessage `json:"settings,omitempty"`
	// Machines are the Hub and the machines the members run on.
	Machines []Machine `json:"machines,omitempty"`
	// Advisor is the team's advisor (advisor.go).
	Advisor *advisorWire `json:"advisor,omitempty"`
	// Reviews are its review rules (review.go).
	Reviews []ReviewRule `json:"reviews,omitempty"`
}

// Machine is a computer a team's agents run on, as the board shows it
// (internal/team Machine, CONCEPTS-愿景-2026-11 (git history) §3 多机器的可视化). Name is "local"
// for the Hub on the wire; the client names it after the host.
type Machine struct {
	Name      string    `json:"name"`
	Kind      string    `json:"kind"` // hub | ssh | dial-in
	Hostname  string    `json:"hostname,omitempty"`
	OS        string    `json:"os,omitempty"`
	Arch      string    `json:"arch,omitempty"`
	This      bool      `json:"this,omitempty"`
	Online    bool      `json:"online"`
	Status    string    `json:"status"` // online | connecting | offline
	Error     string    `json:"error,omitempty"`
	LastSeen  time.Time `json:"last_seen,omitzero"`
	LatencyMS float64   `json:"latency_ms,omitempty"`
	CPUs      int       `json:"cpus,omitempty"`
	Load      float64   `json:"load"`
	MemUsed   float64   `json:"mem_used,omitempty"` // 0..1
	MemTotal  uint64    `json:"mem_total,omitempty"`
	Sessions  int       `json:"sessions"`
	Agents    int       `json:"agents"`
}

// TeamTask is the task a team works on.
type TeamTask struct {
	ID          string    `json:"id"`
	Project     string    `json:"project,omitempty"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	Branch      string    `json:"branch,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
}

// TeamMember is a session in a team, with its live state.
type TeamMember struct {
	ID          string    `json:"id"`
	Team        string    `json:"team,omitempty"`
	Parent      string    `json:"parent,omitempty"`
	Kind        string    `json:"kind"`
	Role        string    `json:"role,omitempty"`
	Name        string    `json:"name,omitempty"`
	Agent       string    `json:"agent,omitempty"`
	Model       string    `json:"model,omitempty"`
	Device      string    `json:"device,omitempty"`
	Dir         string    `json:"dir,omitempty"`
	Repo        string    `json:"repo,omitempty"`
	Worktree    string    `json:"worktree,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	Title       string    `json:"title,omitempty"`
	Status      string    `json:"status,omitempty"`
	Head        string    `json:"head,omitempty"`
	ForkedFrom  string    `json:"forked_from,omitempty"`
	Origin      string    `json:"origin,omitempty"`
	DelegatedBy string    `json:"delegated_by,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
	Live        string    `json:"live_status"`
	Approvals   int       `json:"approvals,omitempty"`
	Usage       TeamUsage `json:"usage"`
	Subagents   int       `json:"subagents,omitempty"`
	// Machine runs the member ("local" is the Hub); Offline while that
	// machine is disconnected.
	Machine string `json:"machine,omitempty"`
	Offline bool   `json:"offline,omitempty"`
	// ReportStatus is its last report; StopReason "idle" when the Hub
	// stopped it after it was idle a while.
	ReportStatus  string `json:"report_status,omitempty"`
	ReportSummary string `json:"report_summary,omitempty"`
	StopReason    string `json:"stop_reason,omitempty"`
	// Step is its latest tool call's title.
	Step string `json:"step,omitempty"`
	// Merge is what auto-merge did with its branch (housekeep.go).
	Merge *MemberMerge `json:"merge,omitempty"`
}

// TeamUsage is a session's context and token use: InputTokens is all its
// input, CachedTokens the part read from the cache; Cost is as the agent
// tells it (a number, or {amount, currency}).
type TeamUsage struct {
	Used         int64 `json:"used"`
	Size         int64 `json:"size"`
	InputTokens  int64 `json:"input_tokens,omitempty"`
	OutputTokens int64 `json:"output_tokens,omitempty"`
	CachedTokens int64 `json:"cached_tokens,omitempty"`
	// CacheWriteTokens is the part of InputTokens written to the cache.
	CacheWriteTokens int64           `json:"cache_write_tokens,omitempty"`
	Cost             json.RawMessage `json:"cost,omitempty"`
}

// USD is the cost in dollars, 0 when not told or in another currency.
func (u TeamUsage) USD() float64 {
	var n float64
	if len(u.Cost) == 0 || json.Unmarshal(u.Cost, &n) == nil {
		return n
	}
	var c struct {
		Amount   float64 `json:"amount"`
		Currency string  `json:"currency"`
	}
	if json.Unmarshal(u.Cost, &c) == nil && (c.Currency == "" || strings.EqualFold(c.Currency, "USD")) {
		return c.Amount
	}
	return 0
}

// TeamNode is a node of GET /v1/teams/{id}/tree.
type TeamNode struct {
	Session  string      `json:"session"`
	Kind     string      `json:"kind"` // agent | subagent
	Role     string      `json:"role,omitempty"`
	Name     string      `json:"name,omitempty"`
	Agent    string      `json:"agent,omitempty"`
	Model    string      `json:"model,omitempty"`
	Status   string      `json:"status,omitempty"`
	Title    string      `json:"title,omitempty"`
	Branch   string      `json:"branch,omitempty"`
	Origin   string      `json:"origin,omitempty"`
	Report   string      `json:"report,omitempty"`
	Summary  string      `json:"summary,omitempty"`
	Children []*TeamNode `json:"children"`
}

// BusMessage is a team bus message.
type BusMessage struct {
	ID       int64     `json:"id"`
	Team     string    `json:"team,omitempty"`
	From     string    `json:"from"`
	FromName string    `json:"from_name,omitempty"`
	To       string    `json:"to"`
	Kind     string    `json:"kind"`
	Text     string    `json:"text"`
	Created  time.Time `json:"created"`
	// Attachments are its files (hash, type, size).
	Attachments []AgentdAttachment `json:"attachments,omitempty"`
	// The machines its ends run on ("local" is the Hub) and whether it
	// crossed the network.
	FromDevice   string `json:"from_device,omitempty"`
	ToDevice     string `json:"to_device,omitempty"`
	CrossMachine bool   `json:"cross_machine,omitempty"`
}

// TeamDeliverable is GET /v1/deliverables's item.
type TeamDeliverable struct {
	ID        string `json:"id"`
	Team      string `json:"team,omitempty"`
	Session   string `json:"session,omitempty"`
	Path      string `json:"path,omitempty"`
	URL       string `json:"url,omitempty"`
	Title     string `json:"title,omitempty"`
	Label     string `json:"label,omitempty"` // the name given in Paddock
	Kind      string `json:"kind"`
	Type      string `json:"type,omitempty"`
	Hidden    bool   `json:"hidden,omitempty"`
	Presented bool   `json:"presented,omitempty"`
	Device    string `json:"device,omitempty"`
	Missing   bool   `json:"missing,omitempty"`
	EventID   string `json:"event_id,omitempty"`
	Latest    int    `json:"latest"`
	Versions  []struct {
		N       int       `json:"n"`
		Hash    string    `json:"hash,omitempty"`
		Mime    string    `json:"mime,omitempty"`
		Size    int64     `json:"size,omitempty"`
		Source  string    `json:"source,omitempty"`
		Created time.Time `json:"created"`
	} `json:"versions,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// TeamMemberSpec names an agent for a team.
type TeamMemberSpec struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// Effort is the reasoning effort, where the program offers it.
	Effort string `json:"effort,omitempty"`
	Name   string `json:"name,omitempty"`
	Role   string `json:"role,omitempty"`
	// Device: a node's name, "auto" (by load) or empty for the Hub.
	Device string `json:"device,omitempty"`
}

// TeamCreate is POST /v1/teams's body.
type TeamCreate struct {
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Dir         string           `json:"dir"`
	Template    string           `json:"template"` // single | lead_workers | versions
	Lead        TeamMemberSpec   `json:"lead"`
	Workers     []TeamMemberSpec `json:"workers,omitempty"`
	Worktree    *bool            `json:"worktree,omitempty"`
	Gateway     bool             `json:"gateway,omitempty"`
	AutoApprove bool             `json:"auto_approve,omitempty"`
	Advisor     *advisorSpecWire `json:"advisor,omitempty"`
	Review      *ReviewRuleInput `json:"review,omitempty"`
	// Lang is the app's language: the Hub names the lead in it (主控).
	Lang string `json:"lang,omitempty"`
	// Base is what the lead's worktree branches from (NewTask.Branch).
	Base string `json:"base,omitempty"`
}

// OpResult is what a conversation operation returns.
type OpResult struct {
	Session  string   `json:"session,omitempty"`
	Sessions []string `json:"sessions,omitempty"`
	Branch   string   `json:"branch,omitempty"`
	Head     string   `json:"head,omitempty"`
	Restored int      `json:"restored,omitempty"`
	Mode     string   `json:"mode,omitempty"`
}

// StoredMessage is a message of GET /v1/sessions/{id}/messages.
type StoredMessage struct {
	ID         string    `json:"id"`
	Parent     string    `json:"parent,omitempty"`
	Role       string    `json:"role"`
	Checkpoint int       `json:"checkpoint,omitempty"`
	Turn       int       `json:"turn,omitempty"`
	Created    time.Time `json:"created"`
}

func (a *Agentd) Teams(ctx context.Context) ([]TeamStatus, error) {
	var out []TeamStatus
	return out, a.do(ctx, http.MethodGet, "/v1/teams", nil, &out)
}

func (a *Agentd) TeamTree(ctx context.Context, id string) ([]*TeamNode, error) {
	var out []*TeamNode
	return out, a.do(ctx, http.MethodGet, "/v1/teams/"+url.PathEscape(id)+"/tree", nil, &out)
}

func (a *Agentd) TeamMessages(ctx context.Context, id string) ([]BusMessage, error) {
	var out []BusMessage
	return out, a.do(ctx, http.MethodGet, "/v1/teams/"+url.PathEscape(id)+"/messages", nil, &out)
}

// SendTeam sends the human's message on a team's bus (to the lead when
// to is empty), with attachments uploaded first (Upload's hashes).
func (a *Agentd) SendTeam(ctx context.Context, id, to, text string, attachments ...string) error {
	body := map[string]any{"to": to, "text": text}
	if len(attachments) > 0 {
		body["attachments"] = attachments
	}
	return a.do(ctx, http.MethodPost, "/v1/teams/"+url.PathEscape(id)+"/messages", body, nil)
}

func (a *Agentd) CreateTeam(ctx context.Context, req TeamCreate) (TeamStatus, error) {
	var out TeamStatus
	return out, a.do(ctx, http.MethodPost, "/v1/teams", req, &out)
}

func (a *Agentd) StopTeam(ctx context.Context, id string) error {
	return a.do(ctx, http.MethodPost, "/v1/teams/"+url.PathEscape(id)+"/stop", struct{}{}, nil)
}

func (a *Agentd) Deliverables(ctx context.Context) ([]TeamDeliverable, error) {
	var out []TeamDeliverable
	return out, a.do(ctx, http.MethodGet, "/v1/deliverables", nil, &out)
}

// EditDeliverable sets the name a deliverable shows in Paddock and
// whether it is removed from the list (PATCH /v1/deliverables/{id}); the
// file is never touched.
func (a *Agentd) EditDeliverable(ctx context.Context, id string, e DeliverableEdit) error {
	body := map[string]any{}
	if e.Title != nil {
		body["label"] = *e.Title
	}
	if e.Hidden != nil {
		body["hidden"] = *e.Hidden
	}
	return a.do(ctx, http.MethodPatch, "/v1/deliverables/"+url.PathEscape(id), body, nil)
}

// DeliverableContent returns a deliverable's latest (version 0) or given
// version's bytes.
func (a *Agentd) DeliverableContent(ctx context.Context, id string, version int) (string, []byte, error) {
	p := "/v1/deliverables/" + url.PathEscape(id) + "/content"
	if version > 0 {
		p += "?version=" + strconv.Itoa(version)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url(p), nil)
	if err != nil {
		return "", nil, err
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("agentd: deliverable: %s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	return res.Header.Get("Content-Type"), b, err
}

// SessionUsage is a session's stored usage.
func (a *Agentd) SessionUsage(ctx context.Context, id string) (TeamUsage, error) {
	var u TeamUsage
	return u, a.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id)+"/usage", nil, &u)
}

func (a *Agentd) SessionMessages(ctx context.Context, id string) ([]StoredMessage, error) {
	var out struct {
		Messages []StoredMessage `json:"messages"`
	}
	return out.Messages, a.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id)+"/messages", nil, &out)
}

// Op runs a conversation operation: fork, split, handoff, rewind.
func (a *Agentd) Op(ctx context.Context, id, op string, body any) (OpResult, error) {
	var out OpResult
	return out, a.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/"+op, body, &out)
}

// Merge asks a team's lead (or an agent) to merge sessions' branches.
func (a *Agentd) Merge(ctx context.Context, team string, sessions []string, note string) (OpResult, error) {
	var out OpResult
	p := "/v1/merge"
	if team != "" {
		p = "/v1/teams/" + url.PathEscape(team) + "/merge"
	}
	return out, a.do(ctx, http.MethodPost, p, map[string]any{"sessions": sessions, "note": note}, &out)
}

// ReadMessages acknowledges the displayed human inbox messages.
func (l *Live) ReadMessages(ctx context.Context, ids []int64) error {
	return l.agentd.do(ctx, http.MethodPost, "/v1/inbox/read", map[string][]int64{"ids": ids}, nil)
}

// SeeSession tells the Hub that the person has a conversation before them:
// what its agent is stuck on needs no more telling, on any device.
func (l *Live) SeeSession(ctx context.Context, id string) error {
	return l.agentd.do(ctx, http.MethodPost, "/v1/attention/seen", map[string]string{"session": id}, nil)
}
