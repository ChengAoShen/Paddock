package team

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/agents"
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

// The store keeps no copy of an agentd session's status (docs/DESIGN-代码结构.md
// 六), so nothing the Hub shows can say a program runs after it is gone:
// a team member left idle by an agentd that was killed reads exited in the
// conversation list and its filters, the conversation, the team's members
// and the snapshot, with nothing reconciled at start.
func TestRestartNeverShowsAGoneProgramLive(t *testing.T) {
	home := t.TempDir()
	e := envAt(t, home)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: "hi"})
	e.idle(t, meta.ID, 1)
	e.h.Flush()
	lead := e.h.EnsureTeam(e.h.EnsureRow(meta.ID))
	if lead.Team == "" {
		t.Fatal("no team")
	}
	if x, _ := e.h.db.Session(meta.ID); x.Status != "" {
		t.Fatalf("the store keeps agentd's status %q", x.Status)
	}
	if got := convStates(t, e); got[meta.ID] != agentd.StatusIdle {
		t.Fatalf("live: %v", got)
	}

	// kill -9 and start again on the same home; then the row says running,
	// as a status copy goes stale (an older Paddock's row, a last status
	// event never imported): it is never read
	e2 := envAt(t, home)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(home, "paddock.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE sessions SET status = 'running' WHERE id = ?`, meta.ID); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	listed := func(state string) bool {
		t.Helper()
		var page store.ConvPage
		e2.get(t, "/v1/conversations?state="+state, &page)
		for _, x := range page.Conversations {
			if x.ID == meta.ID {
				return true
			}
		}
		return false
	}
	if listed("starting,idle,running,waiting") {
		t.Error("listed among the live after the restart")
	}
	if !listed("stopped,exited") {
		t.Error("not listed as ended after the restart")
	}
	if got := convStates(t, e2); got[meta.ID] != agentd.StatusExited {
		t.Errorf("list: %q", got[meta.ID])
	}
	var one struct {
		Conversation store.ConvRow `json:"conversation"`
	}
	e2.get(t, "/v1/conversations/"+meta.ID, &one)
	if one.Conversation.Status != agentd.StatusExited {
		t.Errorf("conversation: %q", one.Conversation.Status)
	}
	ts, err := e2.h.TeamStatus(lead.Team)
	if err != nil || len(ts.Members) != 1 {
		t.Fatalf("team %+v %v", ts, err)
	}
	if m := ts.Members[0]; m.Live != agentd.StatusExited || m.Status != agentd.StatusExited {
		t.Errorf("member live %q status %q", m.Live, m.Status)
	}
	if ts.State == "working" {
		t.Errorf("team state %q", ts.State)
	}
	for _, a := range e2.h.Snapshot().Agents {
		if a.ID == meta.ID && (agents.Alive(a.State) || agents.Busy(a.State)) {
			t.Errorf("snapshot state %s", a.State)
		}
	}
}
