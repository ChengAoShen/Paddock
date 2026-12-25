package convfold

import "time"

// View is everything a session's page reads of its folded conversation:
// the items in the window (OlderNotice first for those it let go) and
// what stands beside them. It is also the Hub's folded stream's state
// (Patch).
type View struct {
	Seq       int64            `json:"seq"`
	Items     []Item           `json:"items"`
	Plan      []PlanEntry      `json:"plan"`
	Files     []ChangedFile    `json:"files"`
	Commands  []Command        `json:"commands"`
	Models    []ModelOption    `json:"models"`
	Options   []ConfigOption   `json:"options"`
	Modes     []ModeOption     `json:"modes"`
	AgentMode string           `json:"agent_mode"`
	Queue     []QueuedPrompt   `json:"queue"`
	Paused    bool             `json:"paused"`
	Steer     bool             `json:"steer"`
	Tasks     []BackgroundTask `json:"tasks"`
	Goal      *Goal            `json:"goal"`
	SignIn    *SignInHold      `json:"sign_in"`
	Allow     *AllowanceWait   `json:"allow"`
	Busy      bool             `json:"busy"`
}

// Apply folds one event in; attachmentURL names where a page loads an
// attachment by its hash (nil: no URL).
func (c *Conv) Apply(e AgentdEvent, attachmentURL func(hash string) string) {
	c.apply(e, attachmentURL)
}

// Seq is the seq of the last event folded.
func (c *Conv) Seq() int64 { return c.lastSeq }

// Busy: a turn runs, as the events tell.
func (c *Conv) Busy() bool { return c.busy }

// EndedAt is when the last turn ended, zero while one runs (or none did).
func (c *Conv) EndedAt() time.Time {
	if c.busy {
		return time.Time{}
	}
	return c.endedAt
}

// NextID is the number the next item's id takes ("i<n>").
func (c *Conv) NextID() int { return c.nextID }

// Unbounded turns the window off: every item is kept (a replay of the
// whole history).
func (c *Conv) Unbounded() { c.unbounded = true }

// Items are the items in memory, hidden ones included (their places
// keep the indexes): the caller must not change them.
func (c *Conv) Items() []Item { return c.items }

// Window is a copy of the items in memory as a page shows them.
func (c *Conv) Window() []Item { return c.window() }

// ChangedFiles are the files the agent changed, in the order it first did.
func (c *Conv) ChangedFiles() []ChangedFile { return c.changedFiles() }

// EndTurnTools ends the calls the turn left open (an old record whose
// calls never told their end, its agent no longer working).
func (c *Conv) EndTurnTools() { c.endTurnTools() }

// View is what a page reads, sharing the conversation's slices and
// pointers: the caller copies what it keeps past the next Apply.
func (c *Conv) View() View {
	return View{Seq: c.lastSeq, Items: c.window(), Plan: c.plan, Files: c.changedFiles(), Commands: c.commands, Models: c.models,
		Options: c.options, Modes: c.modes, AgentMode: c.agentMode, Queue: c.queue, Paused: c.paused, Steer: c.steer, Tasks: c.tasks,
		Goal: c.goal, SignIn: c.signIn, Allow: c.allow, Busy: c.busy}
}

func (c *Conv) zh(s string) string {
	if c.tr == nil {
		return s
	}
	return c.tr(s)
}

// ItemSeq is the number in an item id ("i42" → 42), or -1.
func ItemSeq(id string) int { return itemSeq(id) }

// Older folds a whole history (no window) until its items reach the id
// i<end>, and returns the items shown before it: those a window let go
// (the page reads them on demand). It reads events until done says the
// log has no more.
func Older(events <-chan AgentdEvent, end int, tr func(string) string, url func(string) string, last func(AgentdEvent) bool) []Item {
	c := New(tr)
	c.unbounded = true
	if url == nil {
		url = noURL
	}
	for e := range events {
		c.apply(e, url)
		if c.nextID >= end || last(e) {
			break
		}
	}
	var out []Item
	for _, it := range c.items {
		if n := itemSeq(it.ID); n >= 0 && n < end && it.Kind != HiddenItem {
			out = append(out, it)
		}
	}
	return out
}
