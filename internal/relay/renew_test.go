package relay

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay/relaytest"
	"paddock/internal/secure"
)

// The Hub's relay token lasts minutes; the link connects again before it
// runs out, and the relay never has to close it ("token expired"): a
// device's session through it goes on, message after message, for an
// hour.
func TestHubLinkRenewsBeforeTheTokenRunsOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := relaytest.NewMem()
		SetDialClient(srv.HTTPClient)
		defer SetDialClient(nil)
		hub, _ := pairing.NewHub("hub")
		link, err := NewHubLink(HubOptions{Relay: srv.URL(), HubID: hub.ID(),
			Token: func() string { return hub.IssueToken("hub", pairing.HubTokenTTL) }})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		ran := make(chan struct{})
		go func() { link.Run(ctx); close(ran) }()
		for !link.Online() {
			time.Sleep(10 * time.Millisecond)
		}
		f := &fixture{srv: srv, hub: hub, link: link}
		f.dev, _ = pairing.NewDevice("phone")
		f.echoSessionsUntil(ctx)
		dc, err := DialDevice(ctx, DeviceOptions{Relay: srv.URL(), HubID: hub.ID(), Token: f.devToken})
		if err != nil {
			t.Fatal(err)
		}
		s, err := secure.Client(ctx, dc, secure.ClientConfig{Static: secure.Key(f.dev.Noise), PeerStatic: hub.Noise.Public})
		if err != nil {
			t.Fatal(err)
		}
		for i := range 60 {
			roundTrip(t, s, []byte(fmt.Sprintf("minute %d", i)))
			time.Sleep(time.Minute)
		}
		if n := srv.Expired(); n != 0 {
			t.Fatalf("the relay closed %d links for an expired token", n)
		}
		s.Close()
		dc.Close()
		cancel()
		<-ran
		srv.Close()
	})
}
