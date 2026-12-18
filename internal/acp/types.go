package acp

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// ProtocolVersion is the ACP major version this client speaks.
const ProtocolVersion = 1

// Error codes defined by JSON-RPC and ACP.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternal       = -32603
	CodeCancelled      = -32800
	CodeAuthRequired   = -32000
	CodeNotFound       = -32002
)

// Implementation names a client or agent program.
type Implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

// ---- initialize / authenticate ----

type FileSystemCapabilities struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

type ClientCapabilities struct {
	FS       FileSystemCapabilities `json:"fs"`
	Terminal bool                   `json:"terminal"`
	// Elicitation is set when the handler can answer elicitation/create
	// (structured questions to the user: Claude Code's AskUserQuestion,
	// MCP servers' elicitations).
	Elicitation *ElicitationCapabilities `json:"elicitation,omitempty"`
	// Session says what the client renders of a session's settings.
	Session *ClientSessionCapabilities `json:"session,omitempty"`
}

// ClientSessionCapabilities are the client's session capabilities: here,
// that it shows boolean config options (an agent then sends an on/off
// setting as a boolean instead of a two-value select), and notices (an
// agent then tells a warning of its own as a notice update, not as text
// of its reply: codex-acp's "Warning: …" chunks).
type ClientSessionCapabilities struct {
	ConfigOptions *ConfigOptionsCapabilities `json:"configOptions,omitempty"`
	Notices       *struct{}                  `json:"notices,omitempty"`
}

type ConfigOptionsCapabilities struct {
	Boolean *struct{} `json:"boolean,omitempty"`
}

// ElicitationCapabilities says which elicitation modes the client renders.
type ElicitationCapabilities struct {
	Form *struct{} `json:"form,omitempty"`
	URL  *struct{} `json:"url,omitempty"`
}

type InitializeRequest struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities"`
	ClientInfo         *Implementation    `json:"clientInfo,omitempty"`
}

type PromptCapabilities struct {
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
	EmbeddedContext bool `json:"embeddedContext"`
}

type McpCapabilities struct {
	HTTP bool `json:"http"`
	SSE  bool `json:"sse"`
}

type AgentCapabilities struct {
	LoadSession        bool               `json:"loadSession"`
	PromptCapabilities PromptCapabilities `json:"promptCapabilities"`
	McpCapabilities    McpCapabilities    `json:"mcpCapabilities"`
	// SessionCapabilities lists optional session methods (list, resume,
	// close, ...); kept raw since only presence matters.
	SessionCapabilities map[string]json.RawMessage `json:"sessionCapabilities,omitempty"`
}

// AuthMethod is one way to sign in. Type "" (or "agent") means the agent
// handles it when asked through authenticate; "terminal" means the user must
// run the agent's command with Args/Env in a terminal.
type AuthMethod struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Type        string            `json:"type,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
}

type InitializeResponse struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
	AuthMethods       []AuthMethod      `json:"authMethods,omitempty"`
	AgentInfo         *Implementation   `json:"agentInfo,omitempty"`
	// Meta is the response's _meta: extensions the agent has beyond the
	// protocol (see SteeringCapability).
	Meta *InitializeMeta `json:"_meta,omitempty"`
}

// InitializeMeta is what Paddock reads of an initialize response's _meta.
type InitializeMeta struct {
	Steering *SteeringCapability `json:"steering,omitempty"`
}

// SteeringCapability says the agent takes _session/steering: a message
// for the turn that is running (the extension the Claude and Codex ACP
// adapters ship ahead of the protocol).
type SteeringCapability struct {
	Supported bool `json:"supported"`
}

// RuleCheckMethod is Paddock's extension request, agent to client: before
// a tool call runs that the agent's own mode lets run without asking (its
// accept-edits or bypass mode), does a rule of the client's refuse it?
// Paddock's driver of Claude Code sends it from Claude Code's PreToolUse
// hook. A client without it answers "method not found": nothing refused.
const RuleCheckMethod = "_paddock/rule_check"

// RuleCheckRequest is RuleCheckMethod's params: the tool call as a
// permission request would describe it.
type RuleCheckRequest struct {
	SessionID string   `json:"sessionId"`
	ToolCall  ToolCall `json:"toolCall"`
}

// RuleCheckResponse: Reject when a rule refuses the call, Message the
// words for the agent. Reach says whether a reject rule could reach the
// session at all: the agent keeps it, and refuses its calls while the
// client can't be asked only when one could.
type RuleCheckResponse struct {
	Reject  bool   `json:"reject,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Message string `json:"message,omitempty"`
	Reach   bool   `json:"reach,omitempty"`
}

// SteeringMethod is the extension request that steers a running turn.
const SteeringMethod = "_session/steering"

// SteeringRequest is _session/steering's params: the prompt, as
// session/prompt takes it. Meta's idleBehavior "promptRequired" asks an
// agent with no turn to steer to leave the message to the client rather
// than start a turn of its own for it.
type SteeringRequest struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
	Meta      *SteeringMeta  `json:"_meta,omitempty"`
}

type SteeringMeta struct {
	Steering struct {
		IdleBehavior string `json:"idleBehavior,omitempty"`
		// Priority is when the running turn reads the message: SteerNext
		// (the default) once the tool calls it is running finish, SteerNow
		// at once. Agents that know no priorities ignore it.
		Priority string `json:"priority,omitempty"`
	} `json:"steering"`
}

// Priorities of a steered message (SteeringMeta).
const (
	SteerNext = "next"
	SteerNow  = "now"
)

// Outcomes of _session/steering.
const (
	SteerInjected       = "injected"       // the message joined the running turn
	SteerStartedNewTurn = "startedNewTurn" // no turn ran; the agent started one for it
	SteerPromptRequired = "promptRequired" // no turn ran; the message was not taken: send it as a prompt
)

// SteeringResponse is _session/steering's result.
type SteeringResponse struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

type AuthenticateRequest struct {
	MethodID string `json:"methodId"`
}

// ---- sessions ----

type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// McpServer is an MCP server the agent should connect to. Stdio servers set
// Command; http/sse servers set Type and URL.
type McpServer struct {
	Type    string        `json:"type,omitempty"`
	Name    string        `json:"name"`
	Command string        `json:"command,omitempty"`
	Args    []string      `json:"args,omitempty"`
	Env     []EnvVariable `json:"env,omitempty"`
	URL     string        `json:"url,omitempty"`
	Headers []EnvVariable `json:"headers,omitempty"`
}

// MarshalJSON gives stdio servers the args and env arrays the spec requires.
func (m McpServer) MarshalJSON() ([]byte, error) {
	type plain McpServer
	if m.Command != "" {
		if m.Args == nil {
			m.Args = []string{}
		}
		if m.Env == nil {
			m.Env = []EnvVariable{}
		}
	}
	return json.Marshal(plain(m))
}

type NewSessionRequest struct {
	Cwd        string      `json:"cwd"`
	McpServers []McpServer `json:"mcpServers"`
	// AdditionalDirectories are more roots the session may work in
	// (absolute paths), for agents that advertise
	// sessionCapabilities.additionalDirectories.
	AdditionalDirectories []string `json:"additionalDirectories,omitempty"`
	// SystemPrompt adds to the agent's system prompt, for agents that
	// advertise sessionCapabilities.systemPrompt.
	SystemPrompt *SystemPrompt `json:"systemPrompt,omitempty"`
	// Meta is the request's _meta: an agent's own extensions.
	Meta json.RawMessage `json:"_meta,omitempty"`
}

// SystemPrompt is a client's system prompt: Mode "append" adds Content
// (text blocks) to the agent's own.
type SystemPrompt struct {
	Mode    string         `json:"mode"`
	Content []ContentBlock `json:"content"`
}

type LoadSessionRequest struct {
	SessionID             string          `json:"sessionId"`
	Cwd                   string          `json:"cwd"`
	McpServers            []McpServer     `json:"mcpServers"`
	AdditionalDirectories []string        `json:"additionalDirectories,omitempty"`
	Meta                  json.RawMessage `json:"_meta,omitempty"`
}

type SessionMode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type SessionModeState struct {
	CurrentModeID  string        `json:"currentModeId"`
	AvailableModes []SessionMode `json:"availableModes"`
}

// ModelInfo and SessionModelState are the older (unstable) model selector
// some adapters still send next to, or instead of, config options.
type ModelInfo struct {
	ModelID     string `json:"modelId"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type SessionModelState struct {
	CurrentModelID  string      `json:"currentModelId"`
	AvailableModels []ModelInfo `json:"availableModels"`
}

// ConfigValue is one choice of a select config option. A grouped option
// list carries groups whose Options hold the choices; Flat undoes that.
type ConfigValue struct {
	Value   string        `json:"value,omitempty"`
	Name    string        `json:"name"`
	Group   string        `json:"group,omitempty"`
	Options []ConfigValue `json:"options,omitempty"`
}

// ConfigOption is a session setting such as the model or mode. Type is
// "select" (CurrentValue is a string) or "boolean".
type ConfigOption struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	Category     string          `json:"category,omitempty"`
	Type         string          `json:"type"`
	CurrentValue json.RawMessage `json:"currentValue,omitempty"`
	Options      []ConfigValue   `json:"options,omitempty"`
}

// Flat lists the option's choices with groups flattened.
func (o ConfigOption) Flat() []ConfigValue {
	var out []ConfigValue
	for _, v := range o.Options {
		if len(v.Options) > 0 {
			out = append(out, v.Options...)
		} else {
			out = append(out, v)
		}
	}
	return out
}

// Current is the current value of a select option.
func (o ConfigOption) Current() string {
	var s string
	_ = json.Unmarshal(o.CurrentValue, &s)
	return s
}

// On is the current value of a boolean option.
func (o ConfigOption) On() bool {
	var b bool
	_ = json.Unmarshal(o.CurrentValue, &b)
	return b
}

type NewSessionResponse struct {
	SessionID     string             `json:"sessionId"`
	Modes         *SessionModeState  `json:"modes,omitempty"`
	Models        *SessionModelState `json:"models,omitempty"`
	ConfigOptions []ConfigOption     `json:"configOptions,omitempty"`
}

type LoadSessionResponse struct {
	Modes         *SessionModeState  `json:"modes,omitempty"`
	Models        *SessionModelState `json:"models,omitempty"`
	ConfigOptions []ConfigOption     `json:"configOptions,omitempty"`
}

// ---- content ----

// Content block types.
const (
	BlockText         = "text"
	BlockImage        = "image"
	BlockAudio        = "audio"
	BlockResourceLink = "resource_link"
	BlockResource     = "resource"
)

// ResourceContents is an embedded resource: Text for text, Blob (base64)
// for binary.
type ResourceContents struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// ContentBlock is one piece of a prompt or message. Which fields are set
// depends on Type.
type ContentBlock struct {
	Type     string            `json:"type"`
	Text     string            `json:"text,omitempty"`
	Data     string            `json:"data,omitempty"` // base64, image and audio
	MimeType string            `json:"mimeType,omitempty"`
	URI      string            `json:"uri,omitempty"`
	Name     string            `json:"name,omitempty"`
	Title    string            `json:"title,omitempty"`
	Size     int64             `json:"size,omitempty"`
	Resource *ResourceContents `json:"resource,omitempty"`
}

// TextBlock makes a text block.
func TextBlock(s string) ContentBlock { return ContentBlock{Type: BlockText, Text: s} }

// ImageBlock makes an image block from base64 data.
func ImageBlock(b64, mime string) ContentBlock {
	return ContentBlock{Type: BlockImage, Data: b64, MimeType: mime}
}

// ResourceBlock embeds a text resource.
func ResourceBlock(uri, mime, text string) ContentBlock {
	return ContentBlock{Type: BlockResource, Resource: &ResourceContents{URI: uri, MimeType: mime, Text: text}}
}

// LinkBlock references a resource the agent can read itself.
func LinkBlock(uri, name string) ContentBlock {
	return ContentBlock{Type: BlockResourceLink, URI: uri, Name: name}
}

type PromptRequest struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

// Stop reasons.
const (
	StopEndTurn         = "end_turn"
	StopMaxTokens       = "max_tokens"
	StopMaxTurnRequests = "max_turn_requests"
	StopRefusal         = "refusal"
	StopCancelled       = "cancelled"
)

type PromptResponse struct {
	StopReason string `json:"stopReason"`
	// Usage is what the turn used, from agents that tell it.
	Usage *PromptUsage `json:"usage,omitempty"`
}

// PromptUsage is the tokens of one turn. InputTokens leaves out the
// cached ones, which CachedReadTokens (read from the cache) and
// CachedWriteTokens (written to it) count.
type PromptUsage struct {
	TotalTokens       int64 `json:"totalTokens"`
	InputTokens       int64 `json:"inputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	ThoughtTokens     int64 `json:"thoughtTokens,omitempty"`
	CachedReadTokens  int64 `json:"cachedReadTokens,omitempty"`
	CachedWriteTokens int64 `json:"cachedWriteTokens,omitempty"`
}

type CancelNotification struct {
	SessionID string `json:"sessionId"`
}

type SetModeRequest struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

type SetConfigOptionRequest struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Type      string `json:"type,omitempty"` // "boolean" for boolean options
	Value     any    `json:"value"`
}

type SetModelRequest struct {
	SessionID string `json:"sessionId"`
	ModelID   string `json:"modelId"`
}

// ---- session/update ----

// Session update kinds. UpdateSubagent is a sub-agent with a session of its
// own (sessionId, title), or news of the one a tool call runs (toolCallId
// with message, thought and/or status: its latest message, for its card).
const (
	UpdateUserMessage     = "user_message_chunk"
	UpdateAgentMessage    = "agent_message_chunk"
	UpdateAgentThought    = "agent_thought_chunk"
	UpdateToolCall        = "tool_call"
	UpdateToolCallUpdate  = "tool_call_update"
	UpdatePlan            = "plan"
	UpdateCommands        = "available_commands_update"
	UpdateCurrentMode     = "current_mode_update"
	UpdateConfigOption    = "config_option_update"
	UpdateSessionInfo     = "session_info_update"
	UpdateUsage           = "usage_update"
	UpdateSubagent        = "subagent_update"
	UpdateNotice          = "notice"
	UpdateCompaction      = "compaction_update"
	UpdateCompactionChunk = "compaction_summary_chunk"
	// UpdateRateLimits is Paddock's own (its built-in drivers'): the
	// windows of the account the program runs on, as the program told
	// them ({"limits": [{name, minutes, usedPercent, resetsAt, status}]}).
	// agentd passes them to the gateway and keeps them out of the log.
	UpdateRateLimits = "paddock_rate_limits"
)

// ResetText is when a limit resets, as an UpdateNotice of the native
// adapters says it: the time, with the day when it is not within a day.
func ResetText(t time.Time) string {
	t = t.Local()
	if d := time.Until(t); d < 0 || d > 24*time.Hour {
		return t.Format("Jan 2 15:04")
	}
	return t.Format("15:04")
}

// Tool call statuses.
const (
	ToolPending    = "pending"
	ToolInProgress = "in_progress"
	ToolCompleted  = "completed"
	ToolFailed     = "failed"
)

type ToolCallLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

// ToolCallContent is what a tool call produced: Type "content" (Content),
// "diff" (Path, OldText, NewText) or "terminal" (TerminalID).
type ToolCallContent struct {
	Type       string        `json:"type"`
	Content    *ContentBlock `json:"content,omitempty"`
	Path       string        `json:"path,omitempty"`
	OldText    *string       `json:"oldText,omitempty"`
	NewText    string        `json:"newText,omitempty"`
	TerminalID string        `json:"terminalId,omitempty"`
}

// ToolCall is a tool_call or tool_call_update; in an update only the
// fields that changed are set.
type ToolCall struct {
	ToolCallID string             `json:"toolCallId"`
	Title      string             `json:"title,omitempty"`
	Kind       string             `json:"kind,omitempty"`
	Status     string             `json:"status,omitempty"`
	Content    []ToolCallContent  `json:"content,omitempty"`
	Locations  []ToolCallLocation `json:"locations,omitempty"`
	RawInput   json.RawMessage    `json:"rawInput,omitempty"`
	RawOutput  json.RawMessage    `json:"rawOutput,omitempty"`
	// Meta is the tool call's _meta (e.g. claudeCode.toolName).
	Meta json.RawMessage `json:"_meta,omitempty"`
}

type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority,omitempty"`
	Status   string `json:"status,omitempty"`
}

type AvailableCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type Usage struct {
	Used int64           `json:"used"`
	Size int64           `json:"size"`
	Cost json.RawMessage `json:"cost,omitempty"`
}

// SessionUpdate is the payload of a session/update notification. Kind
// selects which typed field is filled; Raw keeps the exact JSON so updates
// can be stored and forwarded without losing fields this client does not
// model. Kinds it does not know leave only Raw.
type SessionUpdate struct {
	Kind string

	Content   *ContentBlock      // message, thought and compaction chunks
	ToolCall  *ToolCall          // tool_call, tool_call_update
	Plan      []PlanEntry        // plan
	Commands  []AvailableCommand // available_commands_update
	ModeID    string             // current_mode_update
	Config    []ConfigOption     // config_option_update
	Title     string             // session_info_update, subagent_update
	Usage     *Usage             // usage_update
	SessionID string             // subagent_update: the sub-agent's session
	Task      *AsyncTask         // async_task_spawned, _progress, _state_update (tasks.go)

	Raw json.RawMessage
}

// UnmarshalJSON decodes the variant named by "sessionUpdate". Malformed
// variant fields are tolerated: Raw is always kept.
func (u *SessionUpdate) UnmarshalJSON(b []byte) error {
	var head struct {
		Kind string `json:"sessionUpdate"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return err
	}
	*u = SessionUpdate{Kind: head.Kind, Raw: append(json.RawMessage(nil), b...)}
	switch head.Kind {
	case UpdateUserMessage, UpdateAgentMessage, UpdateAgentThought, UpdateCompactionChunk:
		var v struct {
			Content ContentBlock `json:"content"`
		}
		_ = json.Unmarshal(b, &v)
		u.Content = &v.Content
	case UpdateToolCall, UpdateToolCallUpdate:
		var v ToolCall
		_ = json.Unmarshal(b, &v)
		u.ToolCall = &v
	case UpdatePlan:
		var v struct {
			Entries []PlanEntry `json:"entries"`
		}
		_ = json.Unmarshal(b, &v)
		u.Plan = v.Entries
	case UpdateCommands:
		var v struct {
			Commands []AvailableCommand `json:"availableCommands"`
		}
		_ = json.Unmarshal(b, &v)
		u.Commands = v.Commands
	case UpdateCurrentMode:
		var v struct {
			ModeID string `json:"currentModeId"`
		}
		_ = json.Unmarshal(b, &v)
		u.ModeID = v.ModeID
	case UpdateConfigOption:
		var v struct {
			Options []ConfigOption `json:"configOptions"`
		}
		_ = json.Unmarshal(b, &v)
		u.Config = v.Options
	case UpdateSessionInfo, UpdateSubagent, UpdateNotice:
		var v struct {
			Title     string `json:"title"`
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(b, &v)
		u.Title, u.SessionID = v.Title, v.SessionID
	case UpdateUsage:
		var v Usage
		_ = json.Unmarshal(b, &v)
		u.Usage = &v
	case UpdateAsyncTaskSpawned, UpdateAsyncTaskProgress, UpdateAsyncTaskState:
		var v AsyncTask
		_ = json.Unmarshal(b, &v)
		u.Task = &v
	}
	return nil
}

// MarshalJSON returns the update as received.
func (u SessionUpdate) MarshalJSON() ([]byte, error) {
	if len(u.Raw) > 0 {
		return u.Raw, nil
	}
	return json.Marshal(map[string]string{"sessionUpdate": u.Kind})
}

type SessionNotification struct {
	SessionID string        `json:"sessionId"`
	Update    SessionUpdate `json:"update"`
}

// ---- agent -> client requests ----

// Permission option kinds.
const (
	AllowOnce    = "allow_once"
	AllowAlways  = "allow_always"
	RejectOnce   = "reject_once"
	RejectAlways = "reject_always"
)

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type RequestPermissionRequest struct {
	SessionID string             `json:"sessionId"`
	ToolCall  ToolCall           `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

// PermissionOutcome is the answer: Outcome "selected" with OptionID, or
// "cancelled" when the turn was cancelled.
type PermissionOutcome struct {
	Outcome  string `json:"outcome"`
	OptionID string `json:"optionId,omitempty"`
}

// Selected answers with an option.
func Selected(optionID string) PermissionOutcome {
	return PermissionOutcome{Outcome: "selected", OptionID: optionID}
}

// Cancelled answers that the turn was cancelled.
func Cancelled() PermissionOutcome { return PermissionOutcome{Outcome: "cancelled"} }

// PickOption finds the option of kind (allow_once, allow_always,
// reject_once, reject_always) or with that optionId. Asking for a kind the
// agent did not offer falls back to the nearest one: always to once and
// back, within allow or reject.
func PickOption(opts []PermissionOption, want string) (PermissionOption, bool) {
	for _, o := range opts {
		if o.OptionID == want || o.Kind == want {
			return o, true
		}
	}
	prefix, _, _ := strings.Cut(want, "_")
	for _, o := range opts {
		if prefix != "" && strings.HasPrefix(o.Kind, prefix+"_") {
			return o, true
		}
	}
	return PermissionOption{}, false
}

type RequestPermissionResponse struct {
	Outcome PermissionOutcome `json:"outcome"`
}

type ReadTextFileRequest struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      *int   `json:"line,omitempty"`  // 1-based first line
	Limit     *int   `json:"limit,omitempty"` // max lines
}

type ReadTextFileResponse struct {
	Content string `json:"content"`
}

type WriteTextFileRequest struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

type CreateTerminalRequest struct {
	SessionID       string        `json:"sessionId"`
	Command         string        `json:"command"`
	Args            []string      `json:"args,omitempty"`
	Env             []EnvVariable `json:"env,omitempty"`
	Cwd             string        `json:"cwd,omitempty"`
	OutputByteLimit *int64        `json:"outputByteLimit,omitempty"`
}

type CreateTerminalResponse struct {
	TerminalID string `json:"terminalId"`
}

// TerminalRequest addresses a terminal (output, wait_for_exit, kill,
// release).
type TerminalRequest struct {
	SessionID  string `json:"sessionId"`
	TerminalID string `json:"terminalId"`
}

type ExitStatus struct {
	ExitCode *int    `json:"exitCode"`
	Signal   *string `json:"signal"`
}

type TerminalOutputResponse struct {
	Output     string      `json:"output"`
	Truncated  bool        `json:"truncated"`
	ExitStatus *ExitStatus `json:"exitStatus,omitempty"`
}

// ElicitationRequest is elicitation/create: the agent asks the user
// something. Mode "form" carries a JSON Schema of primitive fields (a
// string with enum / oneOf is a single choice, an array with items.enum /
// items.anyOf a multiple choice, a plain string free text); mode "url"
// asks the user to open URL.
type ElicitationRequest struct {
	SessionID       string          `json:"sessionId,omitempty"`
	ToolCallID      string          `json:"toolCallId,omitempty"`
	RequestID       json.RawMessage `json:"requestId,omitempty"`
	Mode            string          `json:"mode"`
	Message         string          `json:"message"`
	RequestedSchema *ElicitSchema   `json:"requestedSchema,omitempty"`
	ElicitationID   string          `json:"elicitationId,omitempty"`
	URL             string          `json:"url,omitempty"`
	Meta            json.RawMessage `json:"_meta,omitempty"`
}

// ElicitSchema is a form's schema: an object of properties.
type ElicitSchema struct {
	Type       string                    `json:"type,omitempty"`
	Title      string                    `json:"title,omitempty"`
	Properties map[string]ElicitProperty `json:"properties,omitempty"`
	Required   []string                  `json:"required,omitempty"`
	// Order keeps the properties in the order the agent sent them.
	Order []string `json:"-"`
}

// UnmarshalJSON keeps the order of the properties.
func (s *ElicitSchema) UnmarshalJSON(b []byte) error {
	type plain ElicitSchema
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*s = ElicitSchema(p)
	var raw struct {
		Properties json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(b, &raw) == nil && len(raw.Properties) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw.Properties))
		if t, err := dec.Token(); err == nil && t == json.Delim('{') {
			for dec.More() {
				t, err := dec.Token()
				if err != nil {
					break
				}
				k, _ := t.(string)
				s.Order = append(s.Order, k)
				var skip json.RawMessage
				if dec.Decode(&skip) != nil {
					break
				}
			}
		}
	}
	return nil
}

// ElicitProperty is one field of a form.
type ElicitProperty struct {
	Type        string          `json:"type"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	Enum        []string        `json:"enum,omitempty"`
	EnumNames   []string        `json:"enumNames,omitempty"`
	OneOf       []ElicitOption  `json:"oneOf,omitempty"`
	AnyOf       []ElicitOption  `json:"anyOf,omitempty"`
	Items       *ElicitProperty `json:"items,omitempty"`
	Default     json.RawMessage `json:"default,omitempty"`
	Meta        json.RawMessage `json:"_meta,omitempty"`
}

// ElicitOption is a titled choice (oneOf / anyOf entries).
type ElicitOption struct {
	Const       string `json:"const"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// ElicitationResponse answers: Action accept (with Content), decline or
// cancel.
type ElicitationResponse struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}

// ElicitationComplete is elicitation/complete: a url-mode elicitation
// finished on the agent's side.
type ElicitationComplete struct {
	ElicitationID string `json:"elicitationId"`
}
