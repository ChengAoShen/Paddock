package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"paddock/internal/convfold"
)

// fixtureHub serves a recorded conversation as session "s1": its raw
// events (every Hub), and with items its folded stream (a 0.0.22 Hub).
func fixtureHub(t *testing.T, events []AgentdEvent, items bool) *httptest.Server {
	t.Helper()
	feed := func(r *http.Request, since int64) chan AgentdEvent {
		ch := make(chan AgentdEvent, len(events))
		for _, e := range events {
			if e.Seq > since {
				ch <- e
			}
		}
		return ch // open: the stream goes on, quiet
	}
	last := events[len(events)-1].Seq
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		w.Header().Set("X-Paddock-Backlog", strconv.FormatInt(last, 10))
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		for _, e := range events {
			if e.Seq > since {
				b, _ := json.Marshal(e)
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b)
			}
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	if items {
		mux.HandleFunc("GET /v1/sessions/{id}/items", func(w http.ResponseWriter, r *http.Request) {
			since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
			convfold.Serve(w, r, feed(r, 0), last, since, r.URL.Query().Get("lang"))
		})
		mux.HandleFunc("GET /v1/sessions/{id}/items/older", func(w http.ResponseWriter, r *http.Request) {
			end := convfold.ItemSeq(r.URL.Query().Get("before"))
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			ch := feed(r, 0)
			close(ch)
			out := convfold.Older(ch, end, convfold.Translator(r.URL.Query().Get("lang")), nil, func(AgentdEvent) bool { return false })
			if len(out) > limit {
				out = out[len(out)-limit:]
			}
			writeJSON(w, map[string]any{"items": out})
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// folded is what the app keeps of session s1 from a Hub.
func foldedFrom(t *testing.T, srv *httptest.Server) (convfold.View, *Live) {
	t.Helper()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	t.Cleanup(func() { l.Close() })
	c := l.conv("s1")
	l.mu.Lock()
	defer l.mu.Unlock()
	v := c.View()
	b, _ := json.Marshal(v) // a copy
	var cp convfold.View
	_ = json.Unmarshal(b, &cp)
	return cp, l
}

// Before and after the fold moved to the Hub: the app shows a recorded
// conversation the same from a 0.0.22 Hub's folded stream as from an
// older Hub's raw events (which it folds itself), in both languages, and
// reads the items a window let go the same way too.
func TestItemsEqualRawFold(t *testing.T) {
	defer SetLanguage("en", false)
	olderSeen := 0
	defer func() {
		if olderSeen == 0 {
			t.Error("no conversation longer than the window")
		}
	}()
	for name, events := range foldFixtures(t) {
		for _, lang := range []string{"en", "zh"} {
			SetLanguage(lang, false)
			newHub, lNew := foldedFrom(t, fixtureHub(t, events, true))
			oldHub, lOld := foldedFrom(t, fixtureHub(t, events, false))
			if !lOld.rawEvents || lNew.rawEvents {
				t.Fatalf("%s: raw %v (old Hub), %v (new)", name, lOld.rawEvents, lNew.rawEvents)
			}
			if len(newHub.Items) < 3 || newHub.Seq != events[len(events)-1].Seq {
				t.Fatalf("%s %s: %d items to seq %d", name, lang, len(newHub.Items), newHub.Seq)
			}
			a, _ := json.Marshal(newHub)
			b, _ := json.Marshal(oldHub)
			if string(a) != string(b) {
				t.Errorf("%s %s: the folded stream shows otherwise than the app's own fold", name, lang)
				diffLines(t, string(b), string(a))
			}
			if len(newHub.Items) > 1 && newHub.Items[0].ID == OlderItemID {
				before := newHub.Items[1].ID
				x, err := lNew.Older(t.Context(), "s1", before, 50)
				if err != nil {
					t.Fatal(err)
				}
				y, err := lOld.Older(t.Context(), "s1", before, 50)
				if err != nil {
					t.Fatal(err)
				}
				a, _ := json.Marshal(x)
				b, _ := json.Marshal(y)
				olderSeen++
				if len(x) != 50 || string(a) != string(b) {
					t.Errorf("%s %s: older items differ (%d, %d)", name, lang, len(x), len(y))
				}
			}
		}
	}
}
