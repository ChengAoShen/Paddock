package client

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// A burst of wakes (a turn's status events, an approval asked and
// answered) is one read of the workspace, not one each.
func TestWakesAreMerged(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		var lists atomic.Int32
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
			lists.Add(1)
			fmt.Fprint(w, `[]`)
		})
		mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
		mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
		l := NewLive(LiveOptions{Gateway: "http://hub", Agentd: "http://hub", Name: "hubbox", HTTP: streamClient(mux)})
		t.Cleanup(func() { l.Close() })
		if _, err := l.Workspace(context.Background()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(wakeGap) // the watcher's own first read is done
		before := lists.Load()
		for range 10 {
			l.wake()
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(wakeSettle + time.Second)
		if n := lists.Load() - before; n != 1 {
			t.Fatalf("10 wakes read the workspace %d times", n)
		}
	})
}
