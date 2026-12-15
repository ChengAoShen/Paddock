package client

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Recorded Hubs: testdata/hubs/<name>.json holds what a Hub's agentd and
// gateway answered to each read of a workspace, keyed "METHOD /path" (or
// "METHOD /path?query"); a read it does not hold answers 404, as a Hub
// without the route does. <name>.want.json is the workspace the app built
// from it, recorded before the app read states, counts and the Needs-You
// queue from the Hub's snapshot alone: the same answers must still give
// the same workspace, numbers included.
//
//	go test ./client -run TestRecordedHubs -update-hubs   # record anew

var updateHubs = flag.Bool("update-hubs", false, "write testdata/hubs/*.want.json")

type recordedHub struct {
	Release string                     `json:"release"`
	Agentd  map[string]json.RawMessage `json:"agentd"`
	Gateway map[string]json.RawMessage `json:"gateway"`
}

// serve answers from the recording; misses lists what it did not hold.
func (h recordedHub) serve(answers map[string]json.RawMessage, misses *sync.Map) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		b, ok := answers[key+"?"+r.URL.RawQuery]
		if !ok {
			b, ok = answers[key]
		}
		if !ok {
			misses.Store(key, true)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	})
}

// recordedWorkspace is the workspace a Live builds from a recorded Hub,
// encoded without what moves on every read.
func recordedWorkspace(t *testing.T, h recordedHub) []byte {
	t.Helper()
	var misses sync.Map
	ag := httptest.NewServer(h.serve(h.Agentd, &misses))
	defer ag.Close()
	gw := httptest.NewServer(h.serve(h.Gateway, &misses))
	defer gw.Close()
	l := NewLive(LiveOptions{Gateway: gw.URL, Agentd: ag.URL, Name: "Studio",
		HubSelf: func(context.Context) (string, string, error) { return h.Release, "app", nil }})
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	w, err := l.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var missed []string
	misses.Range(func(k, _ any) bool { missed = append(missed, k.(string)); return true })
	slices.Sort(missed)
	t.Logf("not recorded (404): %s", strings.Join(missed, ", "))
	w.Updated = time.Time{}
	w.Hub.Address = ""
	b, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// TestRecordedHubs: every recorded Hub still gives the workspace recorded
// with it.
func TestRecordedHubs(t *testing.T) {
	SetLanguage("en", false)
	files, _ := filepath.Glob("testdata/hubs/*.json")
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".want.json") {
			continue
		}
		n++
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var h recordedHub
			if err := json.Unmarshal(raw, &h); err != nil {
				t.Fatal(err)
			}
			got := recordedWorkspace(t, h)
			wantFile := strings.TrimSuffix(f, ".json") + ".want.json"
			if *updateHubs {
				if err := os.WriteFile(wantFile, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(wantFile)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("the workspace from %s changed:\n%s", name, lineDiff(string(want), string(got)))
			}
		})
	}
	if n == 0 {
		t.Fatal("no recorded Hubs in testdata/hubs")
	}
}

// lineDiff is a line diff of want and got (- want, + got), with the
// numbers of got's lines, enough to see which field moved.
func lineDiff(want, got string) string {
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	// lcs[i][j]: the longest common subsequence of a[i:] and b[j:]
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for (i < len(a) || j < len(b)) && len(out) < 120 {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			out = append(out, fmt.Sprintf("%4d + %s", j+1, b[j]))
			j++
		default:
			out = append(out, fmt.Sprintf("%4d - %s", j+1, a[i]))
			i++
		}
	}
	return strings.Join(out, "\n")
}
