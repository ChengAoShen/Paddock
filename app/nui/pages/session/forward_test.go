package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// fwdBackend is the sample's backend with port forwarding: every forward
// gets the next local port; refuse makes it fail.
type fwdBackend struct {
	*nui.SourceBackend
	asked  []string
	refuse error
}

func (b *fwdBackend) ForwardPort(node, host string, port int) (nui.PortForward, error) {
	b.asked = append(b.asked, fmt.Sprintf("%s|%s|%d", node, host, port))
	if b.refuse != nil {
		return nui.PortForward{}, b.refuse
	}
	return nui.PortForward{Node: node, Host: host, Port: port, Local: 50000 + len(b.asked)}, nil
}
func (b *fwdBackend) PortForwards() []nui.PortForward  { return nil }
func (b *fwdBackend) ClosePortForward(local int) error { return nil }

// remoteHub is the sample as a remote Hub's workspace.
type remoteHub struct{ *sample.Mock }

func (r remoteHub) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := r.Mock.Workspace(ctx)
	if w != nil {
		w.Source, w.Here = "hub", "Laptop"
	}
	return w, err
}

func newForwardApp(t *testing.T, start string, remote, phone bool) (*nui.App, *fwdBackend) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true

	m := sample.New(false)
	var src client.Source = m
	if remote {
		src = remoteHub{m}
	}
	b := &fwdBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test", Phone: phone})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

func TestLocalTarget(t *testing.T) {
	for link, want := range map[string]string{
		"http://localhost:3000":             "localhost:3000",
		"http://localhost:5173/app?x=1#top": "localhost:5173",
		"http://127.0.0.1:8080/":            "127.0.0.1:8080",
		"http://[::1]:9000/x":               "::1:9000",
		"https://localhost/":                "localhost:443",
		"http://LOCALHOST":                  "localhost:80",
		"http://localhost.example.com:3000": "",
		"http://192.168.1.4:3000":           "",
		"https://example.com":               "",
		"ftp://localhost:21":                "",
		"/session/a-lead":                   "",
		"http://localhost:port/":            "",
	} {
		host, port, ok := localTarget(link)
		got := ""
		if ok {
			got = fmt.Sprintf("%s:%d", host, port)
		}
		if got != want {
			t.Errorf("%s: %q, want %q", link, got, want)
		}
	}
	if got := throughForward("http://localhost:5173/app?x=1#top", 50001); got != "http://127.0.0.1:50001/app?x=1#top" {
		t.Errorf("through the forward: %s", got)
	}
}

// A localhost link in a conversation on a node asks, and opens through
// the Hub at the forward's local port.
func TestLocalhostLinkOnAnotherMachine(t *testing.T) {
	a, b := newForwardApp(t, "/session/a-review", false, false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	st := pageStateOf(a).states["a-review"]
	if st == nil || !st.runs.ok || st.runs.node != "build-server" || st.runs.machine != "build-server" {
		t.Fatalf("where the conversation runs: %+v", st)
	}
	// Other links open as before.
	st.md.OnLink("https://example.com/docs")
	tt.Frame()
	if st.forward != nil || len(tt.OpenedURLs()) != 1 || tt.OpenedURLs()[0] != "https://example.com/docs" {
		t.Fatalf("an ordinary link: %v %+v", tt.OpenedURLs(), st.forward)
	}
	st.md.OnLink("http://localhost:3000/app?tab=2")
	tt.Frame()
	for _, s := range []string{"This address is on build-server", "Open through the Hub", "Open here anyway", "Cancel"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
	}
	if len(tt.OpenedURLs()) != 1 {
		t.Fatalf("the link opened before the answer: %v", tt.OpenedURLs())
	}
	// A refusal (the Hub's policy, an older Hub) shows in the dialog.
	b.refuse = errors.New("forwarding a port needs full permission")
	if err := tt.Click("Open through the Hub"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("forwarding a port needs full permission") || len(tt.OpenedURLs()) != 1 {
		t.Fatalf("refusal: %q opened %v", tt.Texts(), tt.OpenedURLs())
	}
	b.refuse = nil
	if err := tt.Click("Open through the Hub"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := strings.Join(b.asked, ","); got != "build-server|localhost|3000,build-server|localhost|3000" {
		t.Fatalf("forwards asked for: %s", got)
	}
	if got := tt.OpenedURLs(); len(got) != 2 || got[1] != "http://127.0.0.1:50002/app?tab=2" {
		t.Fatalf("opened %v", got)
	}
	if tt.HasText("This address is on build-server") {
		t.Errorf("the dialog stays: %q", tt.Texts())
	}
	// "Open here anyway" opens the link as it is.
	st.md.OnLink("http://127.0.0.1:8080/")
	tt.Frame()
	if err := tt.Click("Open here anyway"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) != 3 || got[2] != "http://127.0.0.1:8080/" || len(b.asked) != 2 {
		t.Fatalf("opened %v, asked %v", got, b.asked)
	}
}

// On the machine the conversation runs on, a localhost link just opens.
func TestLocalhostLinkOnThisMachine(t *testing.T) {
	a, b := newForwardApp(t, "/session/a-lead", false, false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	if st == nil || st.runs.ok {
		t.Fatalf("a local conversation runs elsewhere: %+v", st)
	}
	st.md.OnLink("http://localhost:3000/")
	tt.Frame()
	if st.forward != nil || len(b.asked) != 0 || len(tt.OpenedURLs()) != 1 || tt.OpenedURLs()[0] != "http://localhost:3000/" {
		t.Fatalf("opened %v, asked %v", tt.OpenedURLs(), b.asked)
	}
}

// With a remote Hub its own machine is another one too: node "".
func TestLocalhostLinkOnARemoteHub(t *testing.T) {
	a, b := newForwardApp(t, "/session/a-lead", true, false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	if st == nil || !st.runs.ok || st.runs.node != "" || st.runs.machine != "Studio Mac" {
		t.Fatalf("where the conversation runs: %+v", st)
	}
	st.md.OnLink("http://localhost:3000/")
	tt.Frame()
	if !tt.HasText("This address is on Studio Mac") {
		t.Fatalf("no question: %q", tt.Texts())
	}
	if err := tt.Click("Open through the Hub"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := strings.Join(b.asked, ","); got != "|localhost|3000" {
		t.Fatalf("forwards asked for: %s", got)
	}
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "http://127.0.0.1:50001/" {
		t.Fatalf("opened %v", got)
	}
}

// A phone is not offered forwards.
func TestLocalhostLinkOnAPhone(t *testing.T) {
	a, b := newForwardApp(t, "/session/a-review", true, true)
	tt := ui.NewTester(a.PhoneView("/session/a-review"), 402, 874)
	tt.Frame()
	st := pageStateOf(a).states["a-review"]
	if st == nil || st.runs.ok {
		t.Fatalf("a phone is offered a forward: %+v", st)
	}
	st.md.OnLink("http://localhost:3000/")
	tt.Frame()
	if st.forward != nil || len(b.asked) != 0 || tt.HasText("Open through the Hub") {
		t.Fatalf("asked %v: %q", b.asked, tt.Texts())
	}
}

// viewHub is the sample as a remote Hub's that this device may only view.
type viewHub struct{ *sample.Mock }

func (r viewHub) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := r.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source, cp.Hub.Perm, cp.Here = "hub", "view", "Laptop"
		w = &cp
	}
	return w, err
}

// A device with less than full permission is not offered a forward the
// Hub would refuse: it is told why the link is dead here, and may open it
// anyway.
func TestLocalhostLinkWithoutFullPermission(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true

	b := &fwdBackend{SourceBackend: nui.NewSourceBackend(viewHub{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/session/a-lead", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	if st == nil || st.runs.ok {
		t.Fatalf("a view-only device is offered a forward: %+v", st)
	}
	st.md.OnLink("http://localhost:3000/")
	tt.Frame()
	if st.forward != nil || len(b.asked) != 0 || len(tt.OpenedURLs()) != 0 {
		t.Fatalf("asked %v, opened %v", b.asked, tt.OpenedURLs())
	}
	if !tt.HasText("needs full permission") {
		t.Fatalf("no word of full permission: %q", tt.Texts())
	}
	if err := tt.Click("Open here anyway"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "http://localhost:3000/" {
		t.Fatalf("opened %v", got)
	}
}
