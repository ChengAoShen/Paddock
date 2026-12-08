package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Live speaks the gateway's /paddock/signin routes.
func TestLiveSignIns(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/paddock/signin":
			var req struct{ Kind string }
			_ = json.Unmarshal(b, &req)
			if req.Kind != "copilot" {
				http.Error(w, "Claude Code isn't installed. Install it, then try again.", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"id":"s1","kind":"copilot","url":"https://github.com/login/device","code":"AB-12","state":"waiting"}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"s1","state":"done","user":"octo","restart":true}`))
		case r.URL.Path == "/paddock/signin/s1/paste":
			http.Error(w, "that address isn't from this sign-in", http.StatusBadRequest)
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	s, err := l.StartSignIn(ctx, "copilot")
	if err != nil || s.Code != "AB-12" || s.State != "waiting" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := l.StartSignIn(ctx, "claude"); err == nil || err.Error() != "Claude Code isn't installed. Install it, then try again." {
		t.Fatalf("err %v", err)
	}
	if s, err := l.SignInStatus(ctx, "s1"); err != nil || s.State != "done" || s.User != "octo" || !s.Restart {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := l.PasteSignIn(ctx, "s1", "x"); err == nil || err.Error() != "that address isn't from this sign-in" {
		t.Fatalf("err %v", err)
	}
	if err := l.CancelSignIn(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if last := got[len(got)-1]; last != "DELETE /paddock/signin/s1 " {
		t.Fatalf("last request %q", last)
	}
}
