package agentd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentcfg"
)

// A session starts its agent with the agent's default working settings:
// environment, arguments, session/new's directories, system prompt and the
// options to set; a resume starts it the same way.
func TestSessionStartsWithSettings(t *testing.T) {
	m := fakeWith(t, map[string]string{acptest.OptionsEnv: "effort,fast", acptest.CapsEnv: "additionalDirectories,systemPrompt"})
	extra := t.TempDir()
	on := true
	if _, err := m.SetDefault("fake", agentcfg.Default{Model: "fake-large", Effort: "low", Settings: agentcfg.Settings{
		Compact: &agentcfg.Compact{Auto: &on, At: .8}, MaxTurns: 7,
		Dirs: []string{extra}, Instructions: "Be brief.", Options: map[string]any{"fast": true, "nope": "x"},
		Env: map[string]string{"PADDOCK_TEST_SETTING": "yes"}, Args: []string{"-test.count=1"},
	}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Settings == nil || meta.Settings.MaxTurns != 7 || meta.Settings.Instructions != "Be brief." {
		t.Fatalf("the settings are not the session's: %+v", meta.Settings)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		var notice string
		var rd readyData
		e := nextEvent(t, ch, func(e Event) bool {
			if e.Kind == EventNotice {
				notice += string(e.Data)
			}
			return e.Kind == EventReady
		})
		_ = json.Unmarshal(e.Data, &rd)
		got := map[string]string{}
		for _, o := range rd.ConfigOptions {
			got[o.ID] = string(o.CurrentValue)
		}
		if got["model"] != `"fake-large"` || got["effort"] != `"low"` || got["fast"] != "true" {
			t.Fatalf("%s: ready's options = %v", when, got)
		}
		// What this agent cannot take is said, once (not auto-compact:
		// Paddock does that between turns).
		for _, s := range []string{"max turns", "option nope"} {
			if !strings.Contains(notice, s) {
				t.Errorf("%s: no %q in the notice %q", when, s, notice)
			}
		}
		if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "launch PADDOCK_TEST_SETTING PADDOCK_SESSION"}); err != nil {
			t.Fatal(err)
		}
		text := until(t, m, ch, "", isKind(EventTurnEnd))
		want := []string{`"systemPrompt":{"mode":"append","content":[{"type":"text","text":"Be brief."}]}`}
		if when == "resumed" {
			want = nil // session/load has none: the loaded session keeps its own
		}
		for _, s := range append(want,
			`"additionalDirectories":["`+extra+`"]`,
			"fast=true",
			"-test.count=1",
			"env PADDOCK_TEST_SETTING=yes",
			"env PADDOCK_SESSION="+meta.ID,
		) {
			if !strings.Contains(text, s) {
				t.Errorf("%s: no %s in what the agent started with:\n%s", when, s, text)
			}
		}
	}
	check("new")
	if err := m.Stop(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	// The defaults change; the session keeps what it started with.
	if _, err := m.SetDefault("fake", agentcfg.Default{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Resume(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	ch, err = m.Events(ctx, meta.ID, lastSeq(t, m, meta.ID))
	if err != nil {
		t.Fatal(err)
	}
	check("resumed")

	// A request's own settings replace the defaults.
	meta2, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Settings: &agentcfg.Settings{Instructions: "Other."}})
	if err != nil || meta2.Settings == nil || meta2.Settings.Instructions != "Other." || meta2.Settings.MaxTurns != 0 {
		t.Fatalf("a request's settings: %+v %v", meta2.Settings, err)
	}
}

// Without the capabilities, directories and a prompt are left out and
// said; an agent that has none of the settings starts as before.
func TestSettingsWithoutCapabilities(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Settings: &agentcfg.Settings{Dirs: []string{t.TempDir()}, Instructions: "Be brief."}})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := m.Events(ctx, meta.ID, 0)
	var notice string
	nextEvent(t, ch, func(e Event) bool {
		if e.Kind == EventNotice {
			notice += string(e.Data)
		}
		return e.Kind == EventReady
	})
	if !strings.Contains(notice, "more directories") || !strings.Contains(notice, "instructions") {
		t.Errorf("notice = %q", notice)
	}
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "launch"}); err != nil {
		t.Fatal(err)
	}
	if text := until(t, m, ch, "", isKind(EventTurnEnd)); strings.Contains(text, "additionalDirectories") || strings.Contains(text, "systemPrompt") {
		t.Errorf("sent to an agent that does not advertise them: %s", text)
	}
}

func TestSetEnvMergesJSON(t *testing.T) {
	env := map[string]string{"CODEX_CONFIG": `{"openai_base_url":"http://gw/v1"}`, "A": "1"}
	setEnv(env, "CODEX_CONFIG", `{"web_search":"live"}`)
	setEnv(env, "A", "2")
	setEnv(env, "B", `{"x":1}`)
	if env["CODEX_CONFIG"] != `{"openai_base_url":"http://gw/v1","web_search":"live"}` || env["A"] != "2" || env["B"] != `{"x":1}` {
		t.Fatalf("env = %v", env)
	}
}

// Codex's adapter gets one CODEX_CONFIG: the gateway's address (under the
// session's /s/<id>/ prefix, Codex sending no session header) and the
// settings, and the settings alone for a direct session.
func TestCodexConfigEnv(t *testing.T) {
	var codex Agent
	for _, a := range Builtins() {
		if a.ID == "codex" {
			codex = a
		}
	}
	l := agentcfg.Apply("codex", "", "", "", "", agentcfg.Settings{Compact: &agentcfg.Compact{Tokens: 150000}})
	build := func(gateway string) string {
		env := codex.envMap("s1", gateway, nil)
		for k, obj := range l.JSONEnv {
			v, err := agentcfg.MergeJSON(env[k], obj)
			if err != nil {
				t.Fatal(err)
			}
			env[k] = v
		}
		return env["CODEX_CONFIG"]
	}
	if got := build("http://127.0.0.1:3535"); got != `{"model_auto_compact_token_limit":150000,"openai_base_url":"http://127.0.0.1:3535/s/s1/v1"}` {
		t.Errorf("through the gateway: %s", got)
	}
	if got := build(""); got != `{"model_auto_compact_token_limit":150000}` {
		t.Errorf("direct: %s", got)
	}
}
