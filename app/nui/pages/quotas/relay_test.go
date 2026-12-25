package quotas

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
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

// relays counts the times the app listened for the browser itself.
func relays(t *testing.T) *int {
	n := new(int)
	was := relayCallback
	relayCallback = func(x *client.SignIn, paste func(context.Context, string) (*client.SignIn, error), result func(*client.SignIn, error), pages client.RelayPages) (*client.CallbackRelay, error) {
		r, err := was(x, paste, result, pages)
		if err == nil {
			*n++
		}
		return r, err
	}
	t.Cleanup(func() { relayCallback = was })
	return n
}

// startCodex opens Add, picks ChatGPT and signs in, until it waits.
func startCodex(t *testing.T, h *relayHub) (*nui.App, *ui.Tester) {
	t.Helper()
	a, tt := joinedApp(t, h, "/quotas?add=codex")
	nuitest.Click(t, tt, "Sign in")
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
	h := &relayHub{joinedSample: joinedSample{Mock: sample.New(false), perm: "full"}, port: loopbackPort(t)}
	n := relays(t)
	a, tt := startCodex(t, h)
	if *n != 1 || tt.HasText("The last page will not load: copy its address here") {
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
	frameUntil(t, tt, func() bool { return a.Router.Query("add") == "" })
	if a.Router.Query("add") != "" {
		t.Fatalf("the sign-in did not finish: %q", tt.Texts())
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
	h := &relayHub{joinedSample: joinedSample{Mock: sample.New(false), perm: "full"}, port: port}
	n := relays(t)
	_, tt := startCodex(t, h)
	if *n != 0 || !tt.HasText("The last page will not load: copy its address here") {
		t.Fatalf("%q", tt.Texts())
	}
}

// Canceling the sign-in lets the port go.
func TestJoinedSignInCancel(t *testing.T) {
	h := &relayHub{joinedSample: joinedSample{Mock: sample.New(false), perm: "full"}, port: loopbackPort(t)}
	n := relays(t)
	_, tt := startCodex(t, h)
	if *n != 1 {
		t.Fatal("no relay")
	}
	nuitest.Click(t, tt, "Cancel")
	nuitest.Settle(tt)
	if !portFree(h.port) {
		t.Fatal("the relay outlived the sign-in")
	}
}

// On the Hub itself the Hub's own listener takes the browser: the app
// does not listen.
func TestHubSignInNoRelay(t *testing.T) {
	n := relays(t)
	_, tt := accountApp(t, "/quotas?add=codex")
	nuitest.Click(t, tt, "Sign in")
	nuitest.Want(t, tt, "Waiting for the sign-in…")
	if *n != 0 {
		t.Fatal("the app listened on the Hub")
	}
}

// A device with only view permission is told it may not sign in.
func TestViewDeviceMayNotSignIn(t *testing.T) {
	src := &joinedSample{Mock: sample.New(false), perm: "view"}
	_, tt := joinedApp(t, src, "/quotas")
	if !tt.HasText("Managing subscriptions needs full permission on Mini") || tt.HasText("Add subscription") {
		t.Fatalf("%q", tt.Texts())
	}
	if err := tt.Click("Add subscription"); err == nil {
		t.Fatal("a view device could open Add")
	}
	// nor by the dialog's own address
	_, tt = joinedApp(t, src, "/quotas?add=codex")
	nuitest.Gone(t, tt, "Add a subscription or API key", "Sign in")
}
