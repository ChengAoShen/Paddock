package nodes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/signinimport"
)

// A machine reports its agent sign-ins to the Hub, identity only; adding
// one to the pool has the machine hand that sign-in's files to the Hub's
// gateway over the nodes link, with the device that asked, and the
// answer to the device carries no token.
func TestNodeSignInsToPool(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("CODEX_HOME", filepath.Join(user, ".codex"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(user, ".config"))
	claims, _ := json.Marshal(map[string]any{"email": "dev@example.com",
		"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-1"}})
	auth, _ := json.Marshal(map[string]any{"tokens": map[string]string{
		"id_token": "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".x", "access_token": "fake-SECRET", "account_id": "acct-1"}})
	os.MkdirAll(filepath.Join(user, ".codex"), 0o700)
	os.WriteFile(filepath.Join(user, ".codex", "auth.json"), auth, 0o600)

	hub := startHub(t, t.TempDir(), 0)
	var mu sync.Mutex
	var got struct {
		body   []byte
		device string
	}
	pool := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/paddock/accounts/import" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		got.body, _ = io.ReadAll(r.Body)
		got.device = r.Header.Get("X-Paddock-Device") + " " + r.Header.Get("X-Paddock-Device-Name")
		mu.Unlock()
		io.WriteString(w, `{"account":"dev@example.com","added":true,"restart":false}`)
	}))
	defer pool.Close()
	hub.h.opts.Gateway = pool.URL

	ln, err := hub.h.ListenNodes("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", ln.Addr().String())
	}
	home := settledDir(t)
	code, _, err := hub.h.Invite("")
	if err != nil {
		t.Fatal(err)
	}
	l, err := StartLocal(context.Background(), LocalOptions{Home: home, Hub: "hub.invalid", Code: code, Name: "desk", Dial: dial,
		Agentd: func(o *agentd.Options) { o.Registry = fakeRegistry(t, home) }, SignIns: signinimport.Discover})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var found []signinimport.Found
	waitFor(t, "the machine's sign-ins", func() bool {
		n := hub.h.node("desk")
		if n == nil {
			return false
		}
		st := n.status()
		if st.Info == nil {
			return false
		}
		found = st.Info.SignIns
		return len(found) > 0
	})
	raw, _ := json.Marshal(hub.h.Statuses())
	if strings.Contains(string(raw), "SECRET") {
		t.Fatalf("the machine's report carries a token: %s", raw)
	}
	if found[0].Kind != "codex" || found[0].Account != "dev@example.com" || !found[0].Copy {
		t.Fatalf("%+v", found)
	}

	api := httptest.NewServer(hub.m.Handler())
	defer api.Close()
	post := func(body string) (int, string) {
		req, _ := http.NewRequest("POST", api.URL+"/v1/nodes/desk/signins/import", strings.NewReader(body))
		req.Header.Set("X-Paddock-Device", "DEV1")
		req.Header.Set("X-Paddock-Device-Name", "Phone")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	code2, ans := post(`{"kind":"codex","key":"` + found[0].Key + `"}`)
	if code2 != 200 || strings.Contains(ans, "SECRET") || !strings.Contains(ans, `"added":true`) {
		t.Fatalf("%d %s", code2, ans)
	}
	mu.Lock()
	body, device := got.body, got.device
	mu.Unlock()
	var req struct {
		Machine string            `json:"machine"`
		Kind    string            `json:"kind"`
		Key     string            `json:"key"`
		Files   map[string][]byte `json:"files"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	if req.Machine != "desk" || req.Kind != "codex" || req.Key != found[0].Key || len(req.Files) != 1 ||
		!strings.Contains(string(req.Files["auth.json"]), "fake-SECRET") || device != "DEV1 Phone" {
		t.Fatalf("the gateway got %+v from %q", req, device)
	}
	if code2, ans = post(`{"kind":"codex","key":"nobody"}`); code2 == 200 || !strings.Contains(ans, "not on this machine") {
		t.Fatalf("an unknown sign-in: %d %s", code2, ans)
	}
	if code2, _ = post(`{"kind":"codex","key":"x"}`); code2 == 200 {
		t.Fatal("accepted")
	}
}
