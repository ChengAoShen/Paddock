package client

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type liveConv struct {
	conv   *conversation
	cancel context.CancelFunc
	used   time.Time
}

// conv returns the session's folded conversation, subscribing to its
// events the first time.
func (l *Live) conv(id string) *conversation {
	l.mu.Lock()
	c, ok := l.convs[id]
	if ok {
		c.used = time.Now()
		l.mu.Unlock()
		return c.conv
	}
	ctx, cancel := context.WithCancel(context.Background())
	c = &liveConv{conv: newConversation(), cancel: cancel, used: time.Now()}
	l.convs[id] = c
	l.mu.Unlock()

	loaded := make(chan struct{})
	go l.follow(ctx, id, c, loaded)
	// Give the history a moment to arrive, so the first answer has it.
	select {
	case <-loaded:
	case <-time.After(1500 * time.Millisecond):
	}
	return c.conv
}

// followEvery is how often the pages are told of a session's events while
// they keep coming (a reply streaming): its text shows as it is written.
const followEvery = 200 * time.Millisecond

// follow streams a session's events into its conversation, reconnecting
// from the last seq until ctx ends.
func (l *Live) follow(ctx context.Context, id string, c *liveConv, loaded chan struct{}) {
	var once sync.Once
	signal := func() { once.Do(func() { close(loaded) }) }
	defer signal()
	for ctx.Err() == nil {
		l.mu.Lock()
		since := c.conv.lastSeq
		l.mu.Unlock()
		ch, err := l.agentd.Events(ctx, id, since)
		if err != nil {
			signal()
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				continue
			}
		}
		idle := time.NewTimer(300 * time.Millisecond)
		// told is when the pages were last told, once the backlog is in
		// (zero before): a reply streaming steadily never leaves the
		// stream quiet, so the pages are told every followEvery too.
		var told time.Time
	loop:
		for {
			select {
			case e, ok := <-ch:
				if !ok {
					break loop
				}
				l.mu.Lock()
				c.conv.apply(e, func(h string) string { return l.fileURL("att:" + h) })
				l.mu.Unlock()
				switch e.Kind {
				case "status", "permission", "resolved", "turn_end":
					l.wake()
				}
				if !told.IsZero() && time.Since(told) >= followEvery {
					told = time.Now()
					l.notify(Change{Kind: "session", SessionID: id})
				}
				idle.Reset(150 * time.Millisecond)
			case <-idle.C:
				// The backlog is in: tell the pages, then wait for more.
				signal()
				told = time.Now()
				l.notify(Change{Kind: "session", SessionID: id})
			case <-ctx.Done():
				return
			}
		}
		idle.Stop()
		signal()
		l.notify(Change{Kind: "session", SessionID: id})
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// Session returns a session's detail.
func (l *Live) Session(ctx context.Context, id string) (*SessionDetail, error) {
	w, err := l.recentWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	d := &SessionDetail{}
	found := false
	find := func() {
		for _, a := range w.Agents {
			if a.ID == id {
				d.Agent, found = a, true
			}
		}
	}
	if find(); !found {
		// The secretary's conversation is in no list (secretary.go).
		d.Agent, found = l.secretaryAgent(ctx, w, id)
		if found {
			d.Task = Task{ID: id, Title: zh("Secretary Bot"), Status: d.Agent.Status, Created: d.Agent.Started, Updated: d.Agent.Updated}
		}
	}
	if !found {
		// made on another machine since the last list read (another
		// computer's conversation, opened here from the Hub's list or a
		// search): read the list anew before saying there is none
		if w, err = l.Workspace(ctx); err != nil {
			return nil, err
		}
		find()
	}
	if !found {
		return nil, fmt.Errorf("no session %s", id)
	}
	for _, t := range w.Tasks {
		if t.ID == d.Agent.TaskID {
			d.Task = t
		}
	}
	for _, a := range w.Agents {
		if a.TaskID == d.Agent.TaskID {
			d.Team = append(d.Team, a)
		}
	}
	if len(d.Team) == 0 {
		d.Team = []Agent{d.Agent}
	}
	if d.Agent.TaskID == d.Agent.ID {
		// A session of no team: its usage is not in the workspace's teams.
		if u, err := l.agentd.SessionUsage(ctx, id); err == nil {
			a := &d.Agent
			a.TokensIn, a.TokensOut, a.TokensCached, a.CostUSD = u.InputTokens, u.OutputTokens, u.CachedTokens, u.USD()
			a.ContextUsed, a.ContextSize = u.Used, u.Size
		}
	}
	if d.Agent.Role == RoleSubagent {
		// A sub-agent lives inside its parent's session: what the store
		// knows of it is its title and summary.
		d.Items = []Item{{ID: "sub", Kind: "notice", Time: d.Agent.Started, Text: "Sub-agent of " + d.Agent.ParentID + ". Its tool calls are in the parent's conversation."}}
		if d.Agent.Activity != "" {
			d.Items = append(d.Items, Item{ID: "sum", Kind: "agent", Time: d.Agent.Updated, Text: d.Agent.Activity})
		}
		return d, nil
	}
	c := l.conv(id)
	l.mu.Lock()
	d.Items = c.window()
	d.Plan = append([]PlanEntry(nil), c.plan...)
	d.Files = c.changedFiles()
	d.Commands = append([]Command(nil), c.commands...)
	d.Models = append([]ModelOption(nil), c.models...)
	d.Options = append([]ConfigOption(nil), c.options...)
	d.Modes, d.AgentMode = append([]ModeOption(nil), c.modes...), c.agentMode
	d.Queue = append([]QueuedPrompt(nil), c.queue...)
	d.QueuePaused, d.Steer = c.paused, c.steer
	d.Tasks = append([]BackgroundTask(nil), c.tasks...)
	if c.goal != nil {
		g := *c.goal
		d.Goal = &g
	}
	if c.signIn != nil {
		h := *c.signIn
		d.SignIn = &h
	}
	if c.allow != nil {
		a := *c.allow
		d.Allowance = &a
	}
	d.Busy = c.busy || d.Agent.Status == StatusRunning || d.Agent.Status == StatusWaiting
	l.mu.Unlock()
	d.Account, d.Items = accountSwitches(l.gateway.rawRoutes(ctx), id, d.Items)
	// what it used of the pool, and what masking kept from the vendors
	if d.Account != "" {
		d.PoolUse, d.Masked = l.gateway.SessionUsage(ctx, id)
	}
	if cps, err := l.agentd.Checkpoints(ctx, id); err == nil {
		for _, cp := range cps {
			d.Checkpoints = append(d.Checkpoints, Checkpoint{N: cp.N, Time: cp.Time, Message: checkpointText(cp.Message), Commit: cp.Commit})
		}
	}
	return d, nil
}

// CompletionText returns the last agent reply in the current turn.
func (l *Live) CompletionText(id string) string {
	c := l.conv(id)
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(c.items) - 1; i >= 0; i-- {
		switch item := c.items[i]; item.Kind {
		case "user":
			return ""
		case "agent":
			if text := strings.TrimSpace(item.Text); text != "" {
				return text
			}
		}
	}
	return ""
}

func (l *Live) Diff(ctx context.Context, id string, n int) (string, error) {
	return l.agentd.Diff(ctx, id, n)
}

func (l *Live) Prompt(ctx context.Context, id string, in PromptInput) error {
	p := AgentdPrompt{Text: in.Text}
	for _, im := range in.Images {
		p.Images = append(p.Images, AgentdImage{Data: im.Data, MimeType: im.Mime})
	}
	for _, f := range in.Files {
		p.Uploads = append(p.Uploads, AgentdUpload{Name: f.Name, Data: f.Data})
	}
	p.Files, p.Delivery, p.ID = in.Paths, in.Delivery, in.ID
	err := l.agentd.Prompt(ctx, id, p)
	if err != nil && strings.Contains(err.Error(), "is in terminal mode") {
		// A message written in the conversation is for the conversation:
		// the agent's own interface is closed and the session comes back.
		if err := l.SetView(ctx, id, ViewConversation); err != nil {
			return err
		}
		err = l.agentd.Prompt(ctx, id, p)
	}
	if err != nil && strings.Contains(err.Error(), "is not running; resume it first") {
		// A message to a stopped conversation brings it back first: the
		// agent restarts with its history, then the message goes.
		if err := l.Control(ctx, id, "resume"); err != nil {
			return err
		}
		err = l.agentd.Prompt(ctx, id, p)
	}
	return err
}

// SessionFiles lists the worktree's files of a session matching q.
func (l *Live) SessionFiles(ctx context.Context, id, q string) ([]string, error) {
	return l.agentd.Files(ctx, id, q)
}

func (l *Live) Answer(ctx context.Context, id, decision string) error {
	err := l.agentd.Answer(ctx, id, decision)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
		l.wake()
	}
	return err
}

func (l *Live) Control(ctx context.Context, id, action string) error {
	err := l.agentd.Control(ctx, id, action)
	if err == nil && (action == "resume" || action == "stop") {
		l.notify(Change{Kind: "workspace"})
		l.wake()
	}
	return err
}

func (l *Live) Unqueue(ctx context.Context, id, qid string) error {
	return l.agentd.Unqueue(ctx, id, qid)
}

func (l *Live) SendQueued(ctx context.Context, id, qid, delivery string) error {
	return l.agentd.SendQueued(ctx, id, qid, delivery)
}

func (l *Live) MoveQueued(ctx context.Context, id, qid string, to int) error {
	return l.agentd.MoveQueued(ctx, id, qid, to)
}

func (l *Live) ResumeQueue(ctx context.Context, id string) error {
	return l.agentd.ResumeQueue(ctx, id)
}

func (l *Live) Restore(ctx context.Context, id string, n int) error {
	return l.agentd.Restore(ctx, id, n)
}

// File serves "att:<hash>" from agentd's attachments.
func (l *Live) File(ctx context.Context, ref string) (string, []byte, error) {
	if h, ok := strings.CutPrefix(ref, "att:"); ok {
		return l.agentd.Attachment(ctx, h)
	}
	if id, ok := strings.CutPrefix(ref, "dlv:"); ok {
		return l.agentd.DeliverableContent(ctx, id, 0)
	}
	return "", nil, fmt.Errorf("no file %s", ref)
}

// Older replays a session's events from the Hub into a conversation of
// its own, without the window, and returns the items before the item
// before: those the in-memory window dropped. The replay is read once and
// let go.
func (l *Live) Older(ctx context.Context, id, before string, limit int) ([]Item, error) {
	end := itemSeq(before)
	if end < 0 {
		return nil, fmt.Errorf("no item %q", before)
	}
	if limit <= 0 || limit > MaxItems {
		limit = MaxItems
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ch, err := l.agentd.Events(ctx, id, 0)
	if err != nil {
		return nil, err
	}
	c := newConversation()
	c.unbounded = true
	idle := time.NewTimer(2 * time.Second)
	defer idle.Stop()
read:
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				break read
			}
			c.apply(e, func(h string) string { return l.fileURL("att:" + h) })
			if c.nextID >= end {
				break read // the replay has reached the window
			}
			idle.Reset(300 * time.Millisecond)
		case <-idle.C:
			break read
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var out []Item
	for _, it := range c.items {
		if n := itemSeq(it.ID); n >= 0 && n < end && it.Kind != hiddenItem {
			out = append(out, it)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}
