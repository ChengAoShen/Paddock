package agentd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentcfg"
)

// matrixEnv is an agentd whose gateway is a fake upstream and whose
// programs are the three that are run end to end (Claude Code, Codex,
// Antigravity CLI): each is the fake agent under the program's own id,
// modes and gateway wiring, so a session of it is a pool session started
// as the real one would be.
func matrixEnv(t *testing.T) (*policyEnv, *httptest.Server) {
	t.Helper()
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "pool/m"}}})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(gw.Close)
	native := map[string]string{
		"claude":      "default,acceptEdits,plan,bypassPermissions",
		"codex":       "read-only,workspace-write,agent-full-access",
		"antigravity": "",
	}
	reg := &Registry{agents: map[string]Agent{}}
	for id, modes := range native {
		b := builtin(t, id)
		env := map[string]string{}
		for _, kv := range acptest.Env() {
			k, v, _ := strings.Cut(kv, "=")
			env[k] = v
		}
		if modes != "" {
			env[acptest.ModesEnv] = modes
		}
		if auth := agentcfg.Cap(id).GatewayAuth; auth != "" {
			// As the program: its own sign-in first, the key's after.
			env[acptest.AuthEnv] = "oauth-personal," + auth
		}
		reg.Add(Agent{ID: id, Name: b.Name, Command: acptest.Command(), Args: acptest.Args(), Env: env,
			Modes: b.Modes, GatewayEnv: b.GatewayEnv})
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	m, err := New(Options{Home: t.TempDir(), Registry: reg, Gateway: gw.URL})
	if err != nil {
		t.Fatal(err)
	}
	db := &memRules{}
	m.SetRules(db)
	t.Cleanup(func() { m.Close() })
	return &policyEnv{m: m, db: db}, gw
}

// The approval matrix of the three main programs, each through the
// gateway: a request is asked, a refusal and an allowance reach the
// program, "always" makes a rule that answers the next one, the person's
// reject rule refuses, and what the guard flags is asked over an allow
// rule and makes no rule.
func TestApprovalMatrix(t *testing.T) {
	for _, program := range []string{"claude", "codex", "antigravity"} {
		t.Run(program, func(t *testing.T) {
			if agentcfg.Experimental(program) {
				t.Fatalf("%s is in the matrix and marked experimental", program)
			}
			e, gw := matrixEnv(t)
			meta, ch := e.start(t, CreateRequest{Agent: program, Model: "pool/m"})
			if !meta.Gateway || meta.PermissionMode != ModeAsk {
				t.Fatalf("not an asking pool session: %+v", meta)
			}
			// Started on the gateway, as the program's row says.
			var names []string
			for k := range agentcfg.Cap(program).GatewayEnv {
				names = append(names, k)
			}
			text, _ := turn(t, e.m, ch, meta.ID, "launch "+strings.Join(names, " "), nil)
			if !strings.Contains(text, gw.URL) {
				t.Errorf("the program was not given the gateway: %s", text)
			}
			if auth := agentcfg.Cap(program).GatewayAuth; auth != "" && !strings.Contains(text, "auth: "+auth) {
				t.Errorf("signed in with another method than %s: %s", auth, text)
			}
			if program == "antigravity" && !strings.Contains(text, "/s/"+meta.ID+"/as/pool/m") {
				t.Errorf("the address does not carry the session and model: %s", text)
			}

			// Asked, and refused.
			var asked int
			text, res := turn(t, e.m, ch, meta.ID, permStep(bashPerm("npm install left-pad")), func(Approval) *AnswerRequest {
				asked++
				return &AnswerRequest{Decision: "reject"}
			})
			if asked != 1 || !strings.Contains(text, "perm: no") || len(res) != 1 || res[0].Auto {
				t.Fatalf("reject: asked %d %q %+v", asked, text, res)
			}
			// Asked, and allowed once: no rule.
			text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("npm install left-pad")), func(Approval) *AnswerRequest {
				return &AnswerRequest{Decision: "allow"}
			})
			if !strings.Contains(text, "perm: yes") || len(res) != 1 || res[0].Auto || res[0].Rule != "" {
				t.Fatalf("allow: %q %+v", text, res)
			}
			if rules, _ := e.db.Rules(); len(rules) != 0 {
				t.Fatalf("allowing once made a rule: %+v", rules)
			}
			// Always: a rule of this program, which answers the next one.
			text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("npm install left-pad")), func(Approval) *AnswerRequest {
				return &AnswerRequest{Decision: "always", Scope: ScopePrefix}
			})
			rules, _ := e.db.Rules()
			if !strings.Contains(text, "perm: yes") || len(rules) != 1 || rules[0].Agent != program || rules[0].Command != "npm install *" {
				t.Fatalf("always: %q %+v %+v", text, res, rules)
			}
			text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("npm install lodash")), func(Approval) *AnswerRequest {
				t.Error("asked again under a rule")
				return nil
			})
			if !strings.Contains(text, "perm: yes") || len(res) != 1 || !res[0].Auto || res[0].By != "rule" {
				t.Fatalf("rule: %q %+v", text, res)
			}
			// The person's reject rule wins.
			deny, err := e.m.PutRule(Rule{Decision: "deny", Tool: "Bash", Command: "npm install evil*"})
			if err != nil {
				t.Fatal(err)
			}
			text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("npm install evil-pkg")), nil)
			if !strings.Contains(text, "perm: no") || len(res) != 1 || res[0].Rule != deny.ID {
				t.Fatalf("reject rule: %q %+v", text, res)
			}
			// The guard: asked over an allow rule, and no rule made of it.
			if _, err := e.m.PutRule(Rule{Tool: "Bash", Command: "git push *"}); err != nil {
				t.Fatal(err)
			}
			var seen Approval
			text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("git push --force origin main")), func(a Approval) *AnswerRequest {
				seen = a
				return &AnswerRequest{Decision: "always"}
			})
			if len(seen.Danger) == 0 || len(res) != 1 || res[0].Auto || res[0].Rule != "" || !strings.Contains(text, "perm: yes") {
				t.Fatalf("guard: %+v %+v %q", seen, res, text)
			}
			if rules, _ := e.db.Rules(); len(rules) != 3 {
				t.Errorf("a rule was made of a dangerous request: %+v", rules)
			}
		})
	}
}
