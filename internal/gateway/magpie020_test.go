package gateway

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// gwOf is a gateway on cfg and its server, for tests that look at the
// accounts' state after a request.
func gwOf(t *testing.T, cfg *config.Config) (*Gateway, *httptest.Server) {
	t.Helper()
	f := false
	cfg.Discover = &f
	g, errs := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	return g, s
}

// A compaction goes where its conversation goes: the lead's group, not
// the titles group a title request goes to.
func TestCompactionGoesWithItsConversation(t *testing.T) {
	g, put, _ := rulesGW(t, config.Group{ID: "lead-g", Models: []string{"a/m"}, DefaultFor: []string{"lead"}})
	if c, b := put("small", `{"models":["b/n"],"default_for":["titles"]}`); c != 200 {
		t.Fatalf("save: %d %s", c, b)
	}
	sample := func(text string) []byte {
		return []byte(`{"model":"x","max_tokens":64,"messages":[{"role":"user","content":"` + text + `"}]}`)
	}
	for _, text := range []string{
		"You are performing a CONTEXT CHECKPOINT COMPACTION. Create a handoff summary.",
		"Your task is to create a detailed summary of the conversation so far.",
	} {
		res, err := g.TryAs(t.Context(), "group/auto", "", "lead", sample(text))
		if err != nil {
			t.Fatal(err)
		}
		if res.DefaultGroup != "lead-g" {
			t.Fatalf("%q went to %+v", text, res)
		}
	}
	res, err := g.TryAs(t.Context(), "group/auto", "", "lead", sample("Please write a 5-10 word title for this conversation"))
	if err != nil || res.DefaultGroup != "small" {
		t.Fatalf("title: %+v %v", res, err)
	}
}

// Importing routing whose candidates name accounts not on this machine
// leaves those candidates out with a word, and imports the rest.
func TestImportDropsCandidatesOfAbsentAccounts(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Models: []string{"a/m"}})
	file := RoutingFile{Version: RoutingVersion, Groups: []config.Group{
		{ID: "x", Models: []string{"a/m", "b/n"}, Seats: []config.GroupSeat{
			{Ref: "a/m", Account: "key1"}, {Ref: "a/m", Account: "elsewhere"}, {Ref: "b/n", Account: "gone"}}},
		{ID: "y", Models: []string{"a/m"}, Seats: []config.GroupSeat{{Ref: "a/m", Account: "nobody"}}},
	}}
	pv, err := g.Import(importReq{File: file, Apply: true})
	if err != nil {
		t.Fatalf("import refused: %v", err)
	}
	if len(pv.NoAccount) != 3 || pv.NoAccount[0] != (MissingSeat{Group: "x", Ref: "a/m", Account: "elsewhere"}) {
		t.Fatalf("left out %+v", pv.NoAccount)
	}
	if !same(pv.Dropped, []string{"y"}) || !pv.Applied {
		t.Fatalf("preview %+v", pv)
	}
	x, ok := g.configured("x")
	if !ok || len(x.Seats) != 1 || x.Seats[0] != (config.GroupSeat{Ref: "a/m", Account: "key1"}) || !same(x.Models, []string{"a/m"}) {
		t.Fatalf("x %+v", x)
	}
}

// A request that got no reply at all rests nobody: it is asked again on a
// new connection, and served.
func TestUnreachedRestsNobody(t *testing.T) {
	var seen atomic.Value
	good := anthropicUp(t, &seen)
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close() // EOF, no status
			return
		}
		good(w, r)
	}))
	defer up.Close()
	old := unreachedPause
	unreachedPause = time.Millisecond
	t.Cleanup(func() { unreachedPause = old })
	g, s := gwOf(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"m"}}}})
	code, body := post(t, s.URL+"/v1/messages", `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "Hello") || hits.Load() != 2 {
		t.Fatalf("status %d, %d hits: %s", code, hits.Load(), body)
	}
	if a := g.provider("a").Accounts()[0]; a.State.Resting(pool.Now()) {
		t.Fatal("the account rests for a broken connection")
	}
}

// An overloaded vendor rests the model on the account, not the account:
// its other models still go there, and it does not climb the account's
// error ladder.
func TestOverloadRestsTheModelOnly(t *testing.T) {
	var seen atomic.Value
	good := anthropicUp(t, &seen)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), `"model":"busy"`) {
			w.WriteHeader(529)
			fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
			return
		}
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		good(w, r)
	}))
	defer up.Close()
	g, s := gwOf(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"busy", "calm"}}}})
	if code, _ := post(t, s.URL+"/v1/messages", `{"model":"a/busy","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`); code != 529 {
		t.Fatalf("busy: %d", code)
	}
	a := g.provider("a").Accounts()[0]
	if a.State.Resting(pool.Now()) || !a.State.RestingFor("busy", pool.Now()) {
		t.Fatal("the account rests, or the model does not")
	}
	if code, body := post(t, s.URL+"/v1/messages", `{"model":"a/calm","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`); code != 200 {
		t.Fatalf("calm: %d %s", code, body)
	}
}

// A relayed stream cut before its last word tells the agent so, rather
// than ending as if the reply were whole.
func TestRelayedCutIsTold(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}`,
		)
	}))
	defer up.Close()
	_, s := gwOf(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"m"}}}})
	_, body := post(t, s.URL+"/v1/messages", `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if !strings.Contains(body, "Hel") || !strings.Contains(body, "event: error") {
		t.Fatalf("no error at the cut: %s", body)
	}
}

// response.done ends a Responses stream as response.completed does
// (magpie's replyEvent); a Chat stream ends without [DONE] and is whole.
func TestStreamEndedWords(t *testing.T) {
	if !streamEnded("responses", "response.done", []byte(`{"type":"response.done"}`)) {
		t.Fatal("response.done not an end")
	}
	if streamEnded("responses", "response.output_text.delta", []byte(`{"type":"response.output_text.delta"}`)) {
		t.Fatal("a delta read as an end")
	}
	if !streamEnded("anthropic", "message_stop", []byte(`{"type":"message_stop"}`)) {
		t.Fatal("message_stop not an end")
	}
}
