package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"paddock/internal/convfold"
	"strconv"
	"strings"
	"time"
)

// DefaultAgentd is where agentd serves its API (agentd.DefaultListen).
const DefaultAgentd = "http://127.0.0.1:3536"

// The types below mirror agentd's API (internal/agentd/api.go, PLAN-旧版 (git history)
// §8). They are copied rather than imported so the app builds against the
// wire format, which is what a remote Hub speaks too.

// AgentdAgent is GET /v1/agents's item.
type AgentdAgent struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Icon      string   `json:"icon"`
	Command   string   `json:"command"`
	Args      []string `json:"args,omitempty"`
	Install   string   `json:"install,omitempty"`
	Installed bool     `json:"installed"`
	Native    string   `json:"native,omitempty"` // Paddock's built-in driver of its own protocol
	// Reported is what it offered when a session of it last became ready;
	// Tunable which working settings Paddock can give it.
	Reported *struct {
		Modes        []ModeOption  `json:"modes"`
		Models       []ModelOption `json:"models"`
		Options      []wireOption  `json:"configOptions"`
		Capabilities []string      `json:"capabilities"`
	} `json:"reported,omitempty"`
	Tunable AgentCaps `json:"tunable,omitzero"`
	// UserDefaultMode: the person's own Claude Code default mode, if any.
	UserDefaultMode string `json:"user_default_mode,omitempty"`
	// NoMCP, GatewayOnly, SignIn: what the program cannot do under
	// Paddock (see Program).
	NoMCP       bool        `json:"no_mcp,omitempty"`
	NoAsk       bool        `json:"no_ask,omitempty"`
	GatewayOnly bool        `json:"gateway_only,omitempty"`
	SignIn      string      `json:"sign_in,omitempty"`
	Can         *ProgramCan `json:"can,omitempty"`
	MinVersion  string      `json:"min_version,omitempty"`
}

// AgentdMeta is a session's description.
type AgentdMeta struct {
	ID         string `json:"id"`
	Agent      string `json:"agent"`
	AgentName  string `json:"agent_name,omitempty"`
	Icon       string `json:"icon,omitempty"`
	Dir        string `json:"dir"`
	Repo       string `json:"repo,omitempty"`
	Worktree   string `json:"worktree,omitempty"`
	Branch     string `json:"branch,omitempty"`
	RepoBranch string `json:"repo_branch,omitempty"`
	Model      string `json:"model,omitempty"`
	Mode       string `json:"mode,omitempty"`
	// PermissionMode is Paddock's permission mode (ask, edit, plan,
	// bypass); ModeGrant is set while a time-boxed one is on.
	PermissionMode string           `json:"permission_mode,omitempty"`
	ModeGrant      *AgentdModeGrant `json:"mode_grant,omitempty"`
	// WorkMode is the mode beneath the plan switch: where turning plan
	// off goes back to.
	WorkMode string `json:"work_mode,omitempty"`
	// Checkout is the main checkout of the session's repository.
	Checkout string `json:"checkout,omitempty"`
	// DirGone: the project folder is no longer on the Hub's machine.
	DirGone bool `json:"dir_gone,omitempty"`
	// DiskAway: the folder is on a disk that is not connected now.
	DiskAway bool   `json:"disk_away,omitempty"`
	Effort   string `json:"effort,omitempty"`
	Driver   string `json:"driver,omitempty"` // "native": Paddock's built-in driver
	// Gateway: the session goes through Paddock's gateway (agentd sends
	// no "direct": a session without it is direct); Only holds it there to
	// one vendor's own accounts ("claude", "codex").
	Gateway bool   `json:"gateway,omitempty"`
	Only    string `json:"only,omitempty"`
	// SignIn is who a Claude Code session began as, SignInNow who is
	// signed in now when that is someone else.
	SignIn      *AgentdSignIn `json:"sign_in,omitempty"`
	SignInNow   *AgentdSignIn `json:"sign_in_now,omitempty"`
	AutoApprove bool          `json:"auto_approve,omitempty"`
	// Node runs the session (empty: the Hub); Offline while it is
	// disconnected. Node sessions' ids are "<node>_<id>".
	Node       string `json:"node,omitempty"`
	Offline    bool   `json:"offline,omitempty"`
	ACPSession string `json:"acp_session,omitempty"`
	Title      string `json:"title,omitempty"`
	Status     string `json:"status"`
	// Outage is set while it cannot go on by itself (outage.go).
	Outage *Outage `json:"outage,omitempty"`
	// StopReason is "idle" when the Hub stopped it after it was idle a
	// while (a finished team member): asleep, not broken.
	StopReason string `json:"stop_reason,omitempty"`
	// Browser is the agents' browser for the session: "" none, "ready"
	// (it adds its tools when first used), "on" (they are added).
	Browser string `json:"browser,omitempty"`
	// AutoCompact: Paddock compacts its context between turns.
	AutoCompact *AutoCompact `json:"auto_compact,omitempty"`
	// View is "terminal" in terminal mode ("" or "conversation" otherwise).
	View string `json:"view,omitempty"`
	// Role is "secretary" for the Hub's secretary (secretary.go).
	Role  string         `json:"role,omitempty"`
	Error string         `json:"error,omitempty"`
	Turns int            `json:"turns"`
	Queue []QueuedPrompt `json:"queue,omitempty"`
	// Background: how many background tasks run (agentd's Meta.Background).
	Background int       `json:"background,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	// History is its status changes of the hours the list asked for
	// (agentd history.go): what the board's timeline draws.
	History []AgentdStatusMark `json:"history,omitempty"`
}

// AgentdStatusMark is one status change: from T on, the session was S.
type AgentdStatusMark struct {
	T time.Time `json:"t"`
	S string    `json:"s"`
}

// historyOf is a session's status changes in the client's words.
func historyOf(h []AgentdStatusMark) []StatusMark {
	var out []StatusMark
	for _, m := range h {
		out = append(out, StatusMark{T: m.T, S: mapStatus(m.S)})
	}
	return out
}

// historyHours is how far back the session list asks for status changes:
// the timeline's default range and Today; older stretches come from the
// agents' own spans.
const historyHours = 24

// Name is the sign-in as people know it: its email, and its organization
// when it has a name.
// AgentdCreate is POST /v1/sessions's body.
type AgentdCreate struct {
	Agent       string            `json:"agent"`
	Dir         string            `json:"dir,omitempty"`
	Worktree    bool              `json:"worktree,omitempty"`
	Model       string            `json:"model,omitempty"`
	Mode        string            `json:"mode,omitempty"`
	Effort      string            `json:"effort,omitempty"`
	Direct      bool              `json:"direct,omitempty"`
	Node        string            `json:"node,omitempty"`
	Gateway     bool              `json:"gateway,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	AutoApprove bool              `json:"auto_approve,omitempty"`
	Title       string            `json:"title,omitempty"`
	Prompt      *AgentdPrompt     `json:"prompt,omitempty"`
	// Base is what the worktree branches from (default HEAD).
	Base string `json:"base,omitempty"`
}

// AgentdImage is an image of a prompt: base64 data, or an uploaded hash.
type AgentdImage struct {
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Hash     string `json:"hash,omitempty"`
}

// AgentdPrompt is POST /v1/sessions/{id}/prompt's body.
type AgentdPrompt struct {
	Text    string         `json:"text"`
	Images  []AgentdImage  `json:"images,omitempty"`
	Files   []string       `json:"files,omitempty"`
	Uploads []AgentdUpload `json:"uploads,omitempty"`
	// Delivery: queue (the default), steer or interrupt.
	Delivery string `json:"delivery,omitempty"`
	// ID is the client's id for the message (optional, a-z0-9_-): its
	// queue entry and prompt event carry it, and a message sent again
	// with it is not taken twice (agentd.PromptRequest.ID).
	ID string `json:"id,omitempty"`
}

// AgentdPromptAck is the Hub's answer to a message it took
// (agentd.PromptAck): State is "sent" (nothing ahead of it), "queued"
// (it waits for the running turn, earlier messages or a hold) or
// "duplicate" (taken before under this ID). A refused message is an
// error instead. A Hub from before the ack answers {"ok":true} only:
// ID and State are empty.
type AgentdPromptAck struct {
	ID    string `json:"id,omitempty"`
	State string `json:"state,omitempty"`
}

// AgentdUpload is a file sent with a prompt.
type AgentdUpload struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// AgentdApproval is a pending permission request.
type AgentdApproval struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	Type    string `json:"type,omitempty"` // permission, mode, question, workflow_limit, confirm
	// AgentName: who asks (the secretary, for a confirm item).
	AgentName string         `json:"agent_name,omitempty"`
	Team      string         `json:"team,omitempty"`
	Name      string         `json:"name,omitempty"` // workflow_limit: the run's name
	ToolCall  AgentdToolCall `json:"tool_call"`
	Options   []struct {
		OptionID string `json:"optionId"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
	} `json:"options"`
	Created time.Time `json:"created"`

	// What agentd made of the request (its Facts), and where it belongs.
	Agent    string   `json:"agent,omitempty"`
	Project  string   `json:"project,omitempty"`
	Tool     string   `json:"tool,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Title    string   `json:"title,omitempty"`
	Command  string   `json:"command,omitempty"`
	Commands []string `json:"commands,omitempty"`
	Cwd      string   `json:"cwd,omitempty"`
	Paths    []string `json:"paths,omitempty"`
	URLs     []string `json:"urls,omitempty"`
	ReadOnly bool     `json:"read_only,omitempty"`
	// Danger lists the guard's hits: such a request always asks.
	Danger []struct {
		Check   string `json:"check"`
		Message string `json:"message"`
	} `json:"danger,omitempty"`
	ModeRequest *AgentdModeRequest `json:"mode_request,omitempty"`
	Question    *AgentdQuestion    `json:"question,omitempty"`
	// Escalated: the agent it was assigned to sent it on to the person.
	Escalated bool `json:"escalated,omitempty"`
	// Proposal: a confirm item's whole proposal (proposals.go).
	Proposal json.RawMessage `json:"proposal,omitempty"`
	// Assignee is who answers it now: "person" (also when empty: an older
	// Hub lists the person's only), or "agent": AssigneeID, the agent that
	// delegated the work (a teammate's request), named AssigneeName.
	Assignee     string `json:"assignee,omitempty"`
	AssigneeID   string `json:"assignee_id,omitempty"`
	AssigneeName string `json:"assignee_name,omitempty"`
}

// ForAgent: an agent answers it now, not the person.
func (a AgentdApproval) ForAgent() bool { return a.Assignee == "agent" && a.AssigneeID != "" }

// AgentdModeGrant is a time-boxed permission mode.
type AgentdModeGrant struct {
	Mode     string    `json:"mode"`
	Previous string    `json:"previous"`
	Reason   string    `json:"reason,omitempty"`
	Until    time.Time `json:"until,omitzero"`
	Approval string    `json:"approval,omitempty"`
	Granted  time.Time `json:"granted"`
}

// AgentdModeRequest is an agent asking for a permission mode.
type AgentdModeRequest struct {
	Mode     string `json:"mode"`
	From     string `json:"from"`
	Reason   string `json:"reason,omitempty"`
	Duration string `json:"duration,omitempty"`
	Source   string `json:"source"`
}

// AgentdQuestion is what an agent asks the person: a form of fields, a
// URL to open, or (Choices) a permission request whose options are the
// answers.
type AgentdQuestion struct {
	Message string                `json:"message"`
	Fields  []AgentdQuestionField `json:"fields,omitempty"`
	URL     string                `json:"url,omitempty"`
	Choices bool                  `json:"choices,omitempty"`
	Source  string                `json:"source"`
}

// AgentdQuestionField is one question of a form.
type AgentdQuestionField struct {
	Key      string `json:"key"`
	Title    string `json:"title,omitempty"`
	Question string `json:"question,omitempty"`
	Type     string `json:"type"` // single | multi | text | boolean | number
	Options  []struct {
		Value       string `json:"value"`
		Label       string `json:"label"`
		Description string `json:"description,omitempty"`
	} `json:"options,omitempty"`
	Other    string `json:"other,omitempty"`
	Required bool   `json:"required,omitempty"`
}

// AgentdCheckpoint is a checkpoint of a session's files.
type AgentdCheckpoint struct {
	Session string    `json:"session"`
	N       int       `json:"n"`
	Commit  string    `json:"commit"`
	Tree    string    `json:"tree"`
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
}

// AgentdAttachment is an uploaded file.
type AgentdAttachment struct {
	Hash string `json:"hash"`
	Mime string `json:"mime"`
	Size int64  `json:"size"`
}

// Agentd talks to an agentd over its HTTP API. HTTP may carry a custom
// transport (an SSH tunnel, the relay) to reach a remote one.
type Agentd struct {
	Base string
	HTTP *http.Client
}

func (a *Agentd) url(p string) string { return strings.TrimRight(a.Base, "/") + p }

func (a *Agentd) do(ctx context.Context, method, path string, body, out any) error {
	return a.doWithin(ctx, 0, method, path, body, out)
}

// doWithin is do with its own wait for the answer in place of the client's
// (0 keeps the client's).
func (a *Agentd) doWithin(ctx context.Context, wait time.Duration, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.url(path), rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := httpClient(a.HTTP)
	if wait > 0 {
		c := *hc
		c.Timeout = wait
		hc = &c
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return fmt.Errorf("agentd: %s", e.Error)
		}
		return fmt.Errorf("agentd: %s %s: %s", method, path, res.Status)
	}
	if out == nil {
		return nil
	}
	if s, ok := out.(*string); ok {
		*s = string(b)
		return nil
	}
	return json.Unmarshal(b, out)
}

// Ping reports whether agentd answers.
func (a *Agentd) Ping(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()
	var list []AgentdAgent
	return a.do(ctx, http.MethodGet, "/v1/agents", nil, &list) == nil
}

// Agents lists the agents agentd knows.
func (a *Agentd) Agents(ctx context.Context) ([]AgentdAgent, error) {
	var list []AgentdAgent
	return list, a.do(ctx, http.MethodGet, "/v1/agents", nil, &list)
}

// Sessions lists every session.
func (a *Agentd) Sessions(ctx context.Context) ([]AgentdMeta, error) {
	var list []AgentdMeta
	return list, a.do(ctx, http.MethodGet, "/v1/sessions?history="+strconv.Itoa(historyHours), nil, &list)
}

// Session returns one session's Meta.
func (a *Agentd) Session(ctx context.Context, id string) (AgentdMeta, error) {
	var m AgentdMeta
	return m, a.do(ctx, http.MethodGet, "/v1/sessions/"+id, nil, &m)
}

// Create starts a session.
func (a *Agentd) Create(ctx context.Context, req AgentdCreate) (AgentdMeta, error) {
	var m AgentdMeta
	return m, a.do(ctx, http.MethodPost, "/v1/sessions", req, &m)
}

// Prompt queues a message.
func (a *Agentd) Prompt(ctx context.Context, id string, p AgentdPrompt) error {
	_, err := a.PromptAck(ctx, id, p)
	return err
}

// PromptAck queues a message and says what became of it.
func (a *Agentd) PromptAck(ctx context.Context, id string, p AgentdPrompt) (AgentdPromptAck, error) {
	var ack AgentdPromptAck
	return ack, a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/prompt", p, &ack)
}

// Control posts cancel, stop or resume. A cancel keeps the queued
// messages, paused: it is the user's Stop.
func (a *Agentd) Control(ctx context.Context, id, action string) error {
	var body any
	switch action {
	case "cancel":
		body = map[string]bool{"keep_queue": true}
	case "stop", "resume":
	default:
		return fmt.Errorf("agentd: unknown action %q", action)
	}
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/"+action, body, nil)
}

// SendQueued sends a queued message now ("" picks steer or interrupt).
func (a *Agentd) SendQueued(ctx context.Context, id, qid, delivery string) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/queue/"+qid+"/send", map[string]string{"delivery": delivery}, nil)
}

// MoveQueued moves a queued message to position to.
func (a *Agentd) MoveQueued(ctx context.Context, id, qid string, to int) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/queue/"+qid+"/move", map[string]int{"to": to}, nil)
}

// ResumeQueue lets a paused queue go on.
func (a *Agentd) ResumeQueue(ctx context.Context, id string) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/queue/resume", struct{}{}, nil)
}

// RetryInteractive is Retry on "this turn ran in Compatible mode": the
// pool's Claude Code tries its interactive mode again and the turn is sent
// again.
func (a *Agentd) RetryInteractive(ctx context.Context, id string) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/retry-interactive", struct{}{}, nil)
}

// Unqueue takes back a queued message.
func (a *Agentd) Unqueue(ctx context.Context, id, qid string) error {
	return a.do(ctx, http.MethodDelete, "/v1/sessions/"+id+"/queue/"+qid, nil, nil)
}

// Checkpoints lists a session's checkpoints.
func (a *Agentd) Checkpoints(ctx context.Context, id string) ([]AgentdCheckpoint, error) {
	var list []AgentdCheckpoint
	return list, a.do(ctx, http.MethodGet, "/v1/sessions/"+id+"/checkpoints", nil, &list)
}

// Files lists the files of a session's work tree matching q.
func (a *Agentd) Files(ctx context.Context, id, q string) ([]string, error) {
	var list []string
	return list, a.do(ctx, http.MethodGet, "/v1/sessions/"+id+"/files?q="+url.QueryEscape(q), nil, &list)
}

// Diff returns the patch from checkpoint n to now.
func (a *Agentd) Diff(ctx context.Context, id string, n int) (string, error) {
	var s string
	return s, a.do(ctx, http.MethodGet, "/v1/sessions/"+id+"/checkpoints/"+strconv.Itoa(n)+"/diff", nil, &s)
}

// Restore restores checkpoint n.
func (a *Agentd) Restore(ctx context.Context, id string, n int) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/checkpoints/"+strconv.Itoa(n)+"/restore", nil, nil)
}

// Approvals lists pending permission requests.
func (a *Agentd) Approvals(ctx context.Context) ([]AgentdApproval, error) {
	var list []AgentdApproval
	return list, a.do(ctx, http.MethodGet, "/v1/approvals", nil, &list)
}

// Queue is the one approval queue: every pending item, each saying who
// answers it now (Assignee). An older Hub ignores ?all and lists the
// person's only.
func (a *Agentd) Queue(ctx context.Context) ([]AgentdApproval, error) {
	var list []AgentdApproval
	return list, a.do(ctx, http.MethodGet, "/v1/approvals?all=1", nil, &list)
}

// Answer answers a permission request.
func (a *Agentd) Answer(ctx context.Context, id, decision string) error {
	return a.do(ctx, http.MethodPost, "/v1/approvals/"+id, map[string]string{"decision": decision}, nil)
}

// Upload stores an attachment.
func (a *Agentd) Upload(ctx context.Context, data []byte, mime string) (AgentdAttachment, error) {
	var out AgentdAttachment
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url("/v1/attachments"), bytes.NewReader(data))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", mime)
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return out, fmt.Errorf("agentd: upload: %s", res.Status)
	}
	return out, json.NewDecoder(res.Body).Decode(&out)
}

// Attachment downloads an attachment.
func (a *Agentd) Attachment(ctx context.Context, hash string) (string, []byte, error) {
	return a.AttachmentScaled(ctx, hash, 0)
}

// AttachmentScaled is Attachment, an image no larger than side pixels on
// either edge when side > 0 (a Hub before 0.0.23 sends the original).
func (a *Agentd) AttachmentScaled(ctx context.Context, hash string, side int) (string, []byte, error) {
	path := "/v1/attachments/" + url.PathEscape(hash)
	if side > 0 {
		path += "?side=" + strconv.Itoa(side)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url(path), nil)
	if err != nil {
		return "", nil, err
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("agentd: attachment: %s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	return res.Header.Get("Content-Type"), b, err
}

// streamAnswerWait is how long a stream's answer may take to begin.
var streamAnswerWait = 20 * time.Second

// Events streams a session's events after since (SSE): past events first,
// then live ones, until ctx ends or the session stops. The channel closes
// when the stream ends.
func (a *Agentd) Events(ctx context.Context, id string, since int64) (<-chan AgentdEvent, error) {
	ch, _, err := a.EventsFrom(ctx, id, since)
	return ch, err
}

// EventsFrom is Events that also returns where the stream's backlog
// ends: the seq of the last event the Hub had logged when it began, -1
// when the Hub does not say (one older than 0.0.20). The stream is lean:
// what no page shows (agentd's leanEvent) is left out.
func (a *Agentd) EventsFrom(ctx context.Context, id string, since int64) (<-chan AgentdEvent, int64, error) {
	// No client timeout: the stream is long-lived. Its answer has one: a
	// Hub that takes the request and says nothing is given up on.
	ctx, cancel := context.WithCancel(ctx)
	answered := time.AfterFunc(streamAnswerWait, cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url("/v1/sessions/"+id+"/events?lean=1&since="+strconv.FormatInt(since, 10)), nil)
	if err != nil {
		cancel()
		return nil, -1, err
	}
	req.Header.Set("Accept", "text/event-stream")
	c := *httpClient(a.HTTP)
	c.Timeout = 0
	res, err := c.Do(req)
	if !answered.Stop() && err == nil {
		res.Body.Close()
		err = context.DeadlineExceeded
	}
	if err != nil {
		cancel()
		return nil, -1, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		cancel()
		return nil, -1, fmt.Errorf("agentd: events: %s", res.Status)
	}
	backlog := int64(-1)
	if v := res.Header.Get("X-Paddock-Backlog"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			backlog = n
		}
	}
	ch := make(chan AgentdEvent, 64)
	go func() {
		defer cancel()
		defer close(ch)
		defer res.Body.Close()
		_ = ReadSSE(res.Body, func(data []byte) bool {
			var e AgentdEvent
			if json.Unmarshal(data, &e) != nil {
				return true
			}
			select {
			case ch <- e:
				return true
			case <-ctx.Done():
				return false
			}
		})
	}()
	return ch, backlog, nil
}

// ItemsFrom streams a session's conversation as the Hub folds it
// (GET /v1/sessions/{id}/items, convfold.Serve) in lang, from the mirror's
// place since; every > 0 asks for a patch at most that often (the relay:
// convfold.MaxPatchEvery). A Hub from before 0.0.22 has no such stream:
// ErrOldHub.
func (a *Agentd) ItemsFrom(ctx context.Context, id string, since int64, lang string, every time.Duration) (<-chan convfold.Patch, error) {
	ctx, cancel := context.WithCancel(ctx)
	answered := time.AfterFunc(streamAnswerWait, cancel)
	q := url.Values{"since": {strconv.FormatInt(since, 10)}, "lang": {lang}}
	if every > 0 {
		q.Set("every", strconv.FormatInt(every.Milliseconds(), 10))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url("/v1/sessions/"+id+"/items?"+q.Encode()), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	c := *httpClient(a.HTTP)
	c.Timeout = 0
	res, err := c.Do(req)
	if !answered.Stop() && err == nil {
		res.Body.Close()
		err = context.DeadlineExceeded
	}
	if err != nil {
		cancel()
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
		res.Body.Close()
		cancel()
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return nil, fmt.Errorf("agentd: items: %s", e.Error)
		}
		if missingRoute(res.StatusCode) {
			return nil, ErrOldHub
		}
		return nil, fmt.Errorf("agentd: items: %s", res.Status)
	}
	ch := make(chan convfold.Patch, 16)
	go func() {
		defer cancel()
		defer close(ch)
		defer res.Body.Close()
		_ = ReadSSE(res.Body, func(data []byte) bool {
			var p convfold.Patch
			if json.Unmarshal(data, &p) != nil {
				return true
			}
			select {
			case ch <- p:
				return true
			case <-ctx.Done():
				return false
			}
		})
	}()
	return ch, nil
}

// OlderItems are the items before the item before that the Hub's window
// let go, folded in lang, the last limit of them; ErrOldHub from a Hub
// before 0.0.22.
func (a *Agentd) OlderItems(ctx context.Context, id, before string, limit int, lang string) ([]Item, error) {
	q := url.Values{"before": {before}, "limit": {strconv.Itoa(limit)}, "lang": {lang}}
	var out struct {
		Items []Item `json:"items"`
	}
	err := a.doNew(ctx, http.MethodGet, "/v1/sessions/"+id+"/items/older?"+q.Encode(), nil, &out)
	return out.Items, err
}

// ReadSSE calls fn with the data of each server-sent event until the
// stream ends or fn returns false.
func ReadSSE(r io.Reader, fn func(data []byte) bool) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 32<<20)
	var data bytes.Buffer
	for sc.Scan() {
		line := sc.Bytes()
		switch {
		case len(line) == 0:
			if data.Len() > 0 {
				if !fn(bytes.Clone(data.Bytes())) {
					return nil
				}
				data.Reset()
			}
		case bytes.HasPrefix(line, []byte("data:")):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.Write(bytes.TrimPrefix(bytes.TrimPrefix(line, []byte("data:")), []byte(" ")))
		}
	}
	if data.Len() > 0 {
		fn(data.Bytes())
	}
	return sc.Err()
}
