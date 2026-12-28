package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A rewind names the very message. With a Hub that knows events it is the
// event, and the conversation is not read for it; with an older one the
// message stored at that time, never the one before it.
func TestRewindToNamesTheMessage(t *testing.T) {
	at := time.Date(2026, 12, 28, 5, 2, 41, 0, time.UTC)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			asked = append(asked, "messages")
			fmt.Fprintf(w, `{"messages":[{"id":"m1","role":"user","created":%q}]}`, at.Add(-time.Minute).Format(time.RFC3339Nano))
		case strings.HasSuffix(r.URL.Path, "/rewind"):
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			asked = append(asked, fmt.Sprint("rewind ", b["message"], " ", b["seq"]))
			fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	l := &Live{agentd: &Agentd{Base: srv.URL, HTTP: srv.Client()}, convs: map[string]*liveConv{}}
	check := func(it Item, ok bool, want string) {
		t.Helper()
		asked = nil
		err := l.RewindTo(context.Background(), "s1", it)
		if got := strings.Join(asked, ", "); got != want || (err == nil) != ok {
			t.Errorf("asked %q, want %q; %v", got, want, err)
		}
	}
	check(Item{Seq: 12, Time: at}, true, "rewind <nil> 12")
	check(Item{Time: at.Add(-time.Minute)}, true, "messages, rewind m1 <nil>")
	check(Item{Time: at}, false, "messages") // taken back already: m1 stays
}
