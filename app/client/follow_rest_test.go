package client

import (
	"encoding/json"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/convfold"
)

// An open conversation whose session stopped asks the Hub less and less
// often (it asked every 2 s, and the Hub folded the whole log each
// time), and asks again at once when the workspace shows the session
// changed.
func TestFollowRestsOnStoppedSession(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		again, rest := followAgain.get(), followRest.get()
		followAgain.set(50 * time.Millisecond)
		followRest.set(3 * time.Second)
		t.Cleanup(func() { followAgain.set(again); followRest.set(rest) })

		data, _ := json.Marshal(map[string]any{"text": "hello"})
		events := []AgentdEvent{{Seq: 1, Kind: "prompt", Time: time.Now(), Data: data}}
		var asked atomic.Int64
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/sessions/{id}/items", func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
			ch := make(chan AgentdEvent, len(events))
			for _, e := range events {
				ch <- e // the Hub folds from the log's start
			}
			close(ch) // stopped: the stream ends with the log
			convfold.Serve(w, r, ch, 1, since, r.URL.Query().Get("lang"))
		})
		l := NewLive(LiveOptions{Gateway: "http://hub", Agentd: "http://hub", HTTP: streamClient(mux)})
		t.Cleanup(func() { l.Close() })
		l.conv("s1")

		time.Sleep(3 * time.Second)
		n := asked.Load()
		t.Logf("%d streams in 3 s (every %v before)", n, followAgain.get())
		if n > 10 {
			t.Fatalf("a stopped session's conversation asked %d times in 3 s; want at most 10 (it rests)", n)
		}

		at := time.Now()
		l.kickConvs([]AgentdMeta{{ID: "s1", Updated: at}}) // seen: nothing to wake
		l.kickConvs([]AgentdMeta{{ID: "s1", Updated: at.Add(time.Second)}})
		deadline := time.Now().Add(time.Second)
		for asked.Load() == n {
			if time.Now().After(deadline) {
				t.Fatal("the session changed in the workspace, and its conversation did not ask again")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}
