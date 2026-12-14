// Package localhost runs this machine's Paddock services in the calling
// process: the gateway and agentd with its team layer, library routes,
// SSH and dial-in nodes and the workflow engine. The desktop app starts
// them on launch so nothing has to be run in a terminal; one already
// serving its port (`paddock gateway`, `paddock agentd --detach`) is
// left alone and used.
package localhost

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/browser"
	"paddock/internal/config"
	"paddock/internal/gateway"
	"paddock/internal/lanshare/link"
	"paddock/internal/library"
	"paddock/internal/nodes"
	"paddock/internal/planner"
	"paddock/internal/team"
	"paddock/internal/workflow"
)

// Services are the ones this process started; Close stops them.
type Services struct {
	Gateway bool // the gateway runs here
	gw      *gateway.Gateway
	Agentd  bool // agentd runs here

	mu     sync.Mutex
	closes []func()
}

// Options say where to serve; empty fields take the defaults.
type Options struct {
	Agentd string // agentd's address, agentd.DefaultListen
	Log    *slog.Logger
	// Version is the app's release version, whose CLI the machines added
	// over SSH get; BundledCLI the CLI shipped with the app for this
	// machine's platform, if any (nodes.HubOptions).
	Version, BundledCLI string
}

// Start brings up whatever is not already serving. A service that cannot
// start is logged and skipped: the app still opens and says it is offline.
func Start(o Options) (*Services, error) {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	if o.Agentd == "" {
		o.Agentd = agentd.DefaultListen
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		return nil, err
	}
	s := &Services{}
	var errs []error
	if err := s.gateway(cfg, log); err != nil {
		errs = append(errs, err)
	}
	if err := s.agentd(cfg, log, o); err != nil {
		errs = append(errs, err)
	}
	return s, errors.Join(errs...)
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

func (s *Services) gateway(cfg *config.Config, log *slog.Logger) error {
	ln, busy, err := listen(cfg.Listen)
	if busy {
		log.Info("gateway already running", "addr", cfg.Listen)
		return nil
	}
	if err != nil {
		return err
	}
	g, errs := gateway.New(cfg, log.With("svc", "gateway"))
	for _, e := range errs {
		log.Warn("provider skipped", "err", e)
	}
	state := filepath.Join(config.Home(), "state.json")
	if err := g.LoadState(state); err != nil {
		log.Warn("saved state unreadable", "err", err)
	}
	g.SetPeerLink(link.Link{Home: config.Home()}) // other Hubs' pools, shared on the local network
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { g.Run(ctx, state); close(ran) }()
	stop := serve(ln, g.Handler(), log, "gateway")
	s.Gateway, s.gw = true, g
	s.onClose(func() { stop(); cancel(); <-ran })
	log.Info("gateway listening", "addr", "http://"+cfg.Listen)
	return nil
}

func (s *Services) agentd(cfg *config.Config, log *slog.Logger, o Options) error {
	addr := o.Agentd
	if _, joined := nodes.LoadJoin(config.Home()); joined {
		// a machine joined to another Hub runs `paddock agentd` as its node
		return errors.New("this machine is a node of another Hub: start it with `paddock agentd`")
	}
	ln, busy, err := listen(addr)
	if busy {
		log.Info("agentd already running", "addr", addr)
		return nil
	}
	if err != nil {
		return err
	}
	gw := "http://" + cfg.Listen
	m, err := agentd.New(agentd.Options{Home: config.Home(), Gateway: gw, Log: log.With("svc", "agentd")})
	if err != nil {
		ln.Close()
		return err
	}
	m.AddRoutes(library.Routes(agentcfg.System))
	m.OnInstall(library.Installed(agentcfg.System))   // a program installed gets the library
	m.AddRoutes(browser.NewAPI(config.Home()).Routes) // /v1/browser: the agents' browser, for apps on other machines
	closeAll := []func(){m.Close}
	h, err := team.Attach(m, team.Options{Home: config.Home(), URL: "http://" + addr, Browser: true, Gateway: gw, Log: log.With("svc", "team")})
	if err != nil {
		log.Warn("team layer unavailable", "err", err)
		h = nil
	} else {
		closeAll = append(closeAll, func() { _ = h.Close() })
		if s.gw != nil {
			// A group can be the default for a team's lead or its
			// teammates: the gateway asks the team layer who is which.
			s.gw.SetRoleOf(h.RoleOf)
		}
	}
	var devOnline func() map[string]bool
	if nh, err := nodes.NewHub(m, nodes.HubOptions{Home: config.Home(), Gateway: gw, Log: log.With("svc", "nodes"),
		Version: o.Version, BundledCLI: o.BundledCLI}); err != nil {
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
		// here (:3537 is the phones' Hub, hubserve); best effort, another
		// Hub may hold the port.
		if _, err := nh.ListenNodes(":3538"); err != nil {
			log.Warn("cannot accept dial-in nodes", "err", err)
		}
		closeAll = append(closeAll, nh.Close)
	}
	if h != nil {
		hp := planner.Install(m, h, gw, devOnline)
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
	stop := serve(ln, m.Handler(), log, "agentd")
	s.Agentd = true
	s.onClose(func() {
		stop()
		for i := len(closeAll) - 1; i >= 0; i-- {
			closeAll[i]()
		}
	})
	log.Info("agentd listening", "addr", "http://"+addr, "home", config.Home())
	return nil
}
