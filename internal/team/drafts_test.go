package team

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/store"
)

// Drafts are kept by the Hub: made, changed, listed and removed through
// the API; a draft is never under itself or under a draft below it, an
// advisor or reviewer is under someone, and removing a draft moves those
// under it up.
func TestDraftsKeptByTheHub(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	var lead, member store.Draft
	e.post(t, "/v1/drafts", store.Draft{Name: "主控", Agent: "fake", Dir: repo, Duty: "Plans the work", MayDelegate: true}, &lead)
	if lead.ID == "" || lead.Repo == "" || lead.Created.IsZero() {
		t.Fatalf("draft %+v: want an id, its repository and when it was made", lead)
	}
	e.post(t, "/v1/drafts", store.Draft{Name: "后端", Agent: "fake2", Parent: lead.ID, Reclaim: ReclaimKeep}, &member)
	if member.Parent != lead.ID {
		t.Fatalf("member %+v", member)
	}
	var list []store.Draft
	e.get(t, "/v1/drafts", &list)
	if len(list) != 2 || list[0].ID != lead.ID || list[1].ID != member.ID {
		t.Fatalf("drafts %+v", list)
	}

	// Changed: a cycle, an advisor under no one and an unknown policy are refused.
	lead.Parent = member.ID
	if code := e.putJSON(t, "/v1/drafts/"+lead.ID, lead, nil); code != http.StatusBadRequest {
		t.Fatalf("a cycle: %d", code)
	}
	lead.Parent, lead.Role = "", DraftAdvisor
	if code := e.putJSON(t, "/v1/drafts/"+lead.ID, lead, nil); code != http.StatusBadRequest {
		t.Fatalf("an advisor under no one: %d", code)
	}
	member.Reclaim = "sometimes"
	if code := e.putJSON(t, "/v1/drafts/"+member.ID, member, nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown policy: %d", code)
	}
	member.Reclaim, member.Role, member.Task = ReclaimDone, DraftReviewer, "  Review the parser  "
	var got store.Draft
	if code := e.putJSON(t, "/v1/drafts/"+member.ID, member, &got); code != http.StatusOK || got.Role != DraftReviewer || got.Task != "Review the parser" || !got.Created.Equal(member.Created) {
		t.Fatalf("changed %d %+v", code, got)
	}

	// Removed: the reviewer moves up, to no one, and is no reviewer then.
	if code := e.del(t, "/v1/drafts/"+lead.ID); code != http.StatusOK {
		t.Fatalf("delete %d", code)
	}
	e.get(t, "/v1/drafts", &list)
	if len(list) != 1 || list[0].ID != member.ID || list[0].Parent != "" || list[0].Role != "" {
		t.Fatalf("after the delete %+v", list)
	}
}

// Launching a draft's tree: the lead first (a new team, idle with no
// task), its member under it (idle too, told its place with its first
// message); the drafts are gone, the duty and abilities are told, and
// the member's rules stay with its session: it may not start teammates,
// and its policy keeps it running past the idle time.
func TestLaunchDraftTree(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	ctx := context.Background()
	lead, err := e.h.PutDraft(store.Draft{Name: "Planner", Agent: "fake", Dir: repo, Duty: "Splits the work", MayDelegate: true, MayMerge: true})
	if err != nil {
		t.Fatal(err)
	}
	member, err := e.h.PutDraft(store.Draft{Name: "Tests", Agent: "fake2", Parent: lead.ID, Duty: "Writes the tests", Reclaim: ReclaimKeep})
	if err != nil {
		t.Fatal(err)
	}
	var res LaunchResult
	// The member alone is asked for: the lead it is under starts first.
	e.post(t, "/v1/drafts/launch", LaunchRequest{IDs: []string{member.ID}, Lang: "en"}, &res)
	if len(res.Errors) > 0 || res.Sessions[lead.ID] == "" || res.Sessions[member.ID] == "" {
		t.Fatalf("launched %+v", res)
	}
	l, m := e.row(t, res.Sessions[lead.ID]), e.row(t, res.Sessions[member.ID])
	if l.Team == "" || l.Role != "lead" || l.Name != "Planner" {
		t.Fatalf("lead %+v", l)
	}
	if m.Team != l.Team || m.Parent != l.ID || m.Name != "Tests" || m.Origin != "delegate" || m.DelegatedBy != store.ToHuman {
		t.Fatalf("member %+v (lead %s)", m, l.ID)
	}
	if tm, _ := e.h.db.Team(l.Team); tm.Template != TemplateLead || tm.Lead != l.ID {
		t.Fatalf("team %+v", tm)
	}
	if ds, _ := e.h.Drafts(); len(ds) != 0 {
		t.Fatalf("drafts left %+v", ds)
	}
	e.idle(t, l.ID, 0)
	e.idle(t, m.ID, 0)
	time.Sleep(300 * time.Millisecond)
	for _, id := range []string{l.ID, m.ID} {
		if meta, _ := e.m.Session(id); meta.Turns != 0 {
			t.Fatalf("%s was sent something with no task: %+v", id, meta)
		}
	}
	if p := e.prefixOf(l.ID); !strings.Contains(p, "Splits the work") || !strings.Contains(p, "Paddock merges your teammates") {
		t.Fatalf("lead's note %q", p)
	}
	if p := e.prefixOf(m.ID); !strings.Contains(p, "Writes the tests") || !strings.Contains(p, "Do not start teammates") ||
		!strings.Contains(p, `working under "Planner"`) {
		t.Fatalf("member's note %q", p)
	}

	// Its rules: no new teammates, kept running past the idle time (the
	// person's own "put idle agents to sleep" still does).
	r, err := e.h.Call(ctx, m.ID, "delegate", args(map[string]string{"task": "help me"}))
	if err != nil || !r.IsError || !strings.Contains(r.Joined(), "did not let you start teammates") {
		t.Fatalf("delegate from a member that may not: %+v %v", r, err)
	}
	meta, _ := e.m.Session(m.ID)
	later := time.Now().Add(DefaultIdleStop + time.Hour)
	meta.Updated = time.Now().Add(-2 * DefaultIdleStop)
	if why := e.h.keepAwake(ctx, m, meta, later, DefaultIdleStop); why != "kept running" {
		t.Fatalf("keepAwake %q, want kept running", why)
	}
	if why := e.h.keepAwake(ctx, m, meta, later, 0); why == "kept running" {
		t.Fatalf("the person's sleep now is held by the policy")
	}

	// A draft added under the running team launches as a member of it,
	// with its task.
	late, err := e.h.PutDraft(store.Draft{Name: "Docs", Agent: "fake", Team: l.Team})
	if err != nil || late.Parent != l.ID {
		t.Fatalf("draft under the team %+v %v", late, err)
	}
	res, err = e.h.LaunchDrafts(ctx, LaunchRequest{IDs: []string{late.ID}})
	if err != nil || res.Sessions[late.ID] == "" {
		t.Fatalf("launch under the team %+v %v", res, err)
	}
	if d := e.row(t, res.Sessions[late.ID]); d.Team != l.Team || d.Parent != l.ID {
		t.Fatalf("late member %+v", d)
	}
}

// A new tree needs its folder; a failed lead leaves its members drafts.
func TestLaunchDraftNeedsAFolder(t *testing.T) {
	e := newEnv(t)
	lead, _ := e.h.PutDraft(store.Draft{Agent: "fake"})
	member, _ := e.h.PutDraft(store.Draft{Agent: "fake", Parent: lead.ID})
	res, err := e.h.LaunchDrafts(context.Background(), LaunchRequest{IDs: []string{lead.ID, member.ID}})
	if err == nil || len(res.Sessions) != 0 || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("launch with no folder: %+v %v", res, err)
	}
	if ds, _ := e.h.Drafts(); len(ds) != 2 {
		t.Fatalf("drafts %+v", ds)
	}
}

// The sleep after done reads the node's policy before its origin: a
// person's "sleep when idle" keeps a once-only delegate up, "sleep when
// done" puts a kept delegate to sleep.
func TestReclaimPolicyBeforeOrigin(t *testing.T) {
	e := newEnv(t)
	once := store.Session{ID: "s-once", Origin: originDelegateOnce}
	kept := store.Session{ID: "s-kept", Origin: "delegate"}
	for _, x := range []store.Session{once, kept} {
		if _, err := e.h.db.UpdateSession(x.ID, func(y *store.Session) { *y = x }); err != nil {
			t.Fatal(err)
		}
	}
	if !e.h.sleepsWhenDone(once) || e.h.sleepsWhenDone(kept) {
		t.Fatal("with no policy the origin decides")
	}
	e.h.putSeatSettings(once.ID, seatSettings{Reclaim: ReclaimIdle})
	e.h.putSeatSettings(kept.ID, seatSettings{Reclaim: ReclaimDone})
	if e.h.sleepsWhenDone(once) || !e.h.sleepsWhenDone(kept) {
		t.Fatal("the policy decides")
	}
}

// A draft launched twice at once (a double click while its program
// starts) starts one agent.
func TestLaunchDraftTwiceStartsOne(t *testing.T) {
	e := newEnv(t)
	d, err := e.h.PutDraft(store.Draft{Name: "Forev", Agent: "fake", Dir: gitRepo(t)})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	sessions := make([]int, 4)
	for i := range sessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, _ := e.h.LaunchDrafts(context.Background(), LaunchRequest{IDs: []string{d.ID}, Lang: "en"})
			sessions[i] = len(res.Sessions)
		}()
	}
	wg.Wait()
	n := 0
	for _, s := range sessions {
		n += s
	}
	if n != 1 {
		t.Fatalf("%d agents started from one draft (%v)", n, sessions)
	}
}
