package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/client"
	"paddock/app/nui"
)

// WorkspaceChanged tells the pages to read the workspace again.
var WorkspaceChanged = mygo.NewEvent[int64]("workspace:changed")

// SessionChanged tells the pages that a session's conversation changed.
var SessionChanged = mygo.NewEvent[string]("session:changed")

// Paddock is the data service the pages call: the workspace, sessions and
// the actions on them, from the data source chosen in Settings.
type Paddock struct {
	mu     sync.Mutex
	src    client.Source
	cancel context.CancelFunc
	gen    int64
	// onChange is called (off the main thread) after every change, for
	// the native shell to redraw its sidebar and badges.
	onChange func()
	// cache is the last workspace, for the native shell.
	cache *client.Workspace
}

// SourceInfo describes the data source.
type SourceInfo struct {
	Kind string `json:"kind"` // mock | live | hub
}

func (p *Paddock) source() client.Source {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.src
}

// use switches the data source and forwards its changes to the pages.
func (p *Paddock) use(kind string) {
	var src client.Source
	client.Language = uiLanguage()
	client.EnglishRoles = client.Language != "zh"
	switch kind {
	case "live":
		o := client.LiveOptions{FileURL: fileURL}
		if !isPhone() {
			o.Paired = localPaired
			ensureLocal()
		}
		src = client.NewLive(o)
	case "hub":
		id := settings.get().Hub
		if id == "" {
			// not paired yet: the sample in development, else nothing
			if sampleAllowed() {
				kind, src = "mock", client.NewMock(true)
			} else {
				src = client.NewEmpty()
			}
			break
		}
		src = link.source(id)
	default:
		if !sampleAllowed() {
			src = client.NewEmpty()
			break
		}
		kind = "mock"
		if o, ok := soakOptions(); ok {
			src = client.NewSoak(o)
		} else {
			src = client.NewMock(true)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	old, oldCancel := p.src, p.cancel
	p.src, p.cancel, p.cache = src, cancel, nil
	p.gen++
	p.mu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
	if old != nil {
		_ = old.Close()
		nativeNotify(nui.Event{Kind: nui.EventSource})
	}
	go func() {
		for ch := range src.Changes(ctx) {
			switch ch.Kind {
			case "session":
				SessionChanged.Broadcast(ch.SessionID)
				nativeNotify(nui.Event{Kind: nui.EventSession, SessionID: ch.SessionID})
			default:
				p.refresh(ctx)
			}
		}
	}()
	p.refresh(ctx)
}

// refresh reloads the workspace for the native shell and tells the pages.
func (p *Paddock) refresh(ctx context.Context) {
	w, err := p.source().Workspace(ctx)
	if err == nil {
		p.mu.Lock()
		p.cache = w
		p.gen++
		gen := p.gen
		p.mu.Unlock()
		WorkspaceChanged.Broadcast(gen)
		nativeNotify(nui.Event{Kind: nui.EventWorkspace})
	}
	if p.onChange != nil {
		p.onChange()
	}
}

// refreshSoon re-reads the workspace off the caller's goroutine (after a
// Hub notification, a device change).
func (p *Paddock) refreshSoon() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		p.refresh(ctx)
	}()
}

// cached returns the last workspace read, or nil.
func (p *Paddock) cached() *client.Workspace {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cache
}

// Source tells which data source the workspace comes from.
func (p *Paddock) Source() SourceInfo { return SourceInfo{Kind: p.source().Kind()} }

// SetSource switches between the sample workspace ("mock") and this
// machine's gateway and agentd ("live").
func (p *Paddock) SetSource(kind string) error {
	if kind != "mock" && kind != "live" && kind != "hub" {
		return errors.New("unknown data source " + kind)
	}
	if kind == "mock" && !sampleAllowed() {
		return errors.New("this build has no sample workspace")
	}
	if kind == "hub" && settings.get().Hub == "" {
		return errors.New("pair with a Hub first: scan its code (paddock pair)")
	}
	settings.update(func(s *Settings) { s.Source = kind })
	p.use(kind)
	return nil
}

// Workspace returns everything the board and resource pages show.
func (p *Paddock) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := p.source().Workspace(ctx)
	if err == nil {
		p.mu.Lock()
		p.cache = w
		p.mu.Unlock()
	}
	return w, err
}

// Session returns one agent session in full.
func (p *Paddock) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	return p.source().Session(ctx, id)
}

// Diff returns the patch from checkpoint n of a session to now.
func (p *Paddock) Diff(ctx context.Context, sessionID string, n int) (string, error) {
	return p.source().Diff(ctx, sessionID, n)
}

// Prompt sends a message, with pasted images, to an agent.
func (p *Paddock) Prompt(ctx context.Context, sessionID string, in client.PromptInput) error {
	return p.source().Prompt(ctx, sessionID, in)
}

// Answer answers an approval: allow_once, allow_always, reject_once or an
// option id.
func (p *Paddock) Answer(ctx context.Context, approvalID, decision string) error {
	return p.source().Answer(ctx, approvalID, decision)
}

// CreateTask starts a task with its team.
func (p *Paddock) CreateTask(ctx context.Context, t client.NewTask) (*client.Task, error) {
	return p.source().CreateTask(ctx, t)
}

// Control cancels the current turn ("cancel"), stops ("stop") or resumes
// ("resume") a session.
func (p *Paddock) Control(ctx context.Context, sessionID, action string) error {
	return p.source().Control(ctx, sessionID, action)
}

// OlderItems reads the items of a session that fell out of the in-memory
// window (the notice with id "older" stands for them) from the Hub: up to
// limit items before the item before, oldest first.
func (p *Paddock) OlderItems(ctx context.Context, sessionID, before string, limit int) ([]client.Item, error) {
	o, ok := p.source().(client.HistoryOps)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return o.Older(ctx, sessionID, before, limit)
}

// soakOptions reads the soak test's settings (app/soak): PADDOCK_SOAK
// agents streaming PADDOCK_SOAK_RATE events a second each (1 by default)
// for PADDOCK_SOAK_FOR (forever by default), on the sample workspace.
func soakOptions() (client.SoakOptions, bool) {
	n, _ := strconv.Atoi(os.Getenv("PADDOCK_SOAK"))
	if n <= 0 {
		return client.SoakOptions{}, false
	}
	o := client.SoakOptions{Agents: n}
	o.Rate, _ = strconv.ParseFloat(os.Getenv("PADDOCK_SOAK_RATE"), 64)
	o.For, _ = time.ParseDuration(os.Getenv("PADDOCK_SOAK_FOR"))
	return o, true
}

// Restore puts a session's files back as they were at checkpoint n.
func (p *Paddock) Restore(ctx context.Context, sessionID string, n int) error {
	return p.source().Restore(ctx, sessionID, n)
}

// FileURL returns the URL a page loads a deliverable or attachment from.
func (p *Paddock) FileURL(ref string) string { return fileURL(ref) }

func (p *Paddock) ops() (client.TeamOps, error) {
	if o, ok := p.source().(client.TeamOps); ok {
		return o, nil
	}
	return nil, client.ErrUnsupported
}

// Fork starts a new session from a session's history, in a new worktree,
// optionally with another agent or model; it returns the new session id.
func (p *Paddock) Fork(ctx context.Context, sessionID string, in client.ForkInput) (string, error) {
	o, err := p.ops()
	if err != nil {
		return "", err
	}
	return o.Fork(ctx, sessionID, in)
}

// Handoff hands a session over to another agent; it returns the new
// session id.
func (p *Paddock) Handoff(ctx context.Context, sessionID string, in client.HandoffInput) (string, error) {
	o, err := p.ops()
	if err != nil {
		return "", err
	}
	return o.Handoff(ctx, sessionID, in)
}

// Rewind undoes a session's last turn, files and conversation.
func (p *Paddock) Rewind(ctx context.Context, sessionID string) error {
	o, err := p.ops()
	if err != nil {
		return err
	}
	return o.Rewind(ctx, sessionID)
}

// Merge asks a task's lead to merge the branches of sessions.
func (p *Paddock) Merge(ctx context.Context, taskID string, sessions []string) (string, error) {
	o, err := p.ops()
	if err != nil {
		return "", err
	}
	return o.Merge(ctx, taskID, sessions)
}

// SendTeam posts a message on a task's team bus ("" sends to the lead).
func (p *Paddock) SendTeam(ctx context.Context, taskID, to, text string) error {
	o, err := p.ops()
	if err != nil {
		return err
	}
	return o.SendTeam(ctx, taskID, to, text)
}

// StopTask stops every agent of a task.
func (p *Paddock) StopTask(ctx context.Context, taskID string) error {
	o, err := p.ops()
	if err != nil {
		return err
	}
	return o.StopTask(ctx, taskID)
}

// SetDefault changes an agent program's defaults: model, mode, effort,
// device, and (Claude Code) direct.
func (p *Paddock) SetDefault(ctx context.Context, agent string, d client.AgentDefault) error {
	o, ok := p.source().(client.DefaultsOps)
	if !ok {
		return client.ErrUnsupported
	}
	return o.SetDefault(ctx, agent, d)
}

// InstallAgent installs an agent program on the Hub with the best of its
// installers; AgentInstallStatus follows it.
func (p *Paddock) InstallAgent(ctx context.Context, agent string) (*client.AgentInstall, error) {
	o, ok := p.source().(client.Installer)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return o.InstallAgent(ctx, agent)
}

func (p *Paddock) AgentInstallStatus(ctx context.Context, agent string) (*client.AgentInstall, error) {
	o, ok := p.source().(client.Installer)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return o.AgentInstallStatus(ctx, agent)
}

// SetFailover sets when the gateway switches accounts: on, quota or off.
func (p *Paddock) SetFailover(ctx context.Context, mode string) error {
	o, ok := p.source().(client.FailoverSetter)
	if !ok {
		return client.ErrUnsupported
	}
	return o.SetFailover(ctx, mode)
}

// SetTiers makes a gateway group route by difficulty: light, standard
// and heavy refs; nil or empty tiers turn it off.
func (p *Paddock) SetTiers(ctx context.Context, group string, tiers *client.Tiers) error {
	o, ok := p.source().(client.TiersSetter)
	if !ok {
		return client.ErrUnsupported
	}
	return o.SetTiers(ctx, group, tiers)
}

// AgentSetup says how an agent program is set up; SetUpAgent sets it up
// for the pool (with a model) or direct to its own subscription.
func (p *Paddock) AgentSetup(ctx context.Context, agent string) (*client.AgentSetup, error) {
	o, ok := p.source().(client.SetupOps)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return o.AgentSetup(ctx, agent)
}

func (p *Paddock) SetUpAgent(ctx context.Context, agent, mode, model string) (*client.AgentSetup, error) {
	o, ok := p.source().(client.SetupOps)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return o.SetUpAgent(ctx, agent, mode, model)
}

// ── Distributed nodes ─────────────────────────────────────

// AddNodeResult is AddNode's answer: when the host key is new, its
// fingerprint to confirm (then call again with trust set to it).
type AddNodeResult struct {
	Host        string `json:"host,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

func (p *Paddock) nodes() (client.NodeOps, error) {
	o, ok := p.source().(client.NodeOps)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return o, nil
}

// AddNode adds an SSH host (user@host[:port]) as a node.
func (p *Paddock) AddNode(ctx context.Context, host, name, trust string) (*AddNodeResult, error) {
	o, err := p.nodes()
	if err != nil {
		return nil, err
	}
	err = o.AddNode(ctx, host, name, trust)
	var uh *client.UnknownHostError
	if errors.As(err, &uh) {
		return &AddNodeResult{Host: uh.Host, Fingerprint: uh.Fingerprint}, nil
	}
	return &AddNodeResult{}, err
}

// InviteNode makes a one-time code for a machine behind NAT to join.
func (p *Paddock) InviteNode(ctx context.Context, name string) (*client.NodeInvite, error) {
	o, err := p.nodes()
	if err != nil {
		return nil, err
	}
	return o.InviteNode(ctx, name)
}

// RemoveNode forgets a node and stops its agentd.
func (p *Paddock) RemoveNode(ctx context.Context, name string) error {
	o, err := p.nodes()
	if err != nil {
		return err
	}
	return o.RemoveNode(ctx, name)
}

// ReconnectNode redials a node now.
func (p *Paddock) ReconnectNode(ctx context.Context, name string) error {
	o, err := p.nodes()
	if err != nil {
		return err
	}
	defer p.refreshSoon()
	return o.ReconnectNode(ctx, name)
}

// NodeLogs is the tail of a node's agentd log.
func (p *Paddock) NodeLogs(ctx context.Context, name string) (string, error) {
	o, err := p.nodes()
	if err != nil {
		return "", err
	}
	return o.NodeLogs(ctx, name)
}

// ── Terminal mode ──────────────────────────────────────────

// SetView switches a session between conversation mode ("conversation")
// and terminal mode ("terminal": its agent's own TUI, resuming the same
// conversation, in a terminal on the Hub).
func (p *Paddock) SetView(ctx context.Context, sessionID, view string) error {
	o, ok := p.source().(client.ViewOps)
	if !ok {
		return client.ErrUnsupported
	}
	return o.SetView(ctx, sessionID, view)
}
