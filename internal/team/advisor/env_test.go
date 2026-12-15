package advisor

import (
	"net/http/httptest"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/team"
	"paddock/internal/team/teamtest"
)

func TestMain(m *testing.M) { teamtest.Main(m, nil) }

var (
	gitRepo    = teamtest.GitRepo
	waitFor    = teamtest.WaitFor
	args       = teamtest.Args
	turnScript = teamtest.TurnScript
)

type env struct {
	*teamtest.Env
	m   *agentd.Manager
	h   *team.Hub
	adv *Svc
	gw  *httptest.Server
	api *httptest.Server
}

// newEnv is the core with the advisor part.
func newEnv(t testing.TB) *env {
	t.Helper()
	var h *team.Hub
	adv := New()
	te := teamtest.New(t, func(m *agentd.Manager, o teamtest.Opts) (teamtest.Hub, error) {
		var err error
		h, err = team.Attach(m, team.Options{Home: o.Home, MCPCommand: o.MCPCommand, MCPArgs: o.MCPArgs, MCPEnv: o.MCPEnv, Gateway: o.Gateway,
			Parts: []team.Part{adv}})
		return h, err
	})
	return &env{Env: te, m: te.M, h: h, adv: adv, gw: te.GW, api: te.API}
}

func (e *env) idle(t *testing.T, id string, turns int)     { t.Helper(); e.Idle(t, id, turns) }
func (e *env) get(t *testing.T, path string, v any)        { t.Helper(); e.Get(t, path, v) }
func (e *env) post(t *testing.T, path string, body, v any) { t.Helper(); e.Post(t, path, body, v) }
func (e *env) patch(t *testing.T, path string, body, v any) {
	t.Helper()
	if code := e.Patch(t, path, body, v); code != 200 {
		t.Fatalf("PATCH %s: %d", path, code)
	}
}
func (e *env) postStatus(t *testing.T, path string, body any) (int, string) {
	t.Helper()
	return e.PostStatus(t, path, body)
}
func (e *env) call(t *testing.T, session, tool string, args any) mcpbus.Result {
	t.Helper()
	return e.Call(t, session, tool, args)
}
