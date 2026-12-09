package team

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

func (e *env) status(t *testing.T, method, path string) int {
	t.Helper()
	req, _ := http.NewRequest(method, e.api.URL+path, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// sideText is the text the side thread said, all its messages.
func (e *env) said(id string) string {
	e.h.Flush()
	hist, _ := e.h.db.History(id)
	var b strings.Builder
	for _, m := range hist {
		if m.Role == "assistant" {
			b.WriteString(m.Text())
		}
	}
	return b.String()
}

// A side question: a session of its own, read-only, seeded with the main
// conversation, in no list; a second question continues it with what is
// new; the main conversation is untouched; Continue makes it a fork.
func TestSideThread(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: repo, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	id := meta.ID
	e.m.Prompt(ctx, id, agentd.PromptRequest{Text: "hello main"})
	e.idle(t, id, 1)
	if e.status(t, "GET", "/v1/sessions/"+id+"/side") != 404 {
		t.Fatal("a side thread before any side question")
	}

	// The first question: it tries to write, asks to edit and to read.
	var st SideThread
	e.post(t, "/v1/sessions/"+id+"/side", SideRequest{Text: acptest.Script(
		acptest.Step{Say: "side answer one"},
		acptest.Step{Write: "side.txt", Content: "x"},
		acptest.Step{Perm: &acptest.Perm{Title: "Edit a.go", Kind: "edit", Paths: []string{filepath.Join(meta.Dir, "a.go")}}},
		acptest.Step{Perm: &acptest.Perm{Title: "Read a.go", Kind: "read", Paths: []string{filepath.Join(meta.Dir, "a.go")}}},
	)}, &st)
	side := st.Session
	if side == "" || side == id || st.Parent != id || st.Questions != 1 {
		t.Fatalf("side thread %+v", st)
	}
	e.idle(t, side, 1)
	sm, _ := e.m.Session(side)
	if sm.SideOf != id || sm.PermissionMode != agentd.ModePlan || sm.Dir != meta.Dir || sm.Worktree != "" || sm.Agent != "fake" {
		t.Errorf("side meta %+v", sm)
	}
	said := e.said(side)
	if !strings.Contains(said, "side answer one") || !strings.Contains(said, "write: side.txt") || strings.Contains(said, "write: side.txt <nil>") {
		t.Errorf("side said %q", said)
	}
	if _, err := os.Stat(filepath.Join(meta.Dir, "side.txt")); err == nil {
		t.Error("the side thread wrote a file")
	}
	if !strings.Contains(said, "perm: no") || !strings.Contains(said, "perm: yes") || strings.Index(said, "perm: no") > strings.Index(said, "perm: yes") {
		t.Errorf("the edit is refused and the read allowed: %q", said)
	}
	if len(e.m.Approvals()) != 0 {
		t.Errorf("a side thread asked the person: %+v", e.m.Approvals())
	}
	if e.h.MCPServers(sm) != nil {
		t.Error("a side thread has the team's tools")
	}
	sh, _ := e.h.db.History(side)
	if len(sh) < 2 || sh[0].Content[0].Type != "context" || !strings.Contains(sh[0].Content[0].Text, "[Paddock handoff] The person is asking you a side question") ||
		!strings.Contains(sh[0].Content[0].Text, "hello main") {
		t.Fatalf("side seed %+v", sh)
	}

	// In no list: agentd's, the conversations, the board's tree.
	var list []agentd.Meta
	e.get(t, "/v1/sessions", &list)
	for _, x := range list {
		if x.ID == side {
			t.Error("the side thread is in the session list")
		}
	}
	e.get(t, "/v1/sessions?side=1", &list)
	found := false
	for _, x := range list {
		found = found || x.ID == side
	}
	if !found {
		t.Error("side=1 leaves the side thread out")
	}
	for _, q := range []string{"", "?kind=all", "?status=all"} {
		var page store.ConvPage
		e.get(t, "/v1/conversations"+q, &page)
		for _, c := range page.Conversations {
			if c.ID == side {
				t.Errorf("the side thread is in the conversations%s", q)
			}
			if c.ID == id && c.Children != 0 {
				t.Errorf("the side thread counts as a child: %+v", c)
			}
		}
	}
	if row, _ := e.h.db.Session(side); row.Kind != store.KindSide || row.Team != "" || row.Parent != "" {
		t.Errorf("side row %+v", row)
	}

	// The main conversation is untouched.
	mh, _ := e.h.db.History(id)
	mm, _ := e.m.Session(id)
	if len(mh) != 2 || mm.Turns != 1 {
		t.Errorf("main after a side question: %d messages, %d turns", len(mh), mm.Turns)
	}

	// The main one goes on; a second question continues the same thread,
	// told what is new and nothing again.
	e.m.Prompt(ctx, id, agentd.PromptRequest{Text: "second main"})
	e.idle(t, id, 2)
	e.post(t, "/v1/sessions/"+id+"/side", SideRequest{Text: "what now?"}, &st)
	if st.Session != side || st.Questions != 2 {
		t.Fatalf("second question %+v", st)
	}
	e.idle(t, side, 2)
	sh, _ = e.h.db.History(side)
	last := sh[len(sh)-2]
	if last.Role != "user" || last.Content[0].Type != "context" || !strings.Contains(last.Content[0].Text, "Since your last answer") ||
		!strings.Contains(last.Content[0].Text, "second main") || strings.Contains(last.Content[0].Text, "hello main") {
		t.Errorf("since-note %+v", last.Content)
	}
	if u := e.h.db.GetUsage(side); u.InputTokens == 0 {
		t.Errorf("the side thread's usage is not recorded: %+v", u)
	}
	if mm, _ := e.m.Session(id); mm.Turns != 2 {
		t.Errorf("main turns %d", mm.Turns)
	}
	var got SideThread
	e.get(t, "/v1/sessions/"+id+"/side", &got)
	if got.Session != side || got.Questions != 2 {
		t.Errorf("GET side %+v", got)
	}

	// Continue: a fork of the main conversation, with the side one too.
	var fr OpResult
	e.post(t, "/v1/sessions/"+id+"/side/continue", nil, &fr)
	if fr.Session == "" || fr.Worktree == "" {
		t.Fatalf("continue %+v", fr)
	}
	// (The fake agent runs the last script it is shown, the side one in
	// the context here: the fork's turn may wait; its message is enough.)
	ctxText := ""
	waitFor(t, "the fork's first message", 30*time.Second, func() bool {
		e.h.Flush()
		fh, _ := e.h.db.History(fr.Session)
		for _, m := range fh {
			if m.Role == "user" && len(m.Content) > 0 && m.Content[0].Type == "context" {
				ctxText = m.Content[0].Text
			}
		}
		return ctxText != ""
	})
	if !strings.Contains(ctxText, "[Paddock handoff] This conversation is a branch") || !strings.Contains(ctxText, "side conversation") || !strings.Contains(ctxText, "what now?") {
		t.Errorf("the fork's context %q", ctxText)
	}
	if fx, _ := e.h.db.Session(fr.Session); fx.Kind != store.KindAgent || fx.Parent != id || fx.Origin != "fork" {
		t.Errorf("the fork row %+v", fx)
	}
	if e.status(t, "GET", "/v1/sessions/"+id+"/side") != 404 {
		t.Error("the side thread stays after Continue")
	}
	if _, err := e.m.Session(side); err == nil {
		t.Error("the side thread's session stays after Continue")
	}
}

// A side thread ends with Clear, with its parent (archived or deleted) and
// after a day without a question.
func TestSideThreadEnds(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	dir := t.TempDir()
	newMain := func() string {
		meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		e.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: "main"})
		e.idle(t, meta.ID, 1)
		return meta.ID
	}
	ask := func(id string) string {
		var st SideThread
		e.post(t, "/v1/sessions/"+id+"/side", SideRequest{Text: "how far along?"}, &st)
		e.idle(t, st.Session, 1)
		return st.Session
	}
	gone := func(what, side string) {
		t.Helper()
		if _, err := e.m.Session(side); err == nil {
			t.Errorf("%s: the side thread is still there", what)
		}
		if _, err := e.h.db.Session(side); err == nil {
			t.Errorf("%s: the side thread's row is still there", what)
		}
	}

	a := newMain()
	sa := ask(a)
	if e.status(t, "DELETE", "/v1/sessions/"+a+"/side") != 200 {
		t.Fatal("DELETE side")
	}
	gone("clear", sa)
	if e.status(t, "DELETE", "/v1/sessions/"+a+"/side") != 404 {
		t.Error("a second clear finds a side thread")
	}

	b := newMain()
	sb := ask(b)
	if _, err := e.h.Archive(b, true, false); err != nil {
		t.Fatal(err)
	}
	gone("archive", sb)

	c := newMain()
	sc := ask(c)
	if _, err := e.h.Delete(ctx, c, false); err != nil {
		t.Fatal(err)
	}
	gone("delete", sc)

	d := newMain()
	sd := ask(d)
	if n := e.h.ReapSides(ctx, time.Now()); n != 0 {
		t.Errorf("reaped a side thread asked just now (%d)", n)
	}
	if n := e.h.ReapSides(ctx, time.Now().Add(SideIdle+time.Hour)); n != 1 {
		t.Errorf("reaped %d after a day", n)
	}
	gone("reap", sd)
	if e.status(t, "GET", "/v1/sessions/"+d+"/side") != 404 {
		t.Error("a reaped side thread is still the session's")
	}

	// A side thread has none of its own; a session that is not there has
	// none either.
	e2 := newMain()
	s2 := ask(e2)
	b2, _ := json.Marshal(SideRequest{Text: "x"})
	res, err := http.Post(e.api.URL+"/v1/sessions/"+s2+"/side", "application/json", strings.NewReader(string(b2)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Errorf("a side thread's side question: %d", res.StatusCode)
	}
	if e.status(t, "GET", "/v1/sessions/nope/side") != 404 {
		t.Error("GET side of no session")
	}
}
