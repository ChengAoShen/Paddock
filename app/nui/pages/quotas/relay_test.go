package quotas

import (
	"context"
	"io"
	"net"
	"net/http"
	"paddock/app/nui"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// relayHub is the joined sample whose Codex sign-in sends the browser
// back to port on this machine; what is pasted to it is kept.
type relayHub struct {
	joinedSample
	port   string
	mu     sync.Mutex
	pasted []string
}

func (h *relayHub) StartSignIn(ctx context.Context, kind string) (*client.SignIn, error) {
	s, err := h.Mock.StartSignIn(ctx, kind)
	if err == nil && kind == "codex" {
		s.URL = strings.Replace(s.URL, "localhost%3A1455", "localhost%3A"+h.port, 1) + "&state=st"
	}
	return s, err
}

func (h *relayHub) PasteSignIn(ctx context.Context, id, text string) (*client.SignIn, error) {
	h.mu.Lock()
	h.pasted = append(h.pasted, text)
	h.mu.Unlock()
	return h.Mock.PasteSignIn(ctx, id, text)
}

func loopbackPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	return port
}

// startCodex opens Add, picks ChatGPT and signs in, until it waits.
func startCodex(t *testing.T, h *relayHub) (*nui.App, *ui.Tester) {
	t.Helper()
	a, tt := joinedApp(t, h, "/quotas?add=1")
	pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "codex", "signin"
	tt.Frame()
	if err := tt.Click("Sign in"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for i := 0; i < 50 && !tt.HasText("Waiting for the sign-in…"); i++ {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("Waiting for the sign-in…") {
		t.Fatalf("not waiting: %q", tt.Texts())
	}
	return a, tt
}

func portFree(port string) bool {
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

// On a joined machine the app takes the browser coming back and hands
// its address to the Hub: the sign-in finishes with nothing pasted by
// hand, and the port is let go.
func TestJoinedSignInRelays(t *testing.T) {
	h := &relayHub{joinedSample: joinedSample{Mock: client.NewMock(false), perm: "full"}, port: loopbackPort(t)}
	a, tt := startCodex(t, h)
	if pageStateOf(a).addForm.relay == nil || tt.HasText("The last page will not load: copy its address here") {
		t.Fatalf("no relay: %q", tt.Texts())
	}
	c := http.Client{Timeout: 10 * time.Second}
	res, err := c.Get("http://localhost:" + h.port + "/auth/callback?code=c0de&state=st")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "Signed in. Go back to Paddock.") {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	h.mu.Lock()
	pasted := append([]string(nil), h.pasted...)
	h.mu.Unlock()
	if len(pasted) != 1 || pasted[0] != "http://localhost:"+h.port+"/auth/callback?code=c0de&state=st" {
		t.Fatalf("pasted %q", pasted)
	}
	for i := 0; i < 50 && pageStateOf(a).addForm.sign != nil; i++ {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if pageStateOf(a).addForm.sign != nil || pageStateOf(a).addForm.relay != nil {
		t.Fatalf("the sign-in did not finish: %+v", pageStateOf(a).addForm.sign)
	}
	for i := 0; i < 100 && !portFree(h.port); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !portFree(h.port) {
		t.Fatal("the port is still held")
	}
}

// The port taken here: the paste box's instruction shows at once.
func TestJoinedSignInPortTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	h := &relayHub{joinedSample: joinedSample{Mock: client.NewMock(false), perm: "full"}, port: port}
	a, tt := startCodex(t, h)
	if pageStateOf(a).addForm.relay != nil || !tt.HasText("The last page will not load: copy its address here") {
		t.Fatalf("%q", tt.Texts())
	}
}

// Canceling the sign-in lets the port go.
func TestJoinedSignInCancel(t *testing.T) {
	h := &relayHub{joinedSample: joinedSample{Mock: client.NewMock(false), perm: "full"}, port: loopbackPort(t)}
	a, tt := startCodex(t, h)
	if pageStateOf(a).addForm.relay == nil {
		t.Fatal("no relay")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if pageStateOf(a).addForm.relay != nil || !portFree(h.port) {
		t.Fatal("the relay outlived the sign-in")
	}
}

// On the Hub itself the Hub's own listener takes the browser: the app
// does not listen.
func TestHubSignInNoRelay(t *testing.T) {
	called := false
	a, tt := accountApp(t, "/quotas?add=1")
	pageStateOf(a).relayCallback = func(*client.SignIn, func(context.Context, string) (*client.SignIn, error), func(*client.SignIn, error), client.RelayPages) (*client.CallbackRelay, error) {
		called = true
		return nil, client.ErrNoCallback
	}
	pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "codex", "signin"
	tt.Frame()
	if err := tt.Click("Sign in"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for i := 0; i < 50 && !tt.HasText("Waiting for the sign-in…"); i++ {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if called || pageStateOf(a).addForm.relay != nil {
		t.Fatal("the app listened on the Hub")
	}
}

// A device with only view permission is told it may not sign in.
func TestViewDeviceMayNotSignIn(t *testing.T) {
	src := &joinedSample{Mock: client.NewMock(false), perm: "view"}
	a, tt := joinedApp(t, src, "/quotas")
	if !tt.HasText("Managing subscriptions needs full permission on Mini") || tt.HasText("Add subscription") {
		t.Fatalf("%q", tt.Texts())
	}
	if err := tt.Click("Add subscription"); err == nil {
		t.Fatal("a view device could open Add")
	}
	// nor by the dialog's own address
	_, tt = joinedApp(t, src, "/quotas?add=1")
	pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "codex", "signin"
	tt.Frame()
	if tt.HasText("Add a subscription or API key") || tt.Click("Sign in") == nil || pageStateOf(a).addForm.relay != nil {
		t.Fatalf("a view device was offered a sign-in: %q", tt.Texts())
	}
}
