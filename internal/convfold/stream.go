package convfold

import (
	"encoding/json"
	"fmt"
	"hash/maphash"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The Hub's folded stream (agentd's GET /v1/sessions/{id}/items): the Hub
// folds a session's events itself and sends the app what changed, a
// Patch at a time, instead of every raw event. An app keeps a Mirror of
// it. A reply streaming in costs a few bytes of new text a patch (Append),
// not a re-sent item; a thought's every piece, a tool call's every update
// and the events no page shows are never sent.
//
// The stream begins where the app's mirror is (?since=<seq> of its last
// patch, in the same language): the Hub folds up to there without sending,
// then sends what changed since, at once (the first patch says the
// backlog is in), then a patch for what comes, at most one every
// PatchEvery. ?since=0 (or none) begins with the whole window (Full).

// PatchEvery is how often the stream sends what changed while events
// come (a reply streaming): the pages show it at that pace anyway.
const PatchEvery = 150 * time.Millisecond

// An app on the relay, where each message is billed, asks for a patch at
// most every ?every=<ms> (it asks 2000): a reply streaming in is then one
// message every two seconds, not seven. What the person must see at once
// is sent at once whatever the pace: an approval or a question asked or
// answered, a turn's end, an error, a prompt, the queue. The pace is kept between
// PatchEvery and MaxPatchEvery; a Hub from before ignores it.
const MaxPatchEvery = 5 * time.Second

// urgentWait is how long an urgent patch waits for what comes with it.
const urgentWait = 20 * time.Millisecond

// urgent says an event is sent at once, whatever the pace.
func urgent(kind string) bool {
	switch kind {
	case "permission", "resolved", "turn_end", "error", "prompt", "queue":
		return true
	}
	return false
}

// paceOf is the stream's pace asked by r.
func paceOf(r *http.Request) time.Duration {
	ms, err := strconv.Atoi(r.URL.Query().Get("every"))
	if err != nil {
		return PatchEvery
	}
	return min(max(time.Duration(ms)*time.Millisecond, PatchEvery), MaxPatchEvery)
}

// Patch is one message of the folded stream.
type Patch struct {
	// Seq is the seq of the last event folded: the mirror's place, to
	// begin the next stream from.
	Seq int64 `json:"seq"`
	// Full: Items is the whole window (hidden items included); the
	// mirror starts over from it.
	Full bool `json:"full,omitempty"`
	// Items are the items new or changed since the last patch, in order:
	// one the mirror has replaces it, a new one goes at the end.
	Items []Item `json:"items,omitempty"`
	// Appends are items whose only change is more text (a reply or a
	// thought being written).
	Appends []Append `json:"appends,omitempty"`
	// First is the id of the window's first item: the mirror lets go of
	// those before it. Dropped is how many the window let go in all (the
	// count its OlderNotice says).
	First   string `json:"first,omitempty"`
	Dropped int    `json:"dropped,omitempty"`
	// State is what stands beside the items, when it changed.
	State *State `json:"state,omitempty"`
	// Ends counts the turns that ended and checkpoints taken since the
	// last patch (the app reads usage and checkpoints again); Wake says a
	// status, an approval or a turn's end came (the workspace changed).
	Ends int  `json:"ends,omitempty"`
	Wake bool `json:"wake,omitempty"`
}

// Append is more text of an item: Text goes at the end of its text, and
// Duration (a thought's) replaces its own.
type Append struct {
	ID       string  `json:"id"`
	Text     string  `json:"text"`
	Duration float64 `json:"duration,omitempty"`
}

// State is a View without its seq and items.
type State struct {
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
	EndedAt   time.Time        `json:"ended_at,omitzero"`
}

func (c *Conv) state() State {
	v := c.View()
	return State{Plan: v.Plan, Files: v.Files, Commands: v.Commands, Models: v.Models, Options: v.Options, Modes: v.Modes,
		AgentMode: v.AgentMode, Queue: v.Queue, Paused: v.Paused, Steer: v.Steer, Tasks: v.Tasks, Goal: v.Goal, SignIn: v.SignIn,
		Allow: v.Allow, Busy: v.Busy, EndedAt: c.EndedAt()}
}

// Differ remembers what a stream sent of a conversation, to send only
// what changed. It keeps a hash of each item's JSON and of the state, not
// the JSON: a stream held a second copy of its whole window that way.
type Differ struct {
	sent    map[string]sentItem
	state   uint64
	stated  bool
	dropped int
	first   string
	cuts    int
}

type sentItem struct {
	rest uint64 // a hash of the item's JSON without its text and duration
	text string // the item's own text (shared, not copied)
	dur  float64
}

// diffSeed is the seed of every Differ's hashes.
var diffSeed = maphash.MakeSeed()

func hashJSON(v any) uint64 {
	b, _ := json.Marshal(v)
	return maphash.Bytes(diffSeed, b)
}

func itemParts(it Item) sentItem {
	text, dur := it.Text, it.Duration
	it.Text, it.Duration = "", 0
	return sentItem{rest: hashJSON(it), text: text, dur: dur}
}

// Patch is what changed in c since the last patch (or Mark); with full,
// the whole window.
func (d *Differ) Patch(c *Conv, full bool) Patch {
	p := Patch{Seq: c.lastSeq, Full: full, Dropped: c.dropped}
	if d.cuts != c.cuts {
		p.Full, d.cuts = true, c.cuts
	}
	if p.Full || d.sent == nil {
		p.Full, d.sent, d.stated = true, map[string]sentItem{}, false
	}
	keep := make(map[string]sentItem, len(c.items))
	for _, it := range c.items {
		now := itemParts(it)
		was, ok := d.sent[it.ID]
		switch {
		case !ok || p.Full:
			p.Items = append(p.Items, it)
		case was.rest == now.rest && strings.HasPrefix(now.text, was.text):
			if now.text != was.text || now.dur != was.dur {
				p.Appends = append(p.Appends, Append{ID: it.ID, Text: now.text[len(was.text):], Duration: now.dur})
			}
		default:
			p.Items = append(p.Items, it)
		}
		keep[it.ID] = now
	}
	d.sent = keep
	if len(c.items) > 0 {
		p.First = c.items[0].ID
	}
	s := c.state()
	if h := hashJSON(s); !d.stated || h != d.state {
		p.State, d.state, d.stated = &s, h, true
	}
	d.dropped, d.first = c.dropped, p.First
	return p
}

// Mark takes c as sent: the stream's baseline when the app's mirror is
// already where c is.
func (d *Differ) Mark(c *Conv) { d.Patch(c, false) }

// Empty reports whether a patch says nothing new.
func (p Patch) Empty() bool {
	return !p.Full && len(p.Items) == 0 && len(p.Appends) == 0 && p.State == nil && p.Ends == 0 && !p.Wake
}

// noURL is the fold's attachment URL on the Hub: the app names its own.
func noURL(string) string { return "" }

// Serve streams the fold of a session's events (as server-sent events of
// Patch) from events, which gives the session's log from its start and
// then what comes. backlog is the seq of its last event when the stream
// began (-1 not known); since and lang are the app's mirror's (see
// above). It returns when the request ends or events closes.
func Serve(w http.ResponseWriter, r *http.Request, events <-chan AgentdEvent, backlog, since int64, lang string) {
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	c := New(Translator(lang))
	var d Differ
	based := since <= 0
	full := since <= 0
	var pend Patch // ends and wake gathered since the last patch
	fold := func(e AgentdEvent) {
		if !based && e.Seq > since {
			d.Mark(c) // the app's mirror is here
			based = true
		}
		c.Apply(e, noURL)
		if !based {
			return // the app's mirror has it: nothing to tell
		}
		switch e.Kind {
		case "turn_end", "checkpoint":
			pend.Ends++
		}
		switch e.Kind {
		case "status", "permission", "resolved", "turn_end":
			pend.Wake = true
		}
	}
	send := func(force bool) bool {
		if !based {
			if c.lastSeq == since {
				d.Mark(c) // the app's mirror is where the log ends
			} else {
				full = true // the mirror is ahead of the log (a log made again): it starts over
			}
			based = true
		}
		p := d.Patch(c, full)
		full = false
		p.Ends, p.Wake = pend.Ends, pend.Wake
		pend = Patch{}
		if !force && p.Empty() {
			return true
		}
		b, _ := json.Marshal(p)
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", p.Seq, b); err != nil {
			return false
		}
		if fl != nil {
			fl.Flush()
		}
		return true
	}
	// The backlog: folded, then sent as one patch.
	quiet := time.NewTimer(time.Hour)
	defer quiet.Stop()
	if backlog < 0 {
		quiet.Reset(300 * time.Millisecond)
	}
	caught := backlog == 0
backlogLoop:
	for !caught {
		select {
		case e, ok := <-events:
			if !ok {
				send(true)
				return
			}
			fold(e)
			if backlog >= 0 && e.Seq >= backlog {
				break backlogLoop
			}
			if backlog < 0 {
				quiet.Reset(300 * time.Millisecond)
			}
		case <-quiet.C:
			break backlogLoop // an agentd that does not say where its log ends
		case <-r.Context().Done():
			return
		}
	}
	if !send(true) {
		return
	}
	// Then what comes, a patch at most every pace (PatchEvery unless the
	// app asked), what is urgent at once.
	pace := paceOf(r)
	tick := time.NewTimer(time.Hour)
	tick.Stop()
	armed := false
	for {
		select {
		case e, ok := <-events:
			if !ok {
				send(false)
				return
			}
			fold(e)
			if urgent(e.Kind) && based && pace > urgentWait {
				// at once, with what comes in the same moment (the
				// status after an approval asked)
				tick.Stop()
				tick.Reset(urgentWait)
				armed = true
				continue
			}
			if !armed {
				tick.Reset(pace)
				armed = true
			}
		case <-tick.C:
			armed = false
			if !send(false) {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}
