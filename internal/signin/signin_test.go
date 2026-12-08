package signin

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/providers"
)

// Nothing here reaches a vendor, the real HOME or the user's browser:
// the vendors are httptest servers, Claude Code a script.

type added struct {
	mu    sync.Mutex
	homes []string
}

func (a *added) fn(restart bool) Added {
	return func(kind, home string) (bool, bool) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.homes = append(a.homes, kind+":"+home)
		return !restart, restart
	}
}

func manager(t *testing.T, restart bool) (*Manager, *added, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PADDOCK_HOME", home)
	a := &added{}
	return &Manager{Home: func() string { return home }, Added: a.fn(restart)}, a, home
}

func jwt(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(`{"alg":"none"}`)) + "." + enc.EncodeToString(b) + ".sig"
}

// fakeOpenAI is ChatGPT's token endpoint: it checks the PKCE verifier
// against the challenge the authorize URL carried.
func fakeOpenAI(t *testing.T, challenge *atomic.Value) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code") != "the-code" || r.Form.Get("client_id") != providers.CodexClientID ||
			base64.RawURLEncoding.EncodeToString(sum[:]) != challenge.Load() || r.Header.Get("originator") != "codex_cli_rs" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"bad code"}`))
			return
		}
		id := jwt(map[string]any{"email": "me@example.com",
			"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-1", "chatgpt_plan_type": "pro"}})
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": id, "access_token": jwt(map[string]any{"exp": 4102444800}), "refresh_token": "rt"})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func freePort(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

func useCodex(t *testing.T, challenge *atomic.Value) {
	srv := fakeOpenAI(t, challenge)
	oldA, oldT, oldC := CodexAuthorizeURL, CodexTokenURL, CodexCallbackAddr
	CodexAuthorizeURL, CodexTokenURL, CodexCallbackAddr = "https://auth.example/authorize", srv.URL, freePort(t)
	t.Cleanup(func() { CodexAuthorizeURL, CodexTokenURL, CodexCallbackAddr = oldA, oldT, oldC })
}

func TestCodexSignIn(t *testing.T) {
	m, a, home := manager(t, false)
	var challenge atomic.Value
	useCodex(t, &challenge)
	st, err := m.Start("codex")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(st.URL)
	q := u.Query()
	challenge.Store(q.Get("code_challenge"))
	if !strings.HasPrefix(st.URL, CodexAuthorizeURL) || q.Get("client_id") != providers.CodexClientID || q.Get("code_challenge_method") != "S256" ||
		!strings.HasSuffix(q.Get("redirect_uri"), "/auth/callback") || q.Get("codex_cli_simplified_flow") != "true" || !st.Paste {
		t.Fatalf("authorize URL %s", st.URL)
	}
	// the browser comes back
	res, err := http.Get("http://" + CodexCallbackAddr + "/auth/callback?code=the-code&state=" + q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("callback %d", res.StatusCode)
	}
	got, _ := m.Wait(st.ID, 5*time.Second)
	if got.State != "done" || got.User != "me@example.com" || got.Restart || got.Again {
		t.Fatalf("state %+v", got)
	}
	homes := providers.ManagedHomes(home, "codex")
	if len(homes) != 1 || len(a.homes) != 1 || a.homes[0] != "codex:"+homes[0] {
		t.Fatalf("homes %v, added %v", homes, a.homes)
	}
	email, plan, err := providers.CodexSignIn(homes[0])
	if err != nil || email != "me@example.com" || plan != "pro" {
		t.Fatalf("auth.json: %q %q %v", email, plan, err)
	}
	// and the Codex provider pools it
	p, err := providers.NewCodexProvider(config.Provider{ID: "codex", Kind: "codex", Homes: homes})
	if err != nil || len(p.Accounts()) != 1 || p.Accounts()[0].Label != "me@example.com" {
		t.Fatalf("provider: %v", err)
	}
}

// The callback port held by something else: the address the browser
// ended on, pasted, finishes the sign-in.
func TestCodexPastedAddress(t *testing.T) {
	m, _, home := manager(t, true)
	var challenge atomic.Value
	useCodex(t, &challenge)
	ln, err := net.Listen("tcp", CodexCallbackAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { // holds the port, and refuses to give it up
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	st, err := m.Start("codex")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(st.URL)
	challenge.Store(u.Query().Get("code_challenge"))
	redirect := u.Query().Get("redirect_uri")
	if err := m.Paste(st.ID, "https://evil.example/auth/callback?code=the-code&state="+u.Query().Get("state")); err == nil {
		t.Fatal("took another host's address")
	}
	if err := m.Paste(st.ID, redirect+"?code=the-code&state=wrong"); err == nil {
		t.Fatal("took another sign-in's state")
	}
	if err := m.Paste(st.ID, redirect+"?code=the-code&state="+u.Query().Get("state")); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Status(st.ID)
	if got.State != "done" || !got.Restart {
		t.Fatalf("state %+v", got)
	}
	if len(providers.ManagedHomes(home, "codex")) != 1 {
		t.Fatal("no home kept")
	}
}

func TestCodexRefusedAndCanceled(t *testing.T) {
	m, a, home := manager(t, false)
	var challenge atomic.Value
	useCodex(t, &challenge)
	st, err := m.Start("codex")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(st.URL)
	challenge.Store("not-it") // the token endpoint refuses
	res, err := http.Get("http://" + CodexCallbackAddr + "/auth/callback?code=the-code&state=" + u.Query().Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	got, _ := m.Wait(st.ID, 5*time.Second)
	if got.State != "failed" || !strings.Contains(got.Message, "bad code") {
		t.Fatalf("state %+v", got)
	}
	st2, err := m.Start("codex")
	if err != nil {
		t.Fatal(err)
	}
	m.Cancel(st2.ID)
	if got, _ := m.Status(st2.ID); got.State != "canceled" {
		t.Fatalf("state %+v", got)
	}
	if h := providers.ManagedHomes(home, "codex"); len(h) != 0 || len(a.homes) != 0 {
		t.Fatalf("left homes %v, added %v", h, a.homes)
	}
}

// fakeClaude is a `claude` that opens its page through $BROWSER, reads
// the pasted code, then signs in to $CLAUDE_CONFIG_DIR.
const fakeClaude = `#!/bin/sh
[ "$1 $2 $3" = "auth login --claudeai" ] || { echo "bad args $*"; exit 2; }
[ -z "$ANTHROPIC_BASE_URL" ] || { echo "gateway wiring leaked"; exit 2; }
"$BROWSER" "https://claude.example/oauth/authorize?redirect_uri=http%3A%2F%2Flocalhost%3A1%2Fcallback&state=st"
printf 'Paste code here if prompted > '
read code
[ "$code" = "abc#st" ] || { echo "Invalid code"; exit 1; }
printf '{"oauthAccount":{"emailAddress":"claude@example.com","accountUuid":"u-1","organizationType":"claude_max"}}' > "$CLAUDE_CONFIG_DIR/.claude.json"
echo "Login successful."
`

func useClaude(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	bin := t.TempDir()
	claude := filepath.Join(bin, "claude")
	browser := filepath.Join(bin, "browser")
	_ = os.WriteFile(claude, []byte(fakeClaude), 0o755)
	_ = os.WriteFile(browser, []byte("#!/bin/sh\nprintf '%s' \"$1\" > \"$"+OpenedURLEnv+"\"\n"), 0o755)
	oldF, oldB := claudeFind, ClaudeBrowser
	claudeFind = func() (string, error) { return claude, nil }
	ClaudeBrowser = func() string { return browser }
	t.Cleanup(func() { claudeFind, ClaudeBrowser = oldF, oldB })
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
}

func TestClaudeSignIn(t *testing.T) {
	m, a, home := manager(t, false)
	useClaude(t)
	st, err := m.Start("claude")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(st.URL, "https://claude.example/oauth/authorize") || !st.Paste {
		t.Fatalf("state %+v", st)
	}
	if err := m.Paste(st.ID, "not a code"); err == nil {
		t.Fatal("took a pasted sentence")
	}
	if err := m.Paste(st.ID, "abc#st"); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Wait(st.ID, 5*time.Second)
	if got.State != "done" || got.User != "claude@example.com" {
		t.Fatalf("state %+v", got)
	}
	homes := providers.ManagedHomes(home, "claude")
	if len(homes) != 1 || len(a.homes) != 1 || a.homes[0] != "claude:"+homes[0] {
		t.Fatalf("homes %v, added %v", homes, a.homes)
	}
	if _, err := os.Stat(filepath.Join(homes[0], ".opened-url")); err == nil {
		t.Error("the page's file was left")
	}
}

func TestClaudeWrongCode(t *testing.T) {
	m, _, home := manager(t, false)
	useClaude(t)
	st, err := m.Start("claude")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Paste(st.ID, "nope#st"); err == nil || !strings.Contains(err.Error(), "Invalid code") {
		t.Fatalf("err %v", err)
	}
	if h := providers.ManagedHomes(home, "claude"); len(h) != 0 {
		t.Fatalf("left %v", h)
	}
}

func TestClaudeNotInstalled(t *testing.T) {
	m, _, home := manager(t, false)
	old := claudeFind
	claudeFind = func() (string, error) { return "", os.ErrNotExist }
	defer func() { claudeFind = old }()
	if _, err := m.Start("claude"); err == nil || !strings.Contains(err.Error(), "isn't installed") {
		t.Fatalf("err %v", err)
	}
	if h := providers.ManagedHomes(home, "claude"); len(h) != 0 {
		t.Fatalf("left %v", h)
	}
}

func fakeGitHub(t *testing.T) {
	var polls int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/device":
			_ = json.NewEncoder(w).Encode(map[string]any{"device_code": "dev", "user_code": "ABCD-1234",
				"verification_uri": "https://github.com/login/device", "interval": 0})
		case "/token":
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			if r.Form.Get("device_code") != "dev" || n < 3 {
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "authorization_pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "gho_new"})
		case "/user":
			if r.Header.Get("Authorization") != "token gho_new" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"login": "octo"})
		}
	}))
	t.Cleanup(srv.Close)
	oldD, oldT, oldU, oldP := GitHubDeviceURL, GitHubTokenURL, GitHubUserURL, PollFloor
	GitHubDeviceURL, GitHubTokenURL, GitHubUserURL, PollFloor = srv.URL+"/device", srv.URL+"/token", srv.URL+"/user", 5*time.Millisecond
	t.Cleanup(func() { GitHubDeviceURL, GitHubTokenURL, GitHubUserURL, PollFloor = oldD, oldT, oldU, oldP })
}

func TestCopilotSignInThroughRoutes(t *testing.T) {
	m, a, home := manager(t, false)
	fakeGitHub(t)
	mux := http.NewServeMux()
	m.Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := http.Post(srv.URL+"/paddock/signin", "application/json", strings.NewReader(`{"kind":"copilot"}`))
	if err != nil {
		t.Fatal(err)
	}
	var st State
	_ = json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if st.Code != "ABCD-1234" || st.URL != "https://github.com/login/device" || st.State != "waiting" || st.Paste {
		t.Fatalf("state %+v", st)
	}
	deadline := time.Now().Add(5 * time.Second)
	for st.State == "waiting" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		res, err := http.Get(srv.URL + "/paddock/signin/" + st.ID)
		if err != nil {
			t.Fatal(err)
		}
		_ = json.NewDecoder(res.Body).Decode(&st)
		res.Body.Close()
	}
	if st.State != "done" || st.User != "octo" {
		t.Fatalf("state %+v", st)
	}
	homes := providers.ManagedHomes(home, "copilot")
	if len(homes) != 1 || len(a.homes) != 1 {
		t.Fatalf("homes %v, added %v", homes, a.homes)
	}
	if toks := providers.CopilotTokens(homes[0]); toks["gho_new"] != "octo" {
		t.Fatalf("tokens %v", toks)
	}
	// a second Copilot account joins the pool beside the first
	p, err := providers.NewCopilotProvider(config.Provider{ID: "copilot", Kind: "copilot", Keys: []string{"gho_first"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := p.AddHomes(homes); n != 1 || len(p.Accounts()) != 2 || p.AddHomes(homes) != 0 {
		t.Fatalf("added %d, accounts %d", n, len(p.Accounts()))
	}
	id := p.Accounts()[1].ID
	if p.AccountHome(id) != homes[0] || !providers.IsManagedHome(home, p.AccountHome(id)) {
		t.Fatalf("home %q", p.AccountHome(id))
	}
	if h, ok := p.RemoveAccount(id); !ok || h != homes[0] || len(p.Accounts()) != 1 {
		t.Fatal("not removed")
	}

	// canceled through the routes
	res, _ = http.Post(srv.URL+"/paddock/signin", "application/json", strings.NewReader(`{"kind":"copilot"}`))
	_ = json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/paddock/signin/"+st.ID, nil)
	if res, err := http.DefaultClient.Do(req); err == nil {
		res.Body.Close()
	}
	if got, _ := m.Status(st.ID); got.State != "canceled" {
		t.Fatalf("state %+v", got)
	}
	res, _ = http.Post(srv.URL+"/paddock/signin", "application/json", strings.NewReader(`{"kind":"gemini"}`))
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("gemini sign-in answered %d", res.StatusCode)
	}
}

// The same account signed in again: its new home goes.
func TestAlreadyInPool(t *testing.T) {
	m, _, home := manager(t, false)
	m.Added = func(kind, home string) (bool, bool) { return false, false }
	fakeGitHub(t)
	st, err := m.Start("copilot")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := m.Wait(st.ID, 5*time.Second)
	if got.State != "done" || !got.Again {
		t.Fatalf("state %+v", got)
	}
	if h := providers.ManagedHomes(home, "copilot"); len(h) != 0 {
		t.Fatalf("left %v", h)
	}
}

func TestTimeout(t *testing.T) {
	m, _, _ := manager(t, false)
	fakeGitHub(t)
	old := Timeout
	Timeout = 50 * time.Millisecond
	defer func() { Timeout = old }()
	oldP := PollFloor
	PollFloor = time.Hour // never polls
	defer func() { PollFloor = oldP }()
	st, err := m.Start("copilot")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := m.Wait(st.ID, 5*time.Second)
	if got.State != "failed" || !strings.Contains(got.Message, "timed out") {
		t.Fatalf("state %+v", got)
	}
}
