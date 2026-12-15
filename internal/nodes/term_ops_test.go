//go:build unix

package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/nodes/sshtest"
	"paddock/internal/store"
	"paddock/internal/team"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// originRepo makes a bare repository with one commit, standing in for a
// project's remote.
func originRepo(t *testing.T, name string) string {
	t.Helper()
	work := filepath.Join(settledDir(t), name)
	os.MkdirAll(work, 0o755)
	gitIn(t, work, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(work, "README.md"), []byte("# "+name+"\n"), 0o644)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-q", "-m", "init")
	bare := filepath.Join(settledDir(t), name+".git")
	gitIn(t, work, "clone", "-q", "--bare", work, bare)
	return bare
}

func cloneTo(t *testing.T, origin, dest string) string {
	t.Helper()
	gitIn(t, filepath.Dir(origin), "clone", "-q", origin, dest)
	real, _ := filepath.EvalSymlinks(dest)
	return real
}

type termOutput struct {
	mu   sync.Mutex
	b    strings.Builder
	done chan struct{}
}

func readTerm(tc *agentd.TermConn) *termOutput {
	o := &termOutput{done: make(chan struct{})}
	go func() {
		defer close(o.done)
		buf := make([]byte, 4096)
		for {
			n, err := tc.Read(buf)
			o.mu.Lock()
			o.b.Write(buf[:n])
			o.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return o
}

func (o *termOutput) wait(t *testing.T, want string) {
	t.Helper()
	waitFor(t, "terminal output "+want, func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return strings.Contains(o.b.String(), want)
	})
}

func turnDone(t *testing.T, hub *hubEnv, id string, prompt string) string {
	t.Helper()
	ctx := context.Background()
	before := lastEventSeq(hub, id)
	if err := hub.m.Prompt(ctx, id, agentd.PromptRequest{Text: prompt}); err != nil {
		t.Fatal(err)
	}
	ch, err := hub.m.Events(ctx, id, before)
	if err != nil {
		t.Fatal(err)
	}
	return runTurn(t, ch, func(a agentd.Approval) { _ = hub.m.Answer(ctx, a.ID, "allow") })
}

func lastEventSeq(hub *hubEnv, id string) int64 {
	evs, _ := hub.m.SessionStore().ReadEvents(id, 0)
	if len(evs) == 0 {
		return 0
	}
	return evs[len(evs)-1].Seq
}

func waitHubStatus(t *testing.T, hub *hubEnv, id, status string) agentd.Meta {
	t.Helper()
	var meta agentd.Meta
	waitFor(t, id+" "+status, func() bool {
		meta, _ = hub.m.Session(id)
		return meta.Status == status
	})
	return meta
}

// TestNodeTerminalsAndOps works with a session that runs on an SSH node,
// all from the Hub: its shell and terminal mode through the Hub's API,
// the model requests' session header namespaced, fork / rewind / handoff
// / merge running on the node, and project checkouts per device (found,
// recorded, cloned where a task is placed without one).
func TestNodeTerminalsAndOps(t *testing.T) {
	nodeCheckouts, hubCheckouts := settledDir(t), settledDir(t)
	node := startNodeWith(t, func(o *agentd.Options) {
		o.Shell, o.CheckoutDir = "/bin/sh", nodeCheckouts
		a, _ := o.Registry.Get("fake")
		// The fake agent's "interface": prints how it was started, then
		// echoes what is typed.
		a.TUI = &agentd.TUI{Command: "/bin/sh", Args: []string{"-c", `echo "FAKETUI $*"; exec cat`, "tui"},
			Resume: []string{"--resume", "{session}"}}
		o.Registry.Add(a)
	})
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir := sshSetup(t, "Work-Station", srv, priv)
	hub := startHubWith(t, dir, node.port(), func(o *agentd.Options) { o.CheckoutDir = hubCheckouts })
	ctx := context.Background()
	_, err = hub.h.AddSSHPassword(ctx, "Work-Station", "", "", "")
	var uh *UnknownHostError
	if !errors.As(err, &uh) {
		t.Fatalf("want unknown host first: %v", err)
	}
	if _, err := hub.h.AddSSHPassword(ctx, "Work-Station", "", uh.Fingerprint, ""); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(hub.m.Handler())
	defer api.Close()
	hubAPI := &agentd.Remote{Base: api.URL, HTTP: api.Client()}

	// The project, checked out on the node; a team led from there.
	origin := originRepo(t, "proj")
	nodeRepo := cloneTo(t, origin, filepath.Join(node.home, "src", "proj"))
	ts, err := hub.team.CreateTeam(ctx, team.CreateTeamRequest{Title: "node work", Description: "say hi", Template: team.TemplateSingle,
		Lead: team.MemberSpec{Agent: "fake", Device: "work-station", Dir: nodeRepo}, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	id := ts.Lead
	if !strings.HasPrefix(id, "work-station_") {
		t.Fatalf("lead %s not on the node", id)
	}
	ch, _ := hub.m.Events(ctx, id, 0)
	runTurn(t, ch, func(agentd.Approval) {})
	turnDone(t, hub, id, acptest.Script(acptest.Step{Write: "hello.txt", Content: "hi from the node\n"}))
	turnDone(t, hub, id, "second turn")
	meta, _ := hub.m.Session(id)
	if meta.Checkout != nodeRepo || meta.Remote != origin || meta.Worktree == "" {
		t.Fatalf("meta %+v", meta)
	}
	if _, err := os.Stat(filepath.Join(meta.Worktree, "hello.txt")); err != nil {
		t.Fatal(err)
	}

	// Model requests from the node carry the Hub's session id.
	req, _ := http.NewRequest("GET", "http://"+node.gw+"/v1/models", nil)
	req.Header.Set("X-Paddock-Session", strings.TrimPrefix(id, "work-station_"))
	if res, err := http.DefaultClient.Do(req); err == nil {
		res.Body.Close()
	}
	if !hub.gw.saw("session " + id) {
		t.Fatalf("gateway saw %v, want session %s", hub.gw.seen, id)
	}

	// The checkout on the node is recorded for the project.
	db := hub.team.Store()
	var project string
	waitFor(t, "node checkout recorded", func() bool {
		cs, _ := db.Checkouts("")
		for _, c := range cs {
			if c.Device == "work-station" && c.Path == nodeRepo && c.Remote == origin {
				project = c.Project
				return true
			}
		}
		return false
	})

	// A shell on the node, through the Hub.
	tc, err := agentd.DialTerminal(ctx, hubAPI, agentd.TermOpen{Session: id, Name: "shell", Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	if tc.Info().Session != id {
		t.Fatalf("terminal session %q", tc.Info().Session)
	}
	out := readTerm(tc)
	tc.Write([]byte("stty size; pwd; echo node-$((6*7))\n"))
	out.wait(t, "30 100")
	out.wait(t, "node-42")
	out.wait(t, filepath.Base(meta.Worktree))
	if list, err := hub.m.Terminals(ctx, id); err != nil || len(list) != 1 || list[0].Session != id || list[0].Viewers != 1 {
		t.Fatalf("terminals %+v %v", list, err)
	}
	if err := hub.m.KillTerminal(ctx, id, "shell"); err != nil {
		t.Fatal(err)
	}
	<-out.done

	// Terminal mode on the node, and back.
	acp := meta.ACPSession
	got, err := hub.m.SetView(ctx, id, agentd.ViewRequest{View: agentd.ViewTerminal, Cols: 90, Rows: 20})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != agentd.StatusTerminal || got.ID != id || got.Node != "work-station" {
		t.Fatalf("terminal mode %+v", got)
	}
	tc, err = agentd.DialTerminal(ctx, hubAPI, agentd.TermOpen{Session: id, NoCreate: true})
	if err != nil {
		t.Fatal(err)
	}
	out = readTerm(tc)
	out.wait(t, "FAKETUI --resume "+acp)
	tc.Write([]byte("typed in the interface\n"))
	out.wait(t, "typed in the interface")
	before := lastEventSeq(hub, id)
	if _, err := hub.m.SetView(ctx, id, agentd.ViewRequest{View: agentd.ViewConversation}); err != nil {
		t.Fatal(err)
	}
	<-out.done
	waitFor(t, "agent back over ACP", func() bool {
		evs, _ := hub.m.SessionStore().ReadEvents(id, before)
		for _, e := range evs {
			if e.Kind == agentd.EventReady {
				return true
			}
		}
		return false
	})
	waitHubStatus(t, hub, id, agentd.StatusIdle)

	// Conversation operations, on the node.
	hub.team.Flush()
	hist, err := db.History(id)
	if err != nil || len(hist) < 4 {
		t.Fatalf("history %d %v", len(hist), err)
	}
	var writeTurn store.Message
	for _, m := range hist {
		if m.Role == "user" && strings.Contains(m.Text(), "hello.txt") {
			writeTurn = m
		}
	}
	if writeTurn.ID == "" {
		t.Fatalf("no write turn in %+v", hist)
	}
	fork, err := hub.team.Fork(ctx, id, team.ForkRequest{Message: writeTurn.ID, Prompt: "forked"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fork.Session, "work-station_") || fork.Worktree == "" {
		t.Fatalf("fork %+v", fork)
	}
	if _, err := os.Stat(fork.Worktree); err != nil {
		t.Fatalf("fork worktree on the node: %v", err)
	}
	// Forked at the user message that wrote hello.txt: the files from before it.
	if _, err := os.Stat(filepath.Join(fork.Worktree, "hello.txt")); err == nil {
		t.Fatal("fork has the files from after its branch point")
	}
	if _, err := node.m.Session(strings.TrimPrefix(fork.Session, "work-station_")); err != nil {
		t.Fatalf("fork not on the node: %v", err)
	}

	rw, err := hub.team.Rewind(ctx, id, team.RewindRequest{Message: writeTurn.ID})
	if err != nil {
		t.Fatal(err)
	}
	if rw.Restored == 0 {
		t.Fatalf("rewind restored nothing: %+v", rw)
	}
	if _, err := os.Stat(filepath.Join(meta.Worktree, "hello.txt")); err == nil {
		t.Fatal("rewind left hello.txt on the node")
	}

	waitHubStatus(t, hub, fork.Session, agentd.StatusIdle)
	mg, err := hub.team.Merge(ctx, team.MergeRequest{Sessions: []string{id, fork.Session}, Agent: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(mg.Session, "work-station_") {
		t.Fatalf("merger not on the node: %+v", mg)
	}

	ho, err := hub.team.Handoff(ctx, fork.Session, team.HandoffRequest{Agent: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ho.Session, "work-station_") || ho.Mode != "load" {
		t.Fatalf("handoff %+v", ho)
	}

	// Delegating from the node lead to the Hub: no checkout there yet, so
	// the project is cloned from its origin and recorded.
	res, err := http.Post(api.URL+"/v1/teams/"+ts.ID+"/delegate", "application/json",
		strings.NewReader(`{"task":"help on the hub","agent":"fake","device":"local","name":"helper"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	var started struct {
		Session string `json:"session"`
	}
	if res.StatusCode != 200 || json.Unmarshal(body, &started) != nil || started.Session == "" {
		t.Fatalf("delegate: %s %s", res.Status, body)
	}
	helper, _ := hub.m.Session(started.Session)
	hubClone := filepath.Join(hubCheckouts, "proj")
	if helper.Node != "" || !sameDir(helper.Checkout, hubClone) {
		t.Fatalf("helper %+v, want a checkout in %s", helper, hubClone)
	}
	if c, err := db.Checkout(project, "local"); err != nil || !sameDir(c.Path, hubClone) || c.Source != "clone" {
		t.Fatalf("hub checkout %+v %v", c, err)
	}

	// A team led on the node from a directory of the Hub: the node's
	// checkout of the same project is used...
	ts2, err := hub.team.CreateTeam(ctx, team.CreateTeamRequest{Description: "again", Dir: hubClone, Lead: team.MemberSpec{Agent: "fake", Device: "work-station"}})
	if err != nil {
		t.Fatal(err)
	}
	if m2, _ := hub.m.Session(ts2.Lead); m2.Checkout != nodeRepo {
		t.Fatalf("lead checkout %q, want %q", m2.Checkout, nodeRepo)
	}
	// ...and a project the node has never seen is cloned there.
	origin2 := originRepo(t, "other")
	hubRepo2 := cloneTo(t, origin2, filepath.Join(settledDir(t), "other"))
	ts3, err := hub.team.CreateTeam(ctx, team.CreateTeamRequest{Description: "new project", Dir: hubRepo2, Lead: team.MemberSpec{Agent: "fake", Device: "work-station"}})
	if err != nil {
		t.Fatal(err)
	}
	m3, _ := hub.m.Session(ts3.Lead)
	if !sameDir(m3.Checkout, filepath.Join(nodeCheckouts, "other")) || m3.Node != "work-station" {
		t.Fatalf("lead on a fresh clone: %+v", m3)
	}

	// Let every turn finish before the directories go away.
	list, _ := hub.m.Sessions()
	for _, s := range list {
		waitFor(t, s.ID+" settled", func() bool {
			m, _ := hub.m.Session(s.ID)
			return m.Status != agentd.StatusStarting && m.Status != agentd.StatusRunning
		})
		_ = hub.m.Stop(ctx, s.ID)
	}
}

func sameDir(a, b string) bool {
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	return ra != "" && ra == rb
}
