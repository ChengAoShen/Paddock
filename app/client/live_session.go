package client

import (
	"context"
	"errors"
	"fmt"
	"paddock/internal/convfold"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// folded is a session's conversation as the app keeps it: a mirror of the
// Hub's fold (convfold.Mirror), or its own fold of the raw events for a
// Hub before 0.0.22 (oldhub.go).
type folded interface {
	Seq() int64
	View() convfold.View
	Window() []Item
	Items() []Item
	Busy() bool
	EndedAt() time.Time
	EndTurnTools()
}

type liveConv struct {
	conv folded
	// turns counts the turns that ended (and checkpoints taken) while it
	// was followed; extras is what the detail read besides the events,
	// read again when turns moved on (sessionExtras).
	turns  uint64
	extras *sessionExtras
	// cancel stops following the session's events, nil while it is not
	// followed (a conversation kept from before, idleConvs); loaded closes
	// once the follow has the backlog in.
	cancel context.CancelFunc
	loaded chan struct{}
	used   time.Time
	// kick wakes a follow resting after a stream that brought nothing
	// (a stopped session), when the workspace shows the session changed
	// (updated, its last change seen there: kickConvs).
	kick    chan struct{}
	updated time.Time
}

// stop stops following the session (l.mu held); the folded conversation
// stays, for the next follow to go on from its last seq.
func (c *liveConv) stop() {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
}

const (
	// convWait is how long a page's first read of a conversation waits
	// for its history: the page shows it loading meanwhile, then whole,
	// rather than filling in from the first message.
	convWait = 25 * time.Second
	// convIdle is how long a conversation no page asked for is followed;
	// keptConvs is how many of those no longer followed are kept folded,
	// the latest used, so that opening one again asks the Hub only for
	// what came since. A long conversation's fold is a few MB: eight kept
	// for ten minutes were up to 40 MB of the app's memory.
	convIdle  = 2 * time.Minute
	keptConvs = 3
	// convIdleRelay: through the relay a conversation is followed only
	// while it is on screen (a page reads it on each of its changes, and
	// again when the workspace changes): a minute after the last read its
	// stream stops. Opened again, or told of a change, it goes on from its
	// last seq.
	convIdleRelay = time.Minute
	convReapEvery = 15 * time.Second
)

// reapIdle stops following c once no page asked for it in a while
// (convIdleRelay through the relay, else convIdle), until ctx (its
// follow) ends. The workspace watcher, which reads rarely while the Hub
// pushes, is no longer the one that stops it.
func (l *Live) reapIdle(ctx context.Context, c *liveConv) {
	t := time.NewTicker(convReapEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		idle := convIdle
		if l.streamPace() > 0 {
			idle = convIdleRelay
		}
		l.mu.Lock()
		if time.Since(c.used) >= idle {
			c.stop()
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
	}
}

// conv returns the session's folded conversation, subscribing to its
// events the first time, or again after a while unused (from the last seq
// folded). It waits for the history to be in.
func (l *Live) conv(id string) folded {
	return l.convWithin(context.Background(), id, convWait)
}

// convWithin is conv waiting at most wait, or until ctx ends (a page
// that no longer wants it): what is folded by then is returned.
func (l *Live) convWithin(ctx context.Context, id string, wait time.Duration) folded {
	l.mu.Lock()
	c, ok := l.convs[id]
	if !ok {
		c = &liveConv{conv: l.newFold(), kick: make(chan struct{}, 1)}
		l.convs[id] = c
		delete(l.left, id)
	}
	c.used = time.Now()
	if c.cancel == nil && l.parked() {
		// a phone in the background follows nothing: what it has folded
		// is shown, and it goes on from there back in front
		defer l.mu.Unlock()
		return c.conv
	}
	if c.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		c.cancel, c.loaded = cancel, make(chan struct{})
		go l.follow(ctx, id, c, c.loaded)
		go l.reapIdle(ctx, c)
	}
	loaded := c.loaded
	l.mu.Unlock()
	select {
	case <-loaded:
	case <-ctx.Done():
	case <-time.After(wait):
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return c.conv // the follow may have made it anew (an older Hub's: its own fold)
}

// parked says the app is a phone's in the background: it reads nothing
// from its Hub and follows no conversation (StopWhenAway).
func (l *Live) parked() bool {
	return l.link != nil && awayStops.Load() && !foreground.Load()
}

// completionWait is how long CompletionText waits for a conversation not
// followed yet: a phone's notice is not held back for a long history.
const completionWait = 1500 * time.Millisecond

// idleConvs stops following the conversations no page asked for in idle,
// and forgets those beyond the keptConvs latest used of them.
func (l *Live) idleConvs(idle time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.idleConvsLocked(idle)
}

func (l *Live) idleConvsLocked(idle time.Duration) {
	var kept []*liveConv
	for _, c := range l.convs {
		if time.Since(c.used) >= idle {
			c.stop()
		}
		if c.cancel == nil {
			kept = append(kept, c)
		}
	}
	if len(kept) <= keptConvs {
		return
	}
	slices.SortFunc(kept, func(a, b *liveConv) int { return b.used.Compare(a.used) })
	for _, c := range kept[keptConvs:] {
		for id, x := range l.convs {
			if x == c {
				delete(l.convs, id)
				if l.left == nil {
					l.left = map[string]time.Time{}
				}
				l.left[id] = c.updated
				if l.older.id == id {
					l.older = olderCache{}
				}
			}
		}
	}
}

// followEvery is how often the pages are told of a session's events while
// they keep coming (a reply streaming): its text shows as it is written.
const followEvery = 200 * time.Millisecond

// newFold is a new conversation to keep: a mirror of the Hub's fold, or
// the app's own fold for a Hub that has none (l.mu held).
func (l *Live) newFold() folded {
	if l.rawEvents {
		return newConversation()
	}
	return convfold.NewMirror(Lang(), func(h string) string { return l.fileURL("att:" + h) })
}

// follow keeps a session's conversation current until ctx ends: from the
// Hub's folded stream (followItems), or for a Hub before 0.0.22 from its
// raw events (followRaw). Either reconnects from where its conversation
// is. The backlog (what the Hub had when the stream began) comes in
// without telling the pages: they are told once it is all in, and show
// the conversation as it is now at once.
func (l *Live) follow(ctx context.Context, id string, c *liveConv, loaded chan struct{}) {
	var once sync.Once
	signal := func() { once.Do(func() { close(loaded) }) }
	defer signal()
	rest := 0 // streams in a row that brought nothing
	for ctx.Err() == nil {
		l.mu.Lock()
		raw := l.rawEvents
		m, mirror := c.conv.(*convfold.Mirror)
		if !raw && (!mirror || m.Lang != Lang()) {
			c.conv = l.newFold() // a fold of its own, or in another language: anew
		} else if raw && mirror {
			c.conv = newConversation()
		}
		before := c.conv.Seq()
		l.mu.Unlock()
		var err error
		if raw {
			err = l.followRaw(ctx, id, c, signal)
		} else {
			err = l.followItems(ctx, id, c, signal)
		}
		if errors.Is(err, ErrOldHub) {
			l.mu.Lock()
			l.rawEvents = true
			l.mu.Unlock()
			continue
		}
		signal() // a stream that ended (or never began) has given what it had
		l.mu.Lock()
		moved := c.conv.Seq() != before
		l.mu.Unlock()
		wait := followAgain.get()
		switch {
		case err != nil:
			wait = 3 * time.Second
		case moved:
			rest = 0
			l.notify(Change{Kind: "session", SessionID: id})
		default:
			// A stopped session's stream ends at once: asked again every
			// 2 s, it made the Hub fold the whole log each time. Its
			// change in the workspace wakes it sooner (kickConvs).
			rest = min(rest+1, 5)
			wait = min(followAgain.get()<<rest, followRest.get())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-c.kick:
		}
	}
}

// followAgain is how soon a follow whose stream ended asks again;
// followRest the longest it waits after streams that brought nothing
// (atomic: a test makes them short).
var followAgain, followRest = durationOf(2 * time.Second), durationOf(time.Minute)

type atomicDuration struct{ n atomic.Int64 }

func durationOf(d time.Duration) *atomicDuration {
	a := &atomicDuration{}
	a.n.Store(int64(d))
	return a
}

func (a *atomicDuration) get() time.Duration  { return time.Duration(a.n.Load()) }
func (a *atomicDuration) set(d time.Duration) { a.n.Store(int64(d)) }

// kickConvs wakes the follows of the sessions whose last change moved in
// the workspace read (a stopped session started again, or wrote). A
// conversation no longer followed (reapIdle) may still be on screen, quiet
// for a while: its page is told, reads it again and so follows it again.
func (l *Live) kickConvs(sessions []AgentdMeta) {
	var on []string
	defer func() {
		for _, id := range on {
			l.notify(Change{Kind: "session", SessionID: id})
		}
	}()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range sessions {
		if at, ok := l.left[s.ID]; ok && !at.Equal(s.Updated) {
			l.left[s.ID] = s.Updated
			on = append(on, s.ID)
		}
		c := l.convs[s.ID]
		if c == nil || c.updated.Equal(s.Updated) {
			continue
		}
		switch {
		case c.updated.IsZero():
		case c.cancel == nil:
			on = append(on, s.ID)
		default:
			select {
			case c.kick <- struct{}{}:
			default:
			}
		}
		c.updated = s.Updated
	}
}

// streamPaceRelay is how often the folded stream sends what changed
// through the relay, where each message is billed (convfold.paceOf):
// urgent changes still come at once. On the LAN and on this machine the
// stream keeps its own pace.
const streamPaceRelay = 2 * time.Second

func (l *Live) streamPace() time.Duration {
	if l.link != nil {
		if route, _ := l.link(); route == "relay" {
			return streamPaceRelay
		}
	}
	return 0
}

// followItems follows the Hub's folded stream into the session's mirror.
func (l *Live) followItems(ctx context.Context, id string, c *liveConv, signal func()) error {
	l.mu.Lock()
	m, _ := c.conv.(*convfold.Mirror)
	since := m.Seq()
	l.mu.Unlock()
	ch, err := l.agentd.ItemsFrom(ctx, id, since, m.Lang, l.streamPace())
	if err != nil {
		return err
	}
	caught := false
	var told time.Time
	idle := time.NewTimer(time.Hour)
	defer idle.Stop()
	for {
		select {
		case p, ok := <-ch:
			if !ok {
				return nil
			}
			l.mu.Lock()
			if ctx.Err() != nil {
				l.mu.Unlock()
				return nil
			}
			m.Apply(p)
			c.turns += uint64(p.Ends)
			l.mu.Unlock()
			if !caught {
				// the first patch has the backlog in
				caught = true
				signal()
				told = time.Now()
				l.notify(Change{Kind: "session", SessionID: id})
				continue
			}
			if p.Wake {
				l.wake()
			}
			if time.Since(told) >= followEvery {
				told = time.Now()
				l.notify(Change{Kind: "session", SessionID: id})
			} else {
				idle.Reset(followEvery)
			}
		case <-idle.C:
			told = time.Now()
			l.notify(Change{Kind: "session", SessionID: id})
		case <-ctx.Done():
			return nil
		}
	}
}

// followRaw streams a session's raw events into the app's own fold, for
// a Hub before 0.0.22 (oldhub.go). A Hub that does not name its backlog's
// end (before 0.0.20) has the backlog taken as in once the stream is
// quiet.
func (l *Live) followRaw(ctx context.Context, id string, c *liveConv, signal func()) error {
	fileURL := func(h string) string { return l.fileURL("att:" + h) }
	l.mu.Lock()
	conv, _ := c.conv.(*conversation)
	since := conv.Seq()
	l.mu.Unlock()
	ch, backlog, err := l.agentd.EventsFrom(ctx, id, since)
	if err != nil {
		return err
	}
	// caught: the backlog is in, and the pages are told of what comes.
	caught := backlog >= 0 && since >= backlog
	if caught {
		signal()
	}
	quiet := 300 * time.Millisecond
	if backlog < 0 {
		quiet = 2 * time.Second // an older Hub reads the whole log before its first event
	}
	idle := time.NewTimer(quiet)
	defer idle.Stop()
	var told time.Time
	catchUp := func() {
		caught = true
		signal()
		told = time.Now()
		l.notify(Change{Kind: "session", SessionID: id})
	}
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				signal()
				return nil
			}
			l.mu.Lock()
			if ctx.Err() != nil {
				// stopped (under l.mu): a follow started since goes on
				// from the last seq folded, and an event folded here now
				// would skip those before it that it streams
				l.mu.Unlock()
				return nil
			}
			conv.Apply(e, fileURL)
			switch e.Kind {
			case "turn_end", "checkpoint":
				c.turns++
			}
			l.mu.Unlock()
			switch {
			case !caught && backlog >= 0 && e.Seq >= backlog:
				catchUp()
			case caught:
				switch e.Kind {
				case "status", "permission", "resolved", "turn_end":
					l.wake()
				}
				if time.Since(told) >= followEvery {
					told = time.Now()
					l.notify(Change{Kind: "session", SessionID: id})
				}
			}
			idle.Reset(150 * time.Millisecond)
		case <-idle.C:
			switch {
			case caught:
				// what came is in: tell the pages, then wait for more
				told = time.Now()
				l.notify(Change{Kind: "session", SessionID: id})
			case backlog < 0:
				catchUp()
			}
		case <-ctx.Done():
			return nil
		}
	}
}

// sessionExtras is what a session's detail shows besides its events: its
// usage (a session of no team), the pool's route log (account switches),
// what it used of the pool, and its checkpoints. They change as a turn
// ends, so they are read when the detail is first read and again after a
// turn ended or this device changed something; the events themselves
// stream in (follow). The page is read again for every few events while a
// reply streams: before, each read asked the Hub for all of these.
type sessionExtras struct {
	turns, writes uint64
	usage         *TeamUsage
	routes        []gwRoute
	poolUse       []PoolUse
	masked        int
	checkpoints   []AgentdCheckpoint
}

// extrasFor is a session's extras, read again when stale.
func (l *Live) extrasFor(ctx context.Context, id string, solo bool) *sessionExtras {
	writes := l.writes.Load()
	l.mu.Lock()
	c := l.convs[id]
	var turns uint64
	var have *sessionExtras
	if c != nil {
		turns, have = c.turns, c.extras
	}
	l.mu.Unlock()
	if have != nil && have.turns == turns && have.writes == writes {
		return have
	}
	x := &sessionExtras{turns: turns, writes: writes}
	var wg sync.WaitGroup
	if solo {
		wg.Go(func() {
			if u, err := l.agentd.SessionUsage(ctx, id); err == nil {
				x.usage = &u
			}
		})
	}
	wg.Go(func() {
		x.routes = l.gateway.rawRoutes(ctx)
		// what it used of the pool, for a session that went through it
		if acct, _ := accountSwitches(x.routes, id, nil); acct != "" {
			x.poolUse, x.masked = l.gateway.SessionUsage(ctx, id)
		}
	})
	wg.Go(func() { x.checkpoints, _ = l.agentd.Checkpoints(ctx, id) })
	wg.Wait()
	if ctx.Err() == nil && c != nil {
		l.mu.Lock()
		c.extras = x
		l.mu.Unlock()
	}
	return x
}

// detailWorkspace is the workspace a session's detail takes its agent,
// task and team from: the last read (the watcher keeps it fresh, woken by
// the session's status events), else a new one.
func (l *Live) detailWorkspace(ctx context.Context, id string) (*Workspace, error) {
	l.mu.Lock()
	w := l.seen
	fresh := w != nil && !l.seenAt.IsZero()
	l.mu.Unlock()
	if fresh && slices.ContainsFunc(w.Agents, func(a Agent) bool { return a.ID == id }) {
		return w, nil
	}
	return l.recentWorkspace(ctx)
}

// Session returns a session's detail.
func (l *Live) Session(ctx context.Context, id string) (*SessionDetail, error) {
	w, err := l.detailWorkspace(ctx, id)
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
		if !found {
			// an in-program sub-agent that ended (in no list), or one its
			// parent's card names before the list has it
			d.Agent, found = subAgentOf(w, id)
		}
	}
	if find(); !found {
		// The secretary's conversation is in no list (secretary.go).
		d.Agent, found = l.secretaryAgent(ctx, w, id)
		if found {
			d.Task = Task{ID: id, Title: Zh("Secretary Bot"), Status: d.Agent.Status, Created: d.Agent.Started, Updated: d.Agent.Updated}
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
	c := l.convWithin(ctx, id, convWait)
	if d.Agent.Role == RoleSubagent {
		// A sub-agent its program ran inside its parent: the Hub serves its
		// own conversation (agentd subagent_events.go), read-only.
		l.mu.Lock()
		v := c.View()
		d.Items = v.Items
		d.Plan = append([]PlanEntry(nil), v.Plan...)
		d.Files = v.Files
		d.Busy = v.Busy && d.Agent.Status == StatusRunning
		l.mu.Unlock()
		if len(d.Items) == 0 {
			// a Hub before 0.0.22 has none: what the store knows of it
			d.Items = []Item{{ID: "sub", Kind: "notice", Time: d.Agent.Started, Text: Zh("Its conversation is in its parent's, on its card.")}}
			if d.Agent.Activity != "" {
				d.Items = append(d.Items, Item{ID: "sum", Kind: "agent", Time: d.Agent.Updated, Text: d.Agent.Activity})
			}
		}
		return d, nil
	}
	// A session of no team: its usage is not in the workspace's teams.
	x := l.extrasFor(ctx, id, d.Agent.TaskID == d.Agent.ID)
	if u := x.usage; u != nil {
		a := &d.Agent
		a.TokensIn, a.TokensOut, a.TokensCached, a.TokensCacheWrite, a.CostUSD = u.InputTokens, u.OutputTokens, u.CachedTokens, u.CacheWriteTokens, u.USD()
		a.ContextUsed, a.ContextSize = u.Used, u.Size
	}
	l.mu.Lock()
	// The events say a turn runs, but agentd said idle after it began: the
	// turn is over and its end never reached this fold. The sidebar's dot
	// (the snapshot's state, from agentd's status) then said idle while
	// the conversation stayed "replying", a message to it only queued.
	over := c.Busy() && idleSince(d.Agent, c.Items())
	if (!c.Busy() || over) && d.Agent.Status != StatusRunning && d.Agent.Status != StatusWaiting {
		// An old record whose calls never told their end: the agent is
		// not working, so none of them is still going.
		c.EndTurnTools()
	}
	ended := c.EndedAt()
	d.setView(c.View())
	l.mu.Unlock()
	if over {
		d.Busy = false
	}
	working := d.Agent.Status == StatusRunning || d.Agent.Status == StatusWaiting
	if working && !ended.IsZero() && !d.Agent.Updated.After(ended) {
		// The other way round: the events told the turn's end, and the
		// workspace's status is still the one from before it. The reply
		// was all there and the page went on saying "replying" until the
		// workspace was read again.
		working = false
		d.Agent.Status = StatusIdle
	}
	d.Busy = d.Busy || working
	d.Account, d.Items = accountSwitches(x.routes, id, d.Items)
	// what it used of the pool, and what masking kept from the vendors
	if d.Account != "" {
		d.PoolUse, d.Masked = x.poolUse, x.masked
	}
	for _, cp := range x.checkpoints {
		d.Checkpoints = append(d.Checkpoints, Checkpoint{N: cp.N, Time: cp.Time, Message: checkpointText(cp.Message), Commit: cp.Commit})
	}
	return d, nil
}

// idleSince says whether agentd told the agent's program idle (or ended)
// after the last turn began: its status is read with the time it last
// changed (Agent.Updated, agentd's meta), and agentd sets a turn running
// as it tells its prompt and idle only once it is over. A prompt newer
// than the status (sent since the workspace was read) keeps the turn.
func idleSince(a Agent, items []Item) bool {
	switch a.Status {
	case StatusIdle, StatusStopped, StatusError:
	default:
		return false
	}
	if a.Updated.IsZero() {
		return false
	}
	var began time.Time
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		if it.Kind == "user" && !it.Steered || it.Kind == "notice" && it.Note != nil && strings.HasPrefix(it.Note.Kind, "prompt_") {
			began = it.Time
			break
		}
	}
	return !began.IsZero() && a.Updated.After(began)
}

// CompletionText returns the last agent reply in the current turn.
func (l *Live) CompletionText(id string) string {
	c := l.convWithin(context.Background(), id, completionWait)
	l.mu.Lock()
	defer l.mu.Unlock()
	items := c.Items()
	for i := len(items) - 1; i >= 0; i-- {
		switch item := items[i]; item.Kind {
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

// kicked reads conversation id again at once: one that does not run (its
// messages kept from a failed start) is otherwise asked again only now and
// then.
func (l *Live) kicked(id string, err error) error {
	l.mu.Lock()
	c := l.convs[id]
	l.mu.Unlock()
	if c != nil && err == nil {
		select {
		case c.kick <- struct{}{}:
		default:
		}
	}
	return err
}

func (l *Live) Unqueue(ctx context.Context, id, qid string) error {
	return l.kicked(id, l.agentd.Unqueue(ctx, id, qid))
}

func (l *Live) SendQueued(ctx context.Context, id, qid, delivery string) error {
	return l.kicked(id, l.agentd.SendQueued(ctx, id, qid, delivery))
}

func (l *Live) MoveQueued(ctx context.Context, id, qid string, to int) error {
	return l.kicked(id, l.agentd.MoveQueued(ctx, id, qid, to))
}

// RetryInteractive is Retry on "this turn ran in Compatible mode".
func (l *Live) RetryInteractive(ctx context.Context, id string) error {
	return l.agentd.RetryInteractive(ctx, id)
}

func (l *Live) ResumeQueue(ctx context.Context, id string) error {
	return l.kicked(id, l.agentd.ResumeQueue(ctx, id))
}

func (l *Live) Restore(ctx context.Context, id string, n int) error {
	return l.agentd.Restore(ctx, id, n)
}

// File serves "att:<hash>" from agentd's attachments.
// ScaledFile reads an image attachment no larger than side pixels on
// either edge (ScaledFiles); other refs are read whole.
func (l *Live) ScaledFile(ctx context.Context, ref string, side int) (string, []byte, error) {
	if h, ok := strings.CutPrefix(ref, "att:"); ok && side > 0 {
		return l.agentd.AttachmentScaled(ctx, h, side)
	}
	return l.File(ctx, ref)
}

func (l *Live) File(ctx context.Context, ref string) (string, []byte, error) {
	if h, ok := strings.CutPrefix(ref, "att:"); ok {
		return l.agentd.Attachment(ctx, h)
	}
	if id, version, ok := dlvRef(ref); ok {
		return l.agentd.DeliverableContent(ctx, id, version)
	}
	return "", nil, fmt.Errorf("no file %s", ref)
}

// olderCache is the items before the window of the conversation whose
// older items were read last: scrolling up reads the session's events
// once, not once a page.
type olderCache struct {
	id    string
	end   int // the items have ids under i<end>
	items []Item
}

// Older returns the items before the item before: those the window let
// go. The Hub folds them (GET …/items/older); for a Hub before 0.0.22 the
// app replays the session's events into a conversation of its own,
// without the window, kept for the next page (olderCache).
func (l *Live) Older(ctx context.Context, id, before string, limit int) ([]Item, error) {
	end := itemSeq(before)
	if end < 0 {
		return nil, fmt.Errorf("no item %q", before)
	}
	if limit <= 0 || limit > MaxItems {
		limit = MaxItems
	}
	l.mu.Lock()
	oc, raw := l.older, l.rawEvents
	l.mu.Unlock()
	if !raw {
		items, err := l.agentd.OlderItems(ctx, id, before, limit, Lang())
		if !errors.Is(err, ErrOldHub) {
			for i := range items {
				convfold.FillURLs(&items[i], func(h string) string { return l.fileURL("att:" + h) })
			}
			return items, err
		}
		l.mu.Lock()
		l.rawEvents = true
		l.mu.Unlock()
	}
	if oc.id != id || oc.end < end {
		items, whole, err := l.replayBefore(ctx, id, end)
		if err != nil {
			return nil, err
		}
		oc = olderCache{id: id, end: end, items: items}
		if whole {
			// a replay cut short (a slow link, a Hub slow to answer) is
			// not kept: the next page reads again rather than find none
			l.mu.Lock()
			l.older = oc
			l.mu.Unlock()
		}
	}
	var out []Item
	for _, it := range oc.items {
		if n := itemSeq(it.ID); n >= 0 && n < end {
			out = append(out, it)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// replayBefore folds a session's events until its items reach i<end>,
// and returns the items shown before it.
func (l *Live) replayBefore(ctx context.Context, id string, end int) (items []Item, whole bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ch, backlog, err := l.agentd.EventsFrom(ctx, id, 0)
	if err != nil {
		return nil, false, err
	}
	c := newConversation()
	c.Unbounded()
	idle := time.NewTimer(2 * time.Second)
	defer idle.Stop()
read:
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				break read
			}
			c.Apply(e, func(h string) string { return l.fileURL("att:" + h) })
			if c.NextID() >= end || backlog >= 0 && e.Seq >= backlog {
				whole = true
				break read // the replay has reached the window, or all there is
			}
			if backlog < 0 {
				// a Hub that does not say where its log ends: a quiet
				// stream is taken as at its end
				idle.Reset(300 * time.Millisecond)
			}
		case <-idle.C:
			if backlog >= 0 {
				continue // a slow link: the backlog's end is still to come
			}
			break read
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	}
	var out []Item
	for _, it := range c.Items() {
		if n := itemSeq(it.ID); n >= 0 && n < end && it.Kind != hiddenItem {
			out = append(out, it)
		}
	}
	return out, whole, nil
}

// setView puts a folded conversation's view in the detail, copied: the
// fold goes on.
func (d *SessionDetail) setView(v convfold.View) {
	d.Items = v.Items
	d.Plan = append([]PlanEntry(nil), v.Plan...)
	d.Files = v.Files
	d.Commands = append([]Command(nil), v.Commands...)
	d.Models = append([]ModelOption(nil), v.Models...)
	d.Options = append([]ConfigOption(nil), v.Options...)
	d.Modes, d.AgentMode = append([]ModeOption(nil), v.Modes...), v.AgentMode
	d.Queue = append([]QueuedPrompt(nil), v.Queue...)
	d.QueuePaused, d.Steer = v.Paused, v.Steer
	d.Tasks = append([]BackgroundTask(nil), v.Tasks...)
	if v.Goal != nil {
		g := *v.Goal
		d.Goal = &g
	}
	if v.SignIn != nil {
		h := *v.SignIn
		d.SignIn = &h
	}
	if v.Allow != nil {
		a := *v.Allow
		d.Allowance = &a
	}
	d.Busy = v.Busy
}
