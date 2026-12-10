package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// A Responses stream cut before response.completed is a failure: before
// any content the next account answers; after it, the agent is told.
func TestResponsesStreamCutIsAFailure(t *testing.T) {
	var n atomic.Int32
	var seen atomic.Value
	good := responsesUp(&seen)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n.Add(1) {
		case 1: // cut with nothing said
			sse(w, `event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r"}}`)
		case 3: // cut mid-reply
			sse(w, `event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r"}}`,
				`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"Hel"}`)
		default:
			good(w, r)
		}
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "oa", Kind: "openai-responses", BaseURL: up.URL, Keys: []string{"k1", "k2"}, Models: []string{"g"}}}})
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"oa/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || n.Load() != 2 || !strings.Contains(body, `"name":"ls"`) {
		t.Fatalf("status %d, %d tries: %s", code, n.Load(), body)
	}
	code, body = post(t, gw.URL+"/v1/messages", `{"model":"oa/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "Hel") || !strings.Contains(body, "event: error") || strings.Contains(body, "message_stop") {
		t.Fatalf("status %d: %s", code, body)
	}
}

// A Chat stream's error chunk is an error, not an empty reply; one that
// comes after content reaches a non-streaming agent as an error too.
func TestChatStreamErrorChunk(t *testing.T) {
	var n atomic.Int32
	var seen atomic.Value
	good := chatUp(&seen)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n.Add(1) {
		case 1:
			sse(w, `data: {"error":{"message":"The server had an error while processing your request.","type":"server_error"}}`)
		case 3:
			sse(w, `data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"Bon"}}]}`,
				`data: {"error":{"message":"upstream overloaded","type":"server_error"}}`)
		default:
			good(w, r)
		}
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "c", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k1", "k2"}, Models: []string{"m"}}}})
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"c/m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || n.Load() != 2 || !strings.Contains(body, "Bonjour") {
		t.Fatalf("status %d, %d tries: %s", code, n.Load(), body)
	}
	code, body = post(t, gw.URL+"/v1/messages", `{"model":"c/m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusBadGateway || !strings.Contains(body, "upstream overloaded") {
		t.Fatalf("status %d: %s", code, body)
	}
}
