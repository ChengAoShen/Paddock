package client

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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
	older    olderCache // live_session.go
	subs     map[chan Change]struct{}
	lastHash [32]byte
	// seen is the last workspace read while the Hub answered: shown,
	// marked unreachable, while it does not.
	seen *Workspace
	// seenAt is when seen was read, and seenGen the gen it was read in:
	// a session's page reuses it for a while (recentWorkspace).
	seenAt  time.Time
	seenGen uint64
	// gen counts wakes (actions, status changes): a workspace read before
	// one is not reused.
	gen uint64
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
	// shown is the Hub's machine as the device list names it (machine).
	shown atomic.Value
	// relayLimit: see LiveOptions.RelayLimit.
	relayLimit func() bool
	// snap is the Hub's last snapshot (snapshot.go), kept through a read
	// that failed (until snapMaxAge after snapAt, when it was read);
	// noSnapAt is when the Hub said it has none (404).
	snapMu sync.Mutex
	snap   *Snapshot
	snapAt time.Time
	// snapFresh: snap may be reused without a fetch; snapGen counts
	// invalidations (invalidateSnapshot).
	snapFresh bool
	snapGen   uint64
	noSnapAt  time.Time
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
	// RelayLimit reports whether the Hub's relay room passed its daily
	// share of messages (HubInfo.RelayLimit); nil when unknown.
	RelayLimit func() bool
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
	l := &Live{kind: o.Kind, name: o.Name, link: o.Link, paired: o.Paired, local: o.Local, hubSelf: o.HubSelf, relayLimit: o.RelayLimit, gateway: &Gateway{Base: o.Gateway, HTTP: o.HTTP}, agentd: &Agentd{Base: o.Agentd, HTTP: o.HTTP},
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
			c.stop()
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
// (docs/archive/CONCEPTS-愿景-2026-11.md §13.5: no busy polling, only timers with backoff) and is
// woken early by the session streams and by actions.
//
// Through the relay every request and answer is billed to its Durable
// Object (shared by every Paddock user), so a Hub reached that way is read
// less often, and much less while the app is in the background (the
// session streams still wake the watcher for approvals and turns ending).
const (
	watchMin = 3 * time.Second
	watchMax = 60 * time.Second
	// watchOffline is the longest wait while the Hub does not answer.
	watchOffline = 10 * time.Second

	watchMinRelay = 6 * time.Second
	watchMaxRelay = 2 * time.Minute

	watchMinAway     = 30 * time.Second
	watchMaxAway     = 5 * time.Minute
	watchOfflineAway = 2 * time.Minute
)

// foreground is whether the app is in front (SetForeground); fgWake is
// closed, and replaced, when it comes back.
var (
	foreground atomic.Bool
	fgMu       sync.Mutex
	fgWake     = make(chan struct{})
)

func init() { foreground.Store(true) }

// SetForeground tells the watchers whether the app is in front (its window
// shown and active, a phone's app open). A remote Hub is read much less
// often while it is not; coming back reads it at once.
func SetForeground(fg bool) {
	if foreground.Swap(fg) == fg || !fg {
		return
	}
	fgMu.Lock()
	close(fgWake)
	fgWake = make(chan struct{})
	fgMu.Unlock()
}

func foregroundWake() <-chan struct{} {
	fgMu.Lock()
	defer fgMu.Unlock()
	return fgWake
}

// watchLimits are the watcher's shortest and longest waits, and the
// longest while the Hub does not answer, for how the Hub is reached now.
func (l *Live) watchLimits() (lo, hi, offline time.Duration) {
	if l.link == nil {
		return watchMin, watchMax, watchOffline // this machine's own
	}
	if !foreground.Load() {
		return watchMinAway, watchMaxAway, watchOfflineAway
	}
	if route, _ := l.link(); route == "relay" {
		return watchMinRelay, watchMaxRelay, watchOffline
	}
	return watchMin, watchMax, watchOffline
}

// wake re-reads the workspace soon and resets the backoff.
func (l *Live) wake() {
	l.mu.Lock()
	l.gen++
	l.mu.Unlock()
	l.invalidateSnapshot()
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
	stop := func() {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
	}
	for {
		lo, _, _ := l.watchLimits()
		select {
		case <-l.closed:
			return
		case <-t.C:
		case <-l.kick:
			stop()
			wait = lo
		case <-foregroundWake():
			stop()
			wait = watchMin
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		w, err := l.Workspace(ctx)
		cancel()
		lo, hi, offline := l.watchLimits()
		if err != nil {
			wait = min(max(wait*2, lo), hi)
			t.Reset(wait)
			continue
		}
		h := workspaceWatchHash(w)
		l.mu.Lock()
		changed := h != l.lastHash
		l.lastHash = h
		// Stop following conversations no page asked for in a while.
		l.idleConvsLocked(convIdle)
		l.mu.Unlock()
		if changed {
			wait = lo
			l.notify(Change{Kind: "workspace"})
		} else {
			wait = min(max(wait*2, lo), hi)
		}
		if !w.Hub.Online {
			wait = min(wait, offline) // it is noticed soon when it is back
		}
		t.Reset(wait)
	}
}

func workspaceWatchHash(w *Workspace) [sha256.Size]byte {
	snapshot := *w
	snapshot.Updated = time.Time{}
	b, _ := json.Marshal(&snapshot)
	return sha256.Sum256(b)
}

// recentWorkspace is the last workspace read, if it is younger than
// watchMin and nothing woke the watcher since; else a new read. A
// session's detail needs only its agent, task and team from it, and it was
// read anew for every change of every open conversation: a dozen requests
// to the gateway and agentd and all their lists decoded, many times a
// second with several agents streaming (most of the app's garbage, and so
// of its GC).
func (l *Live) recentWorkspace(ctx context.Context) (*Workspace, error) {
	l.mu.Lock()
	w := l.seen
	fresh := w != nil && l.seenGen == l.gen && time.Since(l.seenAt) < watchMin
	l.mu.Unlock()
	if fresh {
		return w, nil
	}
	return l.Workspace(ctx)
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

// endError is a session's error when it failed (to start, or after) or
// its agent exited by itself: "exited" shows as stopped, and its reason
// went with it.
func endError(status, err string) string {
	if status == "error" || status == "exited" {
		return err
	}
	return ""
}

// Workspace composes the workspace from the gateway and agentd. Either
// may be down: the workspace then says so in Notices.
// unreachableHub says a paired Hub does not answer, in the pages'
// language; the workspace watcher keeps trying.
func unreachableHub(name string) string {
	if Lang() == "zh" {
		return "连不上 " + name + "。它开着吗？本设备和它在同一网络吗，或者它的中继开了吗？Paddock 会一直重试。"
	}
	return "Cannot reach " + name + ". Is it on, and is this device on its network or its relay on? Paddock keeps trying."
}

func (l *Live) Workspace(ctx context.Context) (*Workspace, error) {
	l.mu.Lock()
	gen := l.gen
	l.mu.Unlock()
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
	if l.relayLimit != nil {
		w.Hub.RelayLimit = l.relayLimit()
	}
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
		drafts   []Draft
		attn     []AttentionItem
		attnErr  error
		events   []Event
		snap     *Snapshot
		zone     string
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
			if g := goneIdle(sessions); len(g) > 0 {
				hidden = maps.Clone(hidden) // the archived set is kept: not written to
				if hidden == nil {
					hidden = map[string]bool{}
				}
				maps.Copy(hidden, g)
			}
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
			tl.teams, tl.hidden = withoutHidden(tl.teams, hidden), hidden
			wfs, _ = l.Workflows(ctx) // nil when this agentd has no workflow engine
			defs, _ = l.agentd.Defaults(ctx)
			nodes, nerr = l.agentd.Nodes(ctx)
			sec, _ = l.agentd.secretary(ctx) // nil when this agentd has no secretary (secretary.go)
			drafts = l.agentd.drafts(ctx)    // drafts.go: none from a Hub without them
			lib = l.agentd.Library(ctx)
			attn, attnErr = l.agentd.Attention(ctx)
			events, _ = l.Events(ctx, "")
			zone = l.myZone(ctx) // zone.go: 我的时区, set from this device's when unset
			snap = l.readSnapshot(ctx)
		}
	}()
	wg.Wait()
	w.Snapshot = snap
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
		w.Mask = gs.Mask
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
		w.Notices = []string{unreachableNotice(w.Hub.Name, aerr)}
	}

	w.Workflows = wfs
	w.Events = events
	w.MyZone = zone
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
	// The programs are on the Hub's machine, named as the device list
	// names it (its label or computer name): the host name the app knows
	// matched no machine of the pages' lists, which then showed none.
	hubMachine := l.machine()
	if nerr == nil {
		for _, n := range nodes {
			if n.Kind == "hub" {
				hubMachine = nonEmpty(n.Label, n.Name)
				break
			}
		}
	}
	// and every page names it so (the Hub's name, the conversations'
	// machine), not by its host name: one machine, one name
	if hubMachine != "" && hubMachine != w.Hub.Name {
		l.shown.Store(hubMachine)
		if w.Here == w.Hub.Name {
			w.Here = hubMachine
		}
		w.Hub.Name = hubMachine
	}
	byID := map[string]AgentdAgent{}
	for _, a := range agents {
		byID[a.ID] = a
		d := w.Defaults[a.ID]
		p := Program{ID: a.ID, Name: a.Name, Icon: a.Icon, Device: nonEmpty(d.Device, hubMachine), Version: versions[a.ID], Installed: a.Installed, Native: a.Native != "",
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
			w.Projects = append(w.Projects, Project{ID: pid, Name: filepath.Base(repo), Path: repo, Branch: br, Gone: s.DirGone, Away: s.DiskAway})
		}
		title := convTitle(s.Title)
		if title == "" {
			title = fmt.Sprintf("%s in %s", nonEmpty(s.AgentName, s.Agent), filepath.Base(s.Dir))
		}
		st := mapStatus(s.Status)
		if st == StatusRunning || st == StatusWaiting || st == StatusStarting {
			running++
		}
		w.Tasks = append(w.Tasks, Task{ID: s.ID, ProjectID: pid, Title: title, Branch: s.Branch,
			Template: "solo", Lead: s.ID, Created: s.Created, Updated: s.Updated})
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
		if s.Outage != nil {
			activity = s.Outage.Text()
		}
		if s.Offline {
			activity = "Node " + s.Node + " is offline"
		}
		mode, until := modeOf(s)
		w.Agents = append(w.Agents, Agent{ID: s.ID, TaskID: s.ID, Name: "Lead", Role: RoleLead, Program: s.Agent, Mode: mode, ModeUntil: until,
			ProgramName: nonEmpty(s.AgentName, byID[s.Agent].Name, s.Agent), Icon: icon, Model: s.Model, ModelIcon: IconFor(s.Model),
			Device: nonEmpty(s.Node, l.machine()), Offline: s.Offline, Effort: s.Effort, Driver: s.Driver, Direct: !s.Gateway, Only: s.Only, StartedAs: s.SignIn.Name(), SignedInAs: s.SignInNow.Name(), Status: st, Background: st == StatusIdle && s.Background > 0, Activity: activity, Error: endError(s.Status, s.Error), Branch: s.Branch, Dir: s.Dir, Turns: s.Turns,
			Started: s.Created, Updated: s.Updated, View: viewOf(s.View), AutoCompact: s.AutoCompact, Asleep: st == StatusStopped && s.StopReason == "idle", Outage: s.Outage, Browser: s.Browser, History: historyOf(s.History)})
	}
	if tl.err == nil && aerr == nil {
		l.applyTeams(w, tl, sessions, byID)
	}
	w.Projects = listedProjects(w)
	agentOf := map[string]Agent{}
	for _, a := range w.Agents {
		agentOf[a.ID] = a
	}
	for _, a := range approv {
		if hidden[a.Session] {
			continue
		}
		switch agentOf[a.Session].Status {
		case StatusStopped, StatusError:
			if a.Type == "permission" || a.Type == "question" || a.Type == "mode" {
				continue
			}
		}
		if hidden[a.Session] {
			continue
		}
		w.Approvals = append(w.Approvals, approvalOf(a, agentOf[a.Session], limits))
	}
	applySecretary(w, sec)
	applyStates(w) // states.go: the snapshot's, else internal/agents
	w.Drafts = drafts
	if aerr == nil && attnErr == nil {
		w.Attention = attn
	} else {
		w.Attention = DeriveAttention(w)
	}
	if aerr == nil {
		w.BgTasks = l.backgroundTasks(ctx, sessions) // graphkids.go
	}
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
			Agentd: ifThen(w.Hub.Agentd, "running", ""), Agents: running, Address: "127.0.0.1", This: l.kind != "hub"}}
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
		l.seen, l.seenAt, l.seenGen = w, time.Now(), gen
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
		req := AgentdCreate{Agent: m.Program, Dir: t.ProjectPath, Worktree: true, Base: strings.TrimSpace(t.Branch), Model: m.Model, Mode: hubMode(m.Mode), Effort: m.Effort,
			Direct: m.Direct && !PoolRef(m.Program, m.Model), Node: l.nodeName(m.Device),
			Gateway:     m.Model != "" && !strings.HasPrefix(m.Model, "default"),
			AutoApprove: t.Permission == "full-auto" || PermMode(m.Mode) == "bypass", Title: t.Title}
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
