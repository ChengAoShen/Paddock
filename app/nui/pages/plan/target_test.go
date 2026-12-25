package plan

import (
	"context"
	"slices"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// 交给谁 → 已有的 Agent: project → task → member picks the agent; an event
// saved so goes to it (session_id).
func TestTargetPicker(t *testing.T) {
	m := sample.New(false)
	_, tt := open(t, m, "/plan")
	nuitest.Click(t, tt, "New plan…", "One deadline", "An agent that is there")
	for _, step := range [][2]string{{"Choose a project", "Paddock"}, {"Choose a task", "Passkey sign-in for the web app"}, {"Choose an agent", "Backend · Passkey sign-in for the web app"}} {
		nuitest.Click(t, tt, step[0], step[1])
	}
	into(t, tt, "For example: finish the sign-in page by Friday, with the tests passing", "Weekly slides")
	nuitest.Click(t, tt, "Save")
	evs, _ := m.Deadlines(context.Background(), "")
	i := slices.IndexFunc(evs, func(e client.Deadline) bool { return e.Title == "Weekly slides" })
	if i < 0 || evs[i].SessionID != "a-backend" || evs[i].ProjectID == "" {
		t.Fatalf("saved %+v; %q", evs, tt.Texts())
	}
}

// The board's 加入计划… opens a new plan going to that agent, whichever it
// becomes: a rule or an event.
func TestNewPlanPrefilledTarget(t *testing.T) {
	a, tt := open(t, sample.New(false), "/plan?new=1&target=a-backend")
	const member = "Backend · Passkey sign-in for the web app"
	nuitest.Want(t, tt, "New plan", member)
	if p := a.Router.Path(); p != "/plan" {
		t.Errorf("the page stays at %s", p)
	}
	nuitest.Click(t, tt, "One deadline")
	nuitest.Want(t, tt, member)
	// One 项目 only: the target's; a new agent's is chosen under the
	// deadline.
	projects := func() (n int) {
		for _, s := range tt.Texts() {
			if s == "Project" {
				n++
			}
		}
		return n
	}
	if n := projects(); n != 1 {
		t.Errorf("an agent that is there: %d Project rows", n)
	}
	nuitest.Click(t, tt, "A new agent")
	if n := projects(); n != 1 {
		t.Errorf("a new agent: %d Project rows", n)
	}
}

// A target that is gone says so.
func TestTargetGone(t *testing.T) {
	nuitest.SetLang(t, "en")
	w, _ := sample.New(false).Workspace(t.Context())
	if _, _, gone := targetName(w, "s-nowhere"); !gone {
		t.Fatal("a missing agent is not gone")
	}
	if name, _, gone := targetName(w, "a-backend"); gone || name == "" {
		t.Fatalf("a-backend: %q %v", name, gone)
	}
}
