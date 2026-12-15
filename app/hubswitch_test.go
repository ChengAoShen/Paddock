//go:build !ios && !android

package main

import (
	"context"
	"os"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/internal/hubserve"
	"paddock/internal/pairing"
)

// A Hub source reads its Hub again after the link connected to another
// Hub meanwhile (which closes the link's connection), and a source the
// app no longer uses connects no more. 0.0.22's release run: the reads of
// the source left behind closed the connection of the new one, which
// kept the closed connection and showed its Hub offline for good.
func TestHubSourceAfterLinkMoved(t *testing.T) {
	appTestHome(t)
	dir, err := os.MkdirTemp("", "paddock-hubswitch-") // not removed: a last dial may still read it
	if err != nil {
		t.Fatal(err)
	}
	oldDir := link.dir
	link.dir = dir
	t.Cleanup(func() {
		link.close()
		link.dialing.Lock()
		link.dialing.Unlock()
		link.dir = oldDir
	})
	pair := func() string {
		t.Helper()
		home := t.TempDir()
		h, err := hubserve.Start(context.Background(), hubserve.Options{Home: home, Listen: "127.0.0.1:0",
			Agentd: answeringAgentd(t), Gateway: "127.0.0.1:1", Owner: "test"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		hub, err := pairing.LoadOrCreateHub(home)
		if err != nil {
			t.Fatal(err)
		}
		off, err := pairing.OpenRegistry(home).CreateOffer(hub, pairing.OfferOptions{Perm: pairing.PermFull, Addrs: h.Addrs()})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rec, err := link.pair(ctx, off.URL(), false)
		if err != nil {
			t.Fatal(err)
		}
		return rec.ID
	}
	a, b := pair(), pair()
	online := func(src client.Source) bool {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		w, err := src.Workspace(ctx)
		return err == nil && w.Hub.Online
	}

	src := link.source(a)
	t.Cleanup(func() { src.Close() })
	if !online(src) {
		t.Fatal("the Hub did not answer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, _, err := link.connect(ctx, b); err != nil { // closes the connection to a
		t.Fatal(err)
	}
	if !online(src) {
		t.Fatal("after the link connected to another Hub, the source's Hub reads as offline")
	}

	// The app switches source: the one left connects no more.
	next := link.source(b)
	t.Cleanup(func() { next.Close() })
	link.close() // nothing connected: the next read would dial
	online(src)  // what it kept may stand; it must not dial
	if c, _ := link.current(a); c != nil {
		t.Fatal("a source the app no longer uses connected to its Hub")
	}
	if !online(next) {
		t.Fatal("the source in use does not read its Hub")
	}
}
