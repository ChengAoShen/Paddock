package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLoopbackFileProxyAuthAndServing(t *testing.T) {
	p := &loopbackFileProxy{
		handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/_files/dlv%3Ad1" && r.URL.Path != "/_files/dlv:d1" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = io.WriteString(w, "%PDF-1.7-decrypted")
		}),
	}
	defer p.close()

	u := p.URL("/_files/dlv%3Ad1")
	if !strings.HasPrefix(u, "http://127.0.0.1:") {
		t.Fatalf("expected loopback URL, got %q", u)
	}

	// Valid tokenized URL succeeds.
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || string(body) != "%PDF-1.7-decrypted" {
		t.Fatalf("unexpected response: %d %q", res.StatusCode, string(body))
	}

	// Wrong token is rejected with 403 Forbidden.
	bad := strings.Replace(u, p.token, strings.Repeat("0", len(p.token)), 1)
	res2, err := http.Get(bad)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bad token, got %d", res2.StatusCode)
	}

	// Missing token is rejected with 403 Forbidden.
	noTok := "http://" + p.addr + "/_files/dlv%3Ad1"
	res3, err := http.Get(noTok)
	if err != nil {
		t.Fatal(err)
	}
	res3.Body.Close()
	if res3.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", res3.StatusCode)
	}
}
