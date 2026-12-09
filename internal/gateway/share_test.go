package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
	"paddock/internal/lanshare"
	"paddock/internal/pairing"
)

// fakeLink reaches a "lending Hub" that is a test server.
type fakeLink struct{ url string }

func (f fakeLink) Join(context.Context, string) (lanshare.Source, error) {
	return lanshare.Source{}, nil
}

func (f fakeLink) Transport(lanshare.Source) http.RoundTripper {
	u, _ := url.Parse(f.url)
	return roundTrip(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
		return http.DefaultTransport.RoundTrip(r)
	})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// textUp answers every message with text, counting what it served.
func textUp(t *testing.T, text string, n *atomic.Int32) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"acct/m1"},{"id":"group/auto"}]}`)
			return
		}
		n.Add(1)
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"`+text+`"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}))
	t.Cleanup(s.Close)
	return s
}

func borrowGW(t *testing.T, first bool) (*Gateway, string, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var local, lent atomic.Int32
	own := textUp(t, "local", &local)
	lender := textUp(t, "lent", &lent)
	home := t.TempDir()
	if err := lanshare.EditSources(home, func([]lanshare.Source) []lanshare.Source {
		return []lanshare.Source{{HubID: "hub-office", Name: "Office", First: first}}
	}); err != nil {
		t.Fatal(err)
	}
	g, gw := newGateway(t, &config.Config{Providers: []config.Provider{{ID: "acct", Kind: "anthropic", BaseURL: own.URL, Keys: []string{"k"}, Models: []string{"m1"}}}})
	g.ShareHome = home
	g.SetPeerLink(fakeLink{lender.URL})
	return g, gw.URL, &local, &lent
}

// A borrowed pool is one more source of a model: after this machine's own
// accounts, or before them when its source says first.
func TestBorrowedPoolOrder(t *testing.T) {
	_, url, local, lent := borrowGW(t, false)
	if got := ask(t, url, "m1", nil, hi); got != "local" || local.Load() != 1 || lent.Load() != 0 {
		t.Fatalf("after: %q", got)
	}
	_, url, local, lent = borrowGW(t, true)
	if got := ask(t, url, "m1", nil, hi); got != "lent" || lent.Load() != 1 || local.Load() != 0 {
		t.Fatalf("first: %q", got)
	}
	// by its own name too
	if got := ask(t, url, (lanshare.Source{HubID: "hub-office"}).ID()+"/group/auto", nil, hi); got != "lent" {
		t.Fatalf("by id: %q", got)
	}
}

// A borrowing machine's request is never lent on to a pool this gateway
// borrows itself (two Hubs lending each other would loop), nor passed
// through on a credential it sent.
func TestLentRequestNotLentOn(t *testing.T) {
	g, url, local, lent := borrowGW(t, true)
	_ = lanshare.SetOn(g.home(), true)
	reg := pairing.OpenRegistry(g.home())
	hub, _ := pairing.LoadOrCreateHub(g.home())
	off, err := reg.CreateOffer(hub, pairing.OfferOptions{Perm: pairing.PermPool})
	if err != nil {
		t.Fatal(err)
	}
	dev, _ := pairing.NewDevice("laptop")
	d, err := reg.CompletePairing(pairing.PairRequest{OfferID: off.ID, PublicKey: dev.Noise.Public, Name: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ask(t, url, "m1", map[string]string{"X-Paddock-Device": d.ID, "x-api-key": "sk-ant-borrower-own-key-0000000000"}, hi); got != "local" || lent.Load() != 0 || local.Load() != 1 {
		t.Fatalf("lent on: %q (lent %d)", got, lent.Load())
	}
	if u := g.shareStore().Get(d.ID); u.Today.Requests != 1 || u.Today.Tokens() == 0 {
		t.Fatalf("not counted: %+v", u)
	}
	// a device that is not a pool machine (or a removed one) is refused
	req, _ := http.NewRequest("POST", url+"/v1/messages", strings.NewReader(`{"model":"m1","max_tokens":5,"messages":[{"role":"user","content":"x"}]}`))
	req.Header.Set("X-Paddock-Device", "dev:nobody")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unknown machine: %d", resp.StatusCode)
	}
}
