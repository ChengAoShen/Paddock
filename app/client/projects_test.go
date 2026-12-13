package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// fakeProjectsHub is a Hub with one project per way of deleting one, as
// a real Hub's answers read: its session index keeps every session, its
// records say which are archived or deleted, a team keeps its record when
// its launch failed or its conversations were purged.
type fakeProjectsHub struct {
	mu      sync.Mutex
	hidden  map[string]bool   // archived or deleted (the records)
	status  map[string]string // by session
	stopped []string
}

func (h *fakeProjectsHub) serve(t *testing.T) *httptest.Server {
	h.status = map[string]string{"sa": "idle", "sd": "idle", "sg": "stopped", "sw": "waiting", "sk": "idle", "sk2": "running", "sx": "stopped"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"codex","name":"Codex","icon":"codex","installed":true}]`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		s := func(id, repo string, gone bool) map[string]any {
			return map[string]any{"id": id, "agent": "codex", "dir": repo, "status": h.status[id], "dir_gone": gone, "disk_away": repo == "/p/away",
				"created": "2026-12-06T10:00:00Z", "updated": "2026-12-06T10:05:00Z"}
		}
		json.NewEncoder(w).Encode([]map[string]any{
			s("sa", "/p/archived", false), // its conversation archived
			s("sd", "/p/deleted", false),  // deleted (kept 30 days)
			s("sg", "/p/gone", true),      // its folder deleted, nothing at work
			s("sw", "/p/gonebusy", true),  // its folder deleted, an agent waits
			s("sk", "/p/keep", false),
			s("sk2", "/p/keep", false),
			s("sx", "/p/away", false), // its disk not connected, stopped
		})
	})
	mux.HandleFunc("GET /v1/conversations/hidden", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		ids := []string{}
		for id := range h.hidden {
			ids = append(ids, id)
		}
		json.NewEncoder(w).Encode(map[string]any{"ids": ids})
	})
	mux.HandleFunc("GET /v1/teams", func(w http.ResponseWriter, r *http.Request) {
		// A failed launch and a team whose conversations were purged: no
		// members, named after the folder.
		fmt.Fprint(w, `[{"id":"t_failed","name":"Textus","template":"single","status":"active","state":"idle","members":[],"task_info":{"id":"k1","title":"Textus"}},
			{"id":"t_purged","name":"purged","lead":"sp","template":"single","status":"active","state":"idle","members":[]}]`)
	})
	mux.HandleFunc("POST /v1/conversations/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.hidden[r.PathValue("id")] = true
		fmt.Fprint(w, `{}`)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.stopped = append(h.stopped, r.PathValue("id"))
		h.status[r.PathValue("id")] = "stopped"
		fmt.Fprint(w, `{}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func projectNames(w *Workspace) []string {
	var out []string
	for _, p := range w.Projects {
		n := p.Name
		if p.Gone {
			n += " (gone)"
		}
		if p.Away {
			n += " (away)"
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Every way a project is deleted takes it off the lists, on a fresh
// client too (another device, or after the Hub restarts): what is left
// of it on the Hub brings it back nowhere.
func TestProjectsGoneEveryWay(t *testing.T) {
	h := &fakeProjectsHub{hidden: map[string]bool{"sa": true, "sd": true}}
	srv := h.serve(t)
	ctx := context.Background()
	open := func() *Live {
		l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
		t.Cleanup(func() { l.Close() })
		return l
	}
	l := open()
	w, err := l.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := projectNames(w); !slices.Equal(got, []string{"away (away)", "gonebusy (gone)", "keep"}) {
		t.Fatalf("projects %v", got)
	}
	for _, x := range w.Tasks {
		if x.ProjectID == "" || x.Title == "Textus" || x.Title == "purged" {
			t.Fatalf("a team with nothing to show is listed: %+v", x)
		}
	}
	for _, a := range w.Agents {
		if a.ID == "sg" || a.ID == "sa" || a.ID == "sd" {
			t.Fatalf("%s is on the board", a.ID)
		}
	}

	// Remove from list: what works is stopped, every conversation archived.
	var keep string
	for _, p := range w.Projects {
		if p.Name == "keep" {
			keep = p.ID
		}
	}
	ids, working := ProjectConversations(w, keep)
	if len(ids) != 2 || working != 1 {
		t.Fatalf("keep's conversations %v, %d at work", ids, working)
	}
	if err := RemoveProject(ctx, l, keep); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.stopped, []string{"sk2"}) || !h.hidden["sk"] || !h.hidden["sk2"] {
		t.Fatalf("stopped %v, hidden %v", h.stopped, h.hidden)
	}
	for _, l := range []*Live{l, open()} { // this device at once, and another
		w, err := l.Workspace(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := projectNames(w); !slices.Equal(got, []string{"away (away)", "gonebusy (gone)"}) {
			t.Fatalf("after remove: %v", got)
		}
	}

	// The waiting agent in the folder that is gone stops: the project goes.
	h.mu.Lock()
	h.status["sw"] = "stopped"
	h.mu.Unlock()
	w, _ = open().Workspace(ctx)
	// The project on the disk that is not connected stays, with its
	// conversation, whatever its agents do.
	if got := projectNames(w); !slices.Equal(got, []string{"away (away)"}) || len(w.Agents) != 1 || !w.Projects[0].NoNewWork() {
		t.Fatalf("left: %v %+v", got, w.Agents)
	}
	h.hidden["sx"] = true // removed from the list
	w, _ = open().Workspace(ctx)
	if len(w.Projects) != 0 || len(w.Tasks) != 0 || len(w.Agents) != 0 {
		t.Fatalf("left: %v %+v %+v", projectNames(w), w.Tasks, w.Agents)
	}
}

// The sample keeps the same rule: a project whose conversations are all
// archived leaves the list; a project marked gone says so.
func TestMockProjectsFollowArchive(t *testing.T) {
	m := NewMock(false)
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	if len(w.Projects) < 2 {
		t.Fatalf("sample projects %v", projectNames(w))
	}
	p := w.Projects[0]
	n := len(w.Projects)
	if err := RemoveProject(ctx, m, p.ID); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	if len(w.Projects) != n-1 || slices.ContainsFunc(w.Projects, func(x Project) bool { return x.ID == p.ID }) {
		t.Fatalf("after remove: %v", projectNames(w))
	}
	rows, err := m.List(ctx, ConvFilter{Archived: "only"}, "")
	if err != nil || len(rows) == 0 {
		t.Fatalf("archived rows %d, %v: the archive must keep them", len(rows), err)
	}
	m.SetProjectFolder(w.Projects[0].ID, "gone")
	w, _ = m.Workspace(ctx)
	if !w.Projects[0].Gone {
		t.Fatal("gone mark lost")
	}
}

// The Hub marks a session's project gone by its repository's folder, not
// its worktree's: a repository with removed worktrees stays on the lists
// while idle; one whose folder was deleted leaves them once nothing in it
// is at work.
func TestGoneIdleByRepository(t *testing.T) {
	const repo, wt = "/p/repo", "/p/repo/.paddock/worktrees/abc"
	kept := []AgentdMeta{
		{ID: "main", Dir: repo, Status: "stopped"},
		{ID: "merged", Dir: wt, Repo: repo, Checkout: repo, Worktree: wt, Status: "stopped"},
		{ID: "mate", Dir: "/p/repo/.paddock/worktrees/def", Checkout: repo, Status: "idle"},
	}
	if g := goneIdle(kept); len(g) != 0 {
		t.Fatalf("worktrees removed, repository there: hidden %v", g)
	}
	gone := []AgentdMeta{
		{ID: "a", Dir: "/p/old", DirGone: true, Status: "stopped"},
		{ID: "b", Dir: "/p/old/.paddock/worktrees/x", Repo: "/p/old", DirGone: true, Status: "idle"},
	}
	if g := goneIdle(gone); !g["a"] || !g["b"] {
		t.Fatalf("repository deleted, idle: hidden %v", g)
	}
	gone[1].Status = "running"
	if g := goneIdle(gone); len(g) != 0 {
		t.Fatalf("repository deleted, one at work: hidden %v", g)
	}
}
