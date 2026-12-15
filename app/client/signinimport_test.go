package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"paddock/internal/signinimport"
)

// An account in the pool is not offered, and one account found on two
// machines is offered once.
func TestPoolOffers(t *testing.T) {
	w := &Workspace{
		Accounts: []Account{{Kind: "codex", Key: "k1"}, {Kind: "deepseek"}},
		SignIns: []MachineSignIn{
			{Machine: "studio", Kind: "codex", Key: "k1"},
			{Machine: "studio", Kind: "copilot", Key: "k1"},
			{Machine: "studio", Kind: "codex", Key: "k2"},
			{Machine: "laptop", Kind: "codex", Key: "k2"},
			{Machine: "laptop", Kind: "claude", Key: ""},
		},
	}
	got := w.PoolOffers()
	if len(got) != 2 || got[0].Kind != "copilot" || got[1].Key != "k2" || got[1].Machine != "studio" {
		t.Fatalf("%+v", got)
	}
}

// This computer's sign-ins (joined to a Hub) and the Hub's machines' are
// listed; adding this computer's sends its files to the gateway, a
// machine's asks the Hub's agentd, and neither reports the files back.
func TestImportSignIn(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var gwBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/paddock/accounts/import" {
			gwBody = b
		}
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/nodes":
			io.WriteString(w, `[{"name":"local","kind":"hub","status":"online","info":{"signins":[{"kind":"codex","account":"hub@x","key":"h"}]}},`+
				`{"name":"gpu","label":"GPU box","kind":"ssh","status":"online","info":{"signins":[{"kind":"claude","account":"c@x","key":"c1"}]}}]`)
		case "/paddock/accounts/import", "/v1/nodes/gpu/signins/import":
			io.WriteString(w, `{"account":"dev@x","added":true}`)
		case "/v1/agents", "/v1/sessions", "/v1/approvals":
			io.WriteString(w, `[]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	exported := ""
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL, Kind: "hub", Local: &LocalSignIns{
		Name: "desk",
		Find: func() []signinimport.Found {
			return []signinimport.Found{{Kind: "codex", Account: "dev@x", Key: "k", Copy: true}}
		},
		Export: func(kind, key string) (*signinimport.Bundle, error) {
			exported = kind + " " + key
			return &signinimport.Bundle{Kind: kind, Key: key, Files: map[string][]byte{"auth.json": []byte(`{"tokens":{"access_token":"fake"}}`)}}, nil
		},
	}})
	defer l.Close()
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(w.SignIns) != 2 || w.SignIns[0].Machine != "desk" || w.SignIns[0].Node != "" ||
		w.SignIns[1].Machine != "GPU box" || w.SignIns[1].Node != "gpu" || w.SignIns[1].Copy {
		t.Fatalf("%+v", w.SignIns)
	}
	res, err := l.ImportSignIn(context.Background(), w.SignIns[0])
	if err != nil || !res.Added || exported != "codex k" {
		t.Fatalf("%+v %v %q", res, err, exported)
	}
	var req struct {
		Machine string            `json:"machine"`
		Kind    string            `json:"kind"`
		Files   map[string][]byte `json:"files"`
	}
	mu.Lock()
	json.Unmarshal(gwBody, &req)
	mu.Unlock()
	if req.Machine != "desk" || req.Kind != "codex" || !strings.Contains(string(req.Files["auth.json"]), "fake") {
		t.Fatalf("%+v", req)
	}
	if _, err := l.ImportSignIn(context.Background(), w.SignIns[1]); err == nil {
		t.Fatal("a Claude sign-in was copied")
	}
	node := w.SignIns[1]
	node.Copy = true
	if _, err := l.ImportSignIn(context.Background(), node); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(strings.Join(paths, "\n"), "POST /v1/nodes/gpu/signins/import") {
		t.Fatalf("%v", paths)
	}
}
