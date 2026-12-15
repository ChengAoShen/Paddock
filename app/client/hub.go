package client

import (
	"context"
	"net/http"
	"time"

	"paddock/internal/netproxy"
)

// HubOptions reach a remote Hub. The Hub serves the same APIs as this
// machine (the gateway's status and agentd's /v1), so a remote Hub is Live
// over another transport: the relay's end-to-end encrypted tunnel
// (internal/relay, internal/secure), an SSH tunnel or a private network.
type HubOptions struct {
	// Name is the Hub's name, shown in the sidebar.
	Name string
	// Transport carries the requests; addresses are the Hub's own
	// loopback addresses as the Hub sees them.
	Transport http.RoundTripper
	// Gateway and Agentd default to the Hub's loopback addresses.
	Gateway, Agentd string
	FileURL         func(ref string) string
	// Link and Paired: see LiveOptions.
	Link   func() (route, perm string)
	Paired func(ctx context.Context) ([]Device, error)
	// Local and HubSelf: see LiveOptions.
	Local      *LocalSignIns
	HubSelf    func(ctx context.Context) (release, build string, err error)
	RelayLimit func() bool
	// Bundle and Away: see LiveOptions.
	Bundle string
	Away   func(away bool)
}

// NewHub makes a source for a remote Hub.
func NewHub(o HubOptions) *Live {
	hub := o.Name
	if hub == "" {
		hub = "The Hub"
	}
	tr := o.Transport
	if tr == nil {
		tr = netproxy.Local.Transport
	}
	return NewLive(LiveOptions{
		Gateway:    o.Gateway,
		Agentd:     o.Agentd,
		HTTP:       &http.Client{Transport: &refusingTransport{next: tr, hub: hub}, Timeout: 15 * time.Second},
		FileURL:    o.FileURL,
		Kind:       "hub",
		Name:       o.Name,
		Link:       o.Link,
		Paired:     o.Paired,
		Local:      o.Local,
		HubSelf:    o.HubSelf,
		RelayLimit: o.RelayLimit,
		Bundle:     o.Bundle,
		Away:       o.Away,
	})
}
