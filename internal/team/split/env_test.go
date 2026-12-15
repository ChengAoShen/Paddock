package split

import (
	"net/http/httptest"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/team"
	"paddock/internal/team/teamtest"
)

func TestMain(m *testing.M) { teamtest.Main(m, nil) }

var (
	gitRepo    = teamtest.GitRepo
	turnScript = teamtest.TurnScript
)

type env struct {
	*teamtest.Env
	m   *agentd.Manager
	h   *team.Hub
	gw  *httptest.Server
	api *httptest.Server
}

// newEnv is the core with the split part.
func newEnv(t testing.TB) *env {
	t.Helper()
	var h *team.Hub
	te := teamtest.New(t, func(m *agentd.Manager, o teamtest.Opts) (teamtest.Hub, error) {
		var err error
		h, err = team.Attach(m, team.Options{Home: o.Home, MCPCommand: o.MCPCommand, MCPArgs: o.MCPArgs, MCPEnv: o.MCPEnv, Gateway: o.Gateway,
			Parts: []team.Part{New()}})
		return h, err
	})
	return &env{Env: te, m: te.M, h: h, gw: te.GW, api: te.API}
}

func (e *env) idle(t *testing.T, id string, turns int)     { t.Helper(); e.Idle(t, id, turns) }
func (e *env) get(t *testing.T, path string, v any)        { t.Helper(); e.Get(t, path, v) }
func (e *env) post(t *testing.T, path string, body, v any) { t.Helper(); e.Post(t, path, body, v) }
