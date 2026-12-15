package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/agentd"
)

// node is the Hub's side of one node: its connection, and its sessions
// and approvals as the Hub shows them.
type node struct {
	h   *Hub
	rec Record

	mu        sync.Mutex
	state     string
	err       string
	info      *Info
	outdated  bool
	lastSeen  time.Time
	latency   time.Duration // last round trip over the connection
	client    *ssh.Client
	remote    *agentd.Remote
	metas     map[string]agentd.Meta     // namespaced id -> meta
	approvals map[string]agentd.Approval // namespaced approval id -> approval
	guardSent string                     // the guard configuration last given to the node
	last      map[string]int64           // namespaced id -> last copied seq
	following map[string]bool
	subs      map[string]map[chan agentd.Event]struct{}
	ready     chan struct{} // closed on the next successful attach
	wake      chan struct{} // reconnect now
	stop      chan struct{}
	stopOnce  sync.Once
	pub       chan pubReq
}

type pubReq struct {
	local, kind string
	data        any
}

func newNode(h *Hub, rec Record) *node {
	n := &node{h: h, rec: rec, state: StatusOffline, metas: map[string]agentd.Meta{}, approvals: map[string]agentd.Approval{},
		last: map[string]int64{}, following: map[string]bool{}, subs: map[string]map[chan agentd.Event]struct{}{},
		wake: make(chan struct{}, 1), stop: make(chan struct{}), pub: make(chan pubReq, 1024)}
	go n.publisher()
	return n
}

func (n *node) ns(local string) string { return n.rec.Name + "_" + local }

func (n *node) local(id string) string {
	_, l, _ := split(id)
	return l
}

func (n *node) shutdown() {
	n.stopOnce.Do(func() {
		close(n.stop)
		n.mu.Lock()
		c := n.client
		n.mu.Unlock()
		if c != nil {
			c.Close()
		}
	})
}

func (n *node) stopped() bool {
	select {
	case <-n.stop:
		return true
	default:
		return false
	}
}

func (n *node) kick() {
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *node) api() *agentd.Remote {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.remote
}

func (n *node) online() bool { return n.api() != nil }

func (n *node) status() Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	st := Status{Record: n.rec, Status: n.state, Error: n.err, Outdated: n.outdated, LastSeen: n.lastSeen}
	if n.state == StatusOnline && n.latency > 0 {
		st.LatencyMS = float64(n.latency.Microseconds()) / 1000
	}
	if n.info != nil {
		i := *n.info
		st.Info = &i
	}
	return st
}

func (n *node) setState(state, errMsg string) {
	n.mu.Lock()
	was := n.state
	n.state, n.err = state, errMsg
	n.mu.Unlock()
	if was != state {
		n.changed()
	}
}

// changed tells agentd's change listeners (the devices' Hub) that the
// machines' list changed.
func (n *node) changed() {
	if n.h != nil && n.h.m != nil {
		n.h.m.Changed("node")
	}
}

// runSSH keeps an SSH node connected, reconnecting with backoff.
func (n *node) runSSH(client *ssh.Client) {
	wait := time.Second
	for !n.stopped() {
		if client == nil {
			n.setState(StatusConnecting, n.status().Error)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			c, err := n.h.connectSSH(ctx, n, "", "")
			cancel()
			if err != nil {
				n.setState(StatusOffline, err.Error())
				n.h.log.Warn("node unreachable", "node", n.rec.Name, "err", err)
				select {
				case <-n.stop:
					return
				case <-n.wake:
				case <-time.After(wait):
				}
				if wait *= 2; wait > n.h.opts.Retry {
					wait = n.h.opts.Retry
				}
				continue
			}
			client = c
		}
		ln, err := client.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			n.setState(StatusOffline, "reverse tunnel: "+err.Error())
			client.Close()
			client = nil
			continue
		}
		start := time.Now()
		n.attach(client, ln)
		client = nil
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
	}
}

// attach runs a connected node until the connection ends: it points the
// node's uplink at up, catches up with its sessions and follows them.
func (n *node) attach(client *ssh.Client, up net.Listener) {
	defer client.Close()
	defer up.Close()
	r := remoteOver(client, fmt.Sprintf("127.0.0.1:%d", n.h.opts.NodePort))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-n.stop:
			client.Close()
		case <-ctx.Done():
		}
	}()
	srv := &http.Server{Handler: n.h.uplink(n.rec.Name), ReadHeaderTimeout: 30 * time.Second}
	go srv.Serve(up)
	defer srv.Close()

	var info Info
	if err := r.Do(ctx, "GET", "/v1/node/info", nil, &info); err != nil {
		n.setState(StatusOffline, "agentd: "+err.Error())
		return
	}
	if n.rec.Kind == KindSSH {
		if err := r.Do(ctx, "POST", "/v1/node/uplink", map[string]string{"addr": up.Addr().String()}, nil); err != nil {
			n.setState(StatusOffline, "uplink: "+err.Error())
			return
		}
		info.Uplink = true
	}
	n.mu.Lock()
	if old := n.client; old != nil && old != client {
		old.Close()
	}
	n.client, n.remote, n.info, n.lastSeen = client, r, &info, time.Now().UTC()
	n.state, n.err = StatusOnline, ""
	ready := n.ready
	n.ready = nil
	n.mu.Unlock()
	n.h.log.Info("node online", "node", n.rec.Name, "os", info.OS, "arch", info.Arch, "version", info.Version)
	n.changed()
	n.mu.Lock()
	n.guardSent = "" // a (re)started node may have lost it
	n.mu.Unlock()
	n.ping(client)
	n.refresh(ctx, r, true)
	if ready != nil {
		close(ready)
	}
	go n.keepalive(ctx, client)
	go n.poll(ctx, r, client)

	_ = client.Wait()
	cancel()
	n.mu.Lock()
	if n.client == client {
		n.client, n.remote = nil, nil
		n.state, n.latency = StatusOffline, 0
		if n.info != nil {
			n.info.Uplink = false
		}
	}
	n.mu.Unlock()
	n.h.log.Info("node offline", "node", n.rec.Name)
}

func (n *node) keepalive(ctx context.Context, c *ssh.Client) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		done := make(chan error, 1)
		go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); done <- err }()
		select {
		case err := <-done:
			if err != nil {
				c.Close()
				return
			}
		case <-time.After(20 * time.Second):
			c.Close()
			return
		case <-ctx.Done():
			return
		}
	}
}

// ping measures the connection's round trip (the board shows it).
func (n *node) ping(c *ssh.Client) {
	start := time.Now()
	done := make(chan error, 1)
	go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			d := max(time.Since(start), time.Microsecond)
			n.mu.Lock()
			if n.client == c {
				n.latency = d
			}
			n.mu.Unlock()
		}
	case <-time.After(10 * time.Second):
	}
}

// How often a node is read. One that streams its changes (/v1/changes,
// 0.0.22) has its sessions and approvals read after each, and its info
// (load, memory) and latency, with a safety read of the rest, every
// nodeQuietEvery; one from before is read every nodePollEvery.
var (
	nodePollEvery  = 3 * time.Second
	nodeQuietEvery = 30 * time.Second
	nodeSettle     = 200 * time.Millisecond
)

// poll refreshes the node's info, sessions, approvals and latency.
func (n *node) poll(ctx context.Context, r *agentd.Remote, c *ssh.Client) {
	var changes <-chan struct{}
	var followed time.Time
	follow := func() {
		followed = time.Now()
		ch, err := r.Changes(ctx)
		switch {
		case err == nil:
			changes = ch
		case errors.Is(err, agentd.ErrNoChanges):
			changes = nil
		default:
			changes = nil // tried again at the next read
		}
	}
	follow()
	// The Hub's own changes: its guard goes to the node at once.
	hub := make(chan struct{}, 1)
	stopHub := n.h.m.OnChange(func(what string) {
		if what == agentd.ChangeGuard || what == agentd.ChangeWrite {
			select {
			case hub <- struct{}{}:
			default:
			}
		}
	})
	defer stopHub()
	n.pushGuard(ctx, r) // one set before the subscription
	every := func() time.Duration {
		if changes != nil {
			return nodeQuietEvery
		}
		return nodePollEvery
	}
	t := time.NewTimer(every())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-changes:
			if !ok { // the stream ended: follow it again, and read all
				changes = nil
				if time.Since(followed) > 5*time.Second {
					follow()
				} // else polled until the next read tries again
				break
			}
			// those of the next moment with it
			select {
			case <-ctx.Done():
				return
			case <-time.After(nodeSettle):
			}
			n.refresh(ctx, r, false)
			continue
		case <-hub:
			n.pushGuard(ctx, r)
			continue
		case <-t.C:
			if changes == nil {
				follow() // a node updated meanwhile, or a stream that failed
			}
		}
		t.Reset(every())
		var info Info
		if err := r.Do(ctx, "GET", "/v1/node/info", nil, &info); err == nil {
			n.mu.Lock()
			if n.rec.Kind == KindSSH {
				info.Uplink = true
			}
			n.info, n.lastSeen = &info, time.Now().UTC()
			n.mu.Unlock()
		}
		n.ping(c)
		n.refresh(ctx, r, false)
	}
}

// refresh syncs the session list and approvals and follows sessions with
// news. all follows every session once (catching up after a reconnect).
func (n *node) refresh(ctx context.Context, r *agentd.Remote, all bool) {
	var list []agentd.Meta
	// side=1: the node's side threads too (their parents' panels follow
	// them; the Hub leaves them out of its own list).
	if err := r.Do(ctx, "GET", "/v1/sessions?side=1", nil, &list); err != nil {
		return
	}
	var follow []string
	n.mu.Lock()
	for _, m := range list {
		m = n.rewriteMeta(m)
		old, had := n.metas[m.ID]
		changed := !had || !old.Updated.Equal(m.Updated) || old.Status != m.Status
		n.metas[m.ID] = m
		if changed {
			_ = n.h.m.SessionStore().Save(m)
		}
		if !n.following[m.ID] && (all || changed || liveStatus(m.Status)) {
			n.following[m.ID] = true
			follow = append(follow, m.ID)
		}
	}
	n.mu.Unlock()
	var aps []agentd.Approval
	if err := r.Do(ctx, "GET", "/v1/approvals", nil, &aps); err == nil {
		var fresh []agentd.Approval
		n.mu.Lock()
		old := n.approvals
		n.approvals = map[string]agentd.Approval{}
		for _, a := range aps {
			a.ID, a.Session = n.ns(a.ID), n.ns(a.Session)
			a.Node = n.rec.Name
			n.approvals[a.ID] = a
			if _, had := old[a.ID]; !had {
				fresh = append(fresh, a)
			}
		}
		n.mu.Unlock()
		// Requests the Hub has not seen as events (e.g. pending across a
		// Hub restart) get the Hub's rules too.
		for _, a := range fresh {
			go n.h.m.NodeApproval(a)
		}
	}
	n.pushGuard(ctx, r)
	for _, id := range follow {
		go n.follow(ctx, r, id)
	}
}

func (n *node) rewriteMeta(m agentd.Meta) agentd.Meta {
	if !strings.HasPrefix(m.ID, n.rec.Name+"_") {
		m.ID = n.ns(m.ID)
	}
	m.Node, m.Offline, m.MCP = n.rec.Name, false, nil
	return m
}

// follow copies a session's events from the node, from the last one the
// Hub has, until the stream ends and the session is no longer live.
func (n *node) follow(ctx context.Context, r *agentd.Remote, id string) {
	defer func() {
		n.mu.Lock()
		delete(n.following, id)
		n.mu.Unlock()
	}()
	local := n.local(id)
	for ctx.Err() == nil {
		ch, err := r.Events(ctx, local, n.lastSeq(id))
		if err != nil {
			return
		}
		for e := range ch {
			n.handle(id, e)
		}
		n.mu.Lock()
		live := liveStatus(n.metas[id].Status)
		n.mu.Unlock()
		if !live {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (n *node) lastSeq(id string) int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lastSeqLocked(id)
}

func (n *node) lastSeqLocked(id string) int64 {
	if s, ok := n.last[id]; ok {
		return s
	}
	var s int64
	if last, err := n.h.m.SessionStore().TailSeq(id); err == nil {
		s = last // the log's last line, not the whole log read
	}
	n.last[id] = s
	return s
}

// handle copies one event: namespaced, into the Hub's session store, to
// the team layer and to the Hub's subscribers.
func (n *node) handle(id string, e agentd.Event) {
	e.Session = id
	var finished bool
	switch e.Kind {
	case agentd.EventSession:
		var m agentd.Meta
		if json.Unmarshal(e.Data, &m) == nil {
			m = n.rewriteMeta(m)
			e.Data, _ = json.Marshal(m)
			n.mu.Lock()
			n.metas[id] = m
			n.mu.Unlock()
			_ = n.h.m.SessionStore().Save(m)
		}
	case agentd.EventPermission:
		var a agentd.Approval
		if json.Unmarshal(e.Data, &a) == nil {
			a.ID, a.Session, a.Node = n.ns(a.ID), id, n.rec.Name
			e.Data, _ = json.Marshal(a)
			n.mu.Lock()
			n.approvals[a.ID] = a
			n.mu.Unlock()
		}
	case agentd.EventResolved:
		var res agentd.Resolution
		if json.Unmarshal(e.Data, &res) == nil {
			res.ID = n.ns(res.ID)
			e.Data, _ = json.Marshal(res)
			n.mu.Lock()
			delete(n.approvals, res.ID)
			n.mu.Unlock()
		}
	case agentd.EventStatus:
		var st struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if json.Unmarshal(e.Data, &st) == nil {
			n.mu.Lock()
			m := n.metas[id]
			m.Status, m.Updated = st.Status, e.Time
			if st.Error != "" {
				m.Error = st.Error
			}
			n.metas[id] = m
			n.mu.Unlock()
			_ = n.h.m.SessionStore().Save(m)
			finished = !liveStatus(st.Status)
		}
	case agentd.EventReady:
		// The agent's own session id (for handoffs and terminal mode)
		// would otherwise only arrive with the next session list.
		var r struct {
			ACPSession string `json:"acp_session"`
		}
		if json.Unmarshal(e.Data, &r) == nil && r.ACPSession != "" {
			n.mu.Lock()
			if m, ok := n.metas[id]; ok {
				m.ACPSession = r.ACPSession
				n.metas[id] = m
			}
			n.mu.Unlock()
		}
	case agentd.EventMode:
		var ev agentd.ModeEvent
		if json.Unmarshal(e.Data, &ev) == nil {
			n.mu.Lock()
			if m, ok := n.metas[id]; ok {
				m.PermissionMode, m.ModeGrant = ev.PermissionMode, ev.Grant
				if ev.AgentMode != "" {
					m.Mode = ev.AgentMode
				}
				n.metas[id] = m
				_ = n.h.m.SessionStore().Save(m)
			}
			n.mu.Unlock()
		}
	case agentd.EventConfig:
		var ev agentd.ConfigEvent
		if json.Unmarshal(e.Data, &ev) == nil && (ev.Model != "" || ev.Effort != "") {
			n.mu.Lock()
			if m, ok := n.metas[id]; ok {
				if ev.Model != "" {
					m.Model = ev.Model
				}
				if ev.Effort != "" {
					m.Effort = ev.Effort
				}
				n.metas[id] = m
				_ = n.h.m.SessionStore().Save(m)
			}
			n.mu.Unlock()
		}
	case agentd.EventCheckpoint:
		var raw map[string]json.RawMessage
		if json.Unmarshal(e.Data, &raw) == nil && raw["session"] != nil {
			raw["session"], _ = json.Marshal(id)
			e.Data, _ = json.Marshal(raw)
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if e.Seq <= n.lastSeqLocked(id) {
		return
	}
	if err := n.h.m.SessionStore().Append(id, e); err != nil {
		n.h.log.Warn("node event not stored", "session", id, "err", err)
	}
	n.last[id] = e.Seq
	n.h.m.Relay(e)
	for ch := range n.subs[id] {
		select {
		case ch <- e:
		default:
			delete(n.subs[id], ch)
			close(ch)
		}
	}
	if finished {
		for ch := range n.subs[id] {
			close(ch)
		}
		delete(n.subs, id)
	}
}

// events streams a node session's events from the Hub's copy, then live
// ones as they arrive (also across reconnections).
func (n *node) events(ctx context.Context, id string, since int64) (<-chan agentd.Event, error) {
	n.mu.Lock()
	meta, ok := n.metas[id]
	if !ok {
		n.mu.Unlock()
		return nil, fmt.Errorf("no session %s", id)
	}
	past, err := n.h.m.SessionStore().ReadEvents(id, since)
	if err != nil {
		n.mu.Unlock()
		return nil, err
	}
	live := make(chan agentd.Event, 1024)
	if liveStatus(meta.Status) {
		if n.subs[id] == nil {
			n.subs[id] = map[chan agentd.Event]struct{}{}
		}
		n.subs[id][live] = struct{}{}
	} else {
		close(live)
	}
	n.mu.Unlock()
	out := make(chan agentd.Event)
	go func() {
		defer close(out)
		defer func() {
			n.mu.Lock()
			if _, ok := n.subs[id][live]; ok {
				delete(n.subs[id], live)
				close(live)
			}
			n.mu.Unlock()
		}()
		last := since
		for _, e := range past {
			select {
			case out <- e:
				last = e.Seq
			case <-ctx.Done():
				return
			}
		}
		for {
			select {
			case e, ok := <-live:
				if !ok {
					return
				}
				if e.Seq <= last {
					continue
				}
				select {
				case out <- e:
					last = e.Seq
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// publisher sends events the Hub adds to node sessions, in order.
func (n *node) publisher() {
	for {
		select {
		case <-n.stop:
			return
		case p := <-n.pub:
			r := n.api()
			if r == nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			if err := r.Do(ctx, "POST", "/v1/node/sessions/"+p.local+"/publish", map[string]any{"kind": p.kind, "data": p.data}, nil); err != nil {
				n.h.log.Warn("publish to node failed", "node", n.rec.Name, "err", err)
			}
			cancel()
		}
	}
}

// raw makes an API call whose body is not JSON.
func (n *node) raw(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	r := n.api()
	if r == nil {
		return nil, fmt.Errorf("node %s is offline", n.rec.Name)
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.Base+path, rd)
	if err != nil {
		return nil, err
	}
	res, err := r.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, agentd.MaxAttachment+1))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return nil, fmt.Errorf("%s: %s", n.rec.Name, e.Error)
		}
		return nil, fmt.Errorf("%s: %s", n.rec.Name, res.Status)
	}
	return b, nil
}

// pushGuard gives the node the Hub's guard configuration (when it
// changed): the node applies the session's mode and the guard itself, so
// that bypass and auto-edit keep working while the Hub is unreachable.
func (n *node) pushGuard(ctx context.Context, r *agentd.Remote) {
	b, _ := json.Marshal(n.h.m.Guard().Config())
	n.mu.Lock()
	same := n.guardSent == string(b)
	n.mu.Unlock()
	if same {
		return
	}
	if err := r.Do(ctx, "PUT", "/v1/guard", json.RawMessage(b), nil); err != nil {
		return
	}
	n.mu.Lock()
	n.guardSent = string(b)
	n.mu.Unlock()
}
