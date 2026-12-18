package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/client"
	"paddock/internal/config"
	"paddock/internal/hubserve"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/remote"
	"paddock/internal/signinimport"
)

// Remote access (docs/DISTRIBUTED.md §10): a phone or laptop pairs with a
// Hub by scanning its QR code, then reaches the Hub's agentd and gateway
// through internal/remote — LAN first, then known addresses, then the
// end-to-end encrypted relay. The data layer is the same Live source with
// remote.Client's HTTP transport underneath.

type hubLink struct {
	// mu guards the fields; it is never held while the Hub is reached,
	// since the pages take it as they draw (Devices: the forwarded ports).
	mu     sync.Mutex
	dir    string // where this device keeps device.json and hubs.json
	client *remote.Client
	rec    *pairing.HubRecord
	token  string // push token, once the OS gave one
	gen    int    // counts close: a connection made meanwhile is dropped
	// dialing lets one connection try at a time; failed is the last one
	// that failed, for the calls that waited for it.
	dialing  sync.Mutex
	failedID string
	failedAt time.Time
	failErr  error
	// live is the source of the Hub liveID, told what the Hub says
	// changed (watcher).
	live   *client.Live
	liveID string
}

func (h *hubLink) setWatcher(id string, l *client.Live) {
	h.mu.Lock()
	h.live, h.liveID = l, id
	h.mu.Unlock()
}

// watcher is the source of the Hub id, if it is the one made last.
func (h *hubLink) watcher(id string) *client.Live {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.liveID == id {
		return h.live
	}
	return nil
}

// hubNotice is a Hub's notice of what changed, as a source takes it.
func hubNotice(m remote.Message) client.HubNotice {
	n := client.HubNotice{Watch: m.Watch, Changed: m.Changed}
	for _, p := range m.Parts {
		n.Parts = append(n.Parts, client.NoticePart{URL: p.URL, ETag: p.ETag, Status: p.Status, Type: p.Type, Header: p.Header,
			Base: p.Base, Z: p.Z, JSON: p.JSON})
	}
	return n
}

var link = &hubLink{}

func (h *hubLink) device() (*pairing.Device, error) {
	return pairing.LoadOrCreateDevice(h.dir)
}

func (h *hubLink) hubs() *pairing.Hubs { return pairing.OpenHubs(h.dir) }

// HubSummary is a paired Hub as the pages show it.
type HubSummary struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Perm     string    `json:"perm"`
	PairedAt time.Time `json:"paired_at"`
	Route    string    `json:"route,omitempty"`
	Current  bool      `json:"current,omitempty"`
}

// connect opens (or reuses) the connection to the chosen Hub.
func (h *hubLink) connect(ctx context.Context, id string) (*remote.Client, *pairing.HubRecord, error) {
	if c, rec := h.current(id); c != nil {
		return c, rec, nil
	}
	asked := time.Now()
	h.dialing.Lock()
	defer h.dialing.Unlock()
	if c, rec := h.current(id); c != nil {
		return c, rec, nil // another call connected while this one waited
	}
	h.mu.Lock()
	if h.failedID == id && h.failedAt.After(asked) {
		err := h.failErr // another call tried while this one waited
		h.mu.Unlock()
		return nil, nil, err
	}
	old, gen := h.client, h.gen
	h.client, h.rec = nil, nil
	h.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	c, rec, err := h.dial(ctx, id)
	h.mu.Lock()
	if err != nil {
		h.failedID, h.failedAt, h.failErr = id, time.Now(), err
		h.mu.Unlock()
		return nil, nil, err
	}
	if h.gen != gen {
		h.mu.Unlock()
		_ = c.Close()
		return nil, nil, errors.New("the Hub was left while connecting to it")
	}
	h.client, h.rec = c, rec
	token := h.token
	h.mu.Unlock()
	if token != "" {
		go h.registerPush(c)
	}
	return c, rec, nil
}

// current is the open connection to the Hub id, if any.
func (h *hubLink) current(id string) (*remote.Client, *pairing.HubRecord) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.client != nil && h.rec != nil && h.rec.ID == id {
		return h.client, h.rec
	}
	return nil, nil
}

// dial reaches the Hub id, within remote.ConnectTimeout.
func (h *hubLink) dial(ctx context.Context, id string) (*remote.Client, *pairing.HubRecord, error) {
	dev, err := h.device()
	if err != nil {
		return nil, nil, err
	}
	rec, err := h.hubs().Get(id)
	if err != nil {
		return nil, nil, fmt.Errorf("no paired Hub %s: %w", id, err)
	}
	ctx, cancel := context.WithTimeout(ctx, remote.ConnectTimeout)
	defer cancel()
	c, err := remote.Connect(ctx, remote.ClientOptions{Device: dev, Hub: *rec, Store: h.hubs(), HandshakeTimeout: hubHandshake,
		OnMessage: func(m remote.Message) {
			// Only a notification means the Hub changed something; the
			// token and address messages that follow every connect would
			// add a second whole read to the first one. A notice of what
			// changed among the reads the Hub watches goes to the source,
			// whose watcher shows it (client.HubNotice).
			if m.T != "notify" {
				return
			}
			if m.Watch != "" {
				if l := h.watcher(id); l != nil {
					l.HubNotice(hubNotice(m))
				}
				return
			}
			data.refreshSoon()
		}})
	if err != nil {
		return nil, nil, err
	}
	return c, rec, nil
}

// hubHandshake bounds each handshake with the Hub; 0 is remote's default
// (tests shorten it).
var hubHandshake time.Duration

func (h *hubLink) close() {
	h.mu.Lock()
	c := h.client
	h.client, h.rec = nil, nil
	h.gen++
	h.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

// source makes the "hub" data source: Live over the remote transport.
// It connects in the background; until then the workspace says offline.
//
// The source keeps no connection of its own: it uses the link's, which the
// link closes when it connects to another Hub or leaves this one. A source
// that held on to its first connection read nothing after that, the Hub
// shown offline for good although it answered (re-pairing, switching Hubs).
// A source the link no longer uses (another made since: the app switched
// source) connects no more: its reads still under way would close the
// connection of the source in use.
func (h *hubLink) source(id string) client.Source {
	get := func() *remote.Client { c, _ := h.current(id); return c }
	var relayLimit atomic.Bool
	name := id
	if rec, err := h.hubs().Get(id); err == nil {
		name = rec.Name
	}
	var self atomic.Pointer[client.Live] // src, once made
	tr := &lazyTransport{get: func(ctx context.Context) (*remote.Client, error) {
		if l := h.watcher(id); l == nil || l != self.Load() {
			return nil, errSourceLeft
		}
		cl, _, err := h.connect(ctx, id)
		return cl, err
	}}
	src := client.NewHub(client.HubOptions{
		Name: name, Transport: tr, Gateway: "http://" + remote.ServiceGateway, Agentd: "http://" + remote.ServiceAgentd,
		Bundle: "http://" + remote.ServiceHub, FileURL: fileURL,
		// A phone in the background lets its relay link go (remote.Client.Away).
		Away: func(away bool) {
			if cl := get(); cl != nil {
				cl.Away(away)
			}
		},
		// This computer's agent sign-ins, offered to the Hub's pool.
		Local: localSignIns(),
		Link: func() (string, string) {
			cl := get()
			if cl == nil {
				return "", ""
			}
			return string(cl.Route()), string(cl.Perm())
		},
		HubSelf: func(ctx context.Context) (string, string, error) {
			cl := get()
			if cl == nil {
				return "", "", errors.New("not connected")
			}
			w, err := cl.Whoami(ctx)
			// asked with the release, once a minute; unknown (not busy)
			// while the Hub does not answer
			relayLimit.Store(err == nil && w.Hub.RelayLimit)
			return w.Hub.Release, w.Hub.Build, err
		},
		RelayLimit: relayLimit.Load,
		Paired: func(ctx context.Context) ([]client.Device, error) {
			cl := get()
			if cl == nil || !cl.Perm().Allows(pairing.PermFull) {
				return nil, errors.New("listing devices needs full permission")
			}
			// read with the workspace (bundled, and watched), else alone
			var ds []pairing.PairedDevice
			handled, err := client.HubGet(ctx, "/v1/devices", &ds)
			if !handled {
				ds, err = cl.Devices(ctx)
			}
			if err != nil {
				return nil, err
			}
			out := pairedDevices(pairing.Listed(ds))
			// This computer is one of them, connected: it is asking.
			if me, err := h.device(); err == nil {
				markThis(out, me.ID(), string(cl.Route()))
			}
			return out, nil
		},
	})
	self.Store(src)
	h.setWatcher(id, src)
	return src
}

// pair completes a scanned or pasted pairing offer and, with use, switches
// to the Hub.
func (h *hubLink) pair(ctx context.Context, offer string, use bool) (*HubSummary, error) {
	dev, err := h.device()
	if err != nil {
		return nil, err
	}
	name, _ := os.Hostname()
	if isPhone() {
		name = map[string]string{"ios": "iPhone", "android": "Android phone"}[runtime.GOOS]
	}
	rec, err := remote.Pair(ctx, remote.PairOptions{Device: dev, Offer: strings.TrimSpace(offer), Name: name,
		Platform: platformName(), Store: h.hubs()})
	if err != nil {
		return nil, err
	}
	if !use {
		return &HubSummary{ID: rec.ID, Name: rec.Name, Perm: string(rec.Perm), PairedAt: rec.PairedAt}, nil
	}
	settings.update(func(s *Settings) { s.Source, s.Hub = "hub", rec.ID })
	data.use("hub")
	if phone != nil {
		go phone.registerPush()
	}
	return &HubSummary{ID: rec.ID, Name: rec.Name, Perm: string(rec.Perm), PairedAt: rec.PairedAt, Current: true}, nil
}

func platformName() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// setPushToken keeps the OS's push token and registers it with the Hub,
// whose relay pushes "N approvals waiting" when the app is closed.
func (h *hubLink) setPushToken(t string) {
	h.mu.Lock()
	h.token = t
	c := h.client
	h.mu.Unlock()
	if c != nil {
		go h.registerPush(c)
	}
}

func (h *hubLink) registerPush(c *remote.Client) {
	h.mu.Lock()
	t := h.token
	var hubID string
	if h.client == c && h.rec != nil {
		hubID = h.rec.ID
	}
	h.mu.Unlock()
	if t == "" || hubID == "" {
		return
	}
	target := pairing.PushTarget{Platform: "fcm", Token: t}
	if runtime.GOOS == "ios" {
		// Development builds (mygo dev) get sandbox APNs tokens; release
		// builds (mygo build: TestFlight, the App Store) production ones,
		// which the sandbox refuses as BadDeviceToken.
		target = pairing.PushTarget{Platform: "apns", Token: t, Topic: appIdentifier,
			Sandbox: mygo.IsDev() && os.Getenv("PADDOCK_APNS_PRODUCTION") == ""}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	id := sha256.Sum256([]byte(hubID))
	var preview struct {
		Key      string `json:"key"`
		Language string `json:"language"`
	}
	if err := mygo.Native("push").Call(ctx, "previewKey", map[string]string{"id": fmt.Sprintf("%x", id[:8])}, &preview); err == nil {
		target.PreviewKey = preview.Key
		if preview.Language == "zh" || strings.HasPrefix(preview.Language, "zh-") {
			target.Language = "zh"
		}
	}
	if err := c.RegisterPush(ctx, target); err != nil {
		log.Printf("push: register with hub: %v", err)
	}
}

// errSourceLeft is a read of a Hub source the app no longer uses.
var errSourceLeft = errors.New("this Hub source is no longer in use")

// lazyTransport sends requests through the Hub connection, opening it on
// the first request (and again after it failed).
type lazyTransport struct {
	get func(ctx context.Context) (*remote.Client, error)
}

func (t *lazyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c, err := t.get(r.Context())
	if err != nil {
		return nil, err
	}
	return c.HTTPClient().Transport.RoundTrip(r)
}

// ── This machine as a Hub ──────────────────────────────────

// The desktop on the Hub machine manages the Hub's paired devices
// directly in its registry (as `paddock devices` does): the Hub hosted
// here applies a change at once, a `paddock hub` within two seconds.

func hubRegistry() *pairing.Registry { return pairing.OpenRegistry(config.Home()) }

func pairedDevices(ds []pairing.PairedDevice) []client.Device {
	var out []client.Device
	names := map[string]string{}
	for _, d := range ds {
		names[d.ID] = d.Name
	}
	for _, d := range ds {
		if d.Perm == pairing.PermPool {
			continue // a machine borrowing the pool: Settings › Privacy lists it
		}
		kind := "desktop"
		if d.Platform == "ios" || d.Platform == "android" {
			kind = "phone"
		}
		// The Hub says who is connected now; a Hub from before that keeps
		// last_seen from connecting only, which a recent one stands for.
		online := (d.Online || !d.LastSeen.IsZero() && time.Since(d.LastSeen) < 2*time.Minute) && !d.Revoked
		out = append(out, client.Device{ID: "dev:" + d.ID, Name: d.Name, Kind: kind, OS: d.Platform, Online: online,
			LastSeen: d.LastSeen, Perm: string(d.Perm), Route: d.LastRoute, Revoked: d.Revoked})
		if d.PairedBy != "" {
			from := names[d.PairedBy]
			if from == "" {
				from = d.PairedBy[:min(6, len(d.PairedBy))]
			}
			out[len(out)-1].PairedFrom = from
		}
	}
	return out
}

// markThis marks this device among the Hub's paired ones: online, by the
// route it is asking over, whatever the list says.
func markThis(out []client.Device, id, route string) {
	for i := range out {
		if out[i].This = out[i].ID == "dev:"+id; out[i].This && !out[i].Revoked {
			out[i].Online, out[i].LastSeen = true, time.Now()
			if route != "" {
				out[i].Route = route
			}
		}
	}
}

// joinedHub is the Hub of another computer this one works with now
// (Devices: the source is "hub"), connected; nil when this computer's
// own Hub is the one.
func joinedHub(ctx context.Context) (*remote.Client, error) {
	st := settings.get()
	if st.Source != "hub" || st.Hub == "" {
		return nil, nil
	}
	c, _, err := link.connect(ctx, st.Hub)
	return c, err
}

// hubErr says why the joined Hub refused a device request: too old to
// know it, or what it answered (a refusal's reason without its status).
func hubErr(err error) error {
	var se *remote.StatusError
	switch {
	case errors.Is(err, remote.ErrHubTooOld):
		return client.OldHub(client.OldHubPairing)
	case errors.As(err, &se) && se.Body != "":
		return errors.New(strings.TrimSpace(se.Body))
	}
	return err
}

// localPaired lists this Hub's paired devices; those connected to the
// Hub hosted here are online, with their route.
func localPaired(ctx context.Context) ([]client.Device, error) {
	ds, err := hubRegistry().Devices()
	if err != nil {
		return nil, err
	}
	live := liveSessions()
	for i := range ds {
		if _, ok := live[ds[i].ID]; ok {
			ds[i].Online = true
		}
	}
	out := pairedDevices(pairing.Listed(ds))
	for i := range out {
		if r, ok := live[strings.TrimPrefix(out[i].ID, "dev:")]; ok && !out[i].Revoked {
			out[i].Online, out[i].Route = true, r
		}
	}
	return out, nil
}

// PairingOffer is a one-time code for a device to pair with this Hub.
type PairingOffer struct {
	URL string `json:"url"` // the code the device scans (the app draws it)
	// Short is the same offer as a short code, which phones from 0.0.8
	// read; URL is then the compatibility code ("" from an older Hub).
	Short   string `json:"short,omitempty"`
	Expires int64  `json:"expires"`
	Perm    string `json:"perm"`
	Relay   string `json:"relay,omitempty"`
}

// CreatePairingOffer opens a pairing offer on this machine's Hub, for a
// phone to scan. perm is view, approve or full.
func (s *Shell) CreatePairingOffer(perm string) (*PairingOffer, error) {
	if isPhone() {
		return nil, errors.New("a phone pairs with a Hub; it is not one")
	}
	p, err := pairing.ParsePerm(perm)
	if err != nil {
		return nil, err
	}
	// This computer joined another computer's Hub: that Hub makes the
	// offer (this device needs full permission there), with its routes;
	// the device pairs with it, not with this computer.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if cl, err := joinedHub(ctx); err != nil {
		return nil, err
	} else if cl != nil {
		rep, err := cl.CreateOffer(ctx, p, "")
		if err != nil {
			return nil, hubErr(err)
		}
		return &PairingOffer{URL: rep.URL, Short: rep.Short, Expires: rep.Expires, Perm: string(rep.Perm), Relay: rep.Relay}, nil
	}
	home := config.Home()
	hub, err := pairing.LoadOrCreateHub(home)
	if err != nil {
		return nil, err
	}
	// Where the Hub serving this machine listens, and its relay: the one
	// this app hosts, or a `paddock hub` running here (hubhost.go).
	addrs, relayURL, err := hubOfferRoutes()
	if err != nil {
		return nil, err
	}
	off, err := hubRegistry().CreateOffer(hub, pairing.OfferOptions{Perm: p, Addrs: addrs, Relay: relayURL})
	if err != nil {
		return nil, err
	}
	return &PairingOffer{URL: off.URL(), Short: off.ShortURL(relay.DefaultURL), Expires: off.Expires, Perm: string(p), Relay: relayURL}, nil
}

// remoteJSON is the Hub's remote settings file (remote.json under the
// Paddock home), shared with `paddock hub` and `paddock pair`.
func remoteJSON() string { return filepath.Join(config.Home(), "remote.json") }

// hubRelay is the relay this Hub uses and puts in its pairing offers:
// remote.json's "relay", overridden by PADDOCK_RELAY, resolved by
// relay.URL (unset is wss://relay.paddock.ing, "off" is none).
func hubRelay() string {
	st, _ := hubserve.LoadSettings(config.Home())
	return st.Relay
}

// RelayEnabled tells whether this Hub uses the relay for devices away
// from home (Settings › Phones & remote).
func (s *Shell) RelayEnabled() bool { return hubRelay() != "" }

// SetRelayEnabled turns the relay on or off in remote.json, keeping its
// other settings and a relay of one's own. Off: pairing offers carry no
// relay and the Hub hosted here leaves it at once (a `paddock hub` on its
// next start); paired phones use the local network or a private one
// (Tailscale).
func (s *Shell) SetRelayEnabled(on bool) error {
	m := map[string]any{}
	path := remoteJSON()
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("remote.json: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	cur, _ := m["relay"].(string)
	switch {
	case on && relay.URL(cur) == "":
		delete(m, "relay") // the default relay
	case !on:
		m["relay"] = "off"
	default:
		return nil
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return err
	}
	hubRelayChanged()
	return nil
}

// SetDevicePerm changes a paired device's permission (view, approve,
// full); a connected device gets it at once.
func (s *Shell) SetDevicePerm(id, perm string) error {
	p, err := pairing.ParsePerm(perm)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if cl, err := joinedHub(ctx); err != nil {
		return err
	} else if cl != nil {
		// Another computer's Hub: it changes it (not this device's own).
		if err := cl.SetDevicePerm(ctx, strings.TrimPrefix(id, "dev:"), p); err != nil {
			return hubErr(err)
		}
		data.refreshSoon()
		return nil
	}
	if err := hubRegistry().SetPerm(strings.TrimPrefix(id, "dev:"), p); err != nil {
		return err
	}
	hubAfterChange()
	data.refreshSoon()
	return nil
}

// RevokeDevice revokes a paired device: it is disconnected and refused.
func (s *Shell) RevokeDevice(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if cl, err := joinedHub(ctx); err != nil {
		return err
	} else if cl != nil {
		if err := cl.RevokeDevice(ctx, strings.TrimPrefix(id, "dev:")); err != nil {
			return hubErr(err)
		}
		data.refreshSoon()
		return nil
	}
	if err := hubRegistry().Revoke(strings.TrimPrefix(id, "dev:")); err != nil {
		return err
	}
	hubAfterChange()
	data.refreshSoon()
	return nil
}

// Hubs lists the Hubs this device has paired with.
func (s *Shell) Hubs() ([]HubSummary, error) {
	recs, err := link.hubs().List()
	if err != nil {
		return nil, err
	}
	cur := settings.get().Hub
	var out []HubSummary
	for _, r := range recs {
		hs := HubSummary{ID: r.ID, Name: r.Name, Perm: string(r.Perm), PairedAt: r.PairedAt, Current: r.ID == cur && settings.get().Source == "hub"}
		if c, _ := link.current(r.ID); c != nil {
			hs.Route = string(c.Route())
		}
		out = append(out, hs)
	}
	return out, nil
}

// UseHub switches to a paired Hub.
func (s *Shell) UseHub(id string) error {
	if _, err := link.hubs().Get(id); err != nil {
		return err
	}
	settings.update(func(st *Settings) { st.Source, st.Hub = "hub", id })
	data.use("hub")
	return nil
}

// ForgetHub removes a paired Hub from this device.
func (s *Shell) ForgetHub(id string) error {
	cur := settings.get().Hub == id
	if cur {
		link.close()
	}
	// Removed first: once no Hub is left, a phone offers the sample again
	// (Platform().Sample, re-read on the settings change below).
	err := link.hubs().Remove(id)
	if cur {
		src := defaultSource() // a phone without a Hub: the empty workspace
		settings.update(func(st *Settings) { st.Hub = ""; st.Source = src })
		data.use(src)
	}
	dropWorkspaceCache(id) // what this device kept of it goes with it
	return err
}

// appIdentifier is the bundle id (mygo.json), the APNs topic.
const appIdentifier = "ing.paddock.app"

// localSignIns is this computer's agent sign-ins (internal/signinimport),
// which a Hub it is joined to offers to add to its pool; a phone has
// none.
func localSignIns() *client.LocalSignIns {
	if isPhone() {
		return nil
	}
	name, _ := os.Hostname()
	return &client.LocalSignIns{Name: name, Find: signinimport.Recent, Export: signinimport.Export}
}
