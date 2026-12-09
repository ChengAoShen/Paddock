package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/translate"
)

func TestClassify(t *testing.T) {
	tools := `"tools":[{"name":"Bash","input_schema":{}},{"name":"Edit","input_schema":{}}]`
	user := func(s string) string { b, _ := json.Marshal(s); return `{"role":"user","content":` + string(b) + `}` }
	req := func(model, extra string, msgs ...string) string {
		if extra != "" {
			extra += ","
		}
		return `{"model":"` + model + `",` + extra + `"max_tokens":1000,"messages":[` + strings.Join(msgs, ",") + `]}`
	}
	big := strings.Repeat("lorem ipsum dolor sit amet ", 10000) // ~67k tokens
	code := "```go\n" + strings.Repeat("x := 1\n", 50) + "```"
	toolLoop := []string{
		user("Refactor the storage layer so the cache is pluggable"),
		`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"cmd":"ls"}}]}`,
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"a.go b.go"}]}`,
	}
	cases := []struct {
		name, body, tier, why string
	}{
		{"haiku background", req("claude-haiku-4-5", tools, user("Refactor everything")), TierLight, "background model"},
		{"title prompt", req("group/auto", `"system":"Analyze if this message indicates a new conversation topic. If it does, extract a 2-3 word title"`, user("fix the build")), TierLight, "background request"},
		{"codex compaction", req("group/auto", tools, user("You are performing a CONTEXT CHECKPOINT COMPACTION. Summarize...")), TierLight, "background request"},
		{"rename, no tools", req("group/auto", "", user("rename foo to bar")), TierLight, `"rename"`},
		{"typo with tools", req("group/auto", tools, user("fix the typo in README")), TierLight, `"typo"`},
		{"plain task", req("group/auto", tools, user("add a --verbose flag to the CLI that prints each step")), TierStandard, ""},
		{"why question", req("group/auto", tools, user("why does the server drop connections after an hour?")), TierStandard, `"why"`},
		{"high effort", req("group/auto", tools+`,"output_config":{"effort":"high"}`, user("add a flag")), TierHeavy, "effort high"},
		{"responses xhigh", req("group/auto", tools+`,"reasoning":{"effort":"xhigh"}`, user("add a flag")), TierHeavy, "effort xhigh"},
		{"thinking budget", req("group/auto", tools+`,"thinking":{"type":"enabled","budget_tokens":32000}`, user("add a flag")), TierHeavy, "effort high"},
		{"low effort", req("group/auto", tools+`,"reasoning_effort":"low"`, user("add a flag")), TierLight, "effort low"},
		{"huge context", req("group/auto", tools, user(big), `{"role":"assistant","content":"ok"}`, user("go on")), TierHeavy, "k-token context"},
		{"architecture + long code", req("group/auto", tools, user("Redesign the architecture of this module:\n"+code)), TierHeavy, "long code block"},
		{"tool loop keeps the task", req("group/auto", tools, toolLoop...), TierStandard, `"refactor"`},
		{"chinese heavy", req("group/auto", tools+`,"output_config":{"effort":"medium"}`, user("帮我重构这个模块，并解释为什么之前会死锁")), TierHeavy, `"重构", "为什么", "死锁"`},
		{"chinese light", req("group/auto", "", user("把变量改个名")), TierLight, `"改个名"`},
	}
	for _, c := range cases {
		var m translate.MsgRequest
		if err := json.Unmarshal([]byte(c.body), &m); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		d := classify(m, []byte(c.body), m.Model, 0)
		if d.Tier != c.tier || !strings.Contains(d.Reason, c.why) {
			t.Errorf("%s: %s (%q, score %d), want %s with %q", c.name, d.Tier, d.Reason, d.Score, c.tier, c.why)
		}
	}
}

func TestClassifyHeavyTokens(t *testing.T) {
	body := `{"model":"group/auto","messages":[{"role":"user","content":"` + strings.Repeat("abcd ", 4000) + `"}],"tools":[{"name":"x"}]}`
	var m translate.MsgRequest
	json.Unmarshal([]byte(body), &m)
	if d := classify(m, []byte(body), "group/auto", 0); d.Tier == TierHeavy {
		t.Fatalf("default threshold: %+v", d)
	}
	if d := classify(m, []byte(body), "group/auto", 3000); d.Tier != TierHeavy {
		t.Fatalf("heavy_tokens 3000: %+v", d)
	}
}

// TestClassifyAgentTurn: the typed text is read when the agent puts its
// own blocks in the same message (Claude Code: a reminder before it and
// its environment as a message of its own; Codex: its environment).
// Before, the whole message was skipped for starting with a reminder and
// the turn read as empty: no word of it counted.
func TestClassifyAgentTurn(t *testing.T) {
	reminder := `{"type":"text","text":"<system-reminder>\nAttribution for git commits...\n</system-reminder>"}`
	cases := []struct{ name, body, tier, why string }{
		{"claude code, low effort, heavy task", `{"model":"group/auto","output_config":{"effort":"low"},"tools":[{"name":"Bash"}],"messages":[
			{"role":"user","content":[` + reminder + `,{"type":"text","text":"Refactor the scheduler architecture and explain why it deadlocks"}]},
			{"role":"system","content":[{"type":"text","text":"# Environment\nYou have been invoked in the following environment"}]}]}`, TierStandard, `"refactor"`},
		{"claude code, typo", `{"model":"group/auto","tools":[{"name":"Bash"}],"messages":[
			{"role":"user","content":[` + reminder + `,{"type":"text","text":"fix the typo in README"}]}]}`, TierLight, `"typo"`},
		{"codex environment", `{"model":"group/auto","tools":[{"name":"shell"}],"messages":[
			{"role":"user","content":[{"type":"text","text":"<environment_context>\n  <cwd>/tmp</cwd>\n</environment_context>"},{"type":"text","text":"why does the server deadlock under load?"}]}]}`, TierStandard, `"why", "deadlock"`},
	}
	for _, c := range cases {
		var m translate.MsgRequest
		if err := json.Unmarshal([]byte(c.body), &m); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		d := classify(m, []byte(c.body), m.Model, 0)
		if d.Tier != c.tier || !strings.Contains(d.Reason, c.why) {
			t.Errorf("%s: %s (%q, score %d), want %s with %q", c.name, d.Tier, d.Reason, d.Score, c.tier, c.why)
		}
	}
}

// tierCfg routes group/auto to three chat providers, one per tier, each
// answering with its key.
func tierCfg(t *testing.T) *config.Config {
	up := httptest.NewServer(keyEcho(nil))
	t.Cleanup(up.Close)
	prov := func(id string) config.Provider {
		return config.Provider{ID: id, Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"key-" + id}, Models: []string{"m"}}
	}
	return &config.Config{
		Providers: []config.Provider{prov("small"), prov("mid"), prov("big")},
		Groups: []config.Group{
			{ID: "big", Models: []string{"big/m"}},
			{ID: "auto", Tiers: &config.Tiers{Light: "small/m", Standard: "mid/m", Heavy: "group/big"}},
		},
		Aliases: map[string]string{"claude-opus-5-5": "group/auto"},
		Sticky:  new(bool),
	}
}

const standardAsk = "add a --verbose flag to the command line tool that prints each step as it runs"

func TestTieredGroupRoutes(t *testing.T) {
	g, gw := newGateway(t, tierCfg(t))
	cases := []struct{ model, msgs, key, tier string }{
		{"group/auto", `[{"role":"user","content":"rename foo to bar"}]`, "key-small", TierLight},
		{"group/auto", `[{"role":"user","content":"` + standardAsk + `"}]`, "key-mid", TierStandard},
		{"claude-opus-5-5", `[{"role":"user","content":"Refactor the scheduler architecture and explain why it deadlocks. ` + strings.Repeat("Context line. ", 150) + `"}]`, "key-big", TierHeavy},
	}
	for _, c := range cases {
		if got := ask(t, gw.URL, c.model, nil, c.msgs); got != c.key {
			t.Errorf("%s: served by %s, want %s", c.msgs, got, c.key)
		}
		e := g.Routes()[0]
		if e.Tier != c.tier || e.TierReason == "" || e.Group != "auto" {
			t.Errorf("%s: route entry %+v, want tier %s in group auto", c.msgs, e, c.tier)
		}
	}
	// A request not to the tiered group carries no tier.
	ask(t, gw.URL, "group/big", nil, hi)
	if e := g.Routes()[0]; e.Tier != "" {
		t.Errorf("untiered request got tier %q", e.Tier)
	}
}

func TestPutTiers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.json")
	os.WriteFile(path, []byte(`{"listen":"127.0.0.1:9","groups":[{"id":"coding","models":["mid/m"]}]}`), 0o600)
	old := SettingsPath
	SettingsPath = func() string { return path }
	defer func() { SettingsPath = old }()
	cfg := tierCfg(t)
	cfg.Groups = cfg.Groups[:1] // no auto group yet
	g, gw := newGateway(t, cfg)
	put := func(body string) int {
		req, _ := http.NewRequest(http.MethodPut, gw.URL+"/paddock/settings", strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := put(`{"group":"auto","tiers":{"light":"small/m","heavy":"big/m"}}`); c != 200 {
		t.Fatalf("put: %d", c)
	}
	if got := ask(t, gw.URL, "group/auto", nil, `[{"role":"user","content":"fix the typo"}]`); got != "key-small" {
		t.Errorf("light: %s", got)
	}
	// standard left empty: falls back to the first tier set (heavy before light).
	if got := ask(t, gw.URL, "group/auto", nil, `[{"role":"user","content":"`+standardAsk+`"}]`); got != "key-big" {
		t.Errorf("standard fallback: %s", got)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"light": "small/m"`) || !strings.Contains(string(b), `"id": "coding"`) || !strings.Contains(string(b), `"listen": "127.0.0.1:9"`) {
		t.Fatalf("file: %s", b)
	}
	if c := put(`{"group":"auto","tiers":{"light":"group/auto"}}`); c != http.StatusBadRequest {
		t.Errorf("self-reference accepted: %d", c)
	}
	if c := put(`{"group":"auto","tiers":null}`); c != 200 {
		t.Fatalf("clear: %d", c)
	}
	// Cleared, group/auto is the automatic one again.
	if _, ok := g.configured("auto"); ok {
		t.Error("cleared tier-only group still there")
	}
	if gr, _ := g.group("auto"); gr.Tiers == nil || *gr.Tiers != AutoTiers() {
		t.Errorf("cleared auto is not automatic: %+v", gr)
	}
	b, _ = os.ReadFile(path)
	if strings.Contains(string(b), `"auto"`) {
		t.Fatalf("file still has auto: %s", b)
	}
}
