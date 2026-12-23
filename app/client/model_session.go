package client

import (
	"strconv"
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
	// Versions are all it had, the oldest first (the Hub keeps a copy of
	// each). Latest is the newest's number; Version is the one this copy
	// shows, Latest unless an older one was chosen (DeliverableRef).
	Versions []DeliverableVersion `json:"versions,omitempty"`
	Latest   int                  `json:"latest,omitempty"`
}

// DeliverableVersion is one version of a deliverable.
type DeliverableVersion struct {
	N      int       `json:"n"`
	Time   time.Time `json:"time"`
	Size   int64     `json:"size,omitempty"`
	Mime   string    `json:"mime,omitempty"`
	Source string    `json:"source,omitempty"` // present | auto | image | message | publish
}

// DeliverableRef is where d's bytes are read from: "dlv:<id>" for its
// latest version, "dlv:<id>@<n>" for an older one.
func DeliverableRef(d Deliverable) string {
	if d.Latest > 0 && d.Version > 0 && d.Version < d.Latest {
		return "dlv:" + d.ID + "@" + strconv.Itoa(d.Version)
	}
	return "dlv:" + d.ID
}

// dlvRef reads a "dlv:" ref: the id and the version (0, the latest).
func dlvRef(ref string) (id string, version int, ok bool) {
	id, ok = strings.CutPrefix(ref, "dlv:")
	if !ok {
		return "", 0, false
	}
	if i := strings.LastIndexByte(id, '@'); i > 0 {
		if n, err := strconv.Atoi(id[i+1:]); err == nil {
			return id[:i], n, true
		}
	}
	return id, 0, true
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

// Checkpoint is a snapshot of the session's files after a turn.
type Checkpoint struct {
	N       int       `json:"n"`
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
	Commit  string    `json:"commit,omitempty"`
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
