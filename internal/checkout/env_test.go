package checkout

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/team"
	"paddock/internal/team/teamtest"
)

// TestMain gives the package its own temporary folder: housekeeping sweeps
// os.TempDir() at times weeks ahead, which would remove the paddock-*
// folders other packages' tests are using at that moment.
func TestMain(m *testing.M) {
	teamtest.Main(m, func() bool {
		if dir, err := os.MkdirTemp("", "checkout-test-tmp-"); err == nil {
			os.Setenv("TMPDIR", dir)
		}
		return false
	})
}

var (
	gitRepo = teamtest.GitRepo
	waitFor = teamtest.WaitFor
	args    = teamtest.Args
)

type env struct {
	*teamtest.Env
	m   *agentd.Manager
	h   *team.Hub
	co  *Svc
	gw  *httptest.Server
	api *httptest.Server
}

// newEnv is the core with the checkout part.
func newEnv(t testing.TB) *env {
	t.Helper()
	var h *team.Hub
	co := New()
	te := teamtest.New(t, func(m *agentd.Manager, o teamtest.Opts) (teamtest.Hub, error) {
		var err error
		h, err = team.Attach(m, team.Options{Home: o.Home, MCPCommand: o.MCPCommand, MCPArgs: o.MCPArgs, MCPEnv: o.MCPEnv, Gateway: o.Gateway,
			Parts: []team.Part{co}})
		return h, err
	})
	return &env{Env: te, m: te.M, h: h, co: co, gw: te.GW, api: te.API}
}

func (e *env) idle(t *testing.T, id string, turns int)     { t.Helper(); e.Idle(t, id, turns) }
func (e *env) get(t *testing.T, path string, v any)        { t.Helper(); e.Get(t, path, v) }
func (e *env) post(t *testing.T, path string, body, v any) { t.Helper(); e.Post(t, path, body, v) }
func (e *env) putJSON(t *testing.T, path string, body, v any) int {
	t.Helper()
	return e.PutJSON(t, path, body, v)
}
func (e *env) postStatus(t *testing.T, path string, body any) (int, string) {
	t.Helper()
	return e.PostStatus(t, path, body)
}

// delegatedTeam is a lead that delegated to one worker; both reported
// done and are idle. It returns the team and the worker.
func delegatedTeam(t *testing.T, e *env, repo string, keep bool) (team.TeamStatus, store.Session) {
	t.Helper()
	worker := acptest.Script(
		acptest.Step{Write: "w.txt", Content: "work\n"},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "worker finished"})},
	)
	delegate := map[string]any{"task": worker, "agent": "fake", "name": "worker"}
	if keep {
		delegate["keep"] = true
	}
	lead := acptest.Script(
		acptest.Step{Tool: "delegate", Args: args(delegate)},
		acptest.Step{Tool: "wait_for_message", Args: args(map[string]any{"from": "worker", "timeout_seconds": 30})},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "team finished"})},
	)
	var ts team.TeamStatus
	e.post(t, "/v1/teams", team.CreateTeamRequest{Title: "Reclaim", Description: lead, Dir: repo, Template: team.TemplateLead,
		Lead: team.MemberSpec{Agent: "fake"}, AutoApprove: true}, &ts)
	waitFor(t, "lead's done report", 60*time.Second, func() bool {
		x, _ := e.h.Store().Session(ts.Lead)
		return x.ReportStatus == "done"
	})
	e.idle(t, ts.Lead, 1)
	ms, _ := e.h.Members(ts.ID)
	var w store.Session
	for _, x := range ms {
		if x.ID != ts.Lead {
			w = x
		}
	}
	if w.ID == "" {
		t.Fatalf("no worker in %+v", ms)
	}
	if keep {
		e.idle(t, w.ID, 1)
	} else {
		waitFor(t, "one-shot worker stopped", 10*time.Second, func() bool {
			m, _ := e.m.Session(w.ID)
			return m.Status == agentd.StatusStopped && m.StopReason == agentd.StopIdle
		})
	}
	waitFor(t, "the worker's messages read", 10*time.Second, func() bool {
		in, _ := e.h.Store().Inbox(ts.Lead, true)
		return len(in) == 0
	})
	return ts, w
}

func gitIn(t *testing.T, dir string, a ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, a...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", a, err, out)
	}
	return strings.TrimSpace(string(out))
}
