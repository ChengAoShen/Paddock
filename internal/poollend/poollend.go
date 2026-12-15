// Package poollend lets other machines' Paddock on the local network use
// this Hub's pool of subscriptions (Settings › Privacy › Share
// subscriptions on the local network), the way Magpie shares its gateway
// with "Remote magpie" (the design, not the code), on Paddock's own device
// pairing.
//
// The sharing side (the lender):
//   - Off by default. While on (remote.json "share": true), the Hub listens
//     on its own port of the local network (the gateway's port + 4, 3539;
//     "share_listen" moves it) and serves there only machines paired for
//     it, and only their model requests (PoolPolicy). The Hub's other
//     listeners refuse them, and this one refuses every other device.
//   - A machine joins with a one-time pairing code the owner shows here
//     (pairing.PermPool): the same Noise handshake as a phone's, so the
//     traffic is encrypted and each request is authenticated as that
//     machine. Nothing is served to a machine that is not paired.
//   - Each machine is listed with what it used today and in all, can be
//     given limits (requests and tokens a day), and can be removed, which
//     ends its access at once (the next request is refused, its session is
//     dropped as the registry is written; within 30 seconds when that
//     write is another process's).
//   - The credentials never leave: the machine sends a model request, this
//     Hub's gateway routes it to one of its accounts and streams the answer
//     back.
//
// The borrowing side: each Hub joined is a Source (poolsources.json), a
// provider of the gateway (Provider) whose models are the lender's, tried
// after this machine's own accounts unless First says before. Its traffic
// goes over the paired link (internal/poollend/link).
package poollend

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"

	"paddock/internal/changed"
	"paddock/internal/pairing"
)

// SettingsFile holds the switch, beside the Hub's relay settings.
const SettingsFile = "remote.json"

// Settings are the sharing switch and where it listens.
type Settings struct {
	On     bool   `json:"share,omitempty"`
	Listen string `json:"share_listen,omitempty"` // e.g. ":3539"; "" is the gateway's port + 4
}

// PortOffset is the sharing port's distance from the gateway's (3535 →
// 3539; 3536-3538 are the agent service, devices and nodes).
const PortOffset = 4

// Load reads the switch under home; a missing or broken file is off.
func Load(home string) Settings {
	var s Settings
	if b, err := os.ReadFile(filepath.Join(home, SettingsFile)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// SetOn turns sharing on or off, keeping the file's other settings.
func SetOn(home string, on bool) error {
	path := filepath.Join(home, SettingsFile)
	m := map[string]json.RawMessage{}
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
	}
	if on {
		m["share"] = json.RawMessage("true")
	} else {
		delete(m, "share")
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	Switched.Notify()
	return nil
}

// Switched is notified each time SetOn writes the switch in this
// process: the Hub's sharing loop waits on it rather than re-reading the
// file every two seconds.
var Switched changed.Signal

// switchers counts the gateways serving in this process (SwitchHere).
var switchers atomic.Int32

// SwitchHere records that a gateway, which writes the switch for
// Settings, serves in this process, until the returned function is
// called: the Hub then hears every switch through Switched and re-reads
// the file only as a safety net.
func SwitchHere() func() {
	switchers.Add(1)
	var once atomic.Bool
	return func() {
		if once.CompareAndSwap(false, true) {
			switchers.Add(-1)
		}
	}
}

// SwitchedHere says whether a gateway serves in this process (SwitchHere).
func SwitchedHere() bool { return switchers.Load() > 0 }

// ListenAddr is where the Hub listens while sharing: Listen, or every
// interface on the gateway's port + PortOffset.
func (s Settings) ListenAddr(gateway string) string {
	if s.Listen != "" {
		return s.Listen
	}
	_, p, err := net.SplitHostPort(gateway)
	n, _ := strconv.Atoi(p)
	if err != nil || n <= 0 {
		n = 3535
	}
	return ":" + strconv.Itoa(n+PortOffset)
}

// Port is ListenAddr's port.
func Port(addr string) int {
	_, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	return n
}

// modelPaths are the routes a borrowing machine may use: the model APIs
// (Anthropic Messages and its token count, Chat Completions, Responses)
// and the model list. Nothing else of the gateway: not its state, not its
// accounts, not its settings.
var modelPaths = map[string]string{
	"/v1/messages":              http.MethodPost,
	"/v1/messages/count_tokens": http.MethodPost,
	"/v1/chat/completions":      http.MethodPost,
	"/v1/responses":             http.MethodPost,
	"/v1/models":                http.MethodGet,
}

// PoolPolicy is the pool service's policy (remote.Server): a machine
// paired to borrow the pool may send model requests, and nothing else
// may come this way.
func PoolPolicy(perm pairing.Perm, r *http.Request) bool {
	return perm == pairing.PermPool && modelPaths[r.URL.Path] == r.Method
}

// ErrOff: sharing is off.
var ErrOff = errors.New("sharing on the local network is off")
