package link_test

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/config/hometest"
	"paddock/internal/gateway"
	"paddock/internal/hubserve"
	"paddock/internal/lanshare"
	"paddock/internal/lanshare/link"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/remote"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }

// upstreamKey is the lending Hub's own credential: it must never reach a
// borrowing machine, on the wire or on its disk.
const upstreamKey = "sk-ant-api03-LENDERSECRETlenderSECRET0123456789abcdef"

// fakeVendor is an Anthropic upstream that checks it gets the lending
// Hub's key and answers "ok".
func fakeVendor(t *testing.T, hits *atomic.Int32) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("x-api-key") != upstreamKey {
			t.Errorf("vendor got key %q", r.Header.Get("x-api-key"))
		}
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":12,"output_tokens":0}}}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok from the lender"}}`,
			`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":0}`,
			`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
			`event: message_stop` + "\n" + `data: {"type":"message_stop"}`,
		} {
			_, _ = io.WriteString(w, e+"\n\n")
		}
	}))
	t.Cleanup(s.Close)
	return s
}

type hub struct {
	home string
	g    *gateway.Gateway
	gw   *httptest.Server
	h    *hubserve.Hub
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// newHub is a Paddock with its own home: a gateway (with providers, or
// none) and, for a lender, its Hub (devices and the sharing listener).
func newHub(t *testing.T, vendor string, serve bool) *hub {
	t.Helper()
	home := t.TempDir()
	f := false
	cfg := &config.Config{Discover: &f}
	if vendor != "" {
		cfg.Providers = []config.Provider{{ID: "acct", Kind: "anthropic", BaseURL: vendor, Keys: []string{upstreamKey}, Models: []string{"m1"}}}
	}
	g, errs := gateway.New(cfg, slog.New(slog.DiscardHandler))
	for _, e := range errs {
		t.Fatal(e)
	}
	g.ShareHome = home
	g.SetPeerLink(link.Link{Home: home})
	gw := httptest.NewServer(g.Handler())
	t.Cleanup(gw.Close)
	x := &hub{home: home, g: g, gw: gw}
	if serve {
		// the sharing listener on a port of its own, on loopback
		port := freePort(t)
		if err := os.WriteFile(filepath.Join(home, "remote.json"), []byte(`{"share_listen":"127.0.0.1:`+strconv.Itoa(port)+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		h, err := hubserve.Start(context.Background(), hubserve.Options{Home: home, Listen: "127.0.0.1:0",
			Agentd: "127.0.0.1:1", Gateway: strings.TrimPrefix(gw.URL, "http://")})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		x.h = h
	}
	return x
}

func (x *hub) do(t *testing.T, method, path, body string, out any) int {
	t.Helper()
	req, _ := http.NewRequest(method, x.gw.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if s, ok := out.(*string); ok {
		*s = string(b)
	} else if out != nil && resp.StatusCode == 200 {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
	return resp.StatusCode
}

func (x *hub) share(t *testing.T) gateway.ShareStatus {
	var st gateway.ShareStatus
	if c := x.do(t, "GET", "/paddock/share", "", &st); c != 200 {
		t.Fatalf("share status %d", c)
	}
	return st
}

func (x *hub) ask(t *testing.T) (int, string) {
	var s string
	c := x.do(t, "POST", "/v1/messages", `{"model":"m1","max_tokens":20,"stream":true,"messages":[{"role":"user","content":"hello"}]}`, &s)
	return c, s
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func listening(port int) bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond)
	if err == nil {
		c.Close()
	}
	return err == nil
}

// Two Hubs, a fake vendor: nothing for an unpaired machine; a paired one
// uses the lender's pool through its own gateway, counted and limited;
// removed, it is refused at once; switched off, the listener closes; the
// lender's credential is never in the borrower's traffic or on its disk.
func TestSharePoolEndToEnd(t *testing.T) {
	old := hubserve.ShareEvery
	hubserve.ShareEvery = 50 * time.Millisecond
	t.Cleanup(func() { hubserve.ShareEvery = old })
	var hits atomic.Int32
	vendor := fakeVendor(t, &hits)
	lender := newHub(t, vendor.URL, true)
	borrower := newHub(t, "", false)
	port := lanshare.Port(lanshare.Load(lender.home).ListenAddr(""))

	// Off by default: no listener, no code.
	if listening(port) || lender.share(t).On {
		t.Fatal("sharing is on before it was turned on")
	}
	if c := lender.do(t, "POST", "/paddock/share/offers", "", nil); c != http.StatusConflict {
		t.Fatalf("a code while off: %d", c)
	}

	if c := lender.do(t, "PUT", "/paddock/share", `{"on":true}`, nil); c != 200 {
		t.Fatalf("switch on: %d", c)
	}
	waitFor(t, "the sharing listener", func() bool { return lender.share(t).Listening })
	if a := lender.share(t).Addrs; len(a) != 1 || a[0] != "127.0.0.1:"+strconv.Itoa(port) {
		t.Fatalf("addrs %v", a)
	}

	// An unpaired machine gets nothing: its handshake is refused.
	stranger, _ := pairing.NewDevice("stranger")
	hubID, err := pairing.LoadOrCreateHub(lender.home)
	if err != nil {
		t.Fatal(err)
	}
	strangerHub := pairing.HubRecord{ID: hubID.ID(), Key: pairing.EncodeKey(hubID.Noise.Public), Addrs: []string{"127.0.0.1:" + strconv.Itoa(port)}}
	cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if _, err := remote.Connect(cctx, remote.ClientOptions{Device: stranger, Hub: strangerHub, Only: []relay.Route{relay.RouteDirect, relay.RouteLAN}}); err == nil {
		t.Fatal("an unpaired machine connected to the sharing listener")
	}
	cancel()

	// A phone paired as a device (full) is refused on the sharing listener.
	reg := pairing.OpenRegistry(lender.home)
	phoneOffer, _ := reg.CreateOffer(hubID, pairing.OfferOptions{Perm: pairing.PermFull, Addrs: []string{"127.0.0.1:" + strconv.Itoa(port)}})
	phone, _ := pairing.NewDevice("phone")
	pctx, pcancel := context.WithTimeout(context.Background(), 5*time.Second)
	if _, err := remote.Pair(pctx, remote.PairOptions{Device: phone, Offer: phoneOffer.URL(), Only: []relay.Route{relay.RouteDirect, relay.RouteLAN}}); err == nil {
		t.Fatal("a device pairing went through on the sharing listener")
	}
	pcancel()

	// Join with a code.
	var off gateway.ShareOffer
	if c := lender.do(t, "POST", "/paddock/share/offers", "", &off); c != 200 || !strings.HasPrefix(off.Code, "paddock://p/") {
		t.Fatalf("offer %d %+v", c, off)
	}
	var src gateway.ShareSource
	if c := borrower.do(t, "POST", "/paddock/share/sources", `{"code":"`+off.Code+`"}`, &src); c != 200 {
		t.Fatalf("join: %d", c)
	}
	if bs := borrower.share(t); len(bs.Sources) != 1 || bs.Sources[0].Models == 0 {
		t.Fatalf("borrower's sources %+v", bs.Sources)
	}
	// The pool machine is not among the lender's devices (Devices page).
	if n := len(lender.share(t).Peers); n != 1 {
		t.Fatalf("lender lists %d machines", n)
	}

	// A model request on the borrower is served by the lender's account.
	code, body := borrower.ask(t)
	if code != 200 || !strings.Contains(body, "ok from the lender") || hits.Load() != 1 {
		t.Fatalf("borrowed request: %d %s (vendor hits %d)", code, body, hits.Load())
	}
	peers := lender.share(t).Peers
	if len(peers) != 1 || peers[0].Today.Requests != 1 || peers[0].Today.Tokens() != 17 {
		t.Fatalf("use counted %+v", peers)
	}
	peerID := peers[0].ID

	// The borrower's own status and disk never hold the lender's key.
	var raw string
	borrower.do(t, "GET", "/paddock/status", "", &raw)
	if strings.Contains(raw+body, upstreamKey) || strings.Contains(raw, "LENDERSECRET") {
		t.Fatal("the lender's credential reached the borrower")
	}
	_ = filepath.WalkDir(borrower.home, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "LENDERSECRET") {
				t.Errorf("%s holds the lender's credential", p)
			}
		}
		return nil
	})

	// Limits: one request a day; the second is refused by the lender.
	if c := lender.do(t, "PUT", "/paddock/share/peers/"+peerID, `{"requests_day":1}`, nil); c != 200 {
		t.Fatalf("limits %d", c)
	}
	if code, body := borrower.ask(t); code == 200 || hits.Load() != 1 {
		t.Fatalf("over the limit, yet served: %d %s", code, body)
	}

	// A second borrower, removed: refused from the very next request.
	other := newHub(t, "", false)
	var off2 gateway.ShareOffer
	lender.do(t, "POST", "/paddock/share/offers", "", &off2)
	if c := other.do(t, "POST", "/paddock/share/sources", `{"code":"`+off2.Code+`"}`, nil); c != 200 {
		t.Fatalf("second join %d", c)
	}
	if code, _ := other.ask(t); code != 200 || hits.Load() != 2 {
		t.Fatalf("second borrower: %d", code)
	}
	var id2 string
	for _, p := range lender.share(t).Peers {
		if p.ID != peerID {
			id2 = p.ID
		}
	}
	if c := lender.do(t, "DELETE", "/paddock/share/peers/"+id2, "", nil); c != 200 {
		t.Fatalf("remove %d", c)
	}
	if code, _ := other.ask(t); code == 200 || hits.Load() != 2 {
		t.Fatalf("removed, yet served: %d", code)
	}

	// Off: the listener closes and the borrowers' links drop.
	if c := lender.do(t, "PUT", "/paddock/share", `{"on":false}`, nil); c != 200 {
		t.Fatalf("switch off %d", c)
	}
	waitFor(t, "the sharing listener to close", func() bool { return !listening(port) })
	if st := lender.share(t); st.On || st.Listening {
		t.Fatalf("off: %+v", st)
	}
	waitFor(t, "the borrowers' sessions to end", func() bool {
		for _, s := range lender.h.Server.Sessions() {
			if s.Device.Perm == pairing.PermPool {
				return false
			}
		}
		return true
	})
	// and a request that reaches the lender's gateway another way (a
	// pool machine's header) is refused while off
	req, _ := http.NewRequest("POST", lender.gw.URL+"/v1/messages", strings.NewReader(`{"model":"m1","max_tokens":5,"messages":[{"role":"user","content":"x"}]}`))
	req.Header.Set("X-Paddock-Device", peerID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || hits.Load() != 2 {
		t.Fatalf("off, a pool machine's request: %d", resp.StatusCode)
	}
}
