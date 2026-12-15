package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestProgramHomesTable(t *testing.T) {
	seen := map[string]bool{}
	for _, h := range ProgramHomes {
		if seen[h.Kind] || h.Var == "" || len(h.Login) == 0 || h.Name == "" {
			t.Errorf("row %+v", h)
		}
		seen[h.Kind] = true
		if ProgramHomeOf(h.Program).Kind != h.Kind || ProgramHomeKind(h.Kind).Program != h.Program {
			t.Errorf("lookup of %s", h.Program)
		}
	}
	for prog, v := range map[string]string{"copilot": "COPILOT_HOME", "kimi": "KIMI_CODE_HOME", "gemini": "GEMINI_CLI_HOME", "cursor": "CURSOR_CONFIG_DIR",
		"droid": "FACTORY_HOME_OVERRIDE", "qodercn": "QODERCN_CONFIG_DIR", "grok": "GROK_HOME", "pi": "PI_CODING_AGENT_DIR", "omp": "PI_CODING_AGENT_DIR",
		"kiro": "KIRO_HOME", "qwen": "QWEN_HOME", "cline": "CLINE_DIR", "dsh": "DSH_HOME", "auggie": "AUGMENT_CACHE_DIR", "hermes": "HERMES_HOME",
		"goose": "GOOSE_PATH_ROOT", "codebuddy": "CODEBUDDY_CONFIG_DIR", "kilo": "XDG_DATA_HOME", "mimo": "XDG_DATA_HOME", "devin": "XDG_DATA_HOME"} {
		if h := ProgramHomeOf(prog); h == nil || h.Var != v {
			t.Errorf("%s: %+v", prog, h)
		}
	}
	if ProgramHomeKind("kimi") != nil || ProgramHomeKind("claude") != nil {
		t.Error("a pool kind taken for a program's")
	}
}

func TestProgramHomeSigned(t *testing.T) {
	d := t.TempDir()
	cp := ProgramHomeOf("copilot")
	write(t, filepath.Join(d, "config.json"), `{"banner":"never"}`)
	if _, ok := cp.Signed(d); ok {
		t.Error("copilot signed in with no user")
	}
	write(t, filepath.Join(d, "config.json"), `{"lastLoggedInUser":{"host":"https://github.com","login":"octo"}}`)
	if who, ok := cp.Signed(d); !ok || who != "octo" {
		t.Errorf("copilot %q %v", who, ok)
	}
	g := ProgramHomeOf("gemini")
	h := t.TempDir()
	if _, ok := g.Signed(h); ok {
		t.Error("empty gemini home signed")
	}
	write(t, filepath.Join(h, ".gemini", "oauth_creds.json"), `{}`)
	write(t, filepath.Join(h, ".gemini", "google_accounts.json"), `{"active":"a@b.c"}`)
	if who, ok := g.Signed(h); !ok || who != "a@b.c" {
		t.Errorf("gemini %q %v", who, ok)
	}
	// No sign-in file known: anything the program wrote, but the shared
	// conversation folder Paddock linked.
	dr := ProgramHomeOf("droid")
	h2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(h2, ".factory", "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok := dr.Signed(h2); ok {
		t.Error("droid signed with only the shared folder")
	}
	write(t, filepath.Join(h2, ".factory", "auth.v2.file"), "x")
	if _, ok := dr.Signed(h2); !ok {
		t.Error("droid not signed")
	}
}

func TestHomeProviderAccounts(t *testing.T) {
	own := t.TempDir()
	t.Setenv("KIMI_CODE_HOME", own)
	h := ProgramHomeOf("kimi")
	write(t, filepath.Join(own, "credentials", "kimi-code.json"), `{}`)
	m1, m2 := t.TempDir(), t.TempDir()
	write(t, filepath.Join(m1, "credentials", "kimi-code.json"), `{}`)
	p := NewHomeProvider(h, []string{m1, m2})
	as := p.Accounts()
	if len(as) != 2 || !p.OwnLogin(as[0].ID) || p.OwnLogin(as[1].ID) || p.AccountHome(as[1].ID) != m1 {
		t.Fatalf("accounts %v", as)
	}
	if as[1].Label != "Kimi Code 1" || as[0].Label != "Kimi Code" {
		t.Errorf("labels %q %q", as[0].Label, as[1].Label)
	}
	// m2 signs in: the next look finds it
	write(t, filepath.Join(m2, "credentials", "kimi-code.json"), `{}`)
	if n := p.AddHomes([]string{m2}); n != 1 || len(p.Accounts()) != 3 {
		t.Errorf("added %d, accounts %d", n, len(p.Accounts()))
	}
	id := p.Accounts()[1].ID
	before := p.Accounts()[1]
	p.Reread()
	if p.Accounts()[1] != before {
		t.Error("an account seen again lost its state")
	}
	if home, ok := p.RemoveAccount(id); !ok || home != m1 || len(p.Accounts()) != 2 {
		t.Errorf("remove %q %v %d", home, ok, len(p.Accounts()))
	}
	if _, err := p.Build(context.Background(), as[0], Request{}); err == nil || p.Models(context.Background()) != nil {
		t.Error("a program's account serves requests")
	}
}

func TestProgramShareHistory(t *testing.T) {
	own, home := t.TempDir(), t.TempDir()
	if err := ShareHistory("home-copilot", home, own); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(filepath.Join(home, "session-state"))
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("session-state not linked: %v %v", fi, err)
	}
	if dst, _ := os.Readlink(filepath.Join(home, "session-state")); dst != filepath.Join(own, "session-state") {
		t.Errorf("linked to %s", dst)
	}
	// Droid's are in .factory
	own2, home2 := t.TempDir(), t.TempDir()
	if err := ShareHistory("home-droid", home2, own2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(home2, ".factory", "sessions")); err != nil {
		t.Error(err)
	}
	// A program whose conversations live with its sign-in shares nothing.
	own3, home3 := t.TempDir(), t.TempDir()
	if err := ShareHistory("home-cursor", home3, own3); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(home3); len(ents) != 0 {
		t.Errorf("cursor home has %v", ents)
	}
	t.Setenv("COPILOT_HOME", own)
	if DefaultHome("home-copilot") != own {
		t.Error("default home")
	}
}

func TestCopilotUsage(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, "config.json"), `{"loggedInUsers":[{"login":"Octo"}]}`)
	now := time.Now().UTC()
	cache := map[string]any{"copilotUserCache": map[string]any{
		"k1": map[string]any{"retrievedAt": now.Add(-time.Hour).Format(time.RFC3339), "response": map[string]any{
			"login": "octo", "quota_reset_date_utc": now.Add(10 * 24 * time.Hour).Format(time.RFC3339),
			"quota_snapshots": map[string]any{
				"premium_interactions": map[string]any{"entitlement": 300, "remaining": 75, "percent_remaining": 25.0},
				"chat":                 map[string]any{"unlimited": true},
				"completions":          map[string]any{"entitlement": 0},
			}}},
		"other": map[string]any{"retrievedAt": now.Format(time.RFC3339), "response": map[string]any{"login": "someone"}},
	}}
	b, _ := json.Marshal(cache)
	write(t, filepath.Join(home, "copilot-user-cache.json"), string(b))
	ws, err := copilotUsage(context.Background(), nil, home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if ws["premium"].UsedPercent != 75 || ws["chat"].UsedPercent != 0 || ws["premium"].Minutes != monthMinutes || ws["premium"].ResetAt.IsZero() {
		t.Errorf("windows %+v", ws)
	}
	if _, ok := ws["completions"]; ok {
		t.Error("a quota the plan has none of")
	}
	// an old reading is not used
	write(t, filepath.Join(home, "copilot-user-cache.json"), `{"copilotUserCache":{"k":{"retrievedAt":"2020-01-01T00:00:00Z","response":{"login":"octo"}}}}`)
	if _, err := copilotUsage(context.Background(), nil, home, home, false); err == nil {
		t.Error("a stale reading used")
	}
}

func TestKimiUsage(t *testing.T) {
	var ua, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua, auth = r.Header.Get("User-Agent"), r.Header.Get("Authorization")
		if r.URL.Path != "/coding/v1/usages" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"usage":{"limit":"100","used":"40","resetTime":"2026-12-20T00:00:00Z"},
			"limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{"limit":"50","remaining":"45"}},
			          {"window":{"duration":24,"timeUnit":"TIME_UNIT_HOUR"},"detail":{"limit":"10","used":"10"}}],
			"usages":{"limit_month_total":{"used_ratio":0.25}}}`))
	}))
	defer srv.Close()
	old := KimiUsageBase
	KimiUsageBase = srv.URL + "/coding/v1"
	defer func() { KimiUsageBase = old }()
	dir := t.TempDir()
	if _, err := kimiUsage(context.Background(), srv.Client(), dir, dir, false); err == nil {
		t.Error("usage read without a sign-in")
	}
	write(t, filepath.Join(dir, "credentials", "kimi-code.json"), `{"access_token":"tok","expires_at":4102444800}`)
	ws, err := kimiUsage(context.Background(), srv.Client(), dir, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if ua != "Paddock" || auth != "Bearer tok" {
		t.Errorf("asked as %q with %q", ua, auth)
	}
	if ws["week"].UsedPercent != 40 || ws["5h"].UsedPercent != 10 || ws["5h"].Minutes != 300 || ws["month"].UsedPercent != 25 {
		t.Errorf("windows %+v", ws)
	}
	write(t, filepath.Join(dir, "credentials", "kimi-code.json"), `{"access_token":"tok","expires_at":1000}`)
	if _, err := kimiUsage(context.Background(), srv.Client(), dir, dir, false); err == nil {
		t.Error("an expired token used")
	}
	for _, prog := range []string{"kimi", "copilot", "gemini"} {
		if !ProgramHomeOf(prog).Reads() {
			t.Errorf("%s usage not read", prog)
		}
	}
	if ProgramHomeOf("cursor").Reads() {
		t.Error("cursor usage is not read")
	}
}
