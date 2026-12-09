package client

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/netproxy"
)

// Live is this machine's (or, with a custom HTTP client, a remote Hub's)
// gateway and agentd.
type Live struct {
	kind    string
	name    string
	link    func() (string, string)
	paired  func(context.Context) ([]Device, error)
	local   *LocalSignIns
	gateway *Gateway
	agentd  *Agentd
	// FileURL makes the URL a page loads an attachment from.
	fileURL func(ref string) string

	mu       sync.Mutex
	convs    map[string]*liveConv
	subs     map[chan Change]struct{}
	lastHash [32]byte
	// seen is the last workspace read while the Hub answered: shown,
	// marked unreachable, while it does not.
	seen *Workspace
	// kick wakes the workspace watcher early (a session's status
	// changed, an approval came or went).
	kick   chan struct{}
	closed chan struct{}
	once   sync.Once
	// archived is which sessions are archived (live_convs.go).
	archived archivedSet
	// hubSelf asks the Hub its release; the answer is kept a minute.
	hubSelf            func(ctx context.Context) (string, string, error)
	selfMu             sync.Mutex
	selfRel, selfBuild string
	selfAt             time.Time
}

// hubRelease is the Paddock release the Hub runs and what hosts it, asked
// at most once a minute ("" when unknown).
func (l *Live) hubRelease(ctx context.Context) (release, build string) {
	if l.hubSelf == nil {
		return "", ""
	}
	l.selfMu.Lock()
	defer l.selfMu.Unlock()
	if !l.selfAt.IsZero() && time.Since(l.selfAt) < time.Minute {
		return l.selfRel, l.selfBuild
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, b, err := l.hubSelf(rctx)
	if err != nil {
		return l.selfRel, l.selfBuild // asked again next time
	}
	l.selfRel, l.selfBuild, l.selfAt = r, b, time.Now()
	return r, b
}

type liveConv struct {
	conv   *conversation
	cancel context.CancelFunc
	used   time.Time
}

// LiveOptions configure Live.
type LiveOptions struct {
	Gateway string // base URL, DefaultGateway when empty
	Agentd  string // base URL, DefaultAgentd when empty
	// HTTP carries the requests: a plain client for this machine, or one
	// whose transport goes through the relay to a remote Hub.
	HTTP *http.Client
	// FileURL makes page URLs for attachments ("att:<hash>").
	FileURL func(ref string) string
	// Kind names the source, "live" by default.
	Kind string
	// Link reports how the Hub is reached (local, lan, private, direct,
	// relay; "" while disconnected) and this device's permission there.
	Link func() (route, perm string)
	// Paired lists the devices paired with the Hub, for Devices.
	Paired func(ctx context.Context) ([]Device, error)
	// Name is the Hub's name; this machine's when empty.
	Name string
	// Local is this computer's agent sign-ins, offered to a Hub it is
	// joined to (poolshare.go).
	Local *LocalSignIns
	// HubSelf says the Paddock release the Hub runs and what hosts it
	// ("app" or "cli"); nil, or "" release, when unknown.
	HubSelf func(ctx context.Context) (release, build string, err error)
}

// NewLive makes a Live source and starts watching for changes.
func NewLive(o LiveOptions) *Live {
	if o.Gateway == "" {
		o.Gateway = DefaultGateway
	}
	if o.Agentd == "" {
		o.Agentd = DefaultAgentd
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Transport: netproxy.Local.Transport, Timeout: 10 * time.Second} // the Hub: never through a proxy
	}
	if o.FileURL == nil {
		o.FileURL = func(ref string) string { return ref }
	}
	if o.Kind == "" {
		o.Kind = "live"
	}
	l := &Live{kind: o.Kind, name: o.Name, link: o.Link, paired: o.Paired, local: o.Local, hubSelf: o.HubSelf, gateway: &Gateway{Base: o.Gateway, HTTP: o.HTTP}, agentd: &Agentd{Base: o.Agentd, HTTP: o.HTTP},
		fileURL: o.FileURL, convs: map[string]*liveConv{}, subs: map[chan Change]struct{}{}, kick: make(chan struct{}, 1), closed: make(chan struct{})}
	go l.poll()
	return l
}

func (l *Live) Kind() string { return l.kind }

// Close stops watching.
func (l *Live) Close() error {
	l.once.Do(func() {
		close(l.closed)
		l.mu.Lock()
		for _, c := range l.convs {
			c.cancel()
		}
		l.mu.Unlock()
	})
	return nil
}

func (l *Live) notify(ch Change) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for s := range l.subs {
		select {
		case s <- ch:
		default:
		}
	}
}

// Changes delivers changes until ctx ends.
func (l *Live) Changes(ctx context.Context) <-chan Change {
	ch := make(chan Change, 32)
	l.mu.Lock()
	l.subs[ch] = struct{}{}
	l.mu.Unlock()
	go func() {
		select {
		case <-ctx.Done():
		case <-l.closed:
		}
		l.mu.Lock()
		delete(l.subs, ch)
		l.mu.Unlock()
	}()
	return ch
}

// Watch intervals: agentd has no workspace-wide event stream yet, so the
// workspace is re-read on a timer that backs off while nothing changes
// (CONCEPTS.md §13.5: no busy polling, only timers with backoff) and is
// woken early by the session streams and by actions.
const (
	watchMin = 3 * time.Second
	watchMax = 60 * time.Second
	// watchOffline is the longest wait while the Hub does not answer.
	watchOffline = 10 * time.Second
)

// wake re-reads the workspace soon and resets the backoff.
func (l *Live) wake() {
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// poll re-reads the gateway and agentd, on a backing-off timer or when
// woken, and tells of a change when what they return differs.
func (l *Live) poll() {
	wait := watchMin
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case <-l.closed:
			return
		case <-t.C:
		case <-l.kick:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
			wait = watchMin
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		w, err := l.Workspace(ctx)
		cancel()
		if err != nil {
			wait = min(wait*2, watchMax)
			t.Reset(wait)
			continue
		}
		w.Updated = time.Time{}
		b, _ := json.Marshal(w)
		h := sha256.Sum256(b)
		l.mu.Lock()
		changed := h != l.lastHash
		l.lastHash = h
		// Forget conversations no page asked for in a while.
		for id, c := range l.convs {
			if time.Since(c.used) > 10*time.Minute {
				c.cancel()
				delete(l.convs, id)
			}
		}
		l.mu.Unlock()
		if changed {
			wait = watchMin
			l.notify(Change{Kind: "workspace"})
		} else {
			wait = min(wait*2, watchMax)
		}
		if !w.Hub.Online {
			wait = min(wait, watchOffline) // it is noticed soon when it is back
		}
		t.Reset(wait)
	}
}

var hostname = sync.OnceValue(func() string {
	h, _ := os.Hostname()
	h = strings.TrimSuffix(h, ".local")
	if h == "" {
		h = "This Mac"
	}
	return h
})

func mapStatus(s string) Status {
	switch s {
	case "starting":
		return StatusStarting
	case "running":
		return StatusRunning
	case "waiting":
		return StatusWaiting
	case "idle":
		return StatusIdle
	case "stopped", "exited":
		return StatusStopped
	case "error":
		return StatusError
	}
	return Status(s)
}

// Workspace composes the workspace from the gateway and agentd. Either
// may be down: the workspace then says so in Notices.
// unreachableHub says a paired Hub does not answer, in the pages'
// language; the workspace watcher keeps trying.
func unreachableHub(name string) string {
	if Language == "zh" {
		return "连不上 " + name + "。它开着吗？本设备和它在同一网络吗，或者它的中继开了吗？Paddock 会一直重试。"
	}
	return "Cannot reach " + name + ". Is it on, and is this device on its network or its relay on? Paddock keeps trying."
}

func (l *Live) Workspace(ctx context.Context) (*Workspace, error) {
	w := &Workspace{Source: l.kind, Updated: time.Now().UTC(),
		Hub: HubInfo{Name: l.machine(), Address: l.agentd.Base, Link: "local", Perm: "full"}}
	w.Here = l.machine()
	if l.kind == "hub" {
		w.Here = hostname()
	}
	if l.link != nil {
		route, perm := l.link()
		w.Hub.Link, w.Hub.Perm = nonEmpty(route, "offline"), nonEmpty(perm, "view")
		w.Hub.Encrypted = route != "local"
	}
	w.Hub.Release, w.Hub.Build = l.hubRelease(ctx)
	var (
		wg       sync.WaitGroup
		gs       *GatewayStatus
		gerr     error
		agents   []AgentdAgent
		sessions []AgentdMeta
		hidden   map[string]bool
		approv   []AgentdApproval
		limits   map[string]LimitInfo
		wfs      []WorkflowInfo
		aerr     error
		tl       teamLayer
		defs     map[string]AgentDefault
		models   []string
		nodes    []NodeStatus
		nerr     error
		sec      *secretaryWire
		lib      []LibraryItem
	)
	wg.Add(4)
	go func() { defer wg.Done(); gs, gerr = l.gateway.Status(ctx) }()
	go func() { defer wg.Done(); w.RouteLog, w.Flow = l.gateway.Routes(ctx), l.gateway.Flow(ctx) }()
	go func() { defer wg.Done(); models, _ = l.gateway.Models(ctx) }()
	go func() {
		defer wg.Done()
		if agents, aerr = l.agentd.Agents(ctx); aerr != nil {
			return
		}
		sessions, aerr = l.agentd.Sessions(ctx)
		if aerr == nil {
			// Archived conversations stay searchable but leave the board;
			// deleted ones (kept 30 days; agentd's session index does not
			// know) leave it too.
			hidden = l.archivedIDs(ctx)
			if len(hidden) > 0 {
				sessions = slices.DeleteFunc(sessions, func(s AgentdMeta) bool { return hidden[s.ID] })
			}
		}
		if aerr == nil {
			approv, aerr = l.agentd.Approvals(ctx)
		}
		if aerr == nil && slices.ContainsFunc(approv, func(a AgentdApproval) bool { return a.Type == "workflow_limit" }) {
			limits, _ = l.agentd.workflowApprovals(ctx)
		}
		if aerr == nil {
			tl = l.readTeams(ctx)
			tl.teams = withoutHidden(tl.teams, hidden)
			wfs, _ = l.Workflows(ctx) // nil when this agentd has no workflow engine
			defs, _ = l.agentd.Defaults(ctx)
			nodes, nerr = l.agentd.Nodes(ctx)
			sec, _ = l.agentd.secretary(ctx) // nil when this agentd has no secretary (secretary.go)
			lib = l.agentd.Library(ctx)
		}
	}()
	wg.Wait()
	// A joined machine whose Hub answers but has no flow route is from
	// before the routing routes (or its policy refuses them).
	w.Hub.OldRouting = l.link != nil && gerr == nil && w.Flow == nil
	if w.RouteLog == nil {
		w.RouteLog = []RouteEntry{}
	}

	if gerr == nil {
		w.Hub.Gateway = true
		w.Accounts = gs.Accounts()
		w.OwnLogins = gs.ownLogins()
		NameAccounts(w)
		w.Groups = gs.Groups
		w.CostUSD, w.CostCNY = gs.CostUSD, gs.CostCNY
		w.Failover = gs.Failover
	} else {
		w.Notices = append(w.Notices, "The gateway is not answering at "+l.gateway.Base+": start it with `paddock`.")
	}
	if aerr == nil {
		w.Hub.Agentd = true
	} else {
		w.Notices = append(w.Notices, "agentd is not answering at "+l.agentd.Base+": start it with `paddock agentd`.")
	}
	w.Hub.Online = w.Hub.Gateway || w.Hub.Agentd
	if l.kind == "hub" && !w.Hub.Online {
		// Another machine's Hub (a phone's, a joined machine's): one line
		// that names it, not the services' addresses and commands to run
		// them here.
		w.Notices = []string{unreachableHub(w.Hub.Name)}
	}

	w.Workflows = wfs
	if lib != nil {
		w.Library = lib
	}
	w.Defaults = defs
	if w.Defaults == nil {
		w.Defaults = map[string]AgentDefault{}
	}
	w.Models = modelList(models, w.Groups)
	// The Hub machine's versions, as it reports them among the nodes.
	versions := map[string]string{}
	if nerr == nil {
		for _, n := range nodes {
			if n.Kind == "hub" && n.Info != nil {
				ins, _ := dedupPrograms(n.Info.Agents)
				for _, a := range ins {
					versions[a.ID] = a.Version
				}
			}
		}
	}
	byID := map[string]AgentdAgent{}
	for _, a := range agents {
		byID[a.ID] = a
		d := w.Defaults[a.ID]
		p := Program{ID: a.ID, Name: a.Name, Icon: a.Icon, Device: nonEmpty(d.Device, l.machine()), Version: versions[a.ID], Installed: a.Installed, Native: a.Native != "",
			ACP: "native", Wiring: ifThen(d.Direct, "direct", "gateway"), Install: a.Install, Model: d.Model}
		switch a.ID {
		case "claude", "codex":
			p.ACP = "adapter"
		}
		if !a.Installed {
			p.Wiring = "unwired"
		}
		p.Tunable, p.UserDefaultMode = a.Tunable, a.UserDefaultMode
		p.NoMCP, p.GatewayOnly, p.SignIn = a.NoMCP, a.GatewayOnly, a.SignIn
		p.NoAsk, p.Can = a.NoAsk, a.Can
		if r := a.Reported; r != nil {
			p.Reported = &AgentReported{Modes: r.Modes, Models: r.Models, Options: configOptions(r.Options), Capabilities: r.Capabilities}
		}
		w.Programs = append(w.Programs, p)
	}
	projects := map[string]bool{}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].Updated.After(sessions[j].Updated) })
	running := 0
	for _, s := range sessions {
		repo := s.Repo
		if repo == "" {
			repo = checkoutOf(s.Dir)
		}
		pid := "p:" + repo
		if !projects[pid] {
			projects[pid] = true
			// the project's branch is its checkout's, not a session's worktree branch
			br := s.RepoBranch
			if br == "" && s.Worktree == "" {
				br = s.Branch
			}
			w.Projects = append(w.Projects, Project{ID: pid, Name: filepath.Base(repo), Path: repo, Branch: br})
		}
		title := s.Title
		if title == "" {
			title = fmt.Sprintf("%s in %s", nonEmpty(s.AgentName, s.Agent), filepath.Base(s.Dir))
		}
		st := mapStatus(s.Status)
		if st == StatusRunning || st == StatusWaiting || st == StatusStarting {
			running++
		}
		taskStatus := st
		if st == StatusIdle && s.Turns > 0 {
			taskStatus = StatusDone
		}
		w.Tasks = append(w.Tasks, Task{ID: s.ID, ProjectID: pid, Title: title, Status: taskStatus, Branch: s.Branch,
			Template: "solo", Lead: s.ID, Created: s.Created, Updated: s.Updated, Progress: progressOf(taskStatus)})
		icon := s.Icon
		if icon == "" {
			icon = byID[s.Agent].Icon
		}
		activity := ""
		switch st {
		case StatusWaiting:
			activity = "Waiting for your approval"
		case StatusRunning:
			activity = "Working"
		case StatusError:
			activity = s.Error
		}
		if s.Offline {
			activity = "Node " + s.Node + " is offline"
		}
		mode, until := modeOf(s)
		w.Agents = append(w.Agents, Agent{ID: s.ID, TaskID: s.ID, Name: "Lead", Role: RoleLead, Program: s.Agent, Mode: mode, ModeUntil: until,
			ProgramName: nonEmpty(s.AgentName, byID[s.Agent].Name, s.Agent), Icon: icon, Model: s.Model, ModelIcon: IconFor(s.Model),
			Device: nonEmpty(s.Node, l.machine()), Offline: s.Offline, Effort: s.Effort, Driver: s.Driver, Direct: !s.Gateway, Only: s.Only, StartedAs: s.SignIn.Name(), SignedInAs: s.SignInNow.Name(), Status: st, Activity: activity, Branch: s.Branch, Dir: s.Dir, Turns: s.Turns,
			Started: s.Created, Updated: s.Updated, View: viewOf(s.View), AutoCompact: s.AutoCompact, Asleep: st == StatusStopped && s.StopReason == "idle"})
	}
	if tl.err == nil && aerr == nil {
		l.applyTeams(w, tl, sessions, byID)
	}
	agentOf := map[string]Agent{}
	for _, a := range w.Agents {
		agentOf[a.ID] = a
	}
	for _, a := range approv {
		w.Approvals = append(w.Approvals, approvalOf(a, agentOf[a.Session], limits))
	}
	applySecretary(w, sec)
	if nerr == nil && len(nodes) > 0 {
		w.Devices = nodeDevices(nodes)
		for i := range w.Devices {
			if l.kind == "hub" {
				// Another machine's Hub: this machine is among its nodes
				// when it runs agents for it, by the name it joined as.
				d := w.Devices[i]
				w.Devices[i].This = d.Kind != "hub" && strings.EqualFold(strings.TrimSuffix(strings.TrimPrefix(d.ID, "node:"), ".local"), w.Here)
			}
		}
	} else {
		w.Devices = []Device{{ID: "this", Name: l.machine(), Kind: "hub", OS: runtime.GOOS, Online: w.Hub.Agentd,
			Agentd: ifThen(w.Hub.Agentd, "running", ""), Agents: running, Address: "127.0.0.1", This: l.kind != "hub", LastSeen: time.Now().UTC()}}
	}
	w.SignIns = l.machineSignIns(nodes)
	if l.paired != nil {
		if ds, err := l.paired(ctx); err == nil {
			w.Devices = append(w.Devices, ds...)
		}
	}
	if aerr == nil && tl.err != nil {
		w.Notices = append(w.Notices, "This agentd has no team layer ("+tl.err.Error()+"): each session shows as a task of its own.")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if w.Hub.Online {
		l.seen = w
		return w, nil
	}
	return lastSeen(l.seen, w), nil
}

// lastSeen is what the pages show while the Hub does not answer (now):
// what it last said (seen), with the Hub's state and notices of now and
// the Hub's machine offline; now itself before the Hub ever answered.
func lastSeen(seen, now *Workspace) *Workspace {
	if seen == nil {
		return now
	}
	w := *seen
	w.Updated, w.Notices = now.Updated, now.Notices
	rel, build := w.Hub.Release, w.Hub.Build
	w.Hub = now.Hub
	w.Hub.Release, w.Hub.Build = rel, build
	w.Devices = slices.Clone(seen.Devices)
	for i, d := range w.Devices {
		if d.Kind == "hub" {
			w.Devices[i].Online, w.Devices[i].Agentd = false, ""
		}
	}
	return &w
}

func progressOf(s Status) float64 {
	switch s {
	case StatusDone:
		return 1
	case StatusRunning, StatusWaiting:
		return 0.5
	}
	return 0
}

func nonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func ifThen(c bool, a, b string) string {
	if c {
		return a
	}
	return b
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
				idle.Reset(150 * time.Millisecond)
			case <-idle.C:
				// The backlog is in: tell the pages, then wait for more.
				signal()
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
	w, err := l.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	d := &SessionDetail{}
	found := false
	for _, a := range w.Agents {
		if a.ID == id {
			d.Agent, found = a, true
		}
	}
	if !found {
		// The secretary's conversation is in no list (secretary.go).
		d.Agent, found = l.secretaryAgent(ctx, w, id)
		if found {
			d.Task = Task{ID: id, Title: "Secretary Bot", Status: d.Agent.Status, Created: d.Agent.Started, Updated: d.Agent.Updated}
		}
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
	if d.Account != "" {
		d.PoolUse = l.gateway.SessionUsage(ctx, id)
	}
	if cps, err := l.agentd.Checkpoints(ctx, id); err == nil {
		for _, cp := range cps {
			d.Checkpoints = append(d.Checkpoints, Checkpoint{N: cp.N, Time: cp.Time, Message: checkpointText(cp.Message), Commit: cp.Commit})
		}
	}
	return d, nil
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

// CreateTask starts the team's agents. agentd has no teams yet, so each
// member is a session of its own in the same project; the lead gets the
// prompt and the others an introduction naming their role. A single agent
// needs none: it starts idle, for the person to talk to.
func (l *Live) CreateTask(ctx context.Context, t NewTask) (*Task, error) {
	if len(t.Members) == 0 {
		return nil, errors.New("a task needs at least one agent")
	}
	if t.ProjectPath == "" {
		return nil, errors.New("choose a project")
	}
	if strings.TrimSpace(t.Prompt) == "" && len(t.Members) != 1 {
		return nil, errors.New("describe the task")
	}
	if task, err := l.createTeam(ctx, t); err == nil || !strings.Contains(err.Error(), "404") {
		return task, err
	}
	var lead AgentdMeta
	for i, m := range t.Members {
		// A pool model picked goes through the pool (agentd refuses it to a
		// direct session): only the agent's own models go direct.
		req := AgentdCreate{Agent: m.Program, Dir: t.ProjectPath, Worktree: true, Model: m.Model, Mode: m.Mode, Effort: m.Effort,
			Direct: m.Direct && !strings.Contains(m.Model, "/"), Node: l.nodeName(m.Device),
			Gateway:     m.Model != "" && !strings.HasPrefix(m.Model, "default"),
			AutoApprove: t.Permission == "full-auto", Title: t.Title}
		if strings.TrimSpace(t.Prompt) == "" {
			req.Title = "" // the first message names it
		}
		if req.Mode == "" && t.Permission == "auto-edit" {
			req.Mode = "acceptEdits"
		}
		text := t.Prompt
		if i > 0 {
			text = fmt.Sprintf("You are the %s of a team working on: %s\n\n%s", m.Role, t.Title, t.Prompt)
		}
		p := &AgentdPrompt{Text: text}
		if i == 0 {
			for _, im := range t.Images {
				p.Images = append(p.Images, AgentdImage{Data: im.Data, MimeType: im.Mime})
			}
		}
		if strings.TrimSpace(text) != "" {
			req.Prompt = p
		}
		meta, err := l.agentd.Create(ctx, req)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			lead = meta
		}
	}
	l.notify(Change{Kind: "workspace"})
	l.wake()
	return &Task{ID: lead.ID, Title: t.Title, Status: StatusStarting, Lead: lead.ID, Created: lead.Created, Updated: lead.Updated}, nil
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

// checkoutOf is the project checkout a session's directory belongs to: a
// directory inside one of Paddock's worktrees (<repo>/.paddock/worktrees/
// <id>, where a review workflow's reviewer works in the author's tree
// without a repo of its own) is the repo's; any other is itself.
func checkoutOf(dir string) string {
	sep := string(filepath.Separator)
	if i := strings.LastIndex(dir, sep+".paddock"+sep+"worktrees"+sep); i > 0 {
		return dir[:i]
	}
	return dir
}
