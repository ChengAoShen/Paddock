package board

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
)

type reclaimSource struct {
	*client.Mock
	agentd *client.Agentd
}

func (s *reclaimSource) CloseIdleMembers(ctx context.Context, team string) error {
	return s.agentd.CloseIdleMembers(ctx, team)
}

func (s *reclaimSource) DismissMember(ctx context.Context, team, session string) error {
	return s.agentd.DismissMember(ctx, team, session)
}

func TestCloseAllIdleCallsHub(t *testing.T) {
	client.SetLanguage("en", true)
	nui.SetLang("en")
	calls := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.Method + " " + r.URL.Path
		w.Write([]byte(`{"sessions":[]}`))
	}))
	defer server.Close()
	source := &reclaimSource{client.NewMock(false), &client.Agentd{Base: server.URL, HTTP: server.Client()}}
	backend := nui.NewSourceBackend(source, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { backend.Close() })
	app := nui.New(backend, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(app.Close)
	tester := ui.NewTester(app.View, 1440, 900)
	for range 5 {
		tester.Frame()
	}
	if err := tester.Click("Close all idle"); err != nil {
		t.Fatalf("%v: %q", err, tester.Texts())
	}
	select {
	case got := <-calls:
		if !strings.HasPrefix(got, "POST /v1/teams/t-") || !strings.HasSuffix(got, "/sleep-idle") {
			t.Fatalf("unexpected request %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("board action did not call Hub")
	}
}
