package team

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// envAt is newEnv on a home that already has sessions (a daemon started again).
func envAt(t *testing.T, home string) *env {
	t.Helper()
	reg, err := agentd.LoadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	fakeEnv := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		fakeEnv[k] = v
	}
	reg.Add(agentd.Agent{ID: "fake", Name: "Fake", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv})
	m, err := agentd.New(agentd.Options{Home: home, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	gw := fakeGateway(t)
	h, err := Attach(m, Options{Home: home, MCPCommand: os.Args[0], MCPArgs: []string{"-test.run=^$"}, MCPEnv: []string{busEnv + "=1"}, Gateway: gw.URL})
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(m.Handler())
	t.Cleanup(func() { api.Close(); m.Close(); h.Close() })
	return &env{m: m, h: h, gw: gw, api: api}
}

func convStates(t *testing.T, e *env) map[string]string {
	t.Helper()
	e.h.Flush()
	var page store.ConvPage
	e.get(t, "/v1/conversations", &page)
	out := map[string]string{}
	for _, x := range page.Conversations {
		out[x.ID] = x.Status
	}
	return out
}

// A stopped conversation refuses a prompt with the words the app answers
// by resuming; and when agentd was killed (no quit to record stopped),
// the conversations it left as idle are listed as exited, not as live.
func TestEndedConversationsNeedResume(t *testing.T) {
	home := t.TempDir()
	e := envAt(t, home)
	ctx := context.Background()
	dir := t.TempDir()
	var ids []string
	for range 2 {
		meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		e.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: "hi"})
		e.idle(t, meta.ID, 1)
		ids = append(ids, meta.ID)
	}
	if err := e.m.Stop(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	err := e.m.Prompt(ctx, ids[0], agentd.PromptRequest{Text: "again"})
	if err == nil || !strings.Contains(err.Error(), "is not running; resume it first") {
		t.Fatalf("prompt to a stopped session: %v", err)
	}
	if got := convStates(t, e); got[ids[0]] != "stopped" || got[ids[1]] != "idle" {
		t.Fatalf("states %v", got)
	}

	// kill -9: nothing is recorded at the end; the next agentd starts on the same home.
	e2 := envAt(t, home)
	got := convStates(t, e2)
	if got[ids[1]] != "exited" {
		t.Errorf("a conversation left idle by a killed agentd is %q, want exited", got[ids[1]])
	}
	if got[ids[0]] != "stopped" {
		t.Errorf("the stopped one is %q", got[ids[0]])
	}
	if _, err := e2.m.Resume(ctx, ids[1]); err != nil {
		t.Fatal(err)
	}
	if err := e2.m.Prompt(ctx, ids[1], agentd.PromptRequest{Text: "back"}); err != nil {
		t.Fatal(err)
	}
}
