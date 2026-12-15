package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/signinimport"
)

func fakeJWT(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".fake"
}

// fakeCodexAuth is a Codex auth.json with fake tokens, which hold the word
// SECRET (no answer and no log line may).
func fakeCodexAuth(email, account string) []byte {
	b, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]string{
			"id_token": fakeJWT(map[string]any{"email": email,
				"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": account, "chatgpt_plan_type": "plus"}}),
			"access_token": "fake-access-SECRET", "refresh_token": "fake-refresh-SECRET", "account_id": account,
		},
	})
	return b
}

// A sign-in copied from another machine becomes a sign-in home of the
// Hub's own, noted with its machine; it joins the pool, shows its machine
// and key in the status, is logged by who, which machine, kind and
// account (never a token), is refused twice, and signing out deletes the
// Hub's copy only.
func TestImportAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	user := t.TempDir()
	t.Setenv("HOME", user)
	hubCodex := filepath.Join(user, ".codex")
	os.MkdirAll(hubCodex, 0o700)
	os.WriteFile(filepath.Join(hubCodex, "auth.json"), fakeCodexAuth("hub@example.com", "acct-hub"), 0o600)
	t.Setenv("CODEX_HOME", hubCodex)
	f := false
	var logs strings.Builder
	g, errs := New(&config.Config{Discover: &f, OwnLogins: map[string]bool{"codex": true}, Providers: []config.Provider{{ID: "codex", Kind: "codex", Homes: []string{hubCodex}}}},
		slog.New(slog.NewTextHandler(&logs, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	defer s.Close()
	var answers strings.Builder
	post := func(body any) int {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", s.URL+"/paddock/accounts/import", strings.NewReader(string(raw)))
		req.Header.Set("X-Paddock-Device", "DEV1")
		req.Header.Set("X-Paddock-Device-Name", "Desk+Mac")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		answers.Write(b)
		return res.StatusCode
	}
	key := signinimport.Key("codex", "acct-2dev@example.com")
	auth := fakeCodexAuth("dev@example.com", "acct-2")
	req := map[string]any{"machine": "studio", "kind": "codex", "key": key, "account": "dev@example.com",
		"files": map[string][]byte{"auth.json": auth}}

	// what is refused first: another account than offered, a path, no machine
	for name, bad := range map[string]map[string]any{
		"another key":  {"machine": "studio", "kind": "codex", "key": signinimport.Key("codex", "x"), "files": map[string][]byte{"auth.json": auth}},
		"another name": {"machine": "studio", "kind": "codex", "key": key, "account": "eve@example.com", "files": map[string][]byte{"auth.json": auth}},
		"a path":       {"machine": "studio", "kind": "codex", "key": key, "files": map[string][]byte{"../auth.json": auth}},
		"no machine":   {"kind": "codex", "key": key, "files": map[string][]byte{"auth.json": auth}},
		"claude":       {"machine": "studio", "kind": "claude", "key": key, "files": map[string][]byte{".credentials.json": []byte(`{}`)}},
	} {
		if code := post(bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, code)
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(home, "accounts", "codex")); len(ents) != 0 {
		t.Fatalf("a refused import left %v", ents)
	}
	// the Hub's own account is in the pool already
	own := map[string]any{"machine": "studio", "kind": "codex", "key": signinimport.Key("codex", "acct-hubhub@example.com"),
		"files": map[string][]byte{"auth.json": fakeCodexAuth("hub@example.com", "acct-hub")}}
	if code := post(own); code != http.StatusConflict {
		t.Fatalf("the pool's own account: %d", code)
	}

	if code := post(req); code != 200 {
		t.Fatalf("import: %d %s", code, answers.String())
	}
	if code := post(req); code != http.StatusConflict {
		t.Fatalf("twice: %d", code)
	}
	st := g.Snapshot()
	var found *AccountStatus
	for _, p := range st.Providers {
		for i, a := range p.Accounts {
			if a.Label == "dev@example.com" {
				found = &p.Accounts[i]
			} else if a.Machine != "" || a.Key != signinimport.Key("codex", "acct-hubhub@example.com") {
				t.Errorf("the Hub's own account: %+v", a)
			}
		}
	}
	if found == nil || found.Machine != "studio" || found.Key != key || !found.Removable {
		t.Fatalf("status %+v", found)
	}
	statusJSON, _ := json.Marshal(st)
	for _, secret := range []string{"SECRET", "fake-access"} {
		if strings.Contains(answers.String(), secret) || strings.Contains(logs.String(), secret) || strings.Contains(string(statusJSON), secret) {
			t.Fatalf("%q shown:\nanswers %s\nlog %s", secret, answers.String(), logs.String())
		}
	}
	want := `msg="account imported" kind=codex account=dev@example.com machine=studio by="device DEV1 (Desk Mac)"`
	if !strings.Contains(logs.String(), want) {
		t.Fatalf("log lacks %s:\n%s", want, logs.String())
	}

	// signing out deletes the Hub's copy only
	r, _ := http.NewRequest("DELETE", s.URL+"/paddock/accounts/codex/"+found.ID, nil)
	res, err := http.DefaultClient.Do(r)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("remove: %v %v", err, res.Status)
	}
	if ents, _ := os.ReadDir(filepath.Join(home, "accounts", "codex")); len(ents) != 0 {
		t.Fatalf("the copy is left: %v", ents)
	}
	if _, err := os.Stat(filepath.Join(hubCodex, "auth.json")); err != nil {
		t.Fatal("the Hub's own sign-in went too")
	}
}
