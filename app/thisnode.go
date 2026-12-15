package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/nodes"
	"paddock/internal/remote"
	"paddock/internal/signinimport"
)

// This computer as a node of the Hub it is connected to (nui.ThisNode):
// what `paddock node invite` on the Hub and `paddock node join` here do,
// from the Devices page. The Hub makes the invite (POST /v1/nodes/invite,
// full permission); the node runs in this process (nodes.StartLocal) with
// its home under the app's data directory, its agentd and gateway on free
// loopback ports (never this computer's own 3535/3536, which only run
// while the source is "This machine", and then the node does not); and
// it reaches the Hub's dial-in port over the device link (a forward), so
// it joins wherever the app reaches the Hub, through the relay too.
// Settings.NodeOf remembers the choice: the node starts again at launch
// while the source is that Hub.

var _ nui.ThisNode = nuiBackend{}

type thisNodeState struct {
	mu      sync.Mutex
	hub     string       // the Hub the node runs for (a paired Hub's id)
	local   *nodes.Local // nil while off
	busy    bool         // starting or stopping
	err     string
	probed  string // the Hub whose join port was asked for
	port    int    // its dial-in port (0: it takes no machines)
	probing bool
	gen     int // a start under way is still wanted
}

var thisNode = &thisNodeState{}

// nodeHubAPI is what the node needs of the source: a paired Hub's.
type nodeHubAPI interface {
	NodeJoinPort(ctx context.Context) (int, error)
	InviteNode(ctx context.Context, name string) (*client.NodeInvite, error)
	RemoveNode(ctx context.Context, name string) error
}

// nodeHome is the node's own directory for the Hub id.
func nodeHome(hub string) string { return filepath.Join(link.dir, "node", hub) }

func (nuiBackend) ThisNodeState() nui.NodeState {
	if isPhone() || data.source() == nil || data.source().Kind() != "hub" {
		return nui.NodeState{}
	}
	hub := settings.get().Hub
	n := thisNode
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.probed != hub && !n.probing {
		n.probing = true
		go n.probe(hub)
	}
	// The page asks for full permission too (it has the workspace's).
	st := nui.NodeState{Offered: n.probed == hub && n.port > 0, Error: n.err, On: settings.get().NodeOf == hub}
	st.Offered = st.Offered || st.On // once on, it can be turned off
	switch {
	case !st.On:
	case n.local != nil && n.local.Connected():
		st.Status, st.Name = "online", n.local.Join.Name
	case n.err != "":
		st.Status = "error"
	default:
		st.Status = "starting"
		if n.local != nil {
			st.Name = n.local.Join.Name
		}
	}
	return st
}

// probe asks the Hub where machines join; an older Hub, or one that takes
// none, hides the switch.
func (n *thisNodeState) probe(hub string) {
	port := 0
	if api, ok := data.source().(nodeHubAPI); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		p, err := api.NodeJoinPort(ctx)
		cancel()
		switch {
		case err == nil:
			port = p
		case !errors.Is(err, client.ErrOldHub):
			// Not reached yet: ask again in a while.
			time.Sleep(10 * time.Second)
			n.mu.Lock()
			n.probing = false
			n.mu.Unlock()
			return
		}
	}
	n.mu.Lock()
	n.probed, n.port, n.probing = hub, port, false
	n.mu.Unlock()
	nativeNotify(nui.Event{Kind: nui.EventWorkspace})
}

func (nuiBackend) SetThisNode(on bool) error {
	if isPhone() {
		return errors.New("a phone does not run agents")
	}
	if data.source() == nil || data.source().Kind() != "hub" {
		return errors.New("this machine runs agents for a Hub only while connected to it")
	}
	hub := settings.get().Hub
	if !on {
		return thisNode.turnOff(hub)
	}
	settings.update(func(s *Settings) { s.NodeOf = hub })
	return thisNode.start(hub)
}

// start runs the node for hub: joined already (node.json in its home), or
// with an invite the Hub makes now.
func (n *thisNodeState) start(hub string) error {
	n.mu.Lock()
	if (n.local != nil || n.busy) && n.hub == hub {
		n.mu.Unlock()
		return nil // running, or starting already
	}
	n.gen++
	gen := n.gen
	n.busy, n.err, n.hub = true, "", hub
	n.mu.Unlock()
	nativeNotify(nui.Event{Kind: nui.EventWorkspace})
	l, err := n.join(hub)
	n.mu.Lock()
	n.busy = false
	switch {
	case err == nil && (n.gen != gen || settings.get().NodeOf != hub || settings.get().Hub != hub):
		// Turned off, or the source moved, while it started.
		n.mu.Unlock()
		l.Close()
		if settings.get().NodeOf != hub {
			n.forget(hub, l.Join.Name)
		}
		return nil
	case err != nil:
		n.err = err.Error()
	default:
		n.local = l
		go n.watch(l)
	}
	n.mu.Unlock()
	nativeNotify(nui.Event{Kind: nui.EventWorkspace})
	data.refreshSoon()
	return err
}

func (n *thisNodeState) join(hub string) (*nodes.Local, error) {
	api, ok := data.source().(nodeHubAPI)
	if !ok {
		return nil, errors.New("this source cannot add machines to its Hub")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	port, err := api.NodeJoinPort(ctx)
	if errors.Is(err, client.ErrOldHub) {
		return nil, client.ErrOldHub
	}
	if err != nil {
		return nil, err
	}
	if port == 0 {
		return nil, errors.New("the Hub does not take machines by invite (run it with `paddock hub start`, or start its agentd with --nodes-listen :3538)")
	}
	name, _ := os.Hostname()
	o := nodes.LocalOptions{Home: nodeHome(hub), Hub: net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), Name: name,
		Dial: func(ctx context.Context, addr string) (net.Conn, error) { return dialHubPort(ctx, hub, addr) }, Log: slog.Default(),
		SignIns: signinimport.Recent, Release: appRelease()}
	if _, joined := nodes.LoadJoin(o.Home); !joined {
		inv, err := api.InviteNode(ctx, name)
		if err != nil {
			return nil, err
		}
		o.Code = inv.Code
	}
	l, err := nodes.StartLocal(ctx, o)
	if err != nil && o.Code == "" {
		// Joined before, to another port of the Hub: join again.
		inv, ierr := api.InviteNode(ctx, name)
		if ierr != nil {
			return nil, err
		}
		o.Code = inv.Code
		_ = os.Remove(nodes.JoinFile(o.Home))
		l, err = nodes.StartLocal(ctx, o)
	}
	return l, err
}

// dialHubPort reaches a port of the Hub's machine (addr is 127.0.0.1:port
// there) over the device link.
func dialHubPort(ctx context.Context, hub, addr string) (net.Conn, error) {
	_, ps, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(ps)
	if err != nil {
		return nil, err
	}
	c, _, err := link.connect(ctx, hub)
	if err != nil {
		return nil, err
	}
	conn, err := c.DialForward(ctx, remote.ForwardTarget{Host: "127.0.0.1", Port: port})
	if errors.Is(err, remote.ErrNoForward) {
		err = client.ErrOldHub
	}
	return conn, err
}

// watch redraws when the node connects or drops, and turns it off when
// the Hub removed it (from another device, or `paddock node remove`). It
// waits on the node's changes (nodes.Local.ConnChanged), with no timer.
func (n *thisNodeState) watch(l *nodes.Local) {
	n.watchNode(l, l.Done(), l.Stopped(), l.ConnChanged, l.Connected, func() {
		n.mu.Lock()
		mine := n.local == l
		if mine {
			n.local = nil
		}
		n.mu.Unlock()
		l.Close()
		if mine {
			_ = os.Remove(nodes.JoinFile(nodeHome(n.hub)))
			settings.update(func(s *Settings) { s.NodeOf = "" })
			nativeNotify(nui.Event{Kind: nui.EventWorkspace})
		}
	}, func() {
		nativeNotify(nui.Event{Kind: nui.EventWorkspace})
		data.refreshSoon()
	})
}

// watchNode is watch's loop: removed (done) ends it with gone; each
// change of connected (told by changed) calls tell; the node stopping
// here (stopped: turned off, the source moved) ends it.
func (n *thisNodeState) watchNode(l *nodes.Local, done, stopped <-chan struct{}, changed func() <-chan struct{}, connected func() bool, gone, tell func()) {
	was := false
	for {
		ch := changed() // before reading: no change between goes unseen
		n.mu.Lock()
		mine := n.local == l
		n.mu.Unlock()
		if !mine {
			return
		}
		if now := connected(); now != was {
			was = now
			tell()
		}
		select {
		case <-done:
			gone()
			return
		case <-stopped:
			select {
			case <-done: // stopped as the Hub removed it
				gone()
			default:
				if connected() != was {
					tell() // offline now
				}
			}
			return
		case <-ch:
		}
	}
}

// stop ends the node here; the Hub keeps it (offline) and the choice is
// kept: the app quitting, the source moving away.
func (n *thisNodeState) stop() {
	n.mu.Lock()
	l := n.local
	n.local, n.err = nil, ""
	n.gen++
	n.mu.Unlock()
	if l != nil {
		l.Close()
	}
}

// turnOff removes this computer from the Hub (its sessions there stop)
// and stops the node here.
func (n *thisNodeState) turnOff(hub string) error {
	n.mu.Lock()
	l := n.local
	n.mu.Unlock()
	settings.update(func(s *Settings) { s.NodeOf = "" })
	name := ""
	if l != nil {
		name = l.Join.Name
	} else if jc, ok := nodes.LoadJoin(nodeHome(hub)); ok {
		name = jc.Name // joined, but not running now
	}
	n.stop()
	err := n.forget(hub, name)
	nativeNotify(nui.Event{Kind: nui.EventWorkspace})
	data.refreshSoon()
	return err
}

// forget removes this computer from the Hub, with stop (what `paddock
// node remove NAME --stop` does), and its join here, so that turning it
// on again joins afresh.
func (n *thisNodeState) forget(hub, name string) error {
	if name == "" {
		return nil
	}
	api, ok := data.source().(nodeHubAPI)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := api.RemoveNode(ctx, name); err != nil {
		return fmt.Errorf("stopped here, but the Hub could not be told: %w", err)
	}
	_ = os.Remove(nodes.JoinFile(nodeHome(hub)))
	return nil
}

// nodeWanted reports whether the node runs with the source kind and the
// settings s: only while the source is the Hub it was turned on for.
func nodeWanted(kind string, s Settings) bool {
	return !isPhone() && kind == "hub" && s.NodeOf != "" && s.NodeOf == s.Hub
}

// thisNodeLeave stops the node before the source moves away from its
// Hub (to another Hub, this computer or the sample).
func thisNodeLeave(kind string) {
	if !nodeWanted(kind, settings.get()) {
		thisNode.stop()
	}
}

// thisNodeFollowSource starts the node once the source is the Hub it was
// turned on for (at launch too).
func thisNodeFollowSource(kind string) {
	if s := settings.get(); nodeWanted(kind, s) {
		go func() { _ = thisNode.start(s.Hub) }()
	}
}
