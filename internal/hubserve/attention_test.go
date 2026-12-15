package hubserve

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/remote"
	"paddock/internal/team"
	"paddock/internal/team/teamtest"
)

type chanNotifier chan remote.Notification

func (c chanNotifier) Notify(_ context.Context, n remote.Notification) (int, error) {
	c <- n
	return 1, nil
}

// inProcessHub is a team layer on a fake agentd, registered as this
// process's agentd at addr (as internal/localhost does), with the
// watcher's timers made an hour: only a change signal makes it look.
func inProcessHub(t *testing.T, addr string) *teamtest.Env {
	t.Helper()
	old := AttentionSafety
	AttentionSafety = time.Hour
	t.Cleanup(func() { AttentionSafety = old })
	var h *team.Hub
	e := teamtest.New(t, func(m *agentd.Manager, o teamtest.Opts) (teamtest.Hub, error) {
		var err error
		h, err = team.Attach(m, team.Options{Home: o.Home, MCPCommand: o.MCPCommand, MCPArgs: o.MCPArgs, MCPEnv: o.MCPEnv, Gateway: o.Gateway})
		return h, err
	})
	t.Cleanup(team.Register(addr, h))
	return e
}

func watch(t *testing.T, addr string) chanNotifier {
	t.Helper()
	got := make(chanNotifier, 16)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		watchAttention(ctx, got, Options{Agentd: addr, ApprovalsEvery: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return got
}

// An approval asked of an agent is pushed within the change signal's
// settle (300 ms), with no ticker: the watcher's timers are an hour, and
// it reads the queue in-process (the agentd address is never dialled).
func TestNeedsYouPushOnApprovalWithoutTicker(t *testing.T) {
	const addr = "127.0.0.1:9" // nothing listens: only the in-process path works
	e := inProcessHub(t, addr)
	got := watch(t, addr)
	w := e.Worker(t)
	input, _ := json.Marshal(map[string]string{"command": "make test"})
	if err := e.M.Prompt(context.Background(), w.ID, teamtest.TurnScript(acptest.Step{Perm: &acptest.Perm{Title: "make test", Kind: "execute", Tool: "Bash", Input: input}})); err != nil {
		t.Fatal(err)
	}
	e.Pending(t, w.ID)
	asked := time.Now()
	for {
		select {
		case n := <-got:
			if n.Kind != KindApprovals {
				continue
			}
			if d := time.Since(asked); d > 1500*time.Millisecond {
				t.Fatalf("pushed %v after the approval was asked", d)
			}
			if n.Badge != 1 {
				t.Fatalf("badge %d", n.Badge)
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatal("no push for the approval")
		}
	}
}

// An idle Hub (no session, nothing written) is not read between the
// watcher's safety looks: the baseline read at the start, then none.
func TestNeedsYouIdleReadsNothing(t *testing.T) {
	const addr = "127.0.0.1:9"
	inProcessHub(t, addr)
	before := attentionReads.Load()
	watch(t, addr)
	teamtest.WaitFor(t, "the baseline read", 5*time.Second, func() bool { return attentionReads.Load() > before })
	at := attentionReads.Load()
	time.Sleep(3 * time.Second)
	if n := attentionReads.Load() - at; n != 0 {
		t.Fatalf("an idle Hub was read %d times in 3s", n)
	}
}
