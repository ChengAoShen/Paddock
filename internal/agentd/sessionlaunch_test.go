package agentd

import (
	"slices"
	"strings"
	"testing"
)

func builtin(t *testing.T, id string) Agent {
	t.Helper()
	for _, a := range Builtins() {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no builtin %s", id)
	return Agent{}
}

// Antigravity CLI through the pool is started on the gateway's Gemini
// entry, with the session and its model in the address (the program asks
// for a model of its own), and a direct session sees none of it.
func TestSessionLaunchAntigravity(t *testing.T) {
	// What `paddock use` leaves in the shell the Hub was started from.
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "http://gw/s/old")
	t.Setenv("GEMINI_API_KEY", gatewayKey)
	m, err := New(Options{Home: t.TempDir(), Registry: &Registry{agents: map[string]Agent{}}, Gateway: "http://gw"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	agy := builtin(t, "antigravity")

	sl := m.SessionLaunch(agy, Meta{ID: "s1", Agent: "antigravity", Gateway: true, Model: "codex/gpt-6-luna"}, nil)
	if len(sl.Args) != 3 || sl.Args[0] != "--settings" || !strings.Contains(sl.Args[1], `"modelProvider":"gemini"`) || sl.Args[2] != "acp" {
		t.Errorf("args %q", sl.Args)
	}
	if got := sl.Env["GOOGLE_GEMINI_BASE_URL"]; got != "http://gw/s/s1/as/codex/gpt-6-luna" {
		t.Errorf("base url %q", got)
	}
	if sl.Env["GEMINI_API_KEY"] != gatewayKey || !sl.Launch.RouteModel || sl.Gateway != "http://gw" {
		t.Errorf("launch %+v env %v", sl.Launch, sl.Env)
	}
	if slices.Contains(sl.Unset, "GOOGLE_GEMINI_BASE_URL") || slices.Contains(sl.Unset, "GEMINI_API_KEY") {
		t.Errorf("a pool session loses its gateway variables: %v", sl.Unset)
	}
	// No model named: the gateway's default route, no /as/.
	sl = m.SessionLaunch(agy, Meta{ID: "s2", Agent: "antigravity", Gateway: true}, nil)
	if got := sl.Env["GOOGLE_GEMINI_BASE_URL"]; got != "http://gw/s/s2" {
		t.Errorf("base url without a model %q", got)
	}
	// Direct: its own sign-in, and the gateway's variables a shell left do
	// not reach it.
	sl = m.SessionLaunch(agy, Meta{ID: "s3", Agent: "antigravity", Model: "gemini-3-pro"}, nil)
	if !slices.Equal(sl.Args, []string{"acp"}) || sl.Gateway != "" {
		t.Errorf("direct args %q gateway %q", sl.Args, sl.Gateway)
	}
	for _, k := range []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"} {
		if _, set := sl.Env[k]; set || !slices.Contains(sl.Unset, k) {
			t.Errorf("direct session keeps %s (env %v, unset %v)", k, sl.Env, sl.Unset)
		}
	}
}
