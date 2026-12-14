package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/config"
)

// The account a conversation is kept on (sticky) that fails in a way that
// may pass (overloaded, a 5xx) is asked again once after a moment before
// it rests and the conversation moves, uncached; a 429 moves at once
// (magpie's keptAgain).
func TestKeptSeatAskedAgainOnce(t *testing.T) {
	old := keptPauseDefault
	keptPauseDefault = 10 * time.Millisecond
	t.Cleanup(func() { keptPauseDefault = old })
	var mu sync.Mutex
	var calls []string
	fails := map[string][]int{} // key -> statuses to answer first
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		k := r.Header.Get("x-api-key")
		mu.Lock()
		calls = append(calls, k)
		var st int
		if q := fails[k]; len(q) > 0 {
			st, fails[k] = q[0], q[1:]
		}
		mu.Unlock()
		switch st {
		case 0:
		case 529:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(529)
			io.WriteString(w, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
			return
		default:
			w.WriteHeader(st)
			io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
			return
		}
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "an", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"ka", "kb"}, Models: []string{"m"}}}})
	send := func(ok bool) []string {
		t.Helper()
		mu.Lock()
		calls = nil
		mu.Unlock()
		req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"an/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("x-claude-code-session-id", "conv-1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadAll(resp.Body)
		resp.Body.Close()
		if ok && resp.StatusCode != 200 {
			t.Fatalf("status %d", resp.StatusCode)
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), calls...)
	}
	first := send(true)
	if len(first) != 1 {
		t.Fatalf("first: %v", first)
	}
	kept := first[0]
	other := map[string]string{"ka": "kb", "kb": "ka"}[kept]

	mu.Lock()
	fails[kept] = []int{529}
	mu.Unlock()
	if got := send(true); strings.Join(got, ",") != kept+","+kept {
		t.Fatalf("overloaded: calls %v, want the kept %s twice", got, kept)
	}
	mu.Lock()
	fails[kept] = []int{529, 529}
	mu.Unlock()
	if got := send(true); strings.Join(got, ",") != kept+","+kept+","+other {
		t.Fatalf("overloaded twice: calls %v, want %s twice then %s", got, kept, other)
	}
	mu.Lock()
	fails[other] = []int{429}
	mu.Unlock()
	// (the conversation is kept on the other now; the first rests)
	if got := send(false); len(got) != 1 || got[0] != other {
		t.Fatalf("429: calls %v, want %s once, not asked again", got, other)
	}
}
