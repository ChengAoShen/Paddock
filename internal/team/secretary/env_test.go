package secretary

import (
	"net/http/httptest"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
	"paddock/internal/team"
	"paddock/internal/team/teamtest"
)

func TestMain(m *testing.M) { teamtest.Main(m, nil) }

func init() { secretaryTick = time.Hour } // the tests brief by hand (briefOnce)

var (
	noSubscription, keyOnly = &teamtest.NoSubscription, &teamtest.KeyOnly
	gitRepo                 = teamtest.GitRepo
	waitFor                 = teamtest.WaitFor
	args                    = teamtest.Args
)

type env struct {
	*teamtest.Env
	m   *agentd.Manager
	h   *team.Hub
	sec *Svc
	gw  *httptest.Server
	api *httptest.Server
}

// newEnv is the core with the Secretary.
func newEnv(t testing.TB) *env {
	t.Helper()
	var h *team.Hub
	sec := New()
	te := teamtest.New(t, func(m *agentd.Manager, o teamtest.Opts) (teamtest.Hub, error) {
		var err error
		h, err = team.Attach(m, team.Options{Home: o.Home, MCPCommand: o.MCPCommand, MCPArgs: o.MCPArgs, MCPEnv: o.MCPEnv, Gateway: o.Gateway,
			Parts: []team.Part{sec}})
		return h, err
	})
	return &env{Env: te, m: te.M, h: h, sec: sec, gw: te.GW, api: te.API}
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
func (e *env) postCode(t *testing.T, path string, body any) int {
	t.Helper()
	return e.PostCode(t, path, body)
}
func (e *env) call(t *testing.T, session, tool string, args any) mcpbus.Result {
	t.Helper()
	return e.Call(t, session, tool, args)
}
func (e *env) worker(t *testing.T) agentd.Meta { t.Helper(); return e.Worker(t) }
func (e *env) pending(t *testing.T, session string) agentd.Approval {
	t.Helper()
	return e.Pending(t, session)
}
func (e *env) project(t *testing.T) store.Project { t.Helper(); return e.Project(t) }
