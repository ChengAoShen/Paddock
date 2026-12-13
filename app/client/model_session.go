package client

import (
	"strings"
	"time"
)

// Deliverable is something an agent presented: an image, a PDF, a report…
type Deliverable struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	SessionID string    `json:"session_id"`
	Agent     string    `json:"agent"`
	Icon      string    `json:"icon"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind"` // image | pdf | markdown | code | diff | html | url | video | audio
	Path      string    `json:"path"`
	Mime      string    `json:"mime"`
	Version   int       `json:"version"` // its latest version's number: how many it has
	Size      int64     `json:"size"`
	Created   time.Time `json:"created"`
	// AgentTitle is the agent's own title, when Title is a name the
	// person gave it in Paddock (the file keeps its name).
	AgentTitle string `json:"agent_title,omitempty"`
	// Presented: an agent presented it (the formal deliverables); the
	// rest are files a tool wrote, and a tool's images.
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
	// EventID links this deliverable to a scheduled Event when assigned.
	EventID string `json:"event_id,omitempty"`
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
	// Masked is how many secrets privacy masking kept from the vendors
	// in the session's requests (each counted once).
	Masked int `json:"masked,omitempty"`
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
	Origin string    `json:"origin,omitempty"`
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
	// Answer is how a permission was answered, once it was: allow_once,
	// allow_always, reject_once, reject_always or cancelled.
	Answer   string  `json:"answer,omitempty"`
	Duration float64 `json:"duration,omitempty"` // seconds, of thoughts and tool calls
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
	// Ended: the call never told its end, and is over all the same (Status
	// completed): its turn ended ("turn"), it is a background agent's that
	// was let run ("background"), its sub-agent ended ("parent"). The Hub
	// says so (_meta.paddock.ended), or the conversation finds it
	// (workflow.go).
	Ended string `json:"ended,omitempty"`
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
	// Background: sent to the background, its call returned at once; the
	// task it runs as ends it (taskSub).
	Background bool `json:"background,omitempty"`
	// Workflow: a Claude Code Workflow run; its steps are its agents'
	// calls (workflow.go).
	Workflow bool `json:"workflow,omitempty"`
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
