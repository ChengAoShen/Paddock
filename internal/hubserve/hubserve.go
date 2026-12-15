// Package hubserve runs this machine's Hub for paired devices: the LAN
// listener with its mDNS advertisement, the relay link, pairing
// completion, sessions that reach agentd, the gateway and terminals, and
// notifications (in-app to connected devices, pushes through the relay).
// `paddock hub` and the desktop app (source "This computer") both run it,
// with the same identity and registry files under the Paddock home.
//
// One Hub per Paddock home: Start takes hub.lock there (an OS file lock,
// released when the process ends however it ends) and fails with a
// *BusyError while another process holds it, or while something else
// already listens on the LAN port (an older `paddock hub` without the
// lock). The process that does not host the Hub needs nothing from it:
// pairing offers, permissions and revocations are made in the shared
// registry files, which the running Hub re-reads.
package hubserve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/changed"
	"paddock/internal/config"
	"paddock/internal/pairing"
	"paddock/internal/poollend"
	"paddock/internal/relay"
	"paddock/internal/remote"
	"paddock/internal/team"
)

// SettingsFile is the Hub's remote settings under the Paddock home
// (relay.SettingsFile).
const SettingsFile = relay.SettingsFile

// Settings are where the Hub listens and which relay it uses
// (relay.Settings: the team layer reads them too).
type Settings = relay.Settings

// LoadSettings reads remote.json under home (relay.LoadSettings).
func LoadSettings(home string) (Settings, error) { return relay.LoadSettings(home) }

// RelayFlag reads a --relay value: empty, "off" or "none" is no relay.
func RelayFlag(v string) string {
	if v == "" {
		return ""
	}
	return relay.URL(v)
}

// Addrs is where devices can dial a Hub listening on listen: the listen
// address itself if it names a host, else every LAN / private-network
// address with port.
func Addrs(listen string, port int) []string {
	host, _, _ := net.SplitHostPort(listen)
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) {
		return []string{net.JoinHostPort(host, strconv.Itoa(port))}
	}
	return relay.Addresses(port)
}

// ListenPort is listen's port (relay.DefaultLANPort if it has none).
func ListenPort(listen string) int {
	_, p, err := net.SplitHostPort(listen)
	if err != nil {
		return relay.DefaultLANPort
	}
	n, _ := strconv.Atoi(p)
	return n
}

// Listening reports whether something accepts connections on this
// machine's port.
func Listening(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Options configure a Hub; empty fields take the defaults.
type Options struct {
	Home   string // the Paddock home (config.Home())
	Listen string // LAN address, ":3537"
	Relay  string // resolved relay URL; "" is none
	Agentd string // agentd.DefaultListen
	// Gateway is the gateway's address; default the gateway.json under
	// Home's listen address.
	Gateway string
	MDNS    bool   // advertise on the local network
	Owner   string // who runs it, for BusyError: "paddock hub", "Paddock app"
	Log     *slog.Logger
	// Notify says whether a kind of notification is wanted (the Kind
	// constants: "approvals", "done", "errors", "quota", "mentions"); nil
	// sends them all.
	Notify func(kind string) bool
	// ApprovalsEvery is how often the Hub's Needs-You queue is polled
	// (watchAttention) when agentd runs in another process; 3s. In one
	// process the watcher waits on agentd's change signal instead.
	ApprovalsEvery time.Duration
	// Self is what the Hub tells devices of itself: its Paddock release,
	// "app" or "cli", its system (OS and Arch default to this machine's).
	Self remote.HubSelf
	// Updater updates this Hub's Paddock at a full device's request; nil:
	// it cannot from there.
	Updater remote.HubUpdater
	// Changes subscribes to agentd's change signals when agentd runs in
	// this process (agentd.Manager.OnChange): what devices watch is then
	// read again after a signal instead of on a timer. nil: it is polled.
	// (The Needs-You queue does not need it: watchAttention reads the team
	// layer of this process directly and waits on its Changes.)
	Changes func(fn func(what string)) (stop func())
}

// LockInfo is what hub.lock says about the process holding it.
type LockInfo struct {
	PID     int       `json:"pid"`
	Owner   string    `json:"owner,omitempty"`
	Listen  string    `json:"listen,omitempty"`
	Relay   string    `json:"relay,omitempty"`
	Started time.Time `json:"started"`
}

// BusyError says another process already hosts this home's Hub.
type BusyError struct{ Info LockInfo }

func (e *BusyError) Error() string {
	who := e.Info.Owner
	if who == "" {
		who = "another process"
	}
	if e.Info.PID > 0 {
		return fmt.Sprintf("this machine's Hub already runs in %s (pid %d)", who, e.Info.PID)
	}
	return fmt.Sprintf("this machine's Hub already runs in %s (port %s)", who, e.Info.Listen)
}

// Holder tells which process hosts home's Hub, if one does.
func Holder(home string) (LockInfo, bool) {
	l, err := acquire(home)
	if err == nil {
		l.release()
		return LockInfo{}, false
	}
	return readLock(home), errors.Is(err, errLocked)
}

func lockPath(home string) string { return filepath.Join(home, "hub.lock") }

func readLock(home string) LockInfo {
	var i LockInfo
	if b, err := os.ReadFile(lockPath(home) + ".json"); err == nil {
		_ = json.Unmarshal(b, &i)
	}
	return i
}

// Hub is a running Hub.
type Hub struct {
	ID, Name string
	Listen   string // as configured
	Port     int    // the LAN port listened on
	Relay    string // "" is none
	Server   *remote.Server

	notify func(kind string) bool
	link   *relay.HubLink
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Addrs is where devices can dial this Hub directly.
func (h *Hub) Addrs() []string { return Addrs(h.Listen, h.Port) }

// RelayOnline reports whether the relay link is up.
func (h *Hub) RelayOnline() bool { return h.link != nil && h.link.Online() }

// RelayLimitReached reports whether the relay said today that this Hub's
// room passed its daily share of relayed messages.
func (h *Hub) RelayLimitReached() bool { return h.link != nil && h.link.LimitReached() }

// Done is closed once the Hub has stopped.
func (h *Hub) Done() <-chan struct{} { return h.done }

// Err is why the Hub stopped (nil after Close), once Done is closed.
func (h *Hub) Err() error { <-h.done; return h.err }

// Close stops the Hub: sessions end, the relay link and the LAN listener
// close and hub.lock is released.
func (h *Hub) Close() {
	h.cancel()
	<-h.done
}

// Start brings up the Hub and returns once it listens (the relay link
// connects in the background). It runs until Close or ctx ends.
func Start(ctx context.Context, o Options) (*Hub, error) {
	if o.Home == "" {
		o.Home = config.Home()
	}
	if o.Listen == "" {
		o.Listen = ":" + strconv.Itoa(relay.DefaultLANPort)
	}
	if o.Agentd == "" {
		o.Agentd = agentd.DefaultListen
	}
	if o.Gateway == "" {
		cfg, err := config.Load(filepath.Join(o.Home, "gateway.json"))
		if err != nil {
			return nil, err
		}
		o.Gateway = cfg.Listen
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ApprovalsEvery <= 0 {
		o.ApprovalsEvery = 3 * time.Second
	}
	log := o.Log
	lk, err := acquire(o.Home)
	if errors.Is(err, errLocked) {
		return nil, &BusyError{Info: readLock(o.Home)}
	}
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			lk.release()
		}
	}()
	hub, err := pairing.LoadOrCreateHub(o.Home)
	if err != nil {
		return nil, err
	}
	reg := pairing.OpenRegistry(o.Home)
	ln, err := relay.ListenLAN(o.Listen)
	if err != nil {
		if p := ListenPort(o.Listen); p > 0 && Listening(p) {
			return nil, &BusyError{Info: LockInfo{Owner: "another process", Listen: o.Listen}}
		}
		return nil, fmt.Errorf("listen %s: %w", o.Listen, err)
	}
	port := ln.Port()
	info, _ := json.Marshal(LockInfo{PID: os.Getpid(), Owner: o.Owner, Listen: ln.Addr().String(), Relay: o.Relay, Started: time.Now()})
	_ = os.WriteFile(lockPath(o.Home)+".json", info, 0o600)
	if o.MDNS {
		if err := ln.Advertise(hub.ID()); err != nil {
			log.Warn("mDNS advertising unavailable", "err", err)
		}
	}
	if o.Self.OS == "" {
		o.Self.OS, o.Self.Arch = runtime.GOOS, runtime.GOARCH
	}
	srv := remote.NewServer(remote.ServerOptions{
		Hub: hub, Registry: reg, Log: log, Relay: o.Relay,
		Addrs:   func() []string { return Addrs(o.Listen, port) },
		Self:    o.Self,
		Updater: o.Updater,
		Running: func(ctx context.Context) (int, error) { return RunningAgents(ctx, o.Agentd) },
	})
	srv.Proxy(remote.ServiceAgentd, o.Agentd, remote.AgentdPolicy)
	srv.Proxy(remote.ServiceGateway, o.Gateway, remote.GatewayPolicy)
	// Machines borrowing the pool: their model requests, on the sharing
	// listener only (poollend.go).
	srv.ProxyAs(remote.ServicePool, o.Gateway, pairing.PermPool, poollend.PoolPolicy)
	// Terminals: full devices type, view-only ones watch (TermService).
	srv.HandleStream(remote.ServiceTerm, pairing.PermView, remote.TermService(o.Agentd))
	// Port forwards, for full devices: a loopback port of this machine,
	// or of a node through agentd's tunnel to it (ForwardService).
	srv.HandleStream(remote.ServiceForward, pairing.PermFull, remote.ForwardService(remote.ForwardOptions{
		AllowPorts: remote.ForwardPorts(),
		DialNode: func(ctx context.Context, t remote.ForwardTarget) (net.Conn, error) {
			return remote.DialNodeTunnel(ctx, o.Agentd, t)
		},
	}))

	ctx, cancel := context.WithCancel(ctx)
	h := &Hub{ID: hub.ID(), Name: hub.Name, Listen: o.Listen, Port: port, Relay: o.Relay, Server: srv,
		notify: o.Notify, cancel: cancel, done: make(chan struct{})}
	var link *relay.HubLink
	if o.Relay != "" {
		link, err = relay.NewHubLink(relay.HubOptions{Relay: o.Relay, HubID: hub.ID(), Log: log,
			Token: func() string { return hub.IssueToken("hub", pairing.HubTokenTTL) }})
		if err != nil {
			cancel()
			srv.Close()
			ln.Close()
			return nil, err
		}
		h.link = link
	}
	ok = true

	var wg sync.WaitGroup
	errc := make(chan error, 1)
	goWG := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	goWG(func() {
		if err := srv.ServeLAN(ctx, ln); err != nil && ctx.Err() == nil {
			errc <- err
		}
	})
	goWG(func() { srv.Watch(ctx) })
	if link != nil {
		goWG(func() { _ = link.Run(ctx) })
		goWG(func() { _ = srv.ServeRelay(ctx, link) })
	}
	// A relay the Hub left is served a while longer: a device away while
	// it moved reaches it there and is told the new one.
	olds, err := remote.OldRelays(o.Home, o.Relay, time.Now())
	if err != nil {
		log.Warn("hub: the relays it left could not be read", "err", err)
	}
	for _, old := range olds {
		ol, err := relay.NewHubLink(relay.HubOptions{Relay: old.URL, HubID: hub.ID(), Log: log,
			Token: func() string { return hub.IssueToken("hub", pairing.HubTokenTTL) }})
		if err != nil {
			continue
		}
		octx, ocancel := context.WithDeadline(ctx, old.Until)
		goWG(func() { defer ocancel(); _ = ol.Run(octx) })
		goWG(func() { _ = srv.ServeOldRelay(octx, ol) })
		log.Info("hub: still serving the relay it left", "relay", old.URL, "until", old.Until)
	}
	if o.Changes != nil {
		srv.UseChanges()
		stop := o.Changes(func(string) { srv.Changed() })
		goWG(func() { <-ctx.Done(); stop() })
	}
	// The Needs-You watcher finds agentd's team layer in this process
	// itself (team.Local) and waits on its Changes; see watchAttention.
	goWG(func() { watchAttention(ctx, srv, o, log) })
	goWG(func() { sharePool(ctx, srv, o, log) })
	log.Info("hub serving", "id", hub.ID(), "name", hub.Name, "listen", ln.Addr().String(), "relay", o.Relay, "addrs", h.Addrs())
	go func() {
		select {
		case <-ctx.Done():
		case h.err = <-errc:
		}
		cancel()
		srv.Close()
		ln.Close()
		waited := make(chan struct{})
		go func() { wg.Wait(); close(waited) }()
		select {
		case <-waited:
		case <-time.After(5 * time.Second):
			log.Warn("hub: stopping took too long")
		}
		os.Remove(lockPath(o.Home) + ".json")
		lk.release()
		log.Info("hub stopped", "id", hub.ID())
		close(h.done)
	}()
	return h, nil
}

// Serve runs the Hub until ctx ends (`paddock hub`). ready, if set, is
// closed once it listens.
func Serve(ctx context.Context, o Options, ready chan<- struct{}) error {
	h, err := Start(ctx, o)
	if err != nil {
		return err
	}
	if ready != nil {
		close(ready)
	}
	<-h.Done()
	if h.err != nil {
		return h.err
	}
	return ctx.Err()
}

// The kinds of notification a device is told about; a push carries the
// kind and a count, never what it is about.
const (
	KindApprovals = "approvals"
	KindDone      = "done"
	KindErrors    = "errors"
	KindQuota     = "quota"
	KindMentions  = "mentions"
)

// PushText is a push's body for n events of kind, and its collapse key: a
// summary only ("2 tasks finished"), since the relay and the push services
// see it. ok is false for a kind it does not know.
func PushText(kind string, n int) (body, collapse string, ok bool) {
	one, many := "", ""
	switch kind {
	case KindApprovals:
		one, many = "1 approval waiting", "%d approvals waiting"
	case KindDone:
		one, many = "1 task finished", "%d tasks finished"
	case KindErrors:
		one, many = "1 agent stopped with an error", "%d agents stopped with an error"
	case KindQuota:
		one, many = "A subscription is nearly used up", "%d subscriptions are nearly used up"
	case KindMentions:
		one, many = "1 new message for you", "%d new messages for you"
	default:
		return "", "", false
	}
	if n <= 1 {
		return one, kind, true
	}
	return fmt.Sprintf(many, n), kind, true
}

// PushTextZh is PushText in Chinese, for devices set to Chinese.
func PushTextZh(kind string, n int) string {
	n = max(n, 1)
	switch kind {
	case KindApprovals:
		return fmt.Sprintf("%d 项审批等你处理", n)
	case KindDone:
		return fmt.Sprintf("%d 个任务已完成", n)
	case KindErrors:
		return fmt.Sprintf("%d 个 Agent 因错误停止", n)
	case KindQuota:
		if n == 1 {
			return "有订阅额度即将用尽"
		}
		return fmt.Sprintf("%d 个订阅额度即将用尽", n)
	case KindMentions:
		return fmt.Sprintf("%d 条给你的新消息", n)
	}
	return ""
}

// Notify tells devices that n events of kind (not approvals, which
// watchAttention follows itself) need a look: in-app to connected ones, a
// push to the others, if the Hub's Notify option wants that kind. The push
// leaves the icon's badge alone. It returns how many devices were reached.
func (h *Hub) Notify(ctx context.Context, kind string, n int) (int, error) {
	return h.NotifyPreview(ctx, kind, n, nil)
}

// NotifyPreview includes localized event text for phones that registered a preview key.
func (h *Hub) NotifyPreview(ctx context.Context, kind string, n int, preview *remote.PushPreview) (int, error) {
	body, collapse, ok := PushText(kind, n)
	if !ok || kind == KindApprovals || n <= 0 {
		return 0, nil
	}
	if h.notify != nil && !h.notify(kind) {
		return 0, nil
	}
	return h.Server.Notify(ctx, remote.Notification{Title: "Paddock", Body: body, BodyZh: PushTextZh(kind, n), Collapse: collapse, Kind: kind, KeepBadge: true, Preview: preview})
}

// RunningAgents counts the agents running on this machine (agentd at
// addr): those an update or a restart of its agentd stops. Agents on
// other machines keep running.
func RunningAgents(ctx context.Context, addr string) (int, error) {
	var list []struct {
		Status string `json:"status"`
		Node   string `json:"node"`
	}
	if err := remote.Local(remote.LocalOptions{Agentd: addr}).Get(ctx, "http://agentd/v1/sessions", &list); err != nil {
		return 0, err
	}
	n := 0
	for _, s := range list {
		switch s.Status {
		case agentd.StatusStarting, agentd.StatusIdle, agentd.StatusRunning, agentd.StatusWaiting:
			if s.Node == "" {
				n++
			}
		}
	}
	return n, nil
}

// attentionItem is an item of the Hub's one Needs-You queue (GET
// /v1/attention, internal/team attention.go), as the watcher reads it.
type attentionItem struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	SubKind     string    `json:"sub_kind"`
	Agent       string    `json:"agent"`
	ProjectName string    `json:"project_name"`
	Title       string    `json:"title"`
	Detail      string    `json:"detail"`
	Created     time.Time `json:"created"`
}

// needsYou: the item waits on the person (what the badge counts): not a
// message, not finished work to review.
func (it attentionItem) needsYou() bool { return it.Kind != "message" && it.Kind != "review" }

// attentionKind is the notification kind of a Needs-You item ("" for one
// that is not notified: a deadline, work to review).
func attentionKind(it attentionItem) string {
	switch it.Kind {
	case "approval":
		return KindApprovals
	case "blocked":
		return KindErrors
	case "message":
		return KindMentions
	}
	return ""
}

// AttentionSafety is how often the Needs-You watcher looks when nothing
// told it of a change, while the team layer runs in this process; a look
// a change starts comes attentionDebounce after it.
var (
	AttentionSafety   = time.Minute
	attentionDebounce = changed.Debounce{Settle: 300 * time.Millisecond, Gap: time.Second}
)

// notifier sends a notification to devices (remote.Server).
type notifier interface {
	Notify(ctx context.Context, n remote.Notification) (int, error)
}

// attentionSource reads the Needs-You queue: in-process from the team
// layer when this process serves agentd (team.Local), with its change
// signal; else over agentd's API, polled (wake is nil).
type attentionSource struct {
	agentd string
	hub    *team.Hub
	c      *remote.Client
}

func (a *attentionSource) wake() *changed.Signal {
	if a.hub == nil {
		return nil
	}
	return a.hub.Manager().Changes()
}

// attentionReads counts the watcher's reads of the queue (tests: an idle
// Hub reads none between its safety looks).
var attentionReads atomic.Int64

func (a *attentionSource) read(ctx context.Context) ([]attentionItem, error) {
	attentionReads.Add(1)
	if a.hub != nil {
		list := a.hub.Attention()
		out := make([]attentionItem, len(list))
		for i, it := range list {
			out[i] = attentionItem{ID: it.ID, Kind: it.Kind, SubKind: it.SubKind, Agent: it.Agent,
				ProjectName: it.ProjectName, Title: it.Title, Detail: it.Detail, Created: it.Created}
		}
		return out, nil
	}
	if a.c == nil {
		a.c = remote.Local(remote.LocalOptions{Agentd: a.agentd})
	}
	var items []attentionItem
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err := a.c.Get(rctx, "http://agentd/v1/attention", &items)
	return items, err
}

// watchAttention notifies devices of what newly needs the person, read
// from the Hub's one Needs-You queue (the source the App's queue, its
// desktop notifications and the Secretary's brief read too): an approval,
// an agent stopped (blocked, failed, an error, a conflict), a message. In
// app to connected devices, a push through the relay to the others. An
// approval's push sets the badge to the Needs-You count and goes only to
// devices that may answer it.
//
// When agentd and its team layer run in this process (the desktop app,
// `paddock hub --all`) it reads the queue in-process and looks only when
// agentd's Changes says something happened (an approval asked or
// answered, a session stopped, a message stored), 300 ms after, at most
// once a second, and once a minute besides. When agentd runs in another
// process it asks its API every ApprovalsEvery, as before.
func watchAttention(ctx context.Context, srv notifier, o Options, log *slog.Logger) {
	safety := AttentionSafety
	reg, stopReg := team.LocalChanged.Subscribe()
	defer stopReg()
	src := &attentionSource{agentd: o.Agentd}
	var wake <-chan struct{}
	stopWake := func() {}
	defer func() { stopWake() }()
	var previous map[string]bool // nil until the first read: the baseline
	d := attentionDebounce
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	first := true
	for {
		if h := team.Local(o.Agentd); h != src.hub || first {
			stopWake()
			src.hub = h
			wake, stopWake = src.wake().Subscribe()
		}
		every := safety
		if src.hub == nil {
			every = o.ApprovalsEvery
		}
		if !first {
			t.Reset(every)
			select {
			case <-ctx.Done():
				return
			case <-reg:
				continue // the team layer came or went: read from where it is now
			case <-t.C:
				d.Looked()
			case <-wake:
				if !d.Wait(ctx, wake) {
					return
				}
			}
		}
		first = false
		items, err := src.read(ctx)
		if err != nil {
			continue
		}
		previous = notifyAttention(ctx, srv, o, log, items, previous)
	}
}

// notifyAttention notifies devices of the items new since previous (nil:
// this read is the baseline) and returns what is there now.
func notifyAttention(ctx context.Context, srv notifier, o Options, log *slog.Logger, items []attentionItem, previous map[string]bool) map[string]bool {
	current := make(map[string]bool, len(items))
	fresh := map[string][]attentionItem{}
	needs, approvals := 0, 0
	for _, it := range items {
		current[it.ID] = true
		if it.needsYou() {
			needs++
		}
		kind := attentionKind(it)
		if kind == KindApprovals {
			approvals++
		}
		// The first read is the baseline for stops and messages (a
		// restart does not tell them again); an approval waiting then is
		// told, as it always was.
		if !previous[it.ID] && kind != "" && (previous != nil || kind == KindApprovals) {
			fresh[kind] = append(fresh[kind], it)
		}
	}
	for _, kind := range []string{KindApprovals, KindErrors, KindMentions} {
		list := fresh[kind]
		if len(list) == 0 || o.Notify != nil && !o.Notify(kind) {
			continue
		}
		latest := list[0]
		for _, it := range list {
			if it.Created.After(latest.Created) {
				latest = it
			}
		}
		n := needsYouNotification(kind, len(list), approvals, needs, latest)
		nctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		reached, err := srv.Notify(nctx, n)
		cancel()
		log.Info("needs you", "kind", kind, "new", len(list), "notified", reached, "err", err)
	}
	return current
}

// needsYouNotification is the notification for fresh new Needs-You items of kind:
// for approvals the count of all waiting (approvals) and the badge
// (needs), for the rest the count of new ones; latest is previewed.
func needsYouNotification(kind string, fresh, approvals, needs int, latest attentionItem) remote.Notification {
	n := fresh
	if kind == KindApprovals {
		n = approvals
	}
	body, collapse, _ := PushText(kind, n)
	out := remote.Notification{Title: "Paddock", Body: body, BodyZh: PushTextZh(kind, n), Collapse: collapse, Kind: kind,
		Preview: attentionPreview(kind, latest)}
	if kind == KindApprovals {
		out.Badge, out.Need = needs, pairing.PermApprove
	} else {
		out.KeepBadge = true
	}
	return out
}

// attentionPreview is the sealed preview of a Needs-You item.
func attentionPreview(kind string, it attentionItem) *remote.PushPreview {
	switch kind {
	case KindApprovals:
		english, chinese := "Waiting for approval", "等待审批"
		if it.SubKind == "question" {
			english, chinese = "Asked you a question", "向你提了问题"
		}
		return remote.NewPushPreview(remote.PreviewTitle(it.Agent, it.ProjectName), english, chinese, it.Title)
	case KindErrors:
		return remote.NewPushPreview(remote.PreviewTitle(it.Agent, it.ProjectName, it.Title), "Stopped", "已停下", it.Detail)
	case KindMentions:
		return remote.NewPushPreview(remote.PreviewTitle(it.Agent, it.ProjectName, it.Title), "Messaged you", "给你发了消息", it.Detail)
	}
	return nil
}
