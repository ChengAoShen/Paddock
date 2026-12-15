package agentd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
)

func quirkManager(t *testing.T) *Manager {
	t.Helper()
	t.Setenv("PADDOCK_HOME", t.TempDir())
	m, err := New(Options{Home: t.TempDir(), Registry: &Registry{agents: map[string]Agent{}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

// The 0.0.22 programs' launch specs (Orca's, 2026-12): command, arguments
// and the environment their ACP needs.
func TestProgramLaunchSpecs(t *testing.T) {
	m := quirkManager(t)
	for _, c := range []struct {
		id   string
		args []string
		env  map[string]string
	}{
		{"droid", []string{"exec", "--output-format", "acp"}, map[string]string{"DROID_DISABLE_AUTO_UPDATE": "true", "FACTORY_DROID_AUTO_UPDATE_ENABLED": "false"}},
		{"qodercn", []string{"--acp"}, nil},
		{"devin", []string{"acp", "--process-model", "in-process"}, nil},
		{"kilo", []string{"acp"}, map[string]string{"KILO_ENABLE_QUESTION_TOOL": "false"}},
		{"mimo", []string{"acp"}, map[string]string{"MIMOCODE_ENABLE_QUESTION_TOOL": "false"}},
		{"omp", []string{"acp"}, map[string]string{"PI_NO_PTY": "1"}},
		{"grok", []string{"agent", "stdio"}, nil},
		{"cursor", []string{"--disable-auto-update", "acp"}, nil},
		{"gemini", []string{"--acp", "--approval-mode", "default"}, map[string]string{"NO_BROWSER": "true"}},
		{"cline", []string{"--acp"}, map[string]string{"CLINE_SESSION_BACKEND_MODE": "local"}},
		{"kimi", []string{"acp"}, map[string]string{"KIMI_CODE_NO_AUTO_UPDATE": "1"}},
	} {
		a := builtin(t, c.id)
		sl := m.SessionLaunch(a, Meta{ID: "s-" + c.id, Agent: c.id, PermissionMode: ModeAsk}, nil)
		if !slices.Equal(sl.Args, c.args) {
			t.Errorf("%s args %q, want %q", c.id, sl.Args, c.args)
		}
		for k, v := range c.env {
			if sl.Env[k] != v {
				t.Errorf("%s env %s=%q, want %q", c.id, k, sl.Env[k], v)
			}
		}
	}
	for id, min := range map[string]string{"droid": "0.236.0", "devin": "3000.14.30821", "omp": "17.0.5", "gemini": "0.68.0",
		"kiro": "3.1.0", "auggie": "1.2.0", "cline": "3.0.66", "codebuddy": "2.121.0", "dsh": "0.2.0", "copilot": "1.0.88", "kimi": "2.5.0",
		"cursor": "2.0.13,2026.10.21"} {
		if got := agentcfg.Find(id).MinVersion; got != min {
			t.Errorf("%s minimum %q, want %q", id, got, min)
		}
	}
}

// Grok Build approves everything only in bypass: --always-approve before
// stdio, never in another mode.
func TestGrokBypassArgs(t *testing.T) {
	m := quirkManager(t)
	g := builtin(t, "grok")
	sl := m.SessionLaunch(g, Meta{ID: "g1", Agent: "grok", PermissionMode: ModeBypass}, nil)
	if want := []string{"agent", "--always-approve", "stdio"}; !slices.Equal(sl.Args, want) {
		t.Errorf("bypass args %q, want %q", sl.Args, want)
	}
	for _, pm := range []string{ModeAsk, ModeEdit, ModeAuto, ModePlan} {
		sl = m.SessionLaunch(g, Meta{ID: "g2", Agent: "grok", PermissionMode: pm}, nil)
		if slices.Contains(sl.Args, "--always-approve") {
			t.Errorf("%s args %q", pm, sl.Args)
		}
	}
	if !hasBypassArgs(g, Meta{Agent: "grok", PermissionMode: ModeBypass}) || hasBypassArgs(g, Meta{Agent: "grok", PermissionMode: ModeAsk}) {
		t.Error("hasBypassArgs")
	}
}

// Droid and Qoder CLI China take instructions in a file; Oh My Pi in the
// same argument.
func TestPromptFileArg(t *testing.T) {
	m := quirkManager(t)
	st := &agentcfg.Settings{Instructions: "Be brief."}
	for id, form := range map[string]string{"droid": "--append-system-prompt-file", "qodercn": "--append-system-prompt-file", "omp": "--append-system-prompt="} {
		sl := m.SessionLaunch(builtin(t, id), Meta{ID: "p-" + id, Agent: id, Settings: st}, nil)
		f := filepath.Join(m.store.Dir("p-"+id), "instructions.md")
		var want []string
		if form == "--append-system-prompt=" {
			want = []string{form + f}
		} else {
			want = []string{form, f}
		}
		if got := sl.Args[len(sl.Args)-len(want):]; !slices.Equal(got, want) {
			t.Errorf("%s args %q, want ending %q", id, sl.Args, want)
		}
		if b, err := os.ReadFile(f); err != nil || string(b) != "Be brief." {
			t.Errorf("%s file %q %v", id, b, err)
		}
		if sl.Launch.Prompt != "" {
			t.Errorf("%s still sends the prompt over ACP", id)
		}
	}
	// A program that takes a system prompt over ACP keeps it there.
	sl := m.SessionLaunch(builtin(t, "kimi"), Meta{ID: "p-kimi", Agent: "kimi", Settings: st}, nil)
	if sl.Launch.Prompt != "Be brief." {
		t.Errorf("kimi prompt %q", sl.Launch.Prompt)
	}
}

func TestShellExit(t *testing.T) {
	for out, failed := range map[string]bool{
		"ok\n[Process exited with code 0]":                  false,
		"boom\n[Process exited with code 2]":                true,
		"[Process exited with code -1]":                     true,
		"Error: Command failed (exit code: 127)\nnot found": true,
		"Command completed successfully":                    false,
		"said [Process exited with code 1] then more":       false,
	} {
		if got := shellExitFailed(out); got != failed {
			t.Errorf("%q: failed %v, want %v", out, got, failed)
		}
	}
	raw := `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"x\n[Process exited with code 1]"}}]}`
	var u acp.SessionUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	fixShellExit("kimi", &u) // not Droid: left as it is
	if u.ToolCall.Status != "completed" {
		t.Fatal("changed for another program")
	}
	fixShellExit("droid", &u)
	var back map[string]any
	_ = json.Unmarshal(u.Raw, &back)
	if u.ToolCall.Status != "failed" || back["status"] != "failed" || back["toolCallId"] != "t1" {
		t.Errorf("status %q raw %s", u.ToolCall.Status, u.Raw)
	}
}

func TestAbsMCP(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "mytool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	in := []acp.McpServer{{Name: "a", Command: "mytool"}, {Name: "b", Command: "missing-tool"}, {Name: "c", Command: "/abs/x"}, {Name: "h", Type: "http", URL: "http://x"}}
	got := absMCP("qodercn", slices.Clone(in))
	if len(got) != 3 || got[0].Command != tool || got[1].Name != "c" || got[2].Name != "h" {
		t.Errorf("qodercn servers %+v", got)
	}
	if got := absMCP("kimi", slices.Clone(in)); len(got) != 4 || got[0].Command != "mytool" {
		t.Errorf("kimi servers changed %+v", got)
	}
}

func TestPreferredAuth(t *testing.T) {
	g := builtin(t, "grok")
	offered := []acp.AuthMethod{{ID: "xai.api_key"}, {ID: "cached_token"}, {ID: "browser"}}
	t.Setenv("XAI_API_KEY", "")
	if got := preferredAuth(g, offered); got != "cached_token" {
		t.Errorf("without a key %q", got)
	}
	t.Setenv("XAI_API_KEY", "k")
	if got := preferredAuth(g, offered); got != "xai.api_key" {
		t.Errorf("with a key %q", got)
	}
	if got := preferredAuth(builtin(t, "kimi"), offered); got != "" {
		t.Errorf("kimi %q", got)
	}
}

func TestSignInHomeOf(t *testing.T) {
	p := t.TempDir()
	home := filepath.Join(p, "accounts", "home-kimi", "20261215T000000Z")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if !signInHomeOf(p, "home-kimi", home) {
		t.Error("a managed home refused")
	}
	for _, bad := range []string{filepath.Join(p, "accounts", "home-kimi"), filepath.Join(p, "accounts", "claude", "x"), "/tmp", filepath.Join(home, "sub")} {
		if signInHomeOf(p, "home-kimi", bad) {
			t.Errorf("%s taken", bad)
		}
	}
}
