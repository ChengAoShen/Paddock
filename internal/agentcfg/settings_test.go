package agentcfg

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestDefaultIsZero(t *testing.T) {
	if !(Default{}).IsZero() || !(Default{Settings: Settings{Compact: &Compact{}, Dirs: []string{}, Options: map[string]any{}}}).IsZero() {
		t.Error("an empty default is not zero")
	}
	for name, d := range map[string]Default{
		"model":   {Model: "opus"},
		"direct":  {Direct: true},
		"compact": {Settings: Settings{Compact: &Compact{Auto: ptr(false)}}},
		"at":      {Settings: Settings{Compact: &Compact{At: .8}}},
		"turns":   {Settings: Settings{MaxTurns: 3}},
		"budget":  {Settings: Settings{BudgetUSD: 1.5}},
		"dirs":    {Settings: Settings{Dirs: []string{"/x"}}},
		"prompt":  {Settings: Settings{Instructions: "Be brief."}},
		"options": {Settings: Settings{Options: map[string]any{"fast": true}}},
		"env":     {Settings: Settings{Env: map[string]string{"A": "b"}}},
		"args":    {Settings: Settings{Args: []string{"--x"}}},
		"style":   {Settings: Settings{OutputStyle: "Concise"}},
		"allow":   {Settings: Settings{AllowedTools: []string{"Read"}}},
		"deny":    {Settings: Settings{DisallowedTools: []string{"Edit"}}},
		"hooks":   {Settings: Settings{HooksOff: true}},
		"network": {Settings: Settings{NetworkAccess: ptr(false)}},
		"review":  {Settings: Settings{ApprovalsReviewer: "user"}},
		"sandbox": {Settings: Settings{Sandbox: true}},
		"credits": {Settings: Settings{MaxAICredits: 5}},
	} {
		if d.IsZero() {
			t.Errorf("%s: a default that sets something is zero", name)
		}
	}
}

// The settings survive a save and a load; entries that set nothing are
// dropped; a defaults.json from before the settings still loads.
func TestDefaultsSettingsRoundTrip(t *testing.T) {
	e := sandbox(t)
	d := Defaults{
		"claude": {Model: "opus", Settings: Settings{Compact: &Compact{Auto: ptr(true), At: .75}, MaxTurns: 40, BudgetUSD: 2.5,
			Dirs: []string{"/data"}, Instructions: "Answer in English.", Options: map[string]any{"fast": true, "effort": "xhigh"},
			Env: map[string]string{"FOO": "bar"}, Args: []string{"--verbose"}}},
		"codex": {Settings: Settings{Compact: &Compact{Tokens: 150000}, NetworkAccess: ptr(true), ApprovalsReviewer: "auto_review",
			Options: map[string]any{"web_search": "cached"}}},
		"extras": {Settings: Settings{OutputStyle: "Explanatory", AllowedTools: []string{"Bash(git diff:*)", "WebSearch"}, DisallowedTools: []string{"Edit"},
			HooksOff: true, Sandbox: true, MaxAICredits: 2.5}},
		"empty":  {Settings: Settings{Compact: &Compact{}}},
		"empty2": {},
	}
	want := map[string]Default{"claude": d["claude"], "codex": d["codex"], "extras": d["extras"]}
	if err := d.Save(e); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDefaults(e)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(map[string]Default(got), want) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}
	// The fields sit beside model and mode, by their own names.
	b := readFile(t, DefaultsPath(e))
	for _, s := range []string{`"compact": {`, `"at": 0.75`, `"max_turns": 40`, `"budget_usd": 2.5`, `"dirs": [`, `"instructions": "Answer in English."`, `"tokens": 150000`,
		`"output_style": "Explanatory"`, `"allowed_tools": [`, `"disallowed_tools": [`, `"hooks_off": true`, `"network_access": true`,
		`"approvals_reviewer": "auto_review"`, `"sandbox": true`, `"max_ai_credits": 2.5`} {
		if !strings.Contains(b, s) {
			t.Errorf("no %s in defaults.json:\n%s", s, b)
		}
	}
	// An older file.
	write(t, DefaultsPath(e), `{"claude":{"model":"opus","mode":"acceptEdits","effort":"high","direct":true,"driver":"native"},"codex":{"device":"build"}}`)
	old, err := LoadDefaults(e)
	if err != nil {
		t.Fatal(err)
	}
	if c := old["claude"]; c.Model != "opus" || c.Mode != "acceptEdits" || c.Effort != "high" || !c.Direct || !c.Settings.IsZero() || old["codex"].Device != "build" {
		t.Fatalf("an older defaults.json: %+v", old)
	}
}

func TestApply(t *testing.T) {
	full := Settings{Compact: &Compact{Auto: ptr(false), At: .8}, MaxTurns: 30, BudgetUSD: 2.5, Dirs: []string{"/data", "relative", "/data/", " /more "},
		Instructions: "Be brief.", Options: map[string]any{"fast": true}, Env: map[string]string{"X": "1"}, Args: []string{"--debug"}}
	type want struct {
		env     map[string]string
		args    []string
		jsonEnv string // JSONEnv, marshaled
		dirs    []string
		prompt  string
		meta    string // Meta, marshaled
		options map[string]any
		own     bool
		skipped []string
	}
	for _, tc := range []struct {
		name                         string
		program, model, mode, effort string
		s                            Settings
		want                         want
	}{
		{name: "claude", program: "claude", model: "opus", effort: "high", s: full, want: want{
			env: map[string]string{"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE": "80", "X": "1"},
			meta: `{"paddock":{"args":["--settings","{\"autoCompactEnabled\":false}","--max-turns","30","--max-budget-usd","2.5",` +
				`"--add-dir","/data","--add-dir","/more","--append-system-prompt","Be brief.","--debug"],"effort":"high","model":"opus"}}`,
			options: map[string]any{"fast": true}, own: true}},
		{name: "claude extras", program: "claude", s: Settings{OutputStyle: "my-style", HooksOff: true,
			AllowedTools: []string{"Bash(git diff:*)", "WebSearch"}, DisallowedTools: []string{"Edit"}}, want: want{own: true,
			meta: `{"paddock":{"args":["--allowedTools","Bash(git diff:*)","WebSearch","--disallowedTools","Edit",` +
				`"--settings","{\"disableAllHooks\":true,\"outputStyle\":\"my-style\"}"]}}`}},
		{name: "claude window in tokens", program: "claude", s: Settings{Compact: &Compact{Tokens: 400000}}, want: want{
			env: map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "400000"}}},
		{name: "claude window too small", program: "claude", s: Settings{Compact: &Compact{Tokens: 5000}}, want: want{
			skipped: []string{"compact at fewer than 100000 tokens"}}},
		{name: "claude, nothing set", program: "claude", want: want{own: true}},
		{name: "codex", program: "codex", model: "gpt-6.2-sol", effort: "high",
			s: Settings{Compact: &Compact{Tokens: 150000}, Dirs: []string{"/data"}, Instructions: "Be brief.", Options: map[string]any{"web_search": "live"}, Args: []string{"-c", "a=1"}},
			want: want{own: true,
				meta: `{"paddock":{"args":["-c","sandbox_workspace_write.writable_roots=[\"/data\"]","-c","a=1"],` +
					`"config":{"model_auto_compact_token_limit":150000,"web_search":"live"},"effort":"high","instructions":"Be brief.","model":"gpt-6.2-sol"}}`}},
		{name: "codex extras", program: "codex", s: Settings{NetworkAccess: ptr(false), ApprovalsReviewer: "user", Options: map[string]any{"web_search": "cached"}},
			want: want{own: true, meta: `{"paddock":{"args":["-c","sandbox_workspace_write.network_access=false"],"config":{"approvals_reviewer":"user","web_search":"cached"}}}`}},
		{name: "codex has no output style", program: "codex", s: Settings{OutputStyle: "Concise", HooksOff: true, AllowedTools: []string{"Read"}, Sandbox: true},
			want: want{skipped: []string{"allowed and disallowed tools", "hooks off", "output style", "sandbox"}}},
		{name: "claude has no sandbox or network switch", program: "claude", s: Settings{NetworkAccess: ptr(true), ApprovalsReviewer: "user", MaxAICredits: 3},
			want: want{skipped: []string{"AI credit limit", "approvals reviewer", "network access in the sandbox"}}},
		{name: "codex takes no share, no limits", program: "codex", s: Settings{Compact: &Compact{Auto: ptr(false), At: .8}, MaxTurns: 3, BudgetUSD: 1},
			want: want{skipped: []string{"auto-compact on/off", "budget", "compact at a share of the window (Codex takes a token count)", "max turns"}}},
		{name: "goose", program: "goose", s: Settings{Compact: &Compact{At: .7}, MaxTurns: 50, Dirs: []string{"/data"}}, want: want{
			env: map[string]string{"GOOSE_AUTO_COMPACT_THRESHOLD": "0.7", "GOOSE_MAX_TURNS": "50"}, dirs: []string{"/data"}}},
		{name: "goose off", program: "goose", s: Settings{Compact: &Compact{Auto: ptr(false), At: .7}}, want: want{
			env: map[string]string{"GOOSE_AUTO_COMPACT_THRESHOLD": "0.0"}}},
		{name: "goose mode and model", program: "goose", model: "gpt-4o", mode: "smart_approve", want: want{
			env: map[string]string{"GOOSE_MODE": "smart_approve", "GOOSE_MODEL": "gpt-4o"}}},
		{name: "goose, a mode it does not know and a model group", program: "goose", model: "group/cheap", mode: "plan"},
		{name: "antigravity mode and effort", program: "antigravity", mode: "accept-edits", effort: "high", want: want{
			args: []string{"--mode=accept-edits", "--effort=high"}, own: false}},
		{name: "antigravity, a mode it does not know", program: "agy", mode: "bypassPermissions"},
		{name: "antigravity shorthand tokens", program: "antigravity", s: Settings{Compact: &Compact{Tokens: 800000}}, want: want{
			env: map[string]string{"AGY_CLI_AUTO_COMPACT_OVERRIDE": "800000"}}},
		{name: "antigravity tokens", program: "antigravity", s: Settings{Compact: &Compact{Tokens: 700000}}, want: want{
			env: map[string]string{"AGY_CLI_AUTO_COMPACT_OVERRIDE": "700000"}}},
		{name: "antigravity share", program: "antigravity", s: Settings{Compact: &Compact{At: .8}}, want: want{
			env: map[string]string{"AGY_CLI_AUTO_COMPACT_OVERRIDE": "80%"}}},
		{name: "copilot effort", program: "copilot", effort: "xhigh", s: Settings{Args: []string{"--x"}}, want: want{args: []string{"--effort=xhigh", "--x"}}},
		{name: "copilot extras", program: "copilot", model: "gpt-5", effort: "max", s: Settings{Sandbox: true, MaxAICredits: 2.5,
			AllowedTools: []string{"shell(git:*)", "MyMCP"}, DisallowedTools: []string{"shell(git push)"}, Args: []string{"--x"}}, want: want{
			env:  map[string]string{"COPILOT_MODEL": "gpt-5"},
			args: []string{"--effort=max", "--sandbox", "--max-ai-credits=2.5", "--allow-tool=shell(git:*),MyMCP", "--deny-tool=shell(git push)", "--x"}}},
		// a pool model by the name its BYOK wiring gives it
		{name: "copilot pool model", program: "copilot", model: "fake/gpt-oss-120b",
			want: want{env: map[string]string{"COPILOT_MODEL": "paddock/fake/gpt-oss-120b"}}},
		{name: "another agent", program: "gemini", s: Settings{Compact: &Compact{At: .8}, MaxTurns: 2, Dirs: []string{"/data"}, Instructions: "Hi.", Env: map[string]string{"A": "b"}, Args: []string{"--y"}, Options: map[string]any{"o": "v"}},
			want: want{env: map[string]string{"A": "b"}, args: []string{"--y"}, dirs: []string{"/data"}, prompt: "Hi.", options: map[string]any{"o": "v"},
				skipped: []string{"max turns"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := Apply(tc.program, tc.model, tc.mode, tc.effort, tc.s)
			w := tc.want
			// Paddock's drivers take the model and effort at launch.
			w.own = w.own || tc.program == "claude" || tc.program == "codex"
			if w.env == nil {
				w.env = map[string]string{}
			}
			if w.options == nil {
				w.options = map[string]any{}
			}
			if !reflect.DeepEqual(l.Env, w.env) {
				t.Errorf("env = %v, want %v", l.Env, w.env)
			}
			if !reflect.DeepEqual(l.Args, w.args) {
				t.Errorf("args = %q, want %q", l.Args, w.args)
			}
			if got := marshal(l.JSONEnv); got != w.jsonEnv {
				t.Errorf("json env = %s, want %s", got, w.jsonEnv)
			}
			if !reflect.DeepEqual(l.Dirs, w.dirs) || l.Prompt != w.prompt {
				t.Errorf("session/new: dirs %q prompt %q, want %q %q", l.Dirs, l.Prompt, w.dirs, w.prompt)
			}
			if got := marshal(l.Meta); got != w.meta {
				t.Errorf("_meta = %s\n       want %s", got, w.meta)
			}
			if !reflect.DeepEqual(l.Options, w.options) {
				t.Errorf("options = %v, want %v", l.Options, w.options)
			}
			if l.OwnModel != w.own {
				t.Errorf("own model = %v", l.OwnModel)
			}
			if !reflect.DeepEqual(l.Skipped, w.skipped) {
				t.Errorf("skipped = %q, want %q", l.Skipped, w.skipped)
			}
		})
	}
	if !Apply("copilot", "", "", "high", Settings{}).OwnEffort {
		t.Error("copilot's effort is not its own")
	}
}

// Paddock's drivers take any model at launch, a pool model too, with its
// effort.
func TestApplyPoolModel(t *testing.T) {
	l := Apply("claude", "claude/claude-opus-5-5", "", "high", Settings{MaxTurns: 3})
	if got := marshal(l.Meta); got != `{"paddock":{"args":["--max-turns","3"],"effort":"high","model":"claude/claude-opus-5-5"}}` || !l.OwnModel {
		t.Errorf("claude: _meta %s own %v", got, l.OwnModel)
	}
	l = Apply("codex", "group/coding", "", "xhigh", Settings{})
	if got := marshal(l.Meta); got != `{"paddock":{"effort":"xhigh","model":"group/coding"}}` || !l.OwnModel || l.JSONEnv != nil {
		t.Errorf("codex: _meta %s own %v env %v", got, l.OwnModel, l.JSONEnv)
	}
	if !TakesPoolModels("claude") || !TakesPoolModels("codex") || TakesPoolModels("opencode") {
		t.Error("TakesPoolModels")
	}
}

// marshal is v as JSON, "" for an empty map.
func marshal[M ~map[string]V, V any](v M) string {
	if len(v) == 0 {
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func TestSupports(t *testing.T) {
	if c := Supports("claude"); c.Compact != "percent" || !c.CompactToggle || !c.MaxTurns || !c.Budget || !c.Dirs || !c.Instructions {
		t.Errorf("claude = %+v", c)
	}
	if c := Supports("codex"); c.Compact != "tokens" || c.CompactToggle || c.MaxTurns || !c.Instructions || !c.WebSearch || !c.Dirs {
		t.Errorf("codex = %+v", c)
	}
	if c := Supports("claude"); !c.OutputStyle || !c.Tools || !c.HooksOff || c.Unverified || c.NetworkAccess {
		t.Errorf("claude's extras = %+v", c)
	}
	if c := Supports("codex"); !c.NetworkAccess || !c.ApprovalsReviewer || c.Unverified || c.Tools {
		t.Errorf("codex's extras = %+v", c)
	}
	// Mapped from documentation only: offered, and said not to be verified.
	if c := Supports("goose"); c.Compact != "fraction" || !c.CompactToggle || !c.MaxTurns || !c.Unverified {
		t.Errorf("goose = %+v", c)
	}
	if c := Supports("antigravity"); c.Compact != "tokens_or_percent" || !c.Unverified || !reflect.DeepEqual(c, Supports("agy")) {
		t.Errorf("antigravity = %+v", c)
	}
	if c := Supports("copilot"); !c.Tools || !c.Sandbox || !c.MaxAICredits || !c.Unverified || len(c.Efforts) != 5 {
		t.Errorf("copilot = %+v", c)
	}
	if c := Supports("gemini"); !reflect.DeepEqual(c, Caps{}) {
		t.Errorf("gemini = %+v", c)
	}
}

// A program with a mechanism of its own is not doubled by Paddock's;
// the agent's compact command is found by one rule.
func TestNativeCompactAndCommand(t *testing.T) {
	for _, p := range []string{"claude", "codex", "goose", "antigravity", "agy"} {
		if !NativeCompact(p) {
			t.Errorf("%s has a native threshold", p)
		}
	}
	for _, p := range []string{"copilot", "gemini", "qwen", "opencode", "kimi", "minimax", "qoder"} {
		if NativeCompact(p) {
			t.Errorf("%s has none", p)
		}
	}
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"review", "/compact"}, "compact"},
		{[]string{"summarize", "compress"}, "compress"},
		{[]string{"summarize"}, "summarize"},
		{[]string{"review", "help"}, ""},
		{nil, ""},
	} {
		if got := CompactCommand(tc.names); got != tc.want {
			t.Errorf("CompactCommand(%v) = %q, want %q", tc.names, got, tc.want)
		}
	}
}

func TestMergeJSON(t *testing.T) {
	got, err := MergeJSON(`{"openai_base_url":"http://x/v1","sandbox_workspace_write":{"network_access":true}}`,
		map[string]any{"model_auto_compact_token_limit": 1000, "sandbox_workspace_write": map[string]any{"writable_roots": []string{"/d"}}})
	want := `{"model_auto_compact_token_limit":1000,"openai_base_url":"http://x/v1","sandbox_workspace_write":{"network_access":true,"writable_roots":["/d"]}}`
	if err != nil || got != want {
		t.Fatalf("merge = %s, %v", got, err)
	}
	if got, _ := MergeJSON("", map[string]any{"a": 1}); got != `{"a":1}` {
		t.Errorf("from nothing = %s", got)
	}
	if _, err := MergeJSON("not json", map[string]any{"a": 1}); err == nil {
		t.Error("a value that is no JSON object merged")
	}
}

// Claude Code's run mode goes to the native driver in _meta.paddock, and
// only a known one.
func TestApplyRunMode(t *testing.T) {
	l := Apply("claude", "", "", "", Settings{RunMode: "compat"})
	if p, _ := l.Meta["paddock"].(map[string]any); p["runMode"] != "compat" {
		t.Fatalf("meta = %v", l.Meta)
	}
	if l := Apply("claude", "opus", "", "", Settings{RunMode: "save"}); l.Meta["paddock"].(map[string]any)["runMode"] != "save" || l.Meta["paddock"].(map[string]any)["model"] != "opus" {
		t.Fatalf("meta = %v", l.Meta)
	}
	if l := Apply("claude", "", "", "", Settings{RunMode: "fast"}); l.Meta != nil {
		t.Fatalf("an unknown run mode went on: %v", l.Meta)
	}
	if (Settings{RunMode: "save"}).IsZero() {
		t.Fatal("a run mode is no setting")
	}
}
