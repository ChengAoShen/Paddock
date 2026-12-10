package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func idsOf(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("claude:%03d", i)
	}
	return out
}

func TestImportInBatchesTellsProgress(t *testing.T) {
	var sizes []int
	var seen [][2]int
	got, err := importInBatches(context.Background(), idsOf(25), 10, func(done, total int) { seen = append(seen, [2]int{done, total}) },
		func(_ context.Context, b []string) ([]string, []string, error) {
			sizes = append(sizes, len(b))
			return b, nil, nil
		})
	if err != nil || len(got) != 25 {
		t.Fatalf("%d, %v", len(got), err)
	}
	if fmt.Sprint(sizes) != "[10 10 5]" || fmt.Sprint(seen) != "[[10 25] [20 25] [25 25]]" {
		t.Errorf("batches %v, progress %v", sizes, seen)
	}
}

// What the batches before a failing one imported is kept and returned with
// the error, which says how far it got.
func TestImportInBatchesKeepsWhatWasImported(t *testing.T) {
	calls := 0
	boom := errors.New("Client.Timeout exceeded while awaiting headers")
	got, err := importInBatches(context.Background(), idsOf(120), 40, nil, func(_ context.Context, b []string) ([]string, []string, error) {
		calls++
		if calls == 2 {
			return nil, nil, boom
		}
		return b, nil, nil
	})
	var st *ImportStopped
	if !errors.As(err, &st) || !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if len(got) != 40 || st.Imported != 40 || st.Done != 40 || st.Total != 120 || calls != 2 {
		t.Errorf("got %d, %+v, %d calls", len(got), st, calls)
	}
}

// A batch of histories that are gone is noted and the rest go on; with
// nothing imported at all the problems are the error.
func TestImportInBatchesProblems(t *testing.T) {
	n := 0
	got, err := importInBatches(context.Background(), idsOf(20), 10, nil, func(_ context.Context, b []string) ([]string, []string, error) {
		n++
		if n == 1 {
			return nil, []string{"claude:x: not in the agents' histories"}, nil
		}
		return b, nil, nil
	})
	if err != nil || len(got) != 10 {
		t.Errorf("%d, %v", len(got), err)
	}
	_, err = importInBatches(context.Background(), idsOf(5), 10, nil, func(_ context.Context, b []string) ([]string, []string, error) {
		return nil, []string{"gone"}, nil
	})
	if err == nil || err.Error() != "import: gone" {
		t.Errorf("err = %v", err)
	}
}

func TestImportInBatchesStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	got, err := importInBatches(ctx, idsOf(30), 10, nil, func(_ context.Context, b []string) ([]string, []string, error) {
		calls++
		cancel()
		return b, nil, nil
	})
	if calls != 1 || len(got) != 10 || !errors.Is(err, context.Canceled) {
		t.Errorf("%d calls, %d imported, %v", calls, len(got), err)
	}
}

// Live posts the import to the Hub ImportBatchSize at a time, and a Hub
// that fails the third request leaves the first two batches imported.
func TestLiveImportRunsInBatches(t *testing.T) {
	var mu sync.Mutex
	var sizes []int
	fail := 3
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/conversations/import", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs []string `json:"ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		sizes = append(sizes, len(req.IDs))
		n := len(sizes)
		mu.Unlock()
		if n == fail {
			http.Error(w, `{"error":"disk full"}`, http.StatusInternalServerError)
			return
		}
		items := []map[string]string{}
		for _, id := range req.IDs {
			items = append(items, map[string]string{"session": "s-" + id, "action": "create"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Kind: "hub", Name: "Hub", Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()

	var progress []int
	got, err := l.ImportBatched(context.Background(), idsOf(45), func(done, total int) { progress = append(progress, done) })
	var st *ImportStopped
	if !errors.As(err, &st) {
		t.Fatalf("err = %v", err)
	}
	if len(got) != 2*ImportBatchSize || st.Imported != 2*ImportBatchSize || st.Total != 45 || fmt.Sprint(progress) != "[10 20]" {
		t.Errorf("imported %d, %+v, progress %v", len(got), st, progress)
	}
	for _, n := range sizes {
		if n > ImportBatchSize {
			t.Errorf("a request carried %d ids: %v", n, sizes)
		}
	}
	// All of them, no failure: ceil(45/10) requests.
	mu.Lock()
	sizes, fail = nil, -1
	mu.Unlock()
	got, err = l.Import(context.Background(), idsOf(45))
	if err != nil || len(got) != 45 || len(sizes) != 5 {
		t.Errorf("%d imported, %d requests, %v", len(got), len(sizes), err)
	}
}
