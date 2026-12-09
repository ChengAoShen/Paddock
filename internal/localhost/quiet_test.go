package localhost

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"paddock/internal/applog"
	"paddock/internal/gateway"
	"paddock/internal/hubserve"
)

type fileState struct {
	size int64
	mod  time.Time
}

// scanFolder is every file's size and time under dir, and every folder's
// time (a file made and removed between two scans changes it).
func scanFolder(dir string) map[string]fileState {
	out := map[string]fileState{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			if fi, err := d.Info(); err == nil {
				st := fileState{fi.Size(), fi.ModTime()}
				if d.IsDir() {
					st.size = 0
				}
				out[p] = st
			}
		}
		return nil
	})
	return out
}

// Paddock at rest writes nothing: the services this machine hosts, with
// their log on and the app's pages reading them, change no file in the
// data folder while nothing happens. The state the gateway saves every
// SaveEvery (shortened here) is written only when it changed.
func TestQuietAtRest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("HOME", home) // no sign-ins of this machine
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	gw, ad := freeAddr(t), freeAddr(t)
	cfg := `{"listen": "` + gw + `", "discover": false, "providers": [{"id":"antigravity","kind":"antigravity","disabled":true},{"id":"gemini-cli","kind":"gemini-cli","disabled":true}]}`
	if err := os.WriteFile(filepath.Join(home, "gateway.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	old := gateway.SaveEvery
	gateway.SaveEvery = 100 * time.Millisecond
	t.Cleanup(func() { gateway.SaveEvery = old })
	applog.Start(home)
	t.Cleanup(applog.Stop)
	s, err := Start(Options{Agentd: ad, Log: slog.New(applog.Handler())})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// and the Hub that serves the devices (no relay, no mDNS)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := hubserve.Start(ctx, hubserve.Options{Home: home, Listen: freeAddr(t), Agentd: ad, Gateway: gw, Log: slog.New(applog.Handler())}); err != nil {
		t.Fatal(err)
	}

	// what the app's pages read while open
	c := &http.Client{Timeout: 5 * time.Second}
	get := func() {
		for _, u := range []string{"http://" + ad + "/v1/sessions", "http://" + ad + "/v1/teams", "http://" + ad + "/v1/deliverables",
			"http://" + ad + "/v1/workflows/rules", "http://" + ad + "/v1/library", "http://" + gw + "/paddock/status",
			"http://" + gw + "/paddock/routes?day=" + time.Now().Format(time.DateOnly)} {
			if res, err := c.Get(u); err == nil {
				_, _ = io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
		}
	}

	// start-up writes what it needs; wait until it is done
	prev, still := scanFolder(home), 0
	for deadline := time.Now().Add(20 * time.Second); still < 6 && time.Now().Before(deadline); {
		time.Sleep(250 * time.Millisecond)
		get()
		cur := scanFolder(home)
		if equalStates(prev, cur) {
			still++
		} else {
			still = 0
		}
		prev = cur
	}
	applog.Flush()

	idle := 20 * time.Second
	if testing.Short() {
		idle = 5 * time.Second
	}
	start := scanFolder(home)
	prev = start
	changed := map[string]int{}
	for end := time.Now().Add(idle); time.Now().Before(end); {
		time.Sleep(250 * time.Millisecond)
		get()
		cur := scanFolder(home)
		for p, st := range cur {
			if prev[p] != st {
				changed[p]++
			}
		}
		prev = cur
	}
	applog.Flush()
	final := scanFolder(home)
	var grew int64
	for p, st := range final {
		if st != start[p] {
			grew += st.size - start[p].size
		}
	}
	var names []string
	for p, n := range changed {
		rel, _ := filepath.Rel(home, p)
		names = append(names, rel+" ×"+strconv.Itoa(n))
	}
	sort.Strings(names)
	t.Logf("%v at rest: %d files changed, %d bytes: %s", idle, len(changed), grew, strings.Join(names, ", "))
	// The budget: nothing. (A file named here writes at rest.)
	if len(changed) > 0 || grew > 0 {
		t.Errorf("the data folder changed at rest: %s (%d bytes)", strings.Join(names, ", "), grew)
	}
}

func equalStates(a, b map[string]fileState) bool {
	if len(a) != len(b) {
		return false
	}
	for p, st := range a {
		if b[p] != st {
			return false
		}
	}
	return true
}
