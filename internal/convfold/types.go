package convfold

import "time"

// ChangedFile is a file an agent changed.
type ChangedFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Status  string `json:"status"` // modified | added | deleted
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
	ID   string    `json:"id"`
	Kind string    `json:"kind"` // user | agent | thought | tool | subagent | deliverable | permission | notice | error | checkpoint | review
	Time time.Time `json:"time"`
	Text string    `json:"text,omitempty"`
	// Seq is the event a prompt came in: what a rewind names it by. 0 from
	// a Hub before 0.0.31.
	Seq int64 `json:"seq,omitempty"`
	// at is the event any item came in, in the fold.
	at     int64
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
	// An account_switch (a direct conversation moved to another account,
	// or between direct and the gateway): Title the account it moved to,
	// Detail the one it left; Why quota, person, back, refused or model;
	// Window the one that ran out (5h, week) and Until when it is back;
	// Route "gateway" or "direct" when that changed, Model the model then.
	Why    string    `json:"why,omitempty"`
	Window string    `json:"window,omitempty"`
	Until  time.Time `json:"until,omitzero"`
	Route  string    `json:"route,omitempty"`
	Model  string    `json:"model,omitempty"`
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
