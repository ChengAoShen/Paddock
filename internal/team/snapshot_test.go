package team

import (
	"fmt"
	"net/http"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// GET /v1/snapshot: a finished single-agent team is one task with its lead,
// every state from internal/agents, and the team's legacy state agrees.
func TestSnapshotTeam(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Snap", Description: acptest.Script(acptest.Step{Say: "ok"}), Dir: t.TempDir(),
		Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 1)

	var snap Snapshot
	e.get(t, "/v1/snapshot", &snap)
	if snap.Version != SnapshotVersion {
		t.Fatalf("version %d", snap.Version)
	}
	var lead *agents.Agent
	for i := range snap.Agents {
		if snap.Agents[i].ID == ts.Lead {
			lead = &snap.Agents[i]
		}
	}
	if lead == nil {
		t.Fatalf("lead %s not in snapshot: %+v", ts.Lead, snap.Agents)
	}
	if lead.Role != agents.RoleLead || lead.State != agents.Idle {
		t.Errorf("lead = %s/%s, want lead/idle", lead.Role, lead.State)
	}
	var task *agents.Task
	for i := range snap.Tasks {
		if snap.Tasks[i].Lead == ts.Lead {
			task = &snap.Tasks[i]
		}
	}
	if task == nil {
		t.Fatalf("no task led by %s: %+v", ts.Lead, snap.Tasks)
	}
	if task.State != agents.Idle && task.State != agents.Done {
		t.Errorf("task state %s", task.State)
	}
	var now TeamStatus
	e.get(t, "/v1/teams/"+ts.ID, &now)
	if now.State != "idle" && now.State != "done" {
		t.Errorf("TeamStatus.State = %q", now.State)
	}
}

// teamState keeps the board's words (working, waiting, attention, done,
// idle). Behavior changes against team_status.go before B2 are the
// contradictions chosen in B1: 矛盾 5, 8 and helpers/background counting.
func TestTeamStateLegacyWords(t *testing.T) {
	ag := func(r agents.Role, s agents.State) agents.Agent { return agents.Agent{Role: r, State: s} }
	cases := []struct {
		name          string
		members       []agents.Agent
		done, waiting bool
		want          string
	}{
		{"approval", []agents.Agent{{Role: agents.RoleLead, State: agents.NeedsYou, Waiting: 1}}, false, true, "waiting"},
		{"blocked report", []agents.Agent{ag(agents.RoleLead, agents.NeedsYou)}, false, false, "attention"},
		{"error", []agents.Agent{ag(agents.RoleLead, agents.Error)}, false, false, "attention"},
		{"running", []agents.Agent{ag(agents.RoleLead, agents.Running)}, false, false, "working"},
		{"starting", []agents.Agent{ag(agents.RoleLead, agents.Starting)}, false, false, "working"},
		{"lead done", []agents.Agent{ag(agents.RoleLead, agents.Idle)}, true, false, "done"},
		{"idle", []agents.Agent{ag(agents.RoleLead, agents.Idle)}, false, false, "idle"},
		{"all stopped", []agents.Agent{ag(agents.RoleLead, agents.Stopped)}, false, false, "idle"},
		// 矛盾 8: a member needing you outranks the lead's done (was: done).
		{"矛盾8 needs before done", []agents.Agent{ag(agents.RoleLead, agents.Idle), {Role: agents.RoleWorker, State: agents.NeedsYou, Waiting: 1}}, true, true, "waiting"},
		// 矛盾 3: idle with background tasks is working (was: idle).
		{"矛盾3 background", []agents.Agent{{Role: agents.RoleLead, State: agents.Idle, Background: 1}}, false, false, "working"},
	}
	for _, c := range cases {
		if got := teamState(c.members, c.done, c.waiting); got != c.want {
			t.Errorf("%s: teamState = %q, want %q", c.name, got, c.want)
		}
	}
}

// 矛盾 19: TeamStatus.State counts members only, as before B2. A team whose
// lead reported done stays "done" with a failed and a stuck "running"
// sub-agent row (such rows never go away).
func TestTeamStatusIgnoresSubagents(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Subs", Description: acptest.Script(acptest.Step{Say: "ok"}), Dir: t.TempDir(),
		Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 1)
	for id, st := range map[string]string{"sub-failed": "error", "sub-stuck": "running"} {
		if err := e.h.db.PutSession(store.Session{ID: ts.Lead + ":" + id, Team: ts.ID, Parent: ts.Lead, Kind: store.KindSubagent, Status: st}); err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		t.Helper()
		var out TeamStatus
		e.get(t, "/v1/teams/"+ts.ID, &out)
		return out.State
	}
	if got := state(); got != "idle" {
		t.Errorf("idle lead with sub-agent rows: state %q, want idle", got)
	}
	if _, err := e.h.db.UpdateTeam(ts.ID, func(x *store.Team) { x.Status = "done" }); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != "done" {
		t.Errorf("lead reported done: state %q, want done", got)
	}
}

// 矛盾 3, decided 2026-12-12: idle with background tasks is working only
// while the program runs (agents.ProcessAlive). A session that exited but
// still lists a stale running task does not make its team working.
func TestSnapshotBackgroundNeedsLiveProgram(t *testing.T) {
	lead := store.Session{ID: "lead", Team: "t1", Kind: store.KindAgent, Role: "lead"}
	for _, c := range []struct {
		status string
		bg     int
		want   string
	}{
		{agentd.StatusIdle, 1, "working"},
		{agentd.StatusIdle, 0, "idle"},
		{agentd.StatusExited, 1, "idle"},
		{agentd.StatusStopped, 2, "idle"},
		{agentd.StatusError, 1, "attention"},
	} {
		src := sources{metas: map[string]*agentd.Meta{"lead": {ID: "lead", Status: c.status, Background: c.bg}}, approvals: map[string]int{}}
		a := src.agentOf(lead, "t1", "")
		if agents.ProcessAlive(c.status) != (a.Background == c.bg) && c.bg > 0 {
			t.Errorf("%s with %d background: Agent.Background = %d", c.status, c.bg, a.Background)
		}
		if got := teamState([]agents.Agent{a}, false, false); got != c.want {
			t.Errorf("%s with %d background: team %q, want %q", c.status, c.bg, got, c.want)
		}
		task := agents.TaskState([]agents.Agent{a}, false, false)
		if (task == agents.Running) != (c.want == "working") {
			t.Errorf("%s with %d background: task %s", c.status, c.bg, task)
		}
	}
}

// snapEnv is a Hub with store rows only (no agentd sessions): a project, a
// team on a task in it with a lead, a worker and sub-agents, and a solo
// conversation in the project's repository.
func snapEnv(t *testing.T) (*env, store.Project, store.Team) {
	t.Helper()
	e := newEnv(t)
	p, err := e.h.db.ProjectFor("/repo/snap")
	if err != nil {
		t.Fatal(err)
	}
	task, _ := e.h.db.CreateTask(store.Task{Project: p.ID, Title: "Snap task"})
	team, _ := e.h.db.CreateTeam(store.Team{Task: task.ID, Name: "Snap", Lead: "lead"})
	for _, x := range []store.Session{
		{ID: "lead", Team: team.ID, Kind: store.KindAgent, Role: "lead", Status: "idle"},
		{ID: "worker", Team: team.ID, Parent: "lead", Kind: store.KindAgent, Role: "worker", Status: "idle",
			ReportStatus: "done", ReportSummary: "Wrote the parser\nand its tests"},
		{ID: "lead:sub-stuck", Team: team.ID, Parent: "lead", Kind: store.KindSubagent, Status: "running"},
		{ID: "lead:sub-failed", Team: team.ID, Parent: "lead", Kind: store.KindSubagent, Status: "failed"},
		{ID: "solo", Kind: store.KindAgent, Repo: "/repo/snap", Dir: "/repo/snap", Status: "idle", Title: "Solo"},
		{ID: "gone", Kind: store.KindAgent, Status: "idle", Title: "Archived"},
		{ID: "binned", Team: team.ID, Parent: "lead", Kind: store.KindAgent, Role: "worker", Status: "error"},
	} {
		if err := e.h.db.PutSession(x); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.h.db.SetArchived([]string{"gone"}, true); err != nil {
		t.Fatal(err)
	}
	if err := e.h.db.SoftDelete([]string{"binned"}); err != nil {
		t.Fatal(err)
	}
	return e, p, team
}

func snapTask(snap Snapshot, id string) *agents.Task {
	for i := range snap.Tasks {
		if snap.Tasks[i].ID == id {
			return &snap.Tasks[i]
		}
	}
	return nil
}

func snapAgent(snap Snapshot, id string) *agents.Agent {
	for i := range snap.Agents {
		if snap.Agents[i].ID == id {
			return &snap.Agents[i]
		}
	}
	return nil
}

// The snapshot's gaps filled: archived and deleted rows left out; a solo
// conversation's project; Doing; Step/Of from the lead's plan or the team's
// workflow run; sub-agents never move a task (矛盾 19); a member that failed
// does not outrank the lead's done, a member's items do (矛盾 8).
func TestSnapshotFields(t *testing.T) {
	e, p, team := snapEnv(t)
	snap := e.h.Snapshot()
	for _, id := range []string{"gone", "binned"} {
		if snapAgent(snap, id) != nil || snapTask(snap, id) != nil {
			t.Errorf("hidden %s in the snapshot", id)
		}
	}
	task := snapTask(snap, team.Task)
	if task == nil {
		t.Fatalf("no task %s: %+v", team.Task, snap.Tasks)
	}
	if task.Project != p.ID {
		t.Errorf("team task project %q, want %q", task.Project, p.ID)
	}
	// 矛盾 19: a sub-agent stuck running and one failed leave the task idle
	if task.State != agents.Idle {
		t.Errorf("team task with sub-agent rows: %s, want idle", task.State)
	}
	solo := snapTask(snap, "solo")
	if solo == nil || solo.Project != p.ID {
		t.Errorf("solo task %+v, want project %s", solo, p.ID)
	}
	if a := snapAgent(snap, "solo"); a == nil || a.Project != p.ID {
		t.Errorf("solo agent %+v, want project %s", a, p.ID)
	}
	if w := snapAgent(snap, "worker"); w == nil || w.Doing != "Wrote the parser" {
		t.Errorf("worker Doing %+v", w)
	}
	stepNow.Store(busKey{e.h, "worker"}, "Edit parser.go")
	if w := snapAgent(e.h.Snapshot(), "worker"); w == nil || w.Doing != "Edit parser.go" {
		t.Errorf("worker Doing with a tool call %+v", w)
	}

	// Step/Of: the lead's plan, then a live workflow run over it.
	planNow.Store(busKey{e.h, "solo"}, [2]int{1, 3})
	planNow.Store(busKey{e.h, "lead"}, [2]int{2, 5})
	snap = e.h.Snapshot()
	if s := snapTask(snap, "solo"); s.Step != 1 || s.Of != 3 {
		t.Errorf("solo step %d/%d, want 1/3", s.Step, s.Of)
	}
	if s := snapTask(snap, team.Task); s.Step != 2 || s.Of != 5 {
		t.Errorf("team plan step %d/%d, want 2/5", s.Step, s.Of)
	}
	e.h.SetProgress(func() map[string][2]int { return map[string][2]int{team.ID: {3, 4}} })
	if s := snapTask(e.h.Snapshot(), team.Task); s.Step != 3 || s.Of != 4 {
		t.Errorf("team run step %d/%d, want 3/4", s.Step, s.Of)
	}

	// 矛盾 8: the lead reported done; a worker that crashed stays out of it.
	if _, err := e.h.db.UpdateTeam(team.ID, func(x *store.Team) { x.Status = "done" }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.db.UpdateSession("worker", func(x *store.Session) { x.Status = "error" }); err != nil {
		t.Fatal(err)
	}
	if s := snapTask(e.h.Snapshot(), team.Task); s.State != agents.Done {
		t.Errorf("done team with a crashed worker: %s, want done", s.State)
	}
	var ts TeamStatus
	e.get(t, "/v1/teams/"+team.ID, &ts)
	if ts.State != "done" {
		t.Errorf("TeamStatus of a done team with a crashed worker: %q, want done", ts.State)
	}
}

// GET /v1/snapshot is guarded like GET /v1/teams: agentd answers only this
// machine (a browser origin elsewhere is refused), and a paired device
// reads it with view permission (remote.AgentdPolicy, policy_test.go).
func TestSnapshotLocalOnly(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/v1/teams", "/v1/snapshot"} {
		for _, c := range []struct {
			origin string
			want   int
		}{{"", http.StatusOK}, {"http://127.0.0.1:9", http.StatusOK}, {"https://evil.example", http.StatusForbidden}} {
			req, _ := http.NewRequest("GET", e.api.URL+path, nil)
			if c.origin != "" {
				req.Header.Set("Origin", c.origin)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != c.want {
				t.Errorf("GET %s from origin %q: %d, want %d", path, c.origin, res.StatusCode, c.want)
			}
		}
		// a foreign Host (DNS rebinding) is refused too
		req, _ := http.NewRequest("GET", e.api.URL+path, nil)
		req.Host = "evil.example"
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s with a foreign Host: %d", path, res.StatusCode)
		}
	}
}

// countStore counts the store reads of a snapshot build.
type countStore struct {
	*store.Store
	n int
}

func (c *countStore) Hidden() ([]string, error)          { c.n++; return c.Store.Hidden() }
func (c *countStore) Projects() ([]store.Project, error) { c.n++; return c.Store.Projects() }
func (c *countStore) Tasks(p string) ([]store.Task, error) {
	c.n++
	return c.Store.Tasks(p)
}
func (c *countStore) KVPrefix(p string) ([][2]string, error) { c.n++; return c.Store.KVPrefix(p) }
func (c *countStore) SessionProjects() (map[string]string, error) {
	c.n++
	return c.Store.SessionProjects()
}
func (c *countStore) Sessions() ([]store.Session, error) { c.n++; return c.Store.Sessions() }
func (c *countStore) Teams() ([]store.Team, error)       { c.n++; return c.Store.Teams() }

// benchTeams adds n teams of a lead, two workers and two sub-agents.
func benchTeams(tb testing.TB, e *env, from, n int) {
	tb.Helper()
	p, _ := e.h.db.ProjectFor("/repo/bench")
	for i := from; i < from+n; i++ {
		task, _ := e.h.db.CreateTask(store.Task{Project: p.ID, Title: fmt.Sprint("task ", i)})
		lead := fmt.Sprintf("t%d-lead", i)
		team, _ := e.h.db.CreateTeam(store.Team{Task: task.ID, Lead: lead})
		rows := []store.Session{{ID: lead, Team: team.ID, Role: "lead", Status: "idle"}}
		for j := range 2 {
			rows = append(rows, store.Session{ID: fmt.Sprintf("t%d-w%d", i, j), Team: team.ID, Parent: lead, Role: "worker", Status: "running"},
				store.Session{ID: fmt.Sprintf("%s:sub%d", lead, j), Team: team.ID, Parent: lead, Kind: store.KindSubagent, Status: "completed"})
		}
		for _, x := range rows {
			if err := e.h.db.PutSession(x); err != nil {
				tb.Fatal(err)
			}
		}
	}
}

// A snapshot reads the store with the same number of queries for 1 team
// and for 20: it never asks per team or per session.
func TestSnapshotQueries(t *testing.T) {
	e := newEnv(t)
	count := func(teams int) int {
		c := &countStore{Store: e.h.db}
		if s := e.h.buildSnapshot(c); len(s.Tasks) != teams {
			t.Fatalf("%d tasks, want %d", len(s.Tasks), teams)
		}
		return c.n
	}
	benchTeams(t, e, 0, 1)
	one := count(1)
	benchTeams(t, e, 1, 19)
	if twenty := count(20); twenty != one || one != 7 {
		t.Errorf("store queries: %d for 1 team, %d for 20 (want 7 both)", one, twenty)
	}
}

// BenchmarkSnapshot builds the snapshot over 1 and 20 teams (the record
// of TestSnapshotQueries' fixed query count).
func BenchmarkSnapshot(b *testing.B) {
	for _, n := range []int{1, 20} {
		b.Run(fmt.Sprintf("teams=%d", n), func(b *testing.B) {
			e := newEnv(b)
			benchTeams(b, e, 0, n)
			b.ResetTimer()
			for b.Loop() {
				if s := e.h.Snapshot(); len(s.Tasks) != n {
					b.Fatalf("%d tasks", len(s.Tasks))
				}
			}
		})
	}
}
