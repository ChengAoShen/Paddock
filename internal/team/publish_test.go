package team

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/store"
)

func TestDeliverableShareRoutes(t *testing.T) {
	e := newEnv(t)
	home := e.h.opts.Home
	hub, err := pairing.LoadOrCreateHub(home)
	if err != nil {
		t.Fatal(err)
	}
	shareID := strings.Repeat("a", 32)
	var creates, revokes atomic.Int32
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("missing Hub authorization")
		}
		switch r.Method {
		case http.MethodPost:
			creates.Add(1)
			var input struct {
				PublishRequest
				Body        []byte `json:"body_b64"`
				ContentType string `json:"content_type"`
				Title       string `json:"title"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || string(input.Body) != "report\n" ||
				input.Passcode != "test-code" || input.TTLSeconds == nil || *input.TTLSeconds != 60 ||
				input.Title != "Report" || !strings.HasPrefix(input.ContentType, "text/plain") ||
				r.URL.Path != "/v1/shares/"+hub.ID() {
				t.Error("unexpected share creation request")
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(Publication{ID: shareID, ExpiresAt: time.Now().Add(time.Minute)})
		case http.MethodDelete:
			revokes.Add(1)
			if r.URL.Path != "/v1/shares/"+hub.ID()+"/"+shareID {
				t.Error("unexpected revoke request path")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected relay method %s", r.Method)
		}
	}))
	defer relay.Close()
	t.Setenv("PADDOCK_RELAY", "ws"+strings.TrimPrefix(relay.URL, "http"))

	dir := t.TempDir()
	path := filepath.Join(dir, "report.txt")
	if err := os.WriteFile(path, []byte("report\n"), 0600); err != nil {
		t.Fatal(err)
	}
	e.put(t, store.Session{ID: "s1", Dir: dir})
	d, err := e.h.dlv.deliverFile(e.row(t, "s1"), path, "Report", "present")
	if err != nil {
		t.Fatal(err)
	}

	call := func(method, path, body string, want int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, e.api.URL+"/v1/deliverables/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res, err := e.api.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d, body %q, read error %v", method, path, res.StatusCode, want, data, err)
		}
		return data
	}
	const options = `{"ttl_seconds":60,"passcode":"test-code"}`
	call("POST", "%2e%2e%2fsecret/share", options, 404)
	call("POST", "missing/share", options, 404)
	call("POST", d.ID+"/share", `{"ttl_seconds":0}`, 400)
	data := call("POST", d.ID+"/share", options, 201)
	var s Publication
	if err := json.Unmarshal(data, &s); err != nil || s.ID != shareID || s.URL != relay.URL+"/s/"+shareID || s.DeliverableID != d.ID {
		t.Fatalf("unexpected share %s: %v", data, err)
	}
	saved, err := os.ReadFile(filepath.Join(home, "shares.json"))
	if err != nil || bytes.Contains(saved, []byte("test-code")) || bytes.Contains(saved, []byte("passcode")) {
		t.Fatal("share record missing or contains an access code")
	}
	var list []Publication
	if err := json.Unmarshal(call("GET", "shares", "", 200), &list); err != nil || len(list) != 1 || list[0].ID != shareID {
		t.Fatalf("unexpected shares: %v, %v", list, err)
	}
	t.Setenv("PADDOCK_RELAY", "off")
	call("DELETE", "shares/"+shareID, "", 204)
	call("DELETE", "shares/"+shareID, "", 404)
	if got := string(call("GET", "shares", "", 200)); strings.TrimSpace(got) != "[]" {
		t.Fatalf("expected empty list, got %s", got)
	}
	if creates.Load() != 1 || revokes.Load() != 1 {
		t.Fatal("unexpected relay request count")
	}
}
