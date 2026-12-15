package client

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/agents"
	"paddock/internal/team"
)

// snapshotSample is GET /v1/snapshot as the Hub encodes it (version 1):
// agents' structs carry no json tags, so the keys are Go field names. A
// rename on either side fails here.
const snapshotSample = `{"version":1,"built":"2026-12-13T06:00:00Z",
 "projects":[{"ID":"p1","Name":"app","Repo":"/tmp/app"}],
 "tasks":[{"ID":"s1","Project":"p1","Title":"Fix the build","Lead":"s1","State":"needs_you","Step":2,"Of":5,"Since":"2026-12-13T05:00:00Z"}],
 "agents":[{"ID":"s1","Task":"s1","Project":"p1","Parent":"","Role":"lead","Life":"task","Name":"Fix the build",
   "Program":"claude","Model":"opus","Device":"mac","Dir":"/tmp/app","Worktree":"","Branch":"",
   "State":"needs_you","Waiting":2,"Background":1,"Doing":"Run go test","Since":"2026-12-13T05:00:00Z"}]}`

func TestSnapshotWire(t *testing.T) {
	var s Snapshot
	if err := json.Unmarshal([]byte(snapshotSample), &s); err != nil {
		t.Fatal(err)
	}
	if s.Version != 1 || len(s.Projects) != 1 || s.Projects[0].Repo != "/tmp/app" {
		t.Fatalf("snapshot %+v", s)
	}
	if tk := s.Tasks[0]; tk.State != agents.NeedsYou || tk.Step != 2 || tk.Of != 5 || tk.Lead != "s1" {
		t.Fatalf("task %+v", tk)
	}
	if a := s.Agents[0]; a.State != agents.NeedsYou || a.Waiting != 2 || a.Background != 1 || a.Role != agents.RoleLead || a.Doing != "Run go test" {
		t.Fatalf("agent %+v", a)
	}
	// and what the Hub itself encodes decodes the same
	want := team.Snapshot{Version: team.SnapshotVersion, Built: time.Now().UTC().Truncate(time.Second),
		Projects: s.Projects, Tasks: s.Tasks, Agents: s.Agents}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got Snapshot
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != want.Version || !got.Built.Equal(want.Built) || len(got.Agents) != 1 || got.Agents[0] != want.Agents[0] || got.Tasks[0] != want.Tasks[0] {
		t.Fatalf("Hub's encoding read back as %+v", got)
	}
}

// snapHub answers the workspace's reads for one solo conversation s1,
// idle on agentd with one approval pending; snapshot is what
// /v1/snapshot answers (status code and body).
func snapHub(t *testing.T, snapshot func() (int, string)) (*Live, *atomic.Int32) {
	var asked atomic.Int32
	hc := streamClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			w.Write([]byte(`[{"id":"claude","name":"Claude Code","installed":true}]`))
		case "/v1/sessions":
			w.Write([]byte(`[{"id":"s1","agent":"claude","status":"idle","dir":"/tmp/app","title":"Fix the build"}]`))
		case "/v1/approvals":
			w.Write([]byte(`[{"id":"ap1","session":"s1","type":"permission","title":"Run tests"}]`))
		case "/v1/nodes":
			w.Write([]byte(`[]`))
		case "/v1/snapshot":
			asked.Add(1)
			code, body := snapshot()
			w.WriteHeader(code)
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	hc.Timeout = time.Second
	l := NewLive(LiveOptions{Kind: "hub", Name: "Studio", Gateway: "http://hub", Agentd: "http://hub", HTTP: hc})
	t.Cleanup(func() { l.Close() })
	return l, &asked
}

func snapAgent(t *testing.T, w *Workspace, id string) Agent {
	t.Helper()
	for _, a := range w.Agents {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no agent %s in %+v", id, w.Agents)
	return Agent{}
}

// A Hub older than /v1/snapshot (404): the workspace derives the same
// states with internal/agents, and the Hub is not asked again each poll.
func TestOldHubWithoutSnapshot(t *testing.T) {
	l, asked := snapHub(t, func() (int, string) { return http.StatusNotFound, "404 page not found" })
	for range 2 {
		w, err := l.Workspace(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if w.Snapshot != nil {
			t.Fatal("a snapshot from a Hub without one")
		}
		a := snapAgent(t, w, "s1")
		if a.State != agents.NeedsYou || a.Waiting != 1 || a.Status != StatusIdle {
			t.Fatalf("s1 state %s waiting %d status %s", a.State, a.Waiting, a.Status)
		}
		if w.Counts.Waiting != 1 || w.Counts.NeedsYou != 1 {
			t.Fatalf("counts %+v", w.Counts)
		}
		if len(w.Tasks) != 1 || w.Tasks[0].State != agents.NeedsYou {
			t.Fatalf("tasks %+v", w.Tasks)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("asked for the snapshot %d times", n)
	}
}

// A Hub with a snapshot: its states win over the App's own reading, and a
// read that fails (500) keeps the last snapshot rather than flipping to
// the derivation.
func TestSnapshotStatesWin(t *testing.T) {
	var fail atomic.Bool
	body := `{"version":1,"agents":[{"ID":"s1","Task":"s1","Role":"lead","State":"running","Waiting":3}],
	  "tasks":[{"ID":"s1","Lead":"s1","State":"running"}]}`
	l, _ := snapHub(t, func() (int, string) {
		if fail.Load() {
			return http.StatusInternalServerError, "boom"
		}
		return http.StatusOK, body
	})
	for _, failing := range []bool{false, true} {
		fail.Store(failing)
		w, err := l.Workspace(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if w.Snapshot == nil {
			t.Fatalf("failing %v: no snapshot", failing)
		}
		a := snapAgent(t, w, "s1")
		if a.State != agents.Running || a.Waiting != 3 || a.Status != StatusIdle {
			t.Fatalf("failing %v: s1 state %s waiting %d status %s", failing, a.State, a.Waiting, a.Status)
		}
		if w.Counts.Waiting != 3 || w.Counts.NeedsYou != 1 || w.Tasks[0].State != agents.Running {
			t.Fatalf("failing %v: counts %+v task %+v", failing, w.Counts, w.Tasks[0])
		}
	}
}

// teamHub is a Hub with one team whose id (t_1) is not its store task's
// (k_1), led by s1, idle; teamStatus is the team row's status and
// snapshot what /v1/snapshot answers.
func teamHub(t *testing.T, teamStatus string, snapshot func() (int, string)) *Live {
	hc := streamClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			w.Write([]byte(`[{"id":"claude","name":"Claude Code","installed":true}]`))
		case "/v1/sessions":
			w.Write([]byte(`[{"id":"s1","agent":"claude","status":"idle","dir":"/tmp/app","title":"Lead"}]`))
		case "/v1/approvals", "/v1/nodes":
			w.Write([]byte(`[]`))
		case "/v1/teams":
			w.Write([]byte(`[{"id":"t_1","task":"k_1","name":"Ship it","template":"single","lead":"s1","status":"` + teamStatus + `","state":"idle",
			  "members":[{"id":"s1","team":"t_1","kind":"agent","role":"lead","agent":"claude","dir":"/tmp/app","status":"idle"}]}]`))
		case "/v1/snapshot":
			code, body := snapshot()
			w.WriteHeader(code)
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	hc.Timeout = time.Second
	l := NewLive(LiveOptions{Kind: "hub", Name: "Studio", Gateway: "http://hub", Agentd: "http://hub", HTTP: hc})
	t.Cleanup(func() { l.Close() })
	return l
}

func teamTask(t *testing.T, w *Workspace) Task {
	t.Helper()
	for _, tk := range w.Tasks {
		if tk.ID == "t_1" {
			return tk
		}
	}
	t.Fatalf("no team task t_1 in %+v", w.Tasks)
	return Task{}
}

// A team task: the App's Task carries the team id, the snapshot its store
// task's. The snapshot's state wins over what the App would derive (an
// idle lead, no report: idle).
func TestSnapshotTeamTaskWins(t *testing.T) {
	l := teamHub(t, "active", func() (int, string) {
		return http.StatusOK, `{"version":1,"agents":[{"ID":"s1","Task":"k_1","Role":"lead","State":"idle"}],
		  "tasks":[{"ID":"k_1","Lead":"s1","State":"done"}]}`
	})
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if tk := teamTask(t, w); tk.State != agents.Done || tk.Status != StatusDone {
		t.Fatalf("team task state %s status %s, want the snapshot's done", tk.State, tk.Status)
	}
	// matched by lead when the ids differ altogether
	l = teamHub(t, "active", func() (int, string) {
		return http.StatusOK, `{"version":1,"tasks":[{"ID":"other","Lead":"s1","State":"needs_you"}]}`
	})
	w, _ = l.Workspace(context.Background())
	if tk := teamTask(t, w); tk.State != agents.NeedsYou {
		t.Fatalf("by lead: team task state %s, want needs_you", tk.State)
	}
}

// An old Hub: a team task is done when the team's status says so, as the
// Hub reads it, whatever its lead reported.
func TestOldHubTeamDone(t *testing.T) {
	for status, want := range map[string]agents.State{"done": agents.Done, "active": agents.Idle} {
		l := teamHub(t, status, func() (int, string) { return http.StatusNotFound, "" })
		w, err := l.Workspace(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if tk := teamTask(t, w); tk.State != want {
			t.Errorf("team status %s: task state %s, want %s", status, tk.State, want)
		}
	}
}

// A snapshot is kept through failed reads, however old: a Hub that has
// snapshots gets its states from the last one, never worked out here
// (oldhub.go derives them only for a Hub without any).
func TestSnapshotKeptThroughFailures(t *testing.T) {
	var fail atomic.Bool
	body := `{"version":1,"agents":[{"ID":"s1","Task":"s1","Role":"lead","State":"running","Waiting":3}],
	  "tasks":[{"ID":"s1","Lead":"s1","State":"running"}]}`
	l, _ := snapHub(t, func() (int, string) {
		if fail.Load() {
			return http.StatusInternalServerError, "boom"
		}
		return http.StatusOK, body
	})
	if w, err := l.Workspace(context.Background()); err != nil || w.Snapshot == nil {
		t.Fatalf("first read: %v %v", err, w)
	}
	fail.Store(true)
	l.snapMu.Lock()
	l.snapAt = time.Now().Add(-snapMaxAge - time.Second)
	l.snapMu.Unlock()
	w, err := l.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if w.Snapshot == nil {
		t.Fatal("the last snapshot was dropped on a failed read")
	}
	if a := snapAgent(t, w, "s1"); a.State != agents.Running || a.Waiting != 3 {
		t.Fatalf("s1 state %s waiting %d, want the snapshot's running 3", a.State, a.Waiting)
	}
}

// The snapshot is reused until something wakes the watcher, a fetch in
// flight across a wake does not revalidate it, and it is never kept past
// snapMaxAge.
func TestSnapshotCache(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		body := `{"version":1,"agents":[{"ID":"s1","Task":"s1","Role":"lead","State":"running"}],"tasks":[{"ID":"s1","Lead":"s1","State":"running"}]}`
		l, asked := snapHub(t, func() (int, string) { return http.StatusOK, body })
		ctx := context.Background()
		for i := 0; i < 3; i++ {
			if _, err := l.Workspace(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if n := asked.Load(); n != 1 {
			t.Fatalf("fetched %d times within the cache window", n)
		}
		// wake kicks the watcher too, which reads the workspace itself: one
		// or two fetches follow, never none; once it settles, reads reuse.
		l.wake()
		l.Workspace(ctx)
		if n := asked.Load(); n < 2 {
			t.Fatalf("wake did not invalidate: %d fetches", n)
		}
		time.Sleep(300 * time.Millisecond)
		settled := asked.Load()
		l.Workspace(ctx)
		l.Workspace(ctx)
		if n := asked.Load(); n != settled {
			t.Fatalf("a fresh snapshot was fetched again: %d -> %d", settled, n)
		}
		l.snapMu.Lock()
		l.snapAt = time.Now().Add(-snapMaxAge - time.Second)
		l.snapMu.Unlock()
		l.Workspace(ctx)
		if n := asked.Load(); n <= settled {
			t.Fatalf("a stale snapshot was reused: %d fetches", n)
		}
	})
}

func TestSnapshotInFlightDoesNotRevalidate(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	body := `{"version":1,"agents":[],"tasks":[]}`
	l, asked := snapHub(t, func() (int, string) {
		if first.CompareAndSwap(false, true) {
			close(started)
			<-release
		}
		return http.StatusOK, body
	})
	done := make(chan struct{})
	go func() { l.readSnapshot(context.Background()); close(done) }()
	<-started
	l.invalidateSnapshot()
	close(release)
	<-done
	l.readSnapshot(context.Background())
	if n := asked.Load(); n != 2 {
		t.Fatalf("an in-flight fetch revalidated the cache: %d fetches", n)
	}
}
