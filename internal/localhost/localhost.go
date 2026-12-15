// Package localhost assembles a Hub's services in the calling process:
// the gateway, agentd with its team layer, library and browser routes,
// SSH and dial-in nodes, the workflow engine and the planner, and the
// Hub that serves paired devices (hubserve). It is the one place they are
// put together: the desktop app starts the gateway and agentd here on
// launch (it hosts the devices' Hub itself, hubhost.go), and the CLI's
// `paddock gateway`, `paddock agentd` and `paddock hub [--all]` start one
// part or all of them. A part whose port something already serves is
// left alone and used, unless Strict.
package localhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/browser"
	"paddock/internal/config"
	"paddock/internal/gateway"
	"paddock/internal/hubserve"
	"paddock/internal/library"
	"paddock/internal/nodes"
	"paddock/internal/planner"
	"paddock/internal/poollend"
	"paddock/internal/poollend/link"
	"paddock/internal/team"
	"paddock/internal/team/parts"
	"paddock/internal/workflow"
)

// Part is one of the services Start can run.
type Part uint8

const (
	Gateway Part = 1 << iota // the model gateway (gateway.json's listen, :3535)
	Agentd                   // agentd, the team layer, workflows, planner, nodes (:3536, dial-in :3538)
	Hub                      // the Hub that serves paired devices (:3537)

	// All is the whole Hub in one process (`paddock hub --all`).
	All = Gateway | Agentd | Hub
)

// Services are the ones this process started; Close stops them.
type Services struct {
	Gateway bool // the gateway runs here
	gw      *gateway.Gateway
	Agentd  bool // agentd runs here
	// Hub is the devices' Hub when it runs here.
	Hub *hubserve.Hub
	// Manager is the agentd served here (nil when another process
	// serves it).
	Manager *agentd.Manager
	// agentdAt is where Manager serves.
	agentdAt string

	mu     sync.Mutex
	closes []func()
}

// Options say what to start and where; empty fields take the defaults.
type Options struct {
	// Parts to start; 0 means Gateway|Agentd (what the desktop app
	// starts: it hosts the devices' Hub itself).
	Parts Part
	// Strict: a part whose port is taken is an error (the CLI starting
	// one service), not one to use as it is.
	Strict bool
	Agentd string // agentd's address, agentd.DefaultListen
	// NodesListen is where machines dial in as nodes. "" is
	// nodes.DefaultHubPort (:3538) when agentd serves on its default
	// address and none otherwise (a development copy on other ports
	// leaves the installed Hub's port alone); "off" is none.
	NodesListen string
	Log         *slog.Logger
	// Version is this Paddock's release version, whose CLI the machines
	// added over SSH get; SelfCLI: this executable is the CLI
	// (nodes.HubOptions).
	Version string
	SelfCLI bool
	// NodePort and NodeGatewayPort are an SSH node's loopback ports
	// (nodes.HubOptions; 0 is the default).
	NodePort, NodeGatewayPort int
	// HubOptions are the devices' Hub's (Hub part); Home, Agentd and
	// Gateway are filled in.
	HubOptions hubserve.Options
	// Serving hears each part this process serves, as it starts to.
	Serving func(p Part, addr string)
}

// Start brings up the parts asked for that are not already serving. A
// part that cannot start is logged and skipped (the app still opens and
// says it is offline) and its error returned.
func Start(o Options) (*Services, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Agentd == "" {
		o.Agentd = agentd.DefaultListen
	}
	if o.Parts == 0 {
		o.Parts = Gateway | Agentd
	}
	if o.Serving == nil {
		o.Serving = func(Part, string) {}
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		return nil, err
	}
	s := &Services{}
	var errs []error
	if o.Parts&Gateway != 0 {
		if err := s.gateway(cfg, o); err != nil {
			errs = append(errs, err)
		}
	}
	if o.Parts&Agentd != 0 {
		if err := s.agentd(cfg, o); err != nil {
			errs = append(errs, err)
		}
	}
	if o.Parts&Hub != 0 {
		if err := s.hub(cfg, o); err != nil {
			errs = append(errs, err)
		}
	}
	return s, errors.Join(errs...)
}

// ChangesOf is agentd's change signals (hubserve.Options.Changes) when
// the agentd at addr is the one served here; nil else.
func (s *Services) ChangesOf(addr string) func(fn func(what string)) (stop func()) {
	if s == nil || s.Manager == nil || addr != s.agentdAt {
		return nil
	}
	return s.Manager.OnChange
}

func (s *Services) onClose(f func()) {
	s.mu.Lock()
	s.closes = append(s.closes, f)
	s.mu.Unlock()
}

// Close stops what Start started, last first.
func (s *Services) Close() {
	s.mu.Lock()
	cs := s.closes
	s.closes = nil
	s.mu.Unlock()
	for i := len(cs) - 1; i >= 0; i-- {
		cs[i]()
	}
}

// listen takes addr, or reports that something already serves it.
func listen(addr string) (net.Listener, bool, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, false, nil
	}
	if c, derr := net.DialTimeout("tcp", addr, 500*time.Millisecond); derr == nil {
		c.Close()
		return nil, true, nil
	}
	return nil, false, err
}

// take is listen with the Strict rule: busy is an error under Strict,
// else (nil, nil) and a note in the log.
func take(addr, name string, o Options) (net.Listener, error) {
	ln, busy, err := listen(addr)
	if busy {
		if o.Strict {
			return nil, fmt.Errorf("%s: %s is already in use", name, addr)
		}
		o.Log.Info(name+" already running", "addr", addr)
		return nil, nil
	}
	return ln, err
}

func serve(ln net.Listener, h http.Handler, log *slog.Logger, name string) func() {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Warn(name+" stopped", "err", err)
		}
	}()
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

// NewGateway is the gateway of cfg, its providers logged, its saved state
// loaded and other Hubs' pools on the local network linked; the caller
// runs it (Run) and serves it.
func NewGateway(cfg *config.Config, log *slog.Logger) (*gateway.Gateway, string) {
	g, errs := gateway.New(cfg, log)
	for _, e := range errs {
		log.Warn("provider skipped", "err", e)
	}
	for _, p := range g.Providers() {
		labels := []string{}
		for _, a := range p.Accounts() {
			labels = append(labels, a.Label)
		}
		log.Debug("provider", "id", p.ID(), "kind", p.Kind(), "accounts", labels)
	}
	state := filepath.Join(config.Home(), "state.json")
	if err := g.LoadState(state); err != nil {
		log.Warn("saved state unreadable", "err", err)
	}
	g.SetPeerLink(link.Link{Home: config.Home()}) // other Hubs' pools, shared on the local network
	return g, state
}

func (s *Services) gateway(cfg *config.Config, o Options) error {
	log := o.Log
	ln, err := take(cfg.Listen, "gateway", o)
	if err != nil || ln == nil {
		return err
	}
	g, state := NewGateway(cfg, log.With("svc", "gateway"))
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { g.Run(ctx, state); close(ran) }()
	stop := serve(ln, g.Handler(), log, "gateway")
	s.Gateway, s.gw = true, g
	// The sharing switch is written here: the devices' Hub in this
	// process hears it at once (hubserve sharePool).
	unswitch := poollend.SwitchHere()
	s.onClose(func() { unswitch(); stop(); cancel(); <-ran })
	o.Serving(Gateway, cfg.Listen)
	log.Info("gateway listening", "addr", "http://"+cfg.Listen)
	return nil
}

// NewManager is agentd with the library and browser routes, the agents
// reaching the gateway at gw (a base URL). No team layer.
func NewManager(gw string, log *slog.Logger) (*agentd.Manager, error) {
	m, _, err := newManager(gw, log)
	return m, err
}

// newManager is NewManager and its browser API (the Hub starts it:
// Start, and closes it).
func newManager(gw string, log *slog.Logger) (*agentd.Manager, *browser.API, error) {
	m, err := agentd.New(agentd.Options{Home: config.Home(), Gateway: gw, Log: log})
	if err != nil {
		return nil, nil, err
	}
	m.AddRoutes(library.Routes(agentcfg.System))    // /v1/library: import, update, sync
	m.OnInstall(library.Installed(agentcfg.System)) // a program installed gets the library
	api := browser.NewAPI(config.Home())
	m.AddRoutes(api.Routes) // /v1/browser: the agents' browser, for apps on other machines
	return m, api, nil
}

// NewTeamManager is NewManager with the team layer attached (nil when it
// could not start, logged). apiURL is where the API is served ("" when
// only in-process: the team layer serves one itself, `paddock run`).
// closeAll closes both.
func NewTeamManager(gw, apiURL string, log *slog.Logger) (*agentd.Manager, *team.Hub, func(), error) {
	m, h, closeAll, _, err := newTeamManager(gw, apiURL, log)
	return m, h, closeAll, err
}

// newTeamManager is NewTeamManager and its browser API.
func newTeamManager(gw, apiURL string, log *slog.Logger) (*agentd.Manager, *team.Hub, func(), *browser.API, error) {
	m, api, err := newManager(gw, log.With("svc", "agentd"))
	if err != nil {
		return nil, nil, nil, nil, err
	}
	h, err := team.Attach(m, team.Options{Home: config.Home(), URL: apiURL, Browser: true, Gateway: gw, Log: log.With("svc", "team"), Parts: parts.All()})
	if err != nil {
		log.Warn("team layer unavailable", "err", err)
		return m, nil, m.Close, api, nil
	}
	return m, h, func() { m.Close(); _ = h.Close() }, api, nil
}

// nodesListen is where dial-in nodes connect, "" for nowhere.
func (o Options) nodesListen() string {
	switch o.NodesListen {
	case "off":
		return ""
	case "":
		if o.Agentd != agentd.DefaultListen {
			return ""
		}
		return ":" + nodes.DefaultHubPort
	}
	return o.NodesListen
}

func (s *Services) agentd(cfg *config.Config, o Options) error {
	log, addr := o.Log, o.Agentd
	if _, joined := nodes.LoadJoin(config.Home()); joined {
		// a machine joined to another Hub runs `paddock agentd` as its node
		return errors.New("this machine is a node of another Hub: start it with `paddock hub start --only agents`")
	}
	ln, err := take(addr, "agentd", o)
	if err != nil || ln == nil {
		return err
	}
	gw := "http://" + cfg.Listen
	m, h, closeTeam, bapi, err := newTeamManager(gw, "http://"+addr, log)
	if err != nil {
		ln.Close()
		return err
	}
	// The Chrome extension's bridge listens from the start in extension
	// mode: the extension checks in and connects without anyone opening
	// the Browser page (internal/browser/extwake.go).
	bapi.Start()
	closeAll := []func(){closeTeam, bapi.Close}
	if h != nil {
		// The devices' Hub in this process reads the Needs-You queue
		// in-process (hubserve's watchAttention), not over loopback.
		closeAll = append(closeAll, team.Register(addr, h))
	}
	if h != nil && s.gw != nil {
		// A group can be the default for a team's lead or its
		// teammates: the gateway asks the team layer who is which.
		s.gw.SetRoleOf(h.RoleOf)
	}
	var devOnline func() map[string]bool
	hopts := nodes.HubOptions{Home: config.Home(), Gateway: gw, Log: log.With("svc", "nodes"),
		Version: o.Version, SelfCLI: o.SelfCLI,
		NodePort: o.NodePort, GatewayPort: o.NodeGatewayPort}
	if nh, err := nodes.NewHub(m, hopts); err != nil {
		log.Warn("nodes unavailable", "err", err)
	} else {
		if h != nil {
			h.SetMachines(nh.Machines)
		}
		devOnline = func() map[string]bool {
			out := map[string]bool{}
			for _, mc := range nh.Machines() {
				out[mc.Name] = mc.Online
			}
			return out
		}
		// Machines that dial in with an invite code (behind NAT) connect
		// here (:3537 is the devices' Hub); best effort, another Hub may
		// hold the port.
		if at := o.nodesListen(); at != "" {
			if ln, err := nh.ListenNodes(at); err != nil {
				log.Warn("cannot accept dial-in nodes", "addr", at, "err", err)
			} else {
				log.Info("accepting dial-in nodes", "addr", ln.Addr().String(), "fingerprint", nh.HubFingerprint())
			}
		}
		closeAll = append(closeAll, nh.Close)
	}
	if h != nil {
		hp := planner.Install(m, h, gw, devOnline)
		if s.gw != nil {
			// the gateway runs here: its pool summary in-process, not
			// over loopback HTTP
			g := s.gw
			hp.SetPool(func(ctx context.Context) any { return g.PoolSummary(ctx) })
		}
		wopts := workflow.Options{
			Home:       config.Home(),
			Log:        log.With("svc", "rules"),
			IdleQuotas: workflow.GatewayIdleQuotas(gw),
		}
		if e, err := workflow.Install(m, h, wopts); err != nil {
			log.Warn("workflow engine unavailable", "err", err)
		} else {
			closeAll = append(closeAll, func() { _ = e.Close() })
			// The due-event runner: closed before the engine (closeAll
			// runs backwards).
			closeAll = append(closeAll, hp.StartRunner(e.DispatchEvent, e.EventRunState))
		}
	}
	for _, a := range m.Agents() {
		log.Debug("agent", "id", a.ID, "command", a.Command, "installed", a.Installed)
	}
	// The agents' browser stops after a while unused, and with the Hub.
	keeper := browser.StartKeeper(config.Home(), log.With("svc", "browser"))
	stop := serve(ln, m.Handler(), log, "agentd")
	s.Agentd, s.Manager, s.agentdAt = true, m, addr
	s.onClose(func() {
		// Alongside the rest: the app gives the whole close a few seconds.
		browserDone := make(chan struct{})
		go func() { keeper.Close(); close(browserDone) }()
		stop()
		for i := len(closeAll) - 1; i >= 0; i-- {
			closeAll[i]()
		}
		<-browserDone
	})
	o.Serving(Agentd, addr)
	log.Info("agentd listening", "addr", "http://"+addr, "home", config.Home())
	return nil
}

// hub starts the devices' Hub (hubserve) on the agentd and gateway of
// this home. Another process holding the Hub (hub.lock) is a
// *hubserve.BusyError, returned as it is under Strict and logged else.
func (s *Services) hub(cfg *config.Config, o Options) error {
	ho := o.HubOptions
	ho.Home = config.Home()
	if ho.Agentd == "" {
		ho.Agentd = o.Agentd
	}
	if ho.Gateway == "" {
		ho.Gateway = cfg.Listen
	}
	if ho.Log == nil {
		ho.Log = o.Log
	}
	if ho.Changes == nil {
		ho.Changes = s.ChangesOf(ho.Agentd)
	}
	h, err := hubserve.Start(context.Background(), ho)
	var busy *hubserve.BusyError
	if errors.As(err, &busy) && !o.Strict {
		o.Log.Info("the devices' Hub already runs", "err", err)
		return nil
	}
	if err != nil {
		return err
	}
	s.Hub = h
	s.onClose(h.Close)
	o.Serving(Hub, net.JoinHostPort("127.0.0.1", strconv.Itoa(hubserve.ListenPort(ho.Listen))))
	return nil
}
