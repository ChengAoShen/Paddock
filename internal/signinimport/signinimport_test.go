package signinimport

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeJWT is an unsigned token with claims, as an id_token looks.
func fakeJWT(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".fake"
}

// FakeCodexAuth is a Codex auth.json with fake tokens (they hold the
// word SECRET, which no report may carry).
func fakeCodexAuth(email, account string) []byte {
	b, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]string{
			"id_token": fakeJWT(map[string]any{"email": email,
				"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": account, "chatgpt_plan_type": "pro"}}),
			"access_token": "fake-access-SECRET", "refresh_token": "fake-refresh-SECRET", "account_id": account,
		},
	})
	return b
}

// fakeMachine makes a home with a Codex, a Claude Code and a Copilot
// sign-in, all fake, and points this process at it.
func fakeMachine(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	write := func(rel string, data []byte) {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".codex/auth.json", fakeCodexAuth("dev@example.com", "acct-1"))
	write(".codex/config.toml", []byte("model = \"x\"\n# not a sign-in file\n"))
	write(".claude.json", []byte(`{"oauthAccount":{"emailAddress":"dev@example.com","accountUuid":"uuid-1","organizationUuid":"org-1","organizationType":"claude_max"},"projects":{"/secret/project":{}}}`))
	write(".claude/.credentials.json", []byte(`{"claudeAiOauth":{"accessToken":"claude-SECRET","refreshToken":"claude-refresh-SECRET"}}`))
	write(".config/github-copilot/apps.json", []byte(`{"github.com:Iv1.x":{"user":"Octo","oauth_token":"gho_SECRET1","githubAppId":"Iv1.x"},`+
		`"github.com:Iv1.y":{"user":"other","oauth_token":"gho_SECRET2","githubAppId":"Iv1.y"}}`))
	return home
}

func TestDiscoverReportsNoTokens(t *testing.T) {
	fakeMachine(t)
	got := Discover()
	raw, _ := json.Marshal(got)
	for _, bad := range []string{"SECRET", "gho_", "access", "refresh", "/secret/project"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("the report carries %q: %s", bad, raw)
		}
	}
	want := map[string]Found{
		"codex":   {Kind: "codex", Account: "dev@example.com", Plan: "pro", Key: Key("codex", "acct-1dev@example.com"), Copy: true},
		"claude":  {Kind: "claude", Account: "dev@example.com", Plan: "max", Key: Key("claude", "uuid-1")},
		"copilot": {Kind: "copilot", Account: "Octo", Key: Key("copilot", "octo"), Copy: true},
	}
	n := map[string]int{}
	for _, f := range got {
		n[f.Kind]++
		if w, ok := want[f.Kind]; ok && f.Kind != "copilot" && f != w {
			t.Errorf("%s: %+v, want %+v", f.Kind, f, w)
		}
		if f.Kind == "copilot" && f.Account == "Octo" && f != want["copilot"] {
			t.Errorf("copilot: %+v", f)
		}
	}
	if n["codex"] != 1 || n["claude"] != 1 || n["copilot"] != 2 {
		t.Fatalf("found %+v", got)
	}
}

func TestDiscoverNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if got := Discover(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestExportOnlyThatSignIn(t *testing.T) {
	fakeMachine(t)
	b, err := Export("copilot", Key("copilot", "octo"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Files) != 1 || b.Files["apps.json"] == nil {
		t.Fatalf("files %v", b.Files)
	}
	s := string(b.Files["apps.json"])
	if !strings.Contains(s, "gho_SECRET1") || strings.Contains(s, "gho_SECRET2") || strings.Contains(s, "other") {
		t.Fatalf("apps.json must hold Octo's sign-in alone: %s", s)
	}
	b, err = Export("codex", Key("codex", "acct-1dev@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Files) != 1 || b.Files["auth.json"] == nil || b.Account != "dev@example.com" {
		t.Fatalf("%+v", b)
	}
	if _, err := Export("claude", Key("claude", "uuid-1")); err == nil {
		t.Fatal("a Claude sign-in was exported")
	}
	if _, err := Export("codex", Key("codex", "someone else")); err != ErrNotFound {
		t.Fatalf("err %v", err)
	}
}

func TestCheck(t *testing.T) {
	good := func() *Bundle {
		return &Bundle{Kind: "codex", Key: Key("codex", "acct-1dev@example.com"),
			Files: map[string][]byte{"auth.json": fakeCodexAuth("dev@example.com", "acct-1")}}
	}
	if acct, err := Check(good()); err != nil || acct != "dev@example.com" {
		t.Fatalf("%q %v", acct, err)
	}
	cases := map[string]func(b *Bundle){
		"unknown kind":     func(b *Bundle) { b.Kind = "gemini-cli" },
		"claude":           func(b *Bundle) { b.Kind = "claude" },
		"another account":  func(b *Bundle) { b.Key = Key("codex", "acct-2x@example.com") },
		"path in a name":   func(b *Bundle) { b.Files["../auth.json"] = b.Files["auth.json"]; delete(b.Files, "auth.json") },
		"subdir name":      func(b *Bundle) { b.Files["sub/auth.json"] = []byte("{}") },
		"another file":     func(b *Bundle) { b.Files["config.toml"] = []byte("x") },
		"not JSON":         func(b *Bundle) { b.Files["auth.json"] = []byte("not json") },
		"too large":        func(b *Bundle) { b.Files["auth.json"] = []byte(`"` + strings.Repeat("a", MaxFile) + `"`) },
		"an API key":       func(b *Bundle) { b.Files["auth.json"] = []byte(`{"auth_mode":"apikey","OPENAI_API_KEY":"sk"}`) },
		"no files":         func(b *Bundle) { b.Files = nil },
		"copilot as codex": func(b *Bundle) { b.Kind = "copilot" },
	}
	for name, change := range cases {
		b := good()
		change(b)
		if _, err := Check(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	two := &Bundle{Kind: "copilot", Key: Key("copilot", "octo"), Files: map[string][]byte{"apps.json": []byte(
		`{"github.com:a":{"user":"Octo","oauth_token":"t1"},"github.com:b":{"user":"other","oauth_token":"t2"}}`)}}
	if _, err := Check(two); err == nil {
		t.Error("an apps.json with two accounts was accepted")
	}
	host := &Bundle{Kind: "copilot", Key: Key("copilot", "octo"), Files: map[string][]byte{"apps.json": []byte(
		`{"evil.example:a":{"user":"Octo","oauth_token":"t1"}}`)}}
	if _, err := Check(host); err == nil {
		t.Error("a sign-in for another host was accepted")
	}
}

func TestWriteHome(t *testing.T) {
	ph := t.TempDir()
	b := &Bundle{Kind: "codex", Key: Key("codex", "acct-1dev@example.com"),
		Files: map[string][]byte{"auth.json": fakeCodexAuth("dev@example.com", "acct-1")}}
	home, err := WriteHome(ph, b, Source{Machine: "studio", Account: "dev@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(home) != filepath.Join(ph, "accounts", "codex") {
		t.Fatalf("home %s", home)
	}
	ents, _ := os.ReadDir(home)
	if len(ents) != 2 {
		t.Fatalf("files %v", ents)
	}
	fi, _ := os.Stat(filepath.Join(home, "auth.json"))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	src, ok := ReadSource(home)
	if !ok || src.Machine != "studio" {
		t.Fatalf("%+v %v", src, ok)
	}
	if _, ok := ReadSource(t.TempDir()); ok {
		t.Fatal("a home signed in on the Hub has a source")
	}
	b.Key = "wrong"
	if _, err := WriteHome(ph, b, Source{Machine: "x"}); err == nil {
		t.Fatal("an unchecked bundle was written")
	}
}
