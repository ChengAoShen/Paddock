// Package remote is Paddock's remote access layer: the Hub side serves
// paired devices over any route (LAN, private network, relay) with Noise
// encryption and stream multiplexing, and the client side gives an app the
// Hub's APIs (agentd, gateway status, the Hub's own endpoints, raw streams
// such as terminals) through one Go API whether the Hub is this machine or
// on the other side of the world.
//
// The protocol is documented in docs/DISTRIBUTED.md ("Remote protocol").
package remote

import (
	"encoding/json"
	"time"

	"paddock/internal/pairing"
)

// Prologue binds every handshake to the protocol and the Hub.
func Prologue(hubID string) []byte { return []byte("paddock-remote/1 " + hubID) }

// hello is the device's handshake message 1 payload. It is encrypted to
// the Hub but replayable, so it holds hints only.
type hello struct {
	V     int    `json:"v"`
	Offer string `json:"offer,omitempty"` // pairing: which offer's secret is the PSK
	// Quiet: through the relay the device sends no keepalive pings and
	// needs none (0.0.22); a Hub then ends the session only after
	// RelayIdle without a word from it. Earlier devices ping every 15 s.
	Quiet bool `json:"quiet,omitempty"`
}

// RelayIdle is how long a Hub keeps a quiet device's relay session with
// nothing from it (a phone in the background, or gone); the device itself
// drops a session it sent nothing on for relayStale, a while before, and
// connects anew.
var (
	RelayIdle  = 30 * time.Minute
	relayStale = 25 * time.Minute
)

// welcome is the Hub's handshake message 2 payload for a paired device.
type welcome struct {
	Device  string       `json:"device"`
	Perm    pairing.Perm `json:"perm"`
	HubName string       `json:"hub_name"`
}

// pairRequest is the first transport message of a pairing session; the
// Hub only trusts the device once this decrypts (proof of the PSK).
type pairRequest struct {
	T        string `json:"t"` // "pair"
	Name     string `json:"name"`
	Platform string `json:"platform,omitempty"`
}

// pairResult is the Hub's answer.
type pairResult struct {
	T          string       `json:"t"` // "paired" or "error"
	Error      string       `json:"error,omitempty"`
	Device     string       `json:"device,omitempty"`
	Perm       pairing.Perm `json:"perm,omitempty"`
	HubName    string       `json:"hub_name,omitempty"`
	RelayToken string       `json:"relay_token,omitempty"`
	Addrs      []string     `json:"addrs,omitempty"`
	Relay      string       `json:"relay,omitempty"`
}

// Message is a session-level message (mux MSG frame) from the Hub.
//
//	{"t":"token","token":"…"}                    fresh relay token for this device
//	{"t":"notify","title":"…","body":"…"}        in-app notification
//	{"t":"notify","watch":"…","parts":[…],"changed":["…"]}
//	                                             watched reads that changed
//	                                             (watch.go; no title)
//	{"t":"addrs","addrs":["…"],"relay":"…"}      the Hub's current addresses
//	                                             and relay ("off": none)
type Message struct {
	T     string   `json:"t"`
	Token string   `json:"token,omitempty"`
	Title string   `json:"title,omitempty"`
	Body  string   `json:"body,omitempty"`
	Badge int      `json:"badge,omitempty"`
	Kind  string   `json:"kind,omitempty"` // what a notify is about (see Notification.Kind)
	Addrs []string `json:"addrs,omitempty"`
	Relay string   `json:"relay,omitempty"`
	// Watch, Parts and Changed: the watched reads that changed (watch.go).
	Watch   string      `json:"watch,omitempty"`
	Parts   []WatchPart `json:"parts,omitempty"`
	Changed []string    `json:"changed,omitempty"`
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// Service names a client can reach.
const (
	ServiceHub     = "hub"     // the Hub's own API (whoami, push registration, devices)
	ServiceAgentd  = "agentd"  // the agent runtime API (internal/agentd)
	ServiceGateway = "gateway" // the pool: its state, and managing it (not model traffic)
	ServiceTerm    = "term"    // session terminals (raw stream; see TermService)
	ServiceForward = "forward" // a TCP connection to a loopback port of the Hub or a node (raw stream; see ForwardService)
	ServicePool    = "pool"    // model requests of another machine's Paddock borrowing the pool (internal/poollend; ServePool only)
)
