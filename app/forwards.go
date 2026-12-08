package main

import (
	"context"
	"errors"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/remote"
)

// Forwarded ports (nui.PortForwards): a localhost link of a conversation
// that runs on the Hub's machine, or on a node, opens in this computer's
// browser through a listener on its loopback. A paired Hub's connection
// carries the forwards (its "forward" service, which holds the policy);
// on the Hub machine itself only a node's ports need one, through
// agentd's tunnel to the node. They end with the connection: when closed,
// when another Hub is chosen, when the app quits.

var _ nui.PortForwards = nuiBackend{}

// forwardClient is the Hub connection of the data source; connect opens
// a paired Hub's when it is not open yet.
func forwardClient(ctx context.Context, connect bool) (*remote.Client, error) {
	if isPhone() {
		return nil, errors.New("ports are forwarded to a computer, not a phone")
	}
	switch data.source().Kind() {
	case "live":
		localHubOnce.Do(func() { localHub = remote.Local(remote.LocalOptions{}) })
		return localHub, nil
	case "hub":
		if !connect {
			link.mu.Lock()
			defer link.mu.Unlock()
			if link.client == nil {
				return nil, errors.New("not connected to the Hub")
			}
			return link.client, nil
		}
		c, _, err := link.connect(ctx, settings.get().Hub)
		return c, err
	}
	return nil, errors.New("the sample workspace has no ports to forward")
}

func (nuiBackend) ForwardPort(node, host string, port int) (nui.PortForward, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := forwardClient(ctx, true)
	if err != nil {
		return nui.PortForward{}, err
	}
	f, err := c.Forward(ctx, remote.ForwardTarget{Node: node, Host: host, Port: port})
	if errors.Is(err, remote.ErrNoForward) {
		err = client.ErrOldHub // said in the user's language
	}
	if err != nil {
		return nui.PortForward{}, err
	}
	return portForward(f), nil
}

func (nuiBackend) PortForwards() []nui.PortForward {
	c, err := forwardClient(context.Background(), false)
	if err != nil {
		return nil
	}
	var out []nui.PortForward
	for _, f := range c.Forwards() {
		out = append(out, portForward(f))
	}
	return out
}

func (nuiBackend) ClosePortForward(local int) error {
	c, err := forwardClient(context.Background(), false)
	if err != nil {
		return err
	}
	return c.CloseForward(local)
}

func portForward(f remote.Forward) nui.PortForward {
	return nui.PortForward{Node: f.Node, Host: f.Host, Port: f.Port, Local: f.Local, Conns: f.Conns, Error: f.Error}
}
