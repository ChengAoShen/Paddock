package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/lanshare"
	"paddock/internal/pairing"
	"paddock/internal/providers"
	lanrelay "paddock/internal/relay"
)

// The pool shared on the local network (internal/lanshare), both sides.
//
// Lending: a request the Hub's pool service forwards carries the machine
// it came from (X-Paddock-Device, set by the Hub after the machine's
// handshake). It is served only while sharing is on and that machine is
// paired for it and not removed, within its limits, and never sent on to
// a pool this gateway borrows (no loops) or passed through on a
// credential of its own. What it used is counted for it.
//
// Borrowing: each Hub joined is a provider (lanshare.Provider) whose
// models are tried after this machine's own accounts unless the source
// says first.
//
//	GET    /paddock/share                 the switch, where it listens, the machines and their use, the sources
//	PUT    /paddock/share                 {"on": bool}
//	POST   /paddock/share/offers          a one-time code for a machine to join (sharing must be on)
//	PUT    /paddock/share/peers/{id}      {"requests_day": n, "tokens_day": n}
//	DELETE /paddock/share/peers/{id}      remove a machine: refused from the next request on
//	POST   /paddock/share/sources         {"code": "…"}: use another Hub's pool
//	PUT    /paddock/share/sources/{id}    {"first": bool}
//	DELETE /paddock/share/sources/{id}    stop using it

// PeerLink joins and reaches lending Hubs (internal/lanshare/link): the
// process that runs the gateway gives it (SetPeerLink), so the gateway
// does not depend on the remote-access client.
type PeerLink interface {
	Join(ctx context.Context, code string) (lanshare.Source, error)
	Transport(src lanshare.Source) http.RoundTripper
}

type shareState struct {
	once  sync.Once
	store *lanshare.Store
	reg   *pairing.Registry
	link  PeerLink
	mu    sync.Mutex // sources being changed
}

func (g *Gateway) shareInit() {
	g.share.once.Do(func() {
		g.share.store = lanshare.OpenStore(g.home())
		g.share.reg = pairing.OpenRegistry(g.home())
	})
}

func (g *Gateway) shareStore() *lanshare.Store { g.shareInit(); return g.share.store }

// SetPeerLink lets the gateway borrow other Hubs' pools: those joined
// before become providers now.
func (g *Gateway) SetPeerLink(l PeerLink) {
	g.share.link = l
	srcs, err := lanshare.Sources(g.home())
	if err != nil {
		g.log.Warn("pool sources unreadable", "err", err)
	}
	for _, s := range srcs {
		g.addSource(s)
	}
}

func (g *Gateway) addSource(s lanshare.Source) {
	p := lanshare.NewProvider(s, g.share.link.Transport(s))
	g.pmu.Lock()
	defer g.pmu.Unlock()
	g.providers = slices.DeleteFunc(slices.Clone(g.providers), func(x providers.Provider) bool { return x.ID() == p.ID() })
	g.providers = append(g.providers, p)
	g.byID[p.ID()] = p
}

func (g *Gateway) dropSource(id string) {
	g.pmu.Lock()
	defer g.pmu.Unlock()
	if p, ok := g.byID[id].(*lanshare.Provider); ok {
		if c, ok := p.Client().Transport.(interface{ Close() error }); ok {
			_ = c.Close()
		}
	}
	g.providers = slices.DeleteFunc(slices.Clone(g.providers), func(x providers.Provider) bool { return x.ID() == id })
	delete(g.byID, id)
}

// home is where the sharing files are: ShareHome, else the Paddock home.
func (g *Gateway) home() string {
	if g.ShareHome != "" {
		return g.ShareHome
	}
	return config.Home()
}

type peerKey struct{}

// peerOf is the machine borrowing the pool a request came from ("" for
// this machine's own).
func peerOf(ctx context.Context) string { s, _ := ctx.Value(peerKey{}).(string); return s }

// peerName is how a borrowing machine shows in the routing log.
func peerSession(name string) string { return "lan:" + name }

// withPeers checks a borrowing machine's requests (see above) before the
// routes see them.
func (g *Gateway) withPeers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Paddock-Device")
		if id == "" || !lanshareModelPath(r) {
			next.ServeHTTP(w, r)
			return
		}
		g.shareInit()
		d, err := g.share.reg.Device(id)
		if err != nil || d.Perm != pairing.PermPool || d.Revoked {
			// a device of this Hub never sends model requests (the device
			// policy refuses them), so this is a removed machine's
			http.Error(w, "this machine may not use this Hub's pool", http.StatusForbidden)
			return
		}
		if !lanshare.Load(g.home()).On {
			http.Error(w, lanshare.ErrOff.Error(), http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path != "/v1/messages/count_tokens" {
			if err := g.share.store.Admit(id); err != nil {
				var le *lanshare.LimitError
				if errors.As(err, &le) {
					w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(le.Until).Seconds())+1))
				}
				writeError(w, formatOfPath(r.URL.Path), http.StatusTooManyRequests, "rate_limit_error", err.Error())
				return
			}
		}
		// what the machine sent of its own is not trusted: no session of
		// this Hub's, no credential to pass through
		r.Header.Del("x-paddock-session")
		r.Header.Del("x-api-key")
		r.Header.Del("Authorization")
		r.Header.Set("x-paddock-session", peerSession(d.Name))
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), peerKey{}, id)))
	})
}

func lanshareModelPath(r *http.Request) bool {
	switch r.URL.Path {
	case "/v1/messages", "/v1/messages/count_tokens", "/v1/chat/completions", "/v1/responses", "/v1/models":
		return true
	}
	return strings.HasPrefix(r.URL.Path, "/v1beta/") || strings.HasPrefix(r.URL.Path, "/s/") || strings.HasPrefix(r.URL.Path, "/only/")
}

func formatOfPath(p string) providers.Format {
	switch p {
	case "/v1/chat/completions":
		return providers.Chat
	case "/v1/responses":
		return providers.Responses
	}
	return providers.Anthropic
}

// notBorrowed drops, for a borrowing machine's request, the pools this
// gateway borrows itself: a request is never lent on.
func notBorrowed(ctx context.Context, ts []Target) []Target {
	if peerOf(ctx) == "" {
		return ts
	}
	return slices.DeleteFunc(ts, func(t Target) bool { return t.Provider.Kind() == lanshare.KindLAN })
}

// orderSources puts the borrowed pools among a model's targets after this
// machine's own accounts (as a group's fallback is), or, when a source
// says first, this machine's own after them.
func orderSources(ts []Target) []Target {
	first := false
	for _, t := range ts {
		if lp, ok := t.Provider.(*lanshare.Provider); ok && lp.Source().First {
			first = true
		}
	}
	for i, t := range ts {
		lp, lan := t.Provider.(*lanshare.Provider)
		switch {
		case first && !lan:
			ts[i].fallback = true
		case lan && !lp.Source().First:
			ts[i].fallback = true
		}
	}
	return ts
}

// ShareStatus is GET /paddock/share.
type ShareStatus struct {
	On        bool          `json:"on"`
	Listening bool          `json:"listening"`
	Addrs     []string      `json:"addrs,omitempty"`
	Problem   *ShareProblem `json:"problem,omitempty"`
	Peers     []SharePeer   `json:"peers"`
	Sources   []ShareSource `json:"sources"`
}

// ShareProblem is why the Hub does not share: it could not listen (the
// port is another program's: InUse) or its listener failed; sharing was
// turned off.
type ShareProblem struct {
	Port  int    `json:"port,omitempty"`
	InUse bool   `json:"in_use,omitempty"`
	Error string `json:"error"`
}

// SharePeer is a machine that may borrow the pool.
type SharePeer struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Platform string    `json:"platform,omitempty"`
	PairedAt time.Time `json:"paired_at"`
	lanshare.PeerUse
}

// ShareSource is another Hub's pool this gateway uses.
type ShareSource struct {
	ID       string    `json:"id"` // its provider id
	Name     string    `json:"name"`
	First    bool      `json:"first,omitempty"`
	Models   int       `json:"models"`
	PairedAt time.Time `json:"paired_at"`
}

// shareAddrs is where other machines reach the sharing listener at addr:
// its host when it names one, else this machine's addresses on the local
// and private networks.
func shareAddrs(addr string) []string {
	host, _, _ := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) {
		return []string{addr}
	}
	return lanrelay.Addresses(lanshare.Port(addr))
}

func (g *Gateway) shareAddr() string {
	return lanshare.Load(g.home()).ListenAddr(g.cfg.Listen)
}

func (g *Gateway) getShare(w http.ResponseWriter, r *http.Request) {
	g.shareInit()
	addr := g.shareAddr()
	st := ShareStatus{On: lanshare.Load(g.home()).On, Peers: []SharePeer{}, Sources: []ShareSource{}}
	ls := lanshare.LoadListen(g.home())
	switch {
	case ls.Error != "":
		// the Hub could not listen, or its listener failed: it turned
		// sharing off
		st.Problem = &ShareProblem{Port: ls.Port, InUse: ls.InUse, Error: ls.Error}
	case st.On && ls.Addr != "" && ls.Port > 0:
		// the Hub's own listener, still there (a Hub that crashed left
		// its record)
		if c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(ls.Port)), 300*time.Millisecond); err == nil {
			c.Close()
			st.Listening = true
			st.Addrs = shareAddrs(addr)
		}
	}
	ds, _ := g.share.reg.Devices()
	for _, d := range ds {
		if d.Perm != pairing.PermPool || d.Revoked {
			continue
		}
		st.Peers = append(st.Peers, SharePeer{ID: d.ID, Name: d.Name, Platform: d.Platform, PairedAt: d.PairedAt, PeerUse: g.share.store.Get(d.ID)})
	}
	for _, p := range g.provs() {
		if lp, ok := p.(*lanshare.Provider); ok {
			s := lp.Source()
			st.Sources = append(st.Sources, ShareSource{ID: lp.ID(), Name: s.Name, First: s.First, Models: len(lp.Models(r.Context())), PairedAt: s.PairedAt})
		}
	}
	_ = g.share.store.Flush()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

// ShareWait is how long turning sharing on waits for the Hub to listen
// (it reads the switch every two seconds).
var ShareWait = 3 * time.Second

func (g *Gateway) putShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if lanshare.LoadListen(g.home()).Error != "" {
		_ = lanshare.ClearListen(g.home()) // the last try's reason: this is a new one
	}
	if err := lanshare.SetOn(g.home(), req.On); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	g.log.Info("pool sharing switched", "on", req.On, "by", requester(r))
	if req.On {
		// the Hub's answer (listening, or why not), so the page shows it
		// as it reloads
		for end := time.Now().Add(ShareWait); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ls := lanshare.LoadListen(g.home()); ls.Addr != "" || ls.Error != "" {
				break
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"on": req.On})
}

// ShareOffer is a code for a machine to join the pool.
type ShareOffer struct {
	Code    string    `json:"code"` // the short code (paddock://p/…), what the other machine pastes
	Link    string    `json:"link"` // the same offer whole
	Expires time.Time `json:"expires"`
}

func (g *Gateway) postShareOffer(w http.ResponseWriter, r *http.Request) {
	g.shareInit()
	if !lanshare.Load(g.home()).On {
		http.Error(w, "turn on sharing first", http.StatusConflict)
		return
	}
	hub, err := pairing.LoadOrCreateHub(g.home())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	addrs := shareAddrs(g.shareAddr())
	if len(addrs) == 0 {
		http.Error(w, "this machine has no address on a local network", http.StatusConflict)
		return
	}
	off, err := g.share.reg.CreateOffer(hub, pairing.OfferOptions{Perm: pairing.PermPool, Addrs: addrs})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	g.log.Info("pool sharing code made", "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ShareOffer{Code: off.ShortURL(lanrelay.DefaultURL), Link: off.URL(), Expires: time.Unix(off.Expires, 0)})
}

func (g *Gateway) putSharePeer(w http.ResponseWriter, r *http.Request) {
	g.shareInit()
	id := r.PathValue("id")
	if d, err := g.share.reg.Device(id); err != nil || d.Perm != pairing.PermPool {
		http.Error(w, "no machine "+id, http.StatusNotFound)
		return
	}
	var l lanshare.Limits
	if err := json.NewDecoder(r.Body).Decode(&l); err != nil || l.RequestsDay < 0 || l.TokensDay < 0 {
		http.Error(w, "limits are requests_day and tokens_day, 0 for none", http.StatusBadRequest)
		return
	}
	if err := g.share.store.SetLimits(id, l); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(l)
}

func (g *Gateway) deleteSharePeer(w http.ResponseWriter, r *http.Request) {
	g.shareInit()
	id := r.PathValue("id")
	if d, err := g.share.reg.Device(id); err != nil || d.Perm != pairing.PermPool {
		http.Error(w, "no machine "+id, http.StatusNotFound)
		return
	}
	if err := g.share.reg.Revoke(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = g.share.store.Forget(id)
	g.log.Info("pool sharing: machine removed", "device", id, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func (g *Gateway) postShareSource(w http.ResponseWriter, r *http.Request) {
	if g.share.link == nil {
		http.Error(w, "this gateway cannot join another Hub's pool", http.StatusNotImplemented)
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		http.Error(w, "a code is needed", http.StatusBadRequest)
		return
	}
	g.share.mu.Lock()
	defer g.share.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	src, err := g.share.link.Join(ctx, strings.TrimSpace(req.Code))
	if err != nil {
		http.Error(w, "joining failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	if err := lanshare.EditSources(g.home(), func(l []lanshare.Source) []lanshare.Source {
		l = slices.DeleteFunc(l, func(x lanshare.Source) bool { return x.HubID == src.HubID })
		return append(l, src)
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	g.addSource(src)
	n := 0
	if p, ok := g.provider(src.ID()).(*lanshare.Provider); ok {
		n = len(p.Models(r.Context())) // its list now, so the answer says how many
	}
	g.log.Info("pool source joined", "name", src.Name, "id", src.ID(), "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ShareSource{ID: src.ID(), Name: src.Name, Models: n, PairedAt: src.PairedAt})
}

func (g *Gateway) editSource(w http.ResponseWriter, r *http.Request, remove bool) {
	id := r.PathValue("id")
	var req struct {
		First bool `json:"first"`
	}
	if !remove {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	g.share.mu.Lock()
	defer g.share.mu.Unlock()
	var found *lanshare.Source
	err := lanshare.EditSources(g.home(), func(l []lanshare.Source) []lanshare.Source {
		for i := range l {
			if l[i].ID() == id {
				l[i].First = req.First
				s := l[i]
				found = &s
			}
		}
		if remove {
			l = slices.DeleteFunc(l, func(x lanshare.Source) bool { return x.ID() == id })
		}
		return l
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if found == nil {
		http.Error(w, "no source "+id, http.StatusNotFound)
		return
	}
	g.dropSource(id)
	if !remove && g.share.link != nil {
		g.addSource(*found)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func (g *Gateway) shareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /paddock/share", g.getShare)
	mux.HandleFunc("PUT /paddock/share", g.putShare)
	mux.HandleFunc("POST /paddock/share/offers", g.postShareOffer)
	mux.HandleFunc("PUT /paddock/share/peers/{id}", g.putSharePeer)
	mux.HandleFunc("DELETE /paddock/share/peers/{id}", g.deleteSharePeer)
	mux.HandleFunc("POST /paddock/share/sources", g.postShareSource)
	mux.HandleFunc("PUT /paddock/share/sources/{id}", func(w http.ResponseWriter, r *http.Request) { g.editSource(w, r, false) })
	mux.HandleFunc("DELETE /paddock/share/sources/{id}", func(w http.ResponseWriter, r *http.Request) { g.editSource(w, r, true) })
}
