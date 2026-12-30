package sample

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/app/client"
)

type mockState struct {
	ws       client.Workspace
	sessions map[string]*client.SessionDetail
	rules    []client.ApprovalRule
	wfSpecs  map[string]client.WorkflowSpec // what each workflow starts (workflows.go)
	// autoRules and autoRuns are the rules and their runs (autorules.go).
	autoRules []client.AutoRule
	autoRuns  []client.AutoRuleRun
	ownOut    map[string]client.Account // own logins' accounts while kept out, by id (ownlogin.go)
	zone      string                    // 我的时区 (zone.go)
	reports   []client.Report           // the report page's (reports.go), made when first read
}

// Mock is a sample workspace that moves: agents' activity changes, quotas
// fill, answers and messages take effect, new tasks start.
type Mock struct {
	mu       sync.Mutex
	st       *mockState
	undo     *mockUndo        // the routing setup before the last import (routing.go)
	lan      *client.PoolLend // the sample's pool shared on the local network (poollend.go)
	subsMu   sync.Mutex       // independent of workspace mutations that notify subscribers
	subs     map[chan client.Change]struct{}
	tell     map[int]func(client.Change) // TellChanges
	nextTell int
	closed   chan struct{}
	once     sync.Once
	tick     int
	// turns are the sessions with a turn of the mock's own running; a
	// message sent to one waits in its queue (queued holds what to send).
	turns  map[string]bool
	seen   map[string]bool // conversations the person opened since their agent stopped (SeeSession)
	queued map[string]client.PromptInput
	nq     int
	// gen counts a session's turns: a turn that was stopped finds another
	// number when its time is up, and ends without a word.
	gen map[string]int
	// goalImages counts the pictures each session's goal was set with.
	goalImages map[string]int
	// idle is the sample's idle stop once set (minutes).
	idle *int
	// autoMerge, autoClean are the sample's Hub-wide switches once set
	// (automerge.go); both are on until then, as on the Hub.
	autoMerge, autoClean *bool
	// Speed scales the mock's pace; tests set it high.
	delay time.Duration
	// sides are the sessions' side threads, by session (side.go).
	sides map[string]*client.SideThread
	// Domain 4 & 5 sample state (domain45.go).
	shares    []client.Publication
	events    []client.Deadline
	dlvEvents map[string]string
	memories  map[string]string
	// cat is the sample catalog's state (catalog.go).
	cat *mockCatalog
}

// New makes the sample workspace. animate starts its clock.
func New(animate bool) *Mock {
	m := &Mock{st: seed(time.Now()), subs: map[chan client.Change]struct{}{}, closed: make(chan struct{}), turns: map[string]bool{}, queued: map[string]client.PromptInput{}, gen: map[string]int{}, delay: 1500 * time.Millisecond}
	seedWorkflows(m.st, time.Now())
	seedAutoRules(m.st, time.Now())
	seedAdvisor(m.st, time.Now())     // a team with an advisor (advisor.go)
	mockMany(m.st, time.Now())        // PADDOCK_MOCK_AGENTS=N: a crowd, for the board
	mockMachines(m.st, time.Now())    // PADDOCK_MOCK_MACHINES=1: a team across three machines, for the board
	m.seedSecretaryLocked(time.Now()) // PADDOCK_MOCK_SECRETARY=1: the secretary on, with its exchange (secretary.go)
	now := time.Now().UTC().Truncate(time.Minute)
	m.events = []client.Deadline{
		{
			ID: "ev-passkey", ProjectID: "web", Title: "Passkey sign-in release",
			Description: "Ship WebAuthn handlers and sign-in form.", DeliverableSpec: "Tested PR + login screenshot",
			StartPolicy: "now", DeadlineAt: now.Add(4 * time.Hour), PlannedStart: now.Add(-1 * time.Hour),
			BufferMinutes: 60, Status: "running", TeamID: "t-passkey", TaskID: "t-passkey",
			EstimatedMinutes: 120, Created: now.Add(-2 * time.Hour), Updated: now,
		},
		{
			ID: "ev-pricing", ProjectID: "web", Title: "Pricing variants review",
			Description: "Compare three pricing layouts and pick one.", DeliverableSpec: "Comparison deck",
			StartPolicy: "when_quota", DeadlineAt: now.Add(28 * time.Hour), PlannedStart: now.Add(2 * time.Hour),
			BufferMinutes: 60, Status: "pending", TeamID: "t-pricing", TaskID: "t-pricing",
			EstimatedMinutes: 90, Created: now.Add(-3 * time.Hour), Updated: now,
		},
		{
			ID: "ev-quota-doc", ProjectID: "paddock", Title: "Quota window write-up",
			Description: "Document 5h and weekly pool window rules.", DeliverableSpec: "docs/QUOTAS.md update",
			StartPolicy: "before_deadline", DeadlineAt: now.Add(52 * time.Hour), PlannedStart: now.Add(6 * time.Hour),
			BufferMinutes: 90, Status: "at_risk", RiskReason: "insufficient_quota: weekly window low",
			EstimatedMinutes: 60, Created: now.Add(-4 * time.Hour), Updated: now,
		},
	}
	m.memories = map[string]string{
		"web":     "# Paddock\n- Keep single source of truth across desktop and phone.\n- Run go vet and go test -short before handing off.\n",
		"paddock": "# Research\n- Track quota reset timestamps in UTC.\n",
	}
	client.ZhAll(&m.st.ws)
	client.ZhAll(&m.st.sessions)
	client.ZhAll(&m.st.rules)
	client.ZhAll(&m.st.wfSpecs)
	client.ZhAll(&m.st.autoRules)
	client.ZhAll(&m.st.autoRuns)
	if animate {
		go m.run()
	}
	return m
}

// SetTurnTime sets how long the sample's turns take (1.5 s as it starts):
// a test that acts while a turn runs makes it long, so that a slow
// machine does not end the turn under it.
func (m *Mock) SetTurnTime(d time.Duration) {
	m.mu.Lock()
	m.delay = d
	m.mu.Unlock()
}

func (m *Mock) Kind() string { return "mock" }

func (m *Mock) Close() error {
	m.once.Do(func() { close(m.closed) })
	return nil
}

func (m *Mock) notify(c client.Change) {
	m.subsMu.Lock()
	defer m.subsMu.Unlock()
	for s := range m.subs {
		select {
		case s <- c:
		default:
		}
	}
	for _, fn := range m.tell {
		fn(c)
	}
}

// TellChanges has fn told of each change as it is made (client.ChangeTeller):
// by way of a channel and a goroutine, a view test on a busy machine saw a
// change a frame or two late and failed now and then.
func (m *Mock) TellChanges(fn func(client.Change)) (stop func()) {
	m.subsMu.Lock()
	defer m.subsMu.Unlock()
	m.nextTell++
	id := m.nextTell
	if m.tell == nil {
		m.tell = map[int]func(client.Change){}
	}
	m.tell[id] = fn
	return func() {
		m.subsMu.Lock()
		defer m.subsMu.Unlock()
		delete(m.tell, id)
	}
}

func (m *Mock) Changes(ctx context.Context) <-chan client.Change {
	ch := make(chan client.Change, 32)
	m.subsMu.Lock()
	m.subs[ch] = struct{}{}
	m.subsMu.Unlock()
	go func() {
		select {
		case <-ctx.Done():
		case <-m.closed:
		}
		m.subsMu.Lock()
		delete(m.subs, ch)
		close(ch)
		m.subsMu.Unlock()
	}()
	return ch
}

// clone deep-copies through JSON, so callers never share the state.
func clone[T any](v *T) *T {
	b, _ := json.Marshal(v)
	out := new(T)
	_ = json.Unmarshal(b, out)
	return out
}

func (m *Mock) Workspace(ctx context.Context) (*client.Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nameAgentsLocked() // new agents get their role names (names.go)
	m.st.ws.Updated = time.Now().UTC()
	w := clone(&m.st.ws)
	if w.Mask == nil {
		on := true // the sample shows it on (a Hub's is off by default)
		w.Mask = &on
	}
	w.Projects = client.ListedProjects(w) // projects.go: as the Hub's
	client.DeriveStates(w)                // oldhub.go: the sample has no snapshot
	w.Approvals = append(w.Approvals, m.proposalItemsLocked(w.Secretary)...)
	w.Attention = slices.DeleteFunc(mockAttention(w), func(it client.AttentionItem) bool { return it.GoesOnceSeen() && m.seen[it.SessionID] }) // attention.go: the Hub's queue, for the sample
	if len(m.events) > 0 {
		w.Events = slices.Clone(m.events)
	}
	w.MyZone = m.mockZone()
	if len(m.dlvEvents) > 0 {
		for i := range w.Deliverables {
			if eid, ok := m.dlvEvents[w.Deliverables[i].ID]; ok {
				w.Deliverables[i].EventID = eid
			}
		}
	}
	for id, d := range m.st.sessions { // the Graph's background tasks (graphkids.go)
		if len(d.Tasks) > 0 {
			if w.BgTasks == nil {
				w.BgTasks = map[string][]client.BackgroundTask{}
			}
			w.BgTasks[id] = append([]client.BackgroundTask(nil), d.Tasks...)
		}
	}
	return w, nil
}

// SetProjectFolder marks a sample project's folder as a Hub's session
// list tells it: "gone" (deleted), "away" (its disk not connected) or ""
// (there).
func (m *Mock) SetProjectFolder(id, state string) {
	m.mu.Lock()
	for i := range m.st.ws.Projects {
		if m.st.ws.Projects[i].ID == id {
			m.st.ws.Projects[i].Gone, m.st.ws.Projects[i].Away = state == "gone", state == "away"
		}
	}
	m.changedLocked()
	m.mu.Unlock()
}

// SetRelayBusy has the sample Hub reached through its relay, and the
// relay's room past its daily share of messages (HubInfo.RelayLimit).
func (m *Mock) SetRelayBusy(on bool) {
	m.mu.Lock()
	m.st.ws.Hub.RelayLimit = on
	if on {
		m.st.ws.Hub.Link = "relay"
	}
	m.changedLocked()
	m.mu.Unlock()
}

// SetReport gives a sample agent a last report (its status, and its
// words to the agent it works under) and what became of its branch
// (merge, nil for nothing yet), as a Hub's team status tells them.
func (m *Mock) SetReport(id, status, text string, merge *client.MemberMerge) {
	m.mu.Lock()
	if a := m.agentLocked(id); a != nil {
		a.ReportStatus, a.Merge = status, merge
		if text != "" {
			to := a.ParentID
			if to == "" {
				to = "you"
			}
			m.st.ws.Messages = append(m.st.ws.Messages, client.TeamMessage{ID: "rep-" + id, TaskID: a.TaskID, From: id, To: to, Text: text, Time: time.Now().UTC()})
		}
	}
	m.changedLocked()
	m.mu.Unlock()
}

func (m *Mock) agentLocked(id string) *client.Agent {
	for i := range m.st.ws.Agents {
		if m.st.ws.Agents[i].ID == id {
			return &m.st.ws.Agents[i]
		}
	}
	return nil
}

func (m *Mock) taskLocked(id string) *client.Task {
	for i := range m.st.ws.Tasks {
		if m.st.ws.Tasks[i].ID == id {
			return &m.st.ws.Tasks[i]
		}
	}
	return nil
}

// syncSessionLocked refreshes a session's copy of its agent, task and team.
func (m *Mock) syncSessionLocked(d *client.SessionDetail) {
	if a := m.agentLocked(d.Agent.ID); a != nil {
		d.Agent = *a
	}
	if t := m.taskLocked(d.Agent.TaskID); t != nil {
		d.Task = *t
	}
	if d.Options == nil {
		d.Options = mockOptions(d.Agent.Program, d.Agent.Effort)
	}
	d.Team = d.Team[:0]
	for _, o := range m.st.ws.Agents {
		if o.TaskID == d.Agent.TaskID {
			d.Team = append(d.Team, o)
		}
	}
}

func (m *Mock) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return nil, fmt.Errorf("no session %s", id)
	}
	m.nameAgentsLocked()
	m.syncSessionLocked(d)
	d.Steer = mockSteers(d.Agent.Program)
	out := clone(d)
	out.Agent.Worktree = strings.HasPrefix(out.Agent.Branch, "paddock/") // the sample's own worktrees
	if u, ok := mockPoolUse[id]; ok && out.Account == "" {
		out.Account, out.PoolUse = u.Account, []client.PoolUse{u}
	}
	if id == "a-backend" && (m.st.ws.Mask == nil || *m.st.ws.Mask) {
		out.Masked = 2 // the sample's backend read a .env with two keys
	}
	return out, nil
}

// mockPoolUse is what the sample's pooled sessions used of their account.
var mockPoolUse = map[string]client.PoolUse{
	"a-lead": {Account: "claude · Claude Max", Requests: 214, TokensIn: 3_100_000, TokensOut: 182_000, CostUSD: 14.6,
		Windows: []client.WindowShare{{Kind: "5h", Used: 81, Share: 23, ResetAt: time.Now().Add(41 * time.Minute)}, {Kind: "week", Used: 54, Share: 4.2}}},
	"a-backend": {Account: "codex · ChatGPT Pro", Requests: 96, TokensIn: 1_400_000, TokensOut: 88_000,
		Windows: []client.WindowShare{{Kind: "5h", Used: 62, Share: 11}}},
}

// mockSteers: the sample's Claude Code and Codex take a message for the
// turn that runs, as the real ones do; the others read between turns.
func mockSteers(program string) bool { return program == "claude" || program == "codex" }

func (m *Mock) Diff(ctx context.Context, id string, n int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return "", fmt.Errorf("no session %s", id)
	}
	var sb strings.Builder
	for _, it := range d.Items {
		if it.Tool != nil && it.Tool.Diff != "" {
			sb.WriteString(it.Tool.Diff)
		}
	}
	if sb.Len() == 0 {
		for _, f := range d.Files {
			fmt.Fprintf(&sb, "--- a/%s\n+++ b/%s\n@@ -1,3 +1,%d @@\n // %s\n+// … %d lines added since checkpoint %d\n", f.Path, f.Path, 3+f.Added, f.Path, f.Added, n)
		}
	}
	return sb.String(), nil
}

func (m *Mock) addItemLocked(id string, it client.Item) {
	d := m.st.sessions[id]
	if d == nil {
		return
	}
	it.ID = fmt.Sprintf("%s-x%d", id, len(d.Items)+1)
	if it.Time.IsZero() {
		it.Time = time.Now().UTC()
	}
	d.Items = append(d.Items, it)
}

func (m *Mock) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	steers := mockSteers(m.programLocked(id))
	switch {
	case !m.turns[id]:
		// Idle: it runs now, and a paused queue goes on behind it.
		d.QueuePaused = false
		m.startTurnLocked(id, d, in)
	case in.Delivery == client.DeliverSteer && steers:
		m.steerLocked(id, in)
	case in.Delivery == client.DeliverInterrupt:
		m.stopTurnLocked(id, d)
		m.startTurnLocked(id, d, in)
	default:
		m.nq++
		q := client.QueuedPrompt{ID: fmt.Sprintf("%s-q%d", id, m.nq), Text: in.Text, Images: len(in.Images), Files: len(in.Files), Time: time.Now().UTC()}
		if in.Delivery == client.DeliverSteer { // an agent that cannot steer runs it next
			d.Queue = append([]client.QueuedPrompt{q}, d.Queue...)
		} else {
			d.Queue = append(d.Queue, q)
		}
		m.queued[q.ID] = in
		m.notify(client.Change{Kind: "session", SessionID: id})
	}
	return nil
}

func (m *Mock) programLocked(id string) string {
	if a := m.agentLocked(id); a != nil {
		return a.Program
	}
	return ""
}

// steerLocked shows a message the running turn takes: it is in the
// conversation at once, marked, and no turn of its own follows.
func (m *Mock) steerLocked(id string, in client.PromptInput) {
	m.addItemLocked(id, m.userItem(in, true))
	m.notify(client.Change{Kind: "session", SessionID: id})
}

// stopTurnLocked ends the running turn where it is.
func (m *Mock) stopTurnLocked(id string, d *client.SessionDetail) {
	if !m.turns[id] {
		return
	}
	m.gen[id]++
	delete(m.turns, id)
	d.Busy = false
	m.addItemLocked(id, client.Item{Kind: "notice", Text: client.Zh("Turn cancelled")})
}

// nextLocked starts the first waiting message, unless the queue is paused.
func (m *Mock) nextLocked(id string, d *client.SessionDetail) {
	if len(d.Queue) == 0 {
		d.QueuePaused = false
	}
	if m.turns[id] || d.QueuePaused || len(d.Queue) == 0 {
		return
	}
	q := d.Queue[0]
	d.Queue = slices.Delete(d.Queue, 0, 1)
	next := m.queued[q.ID]
	delete(m.queued, q.ID)
	m.startTurnLocked(id, d, next)
}

// SendQueued sends a waiting message now: steered into the running turn
// when the agent can, else the turn stops and it runs next.
func (m *Mock) SendQueued(ctx context.Context, id, qid, delivery string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	i := slices.IndexFunc(d.Queue, func(q client.QueuedPrompt) bool { return q.ID == qid })
	if i < 0 {
		return fmt.Errorf("no queued prompt %s", qid)
	}
	can := mockSteers(m.programLocked(id)) && m.turns[id]
	if delivery == "" {
		delivery = client.DeliverInterrupt
		if can {
			delivery = client.DeliverSteer
		}
	}
	in := m.queued[qid]
	switch {
	case delivery == client.DeliverSteer && can:
		d.Queue = slices.Delete(d.Queue, i, i+1)
		delete(m.queued, qid)
		m.steerLocked(id, in)
	case delivery == client.DeliverSteer || delivery == client.DeliverInterrupt:
		q := d.Queue[i]
		d.Queue = append([]client.QueuedPrompt{q}, slices.Delete(d.Queue, i, i+1)...)
		d.QueuePaused = false
		if delivery == client.DeliverInterrupt {
			m.stopTurnLocked(id, d)
		}
		m.nextLocked(id, d)
	default:
		return fmt.Errorf("unknown delivery %q", delivery)
	}
	m.notify(client.Change{Kind: "session", SessionID: id})
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

// MoveQueued moves a waiting message to position to.
func (m *Mock) MoveQueued(ctx context.Context, id, qid string, to int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	i := slices.IndexFunc(d.Queue, func(q client.QueuedPrompt) bool { return q.ID == qid })
	if i < 0 {
		return fmt.Errorf("no queued prompt %s", qid)
	}
	q := d.Queue[i]
	rest := slices.Delete(slices.Clone(d.Queue), i, i+1)
	d.Queue = slices.Insert(rest, max(0, min(to, len(rest))), q)
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}

// ResumeQueue lets a paused queue go on.
func (m *Mock) ResumeQueue(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	d.QueuePaused, d.SignIn = false, nil
	m.nextLocked(id, d)
	m.notify(client.Change{Kind: "session", SessionID: id})
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

// userItem is the conversation's entry for a message sent.
func (m *Mock) userItem(in client.PromptInput, steered bool) client.Item {
	it := client.Item{Kind: "user", Text: in.Text, Steered: steered}
	for i, im := range in.Images {
		it.Images = append(it.Images, client.Attachment{Mime: im.Mime, URL: "data:" + im.Mime + ";base64," + im.Data, Hash: fmt.Sprintf("pasted-%d", i)})
	}
	for _, f := range in.Files {
		it.Files = append(it.Files, f.Name)
	}
	it.Files = append(it.Files, in.Paths...)
	return it
}

// Unqueue takes a waiting message back.
func (m *Mock) Unqueue(ctx context.Context, id, qid string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	i := slices.IndexFunc(d.Queue, func(q client.QueuedPrompt) bool { return q.ID == qid })
	if i < 0 {
		return fmt.Errorf("no queued prompt %s", qid)
	}
	d.Queue = slices.Delete(d.Queue, i, i+1)
	delete(m.queued, qid)
	if len(d.Queue) == 0 {
		d.QueuePaused = false
	}
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}

// startTurnLocked shows the message and runs a turn on it; when the turn
// ends, the next queued message goes.
func (m *Mock) startTurnLocked(id string, d *client.SessionDetail, in client.PromptInput) {
	m.turns[id] = true
	m.gen[id]++
	gen := m.gen[id]
	m.addItemLocked(id, m.userItem(in, false))
	d.Busy = true
	if a := m.agentLocked(id); a != nil {
		a.Status, a.Activity, a.Turns = client.StatusRunning, client.Zh("Reading your message"), a.Turns+1
	}
	m.notify(client.Change{Kind: "session", SessionID: id})
	m.notify(client.Change{Kind: "workspace"})

	go func() {
		select {
		case <-time.After(m.delay):
		case <-m.closed:
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.gen[id] != gen {
			return // stopped meanwhile
		}
		if id == MockSecretaryID {
			m.secretaryReplyLocked(id, in.Text) // secretary.go
		} else if !m.mockCommandLocked(id, d, in.Text) { // Codex's /review and /goal (background.go)
			reply := client.Zh("Got it. I'll fold that in and report back on the team channel.")
			if len(in.Images) > 0 {
				reply = fmt.Sprintf("Thanks for the screenshot%s. I can see the layout; adjusting the spacing to match it.", plural(len(in.Images)))
			}
			m.addItemLocked(id, client.Item{Kind: "thought", Text: client.Zh("The user added context mid-task; adjust without restarting the plan."), Duration: 3})
			m.addItemLocked(id, client.Item{Kind: "agent", Text: reply})
		}
		d.Busy = false
		if a := m.agentLocked(id); a != nil {
			a.Activity = client.Zh("Applying your note")
		}
		delete(m.turns, id)
		m.nextLocked(id, d)
		m.notify(client.Change{Kind: "session", SessionID: id})
		m.notify(client.Change{Kind: "workspace"})
	}()
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (m *Mock) Answer(ctx context.Context, approvalID, decision string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	sid, err := m.answerLocked(approvalID, decision, "")
	if err != nil {
		return err
	}
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: sid})
	return nil
}

// answerLocked takes an approval off the queue and lets its session go on;
// a reason for a rejection goes into the conversation for the agent.
func (m *Mock) answerLocked(approvalID, decision, reason string) (string, error) {
	i := slices.IndexFunc(m.st.ws.Approvals, func(a client.Approval) bool { return a.ID == approvalID })
	if i < 0 {
		return "", fmt.Errorf("no pending approval %s", approvalID)
	}
	ap := m.st.ws.Approvals[i]
	m.st.ws.Approvals = slices.Delete(m.st.ws.Approvals, i, i+1)
	for _, o := range ap.Options {
		if o.ID == decision {
			decision = o.Kind
		}
	}
	allowed := strings.HasPrefix(decision, "allow") || decision == "always"
	if ap.Kind == "workflow_limit" {
		m.continueLoopLocked(ap, allowed)
		return ap.SessionID, nil
	}
	verdict := "denied"
	if allowed {
		verdict = "allowed"
		if decision == "always" || decision == "allow_always" {
			verdict = "always allowed"
		}
		if ap.Kind == "mode" {
			if a := m.agentLocked(ap.SessionID); a != nil {
				a.Mode = ap.Mode
				a.ModeUntil = time.Time{}
				if ap.Minutes > 0 {
					a.ModeUntil = time.Now().Add(time.Duration(ap.Minutes) * time.Minute).UTC().Truncate(time.Second)
				}
			}
		}
	} else if reason != "" {
		verdict += ": " + reason
	}
	if ap.Kind == "question" {
		allowed, verdict = true, "answered"
		if strings.HasPrefix(decision, "reject") {
			verdict = "skipped"
		}
	}
	if d := m.st.sessions[ap.SessionID]; d != nil {
		for j := range d.Items {
			if d.Items[j].Approval == approvalID {
				d.Items[j].Approval = ""
				d.Items[j].Text += " · " + verdict
				if d.Items[j].Tool != nil {
					d.Items[j].Tool.Status = map[bool]string{true: "completed", false: "failed"}[allowed]
				}
			}
		}
	}
	if a := m.agentLocked(ap.SessionID); a != nil {
		pending := slices.ContainsFunc(m.st.ws.Approvals, func(o client.Approval) bool { return o.SessionID == a.ID })
		if !pending {
			a.Status = client.StatusRunning
			if allowed {
				a.Activity = client.Zh("Continuing: ") + ap.Title
			} else {
				a.Activity = client.Zh("Finding another way (denied: ") + ap.Title + client.Zh(")")
			}
		}
	}
	return ap.SessionID, nil
}

// recomputeTasksLocked derives each task's status from its agents.
func (m *Mock) recomputeTasksLocked() {
	for i := range m.st.ws.Tasks {
		t := &m.st.ws.Tasks[i]
		if t.Status == client.StatusDone || t.Status == client.StatusQueued {
			continue
		}
		st := client.StatusIdle
		for _, a := range m.st.ws.Agents {
			if a.TaskID != t.ID {
				continue
			}
			switch {
			case a.Status == client.StatusWaiting:
				st = client.StatusWaiting
			case a.Status == client.StatusRunning && st != client.StatusWaiting:
				st = client.StatusRunning
			}
		}
		t.Status = st
	}
}

func (m *Mock) CreateTask(ctx context.Context, nt client.NewTask) (*client.Task, error) {
	if len(nt.Members) == 0 {
		return nil, fmt.Errorf("a task needs at least one agent")
	}
	// A single agent may start with no prompt: idle, for the person to talk
	// to, called after the project until its first message names it.
	quiet := strings.TrimSpace(nt.Prompt) == "" && len(nt.Members) == 1
	if strings.TrimSpace(nt.Prompt) == "" && !quiet {
		return nil, fmt.Errorf("describe the task")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	id := fmt.Sprintf("t-new%d", len(m.st.ws.Tasks)+1)
	title := nt.Title
	if title == "" {
		title = firstLine(nt.Prompt, 60)
	}
	proj := "web"
	projName := ""
	for _, p := range m.st.ws.Projects {
		if p.Path == nt.ProjectPath || p.ID == nt.ProjectPath {
			proj, projName = p.ID, p.Name
		}
	}
	if title == "" {
		title = nonEmpty(projName, filepath.Base(nt.ProjectPath))
	}
	t := client.Task{ID: id, ProjectID: proj, Title: title, Status: client.StatusStarting, Branch: "paddock/" + slug(title), Template: nt.Template, Created: now, Updated: now}
	names := map[string]string{"claude": "Claude Code", "codex": "Codex", "antigravity": "Antigravity CLI", "opencode": "OpenCode", "kimi": "Kimi CLI", "qwen": "Qwen Code", "gemini": "Gemini CLI"}
	icons := map[string]string{"claude": "claudecode", "codex": "codex", "antigravity": "antigravity", "opencode": "opencode", "kimi": "kimi", "qwen": "qwen", "gemini": "geminicli"}
	leadID := ""
	for i, mem := range nt.Members {
		aid := fmt.Sprintf("%s-a%d", id, i+1)
		role := mem.Role
		if role == "" {
			role = client.RoleWorker
			if i == 0 {
				role = client.RoleLead
			}
		}
		parent := ""
		if i > 0 {
			parent = leadID
		} else {
			leadID = aid
		}
		name := map[client.Role]string{client.RoleLead: client.Zh("Lead"), client.RoleWorker: fmt.Sprintf("Worker %d", i), client.RoleReviewer: client.Zh("Reviewer")}[role]
		source := ""
		if n := strings.TrimSpace(mem.Name); n != "" {
			name, source = n, "user"
		}
		if nt.Template == "lead-workers" && i > 0 {
			// As the daemon does: only the lead starts; the others are the
			// team's roster, which the lead starts when it delegates.
			t.Planned = append(t.Planned, client.PlannedMember{Name: name, Role: string(role), Program: mem.Program,
				ProgramName: nonEmpty(names[mem.Program], mem.Program), Icon: nonEmpty(icons[mem.Program], mem.Program), Model: mem.Model})
			continue
		}
		a := client.Agent{ID: aid, TaskID: id, ParentID: parent, Name: name, NameSource: source, Role: role, Program: mem.Program, ProgramName: nonEmpty(names[mem.Program], mem.Program),
			Icon: nonEmpty(icons[mem.Program], mem.Program), Model: mem.Model, ModelIcon: client.IconFor(mem.Model), Device: nonEmpty(mem.Device, "Studio Mac"),
			Status: client.StatusStarting, Activity: client.Zh("Starting in a new worktree"), Branch: t.Branch, Started: now, Updated: now,
			Timeline: []client.Span{{Start: now, Kind: "think", Label: "Start"}}, Mode: nonEmpty(client.PermMode(mem.Mode), "ask")}
		if quiet {
			a.Status, a.Activity = client.StatusIdle, ""
		}
		m.st.ws.Agents = append(m.st.ws.Agents, a)
		d := &client.SessionDetail{Agent: a, Task: t, Models: []client.ModelOption{{Value: a.Model, Name: a.Model}}}
		text := nt.Prompt
		if i > 0 {
			text = fmt.Sprintf("From Lead: you are %s on \"%s\".", strings.ToLower(name), title)
		}
		it := client.Item{ID: aid + "-1", Kind: "user", Time: now, Text: text}
		if i == 0 {
			for _, im := range nt.Images {
				it.Images = append(it.Images, client.Attachment{Mime: im.Mime, URL: "data:" + im.Mime + ";base64," + im.Data})
			}
		}
		d.Items = []client.Item{it}
		d.Busy = !quiet
		if quiet {
			d.Items = nil
		}
		m.st.sessions[aid] = d
	}
	t.Lead = leadID
	if quiet {
		t.Status = client.StatusIdle
	}
	if nt.Advisor != nil || nt.Template == client.TemplateAdvised {
		spec := client.DefaultAdvisorSpec()
		if nt.Advisor != nil {
			spec = *nt.Advisor
		}
		m.addAdvisorLocked(&t, spec, now)
	}
	if r := nt.Review; r != nil && !r.By.Self {
		t.Reviews = []client.ReviewRule{{By: r.By.Session, Program: r.By.Program, Model: r.By.Model, Rounds: max(r.Rounds, 1)}}
	}
	m.st.ws.Tasks = append([]client.Task{t}, m.st.ws.Tasks...)
	m.notify(client.Change{Kind: "workspace"})
	if quiet {
		return &t, nil
	}
	go func() {
		select {
		case <-time.After(m.delay):
		case <-m.closed:
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		for i := range m.st.ws.Agents {
			a := &m.st.ws.Agents[i]
			if a.TaskID == id {
				a.Status, a.Activity = client.StatusRunning, client.Zh("Reading the codebase")
			}
		}
		if tt := m.taskLocked(id); tt != nil {
			tt.Status, tt.Progress = client.StatusRunning, 0.05
		}
		m.addItemLocked(leadID, client.Item{Kind: "thought", Text: client.Zh("Start by reading the project layout and the files the task names."), Duration: 4})
		m.notify(client.Change{Kind: "workspace"})
		m.notify(client.Change{Kind: "session", SessionID: leadID})
	}()
	return &t, nil
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 32 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "task"
	}
	return out
}

func (m *Mock) Control(ctx context.Context, id, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return fmt.Errorf("no session %s", id)
	}
	switch action {
	case "cancel":
		// The user's Stop: the turn ends, what waited stays, paused.
		a.Status, a.Activity = client.StatusIdle, client.Zh("Turn cancelled")
		if d := m.st.sessions[id]; d != nil {
			m.gen[id]++
			delete(m.turns, id)
			d.QueuePaused = len(d.Queue) > 0
		}
	case "stop":
		a.Status, a.Activity = client.StatusStopped, "Stopped"
	case "resume":
		a.Status, a.Activity, a.Asleep = client.StatusRunning, "Resumed", false
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	if d := m.st.sessions[id]; d != nil {
		d.Busy = a.Status == client.StatusRunning
		if action == "cancel" { // as agentd's stopped turn folds (fold.go)
			m.addItemLocked(id, client.Item{Kind: "notice", Text: client.Zh("Stopped"), Note: &client.Note{Kind: "stopped", Severity: "info", Title: "Stopped"}})
		} else {
			m.addItemLocked(id, client.Item{Kind: "notice", Text: a.Activity})
		}
	}
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}

func (m *Mock) Restore(ctx context.Context, id string, n int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[id]
	if d == nil {
		return fmt.Errorf("no session %s", id)
	}
	m.addItemLocked(id, client.Item{Kind: "checkpoint", Text: fmt.Sprintf("Restored checkpoint %d (backup saved as checkpoint %d)", n, len(d.Checkpoints)+1)})
	d.Checkpoints = append(d.Checkpoints, client.Checkpoint{N: len(d.Checkpoints) + 1, Time: time.Now().UTC(), Message: fmt.Sprintf("backup before restoring %d", n)})
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}

func (m *Mock) File(ctx context.Context, ref string) (string, []byte, error) {
	id := strings.TrimPrefix(strings.TrimPrefix(ref, "dlv:"), "att:")
	if i := strings.LastIndexByte(id, '@'); i > 0 {
		id = id[:i] // an older version: the sample keeps one picture
	}
	b := mockFile(id)
	if b == nil {
		return "", nil, fmt.Errorf("no file %s", ref)
	}
	return mockMime(id), b, nil
}

// run moves the sample along: activity, quotas, timelines.
func (m *Mock) run() {
	t := time.NewTicker(4 * time.Second)
	defer t.Stop()
	activities := map[string][]string{
		"a-lead":      {client.Zh("Reviewing Backend's WebAuthn handlers"), client.Zh("Reading internal/auth/passkey_test.go"), client.Zh("Checking challenge expiry paths"), client.Zh("Writing review notes for Backend")},
		"a-tests":     {"go test ./internal/auth/...", client.Zh("Running 48 tests (31 passed)"), client.Zh("Re-running TestFinishLoginExpired")},
		"a-pv-claude": {client.Zh("Comparing the three variants"), client.Zh("Merging B's table with A's FAQ"), client.Zh("Checking contrast in dark mode")},
	}
	for {
		select {
		case <-m.closed:
			return
		case <-t.C:
		}
		m.mu.Lock()
		m.tick++
		now := time.Now().UTC()
		for i := range m.st.ws.Agents {
			a := &m.st.ws.Agents[i]
			if !a.ModeUntil.IsZero() && now.After(a.ModeUntil) {
				a.Mode, a.ModeUntil = "ask", time.Time{} // a time-boxed bypass ends
			}
			if a.Status != client.StatusRunning {
				continue
			}
			if acts := activities[a.ID]; len(acts) > 0 {
				a.Activity = acts[m.tick%len(acts)]
			}
			a.TokensIn += 1800
			a.TokensOut += 140
			a.Updated = now
		}
		for i := range m.st.ws.Accounts {
			for j := range m.st.ws.Accounts[i].Windows {
				w := &m.st.ws.Accounts[i].Windows[j]
				if w.Kind == "5h" && w.UsedPercent < 99 && m.tick%3 == 0 {
					w.UsedPercent += 0.5
				}
			}
		}
		for i := range m.st.ws.Tasks {
			t := &m.st.ws.Tasks[i]
			if t.Status == client.StatusRunning && t.Progress < 0.95 {
				t.Progress += 0.005
			}
		}
		if m.tick%2 == 0 {
			m.st.ws.RouteLog = append([]client.RouteEntry{{Time: now, Model: "group/coding → gpt-6.2-sol", Group: "coding", Account: "codex · ChatGPT Pro", Icon: "openai",
				Reason: "session sticky (prompt cache)", Status: 200, Latency: 1200 + m.tick%7*90, Session: "a-backend", Provider: "codex",
				Upstream: "gpt-6.2-sol", AccountID: "pro", Tokens: 31_000, CostUSD: 0.12}}, m.st.ws.RouteLog...)
			stepFlow(m.st.ws.Flow, 5, now)
			if len(m.st.ws.RouteLog) > 40 {
				m.st.ws.RouteLog = m.st.ws.RouteLog[:40]
			}
		}
		m.stepWorkflowsLocked(now)
		m.notify(client.Change{Kind: "workspace"})
		m.mu.Unlock()
	}
}
