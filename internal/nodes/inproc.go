package nodes

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/signinimport"
)

// A node run inside another program: the desktop app that is a device of
// a Hub also runs agents for it. It is what `paddock node join` and then
// `paddock agentd --node` do, in process: its own home (node.json, its
// certificate, its sessions), its agentd API and the agents' gateway on
// free loopback ports (never a local Hub's 3535/3536), and the dial-in
// connection to the Hub, carried by Dial.

// LocalOptions configure StartLocal.
type LocalOptions struct {
	// Home is the node's own directory.
	Home string
	// Hub is the Hub's dial-in address as Dial reaches it, and Code a
	// one-time code from the Hub (Hub.Invite): both are needed only to
	// join, when Home has not joined that Hub yet.
	Hub, Code string
	// Name is the name asked for (the Hub may change it to keep names
	// unique).
	Name string
	// Dial reaches the Hub (nil: TCP).
	Dial Dialer
	// Agentd changes the agentd options (tests).
	Agentd func(*agentd.Options)
	Log    *slog.Logger
	// SignIns and Release: see NodeOptions.
	SignIns func() []signinimport.Found
	Release string
}

// Local is a node running in this process.
type Local struct {
	Join JoinConfig
	n    *Node
	m    *agentd.Manager
	gw   net.Listener
	srv  *http.Server
	stop context.CancelFunc
	ran  chan struct{}
	once sync.Once
}

// StartLocal joins the Hub when Home has not (with Code), then runs the
// node until Close. A Home that joined another Hub joins this one again.
func StartLocal(ctx context.Context, o LocalOptions) (*Local, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	jc, joined := LoadJoin(o.Home)
	if !joined || (o.Hub != "" && jc.Hub != withPort(o.Hub, DefaultHubPort)) {
		if o.Code == "" {
			return nil, errors.New("this machine has not joined the Hub yet: a code is needed")
		}
		var err error
		if jc, err = JoinVia(ctx, o.Dial, o.Home, o.Hub, o.Code, o.Name); err != nil {
			return nil, err
		}
	}
	gw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	api, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		gw.Close()
		return nil, err
	}
	ao := agentd.Options{Home: o.Home, Gateway: "http://" + gw.Addr().String(), Log: o.Log}
	if o.Agentd != nil {
		o.Agentd(&ao)
	}
	m, err := agentd.New(ao)
	if err != nil {
		gw.Close()
		api.Close()
		return nil, err
	}
	n := NewNode(m, gw, NodeOptions{Home: o.Home, API: api.Addr().String(), Dial: o.Dial, Log: o.Log, SignIns: o.SignIns, Release: o.Release})
	srv := &http.Server{Handler: m.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(api) }()
	rctx, stop := context.WithCancel(context.Background())
	l := &Local{Join: jc, n: n, m: m, gw: gw, srv: srv, stop: stop, ran: make(chan struct{})}
	go func() {
		defer close(l.ran)
		_ = n.RunDialIn(rctx, jc)
	}()
	o.Log.Info("node in process", "hub", jc.Hub, "name", jc.Name, "api", api.Addr().String(), "gateway", gw.Addr().String(), "home", o.Home)
	return l, nil
}

// Connected reports whether the node is connected to the Hub now.
func (l *Local) Connected() bool {
	l.n.mu.Lock()
	defer l.n.mu.Unlock()
	return l.n.sconn != nil
}

// ConnChanged is closed when the node connects to the Hub or its
// connection ends (Node.ConnChanged): take it, read Connected, wait.
func (l *Local) ConnChanged() <-chan struct{} { return l.n.ConnChanged() }

// Stopped is closed once the node stopped running (Close, or the Hub
// asked it to shut down).
func (l *Local) Stopped() <-chan struct{} { return l.ran }

// Done is closed when the Hub asks the node to shut down (it was removed
// with stop).
func (l *Local) Done() <-chan struct{} { return l.n.Done() }

// Close disconnects from the Hub and stops the node's sessions.
func (l *Local) Close() {
	l.once.Do(func() {
		l.stop()
		<-l.ran
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = l.srv.Shutdown(ctx)
		cancel()
		l.m.Close()
		l.gw.Close()
	})
}
