package newmenu

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// recorder is a Hub that keeps what the menu sent it.
type recorder struct {
	*sample.Mock
	task   *client.NewTask
	flow   *client.WorkflowSpec
	goal   string
	prompt *client.PromptInput
}

func (r *recorder) CreateTask(ctx context.Context, nt client.NewTask) (*client.Task, error) {
	r.task = &nt
	return r.Mock.CreateTask(ctx, nt)
}

func (r *recorder) StartWorkflow(ctx context.Context, s client.WorkflowSpec) (*client.WorkflowInfo, error) {
	r.flow = &s
	return r.Mock.StartWorkflow(ctx, s)
}

func (r *recorder) ControlGoal(ctx context.Context, id, action, objective string, check ...string) error {
	r.goal = objective
	return r.Mock.ControlGoal(ctx, id, action, objective, check...)
}

func (r *recorder) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	r.prompt = &in
	return r.Mock.Prompt(ctx, id, in)
}

func recApp(t *testing.T) (*nui.App, *recorder) {
	t.Helper()
	nui.SetLang("en")
	r := &recorder{Mock: sample.New(false)}
	b := nui.NewSourceBackend(r, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, r
}

// What the old start page started, the More options start again: a
// branch, a goal, a reviewer and an advisor, a pipeline, a saved
// template; folded, one agent as before. There is no team shape to
// choose: a team grows from one agent (or starts from a template).
func TestMoreOptionsPlan(t *testing.T) {
	a, r := recApp(t)
	w := a.Workspace()
	dir := DefaultProject(w)
	prog := DefaultMember(w, "").Program

	l, err := plan(a, w, dir, prog, "fix it", nil)
	if err != nil || l.task == nil || len(l.task.Members) != 1 || l.task.Template != kSolo || l.task.Branch != "" {
		t.Fatalf("folded: %+v %v", l.task, err)
	}

	x := &more{branch: " feature ", review: true, advisor: true}
	l, err = plan(a, w, dir, prog, "build it", x)
	if err != nil {
		t.Fatal(err)
	}
	nt := l.task
	if nt.Branch != "feature" || nt.Template != kSolo || len(nt.Members) != 1 || nt.Members[0].Role != client.RoleLead {
		t.Fatalf("one agent: %+v", nt)
	}
	if nt.Advisor == nil || nt.Review == nil || nt.Review.By.Session != client.ReviewByAdvisor || !nt.Advisor.ReviewDone {
		t.Fatalf("advisor %+v review %+v", nt.Advisor, nt.Review)
	}

	// A goal: the prompt is the goal, set once the agent starts.
	if _, err := plan(a, w, dir, prog, "", &more{goal: true}); err == nil {
		t.Fatal("a goal with nothing said started")
	}
	l, err = plan(a, w, dir, prog, "tests pass", &more{goal: true, check: "go test ./..."})
	if err != nil || l.goal != "tests pass" || l.check != "go test ./..." || l.task.Prompt != "" {
		t.Fatalf("goal: %+v %v", l, err)
	}
	done := false
	l.Start(a, func(id string, err error) {
		done = true
		if err != nil || id == "" {
			t.Errorf("start: %q %v", id, err)
		}
	})
	if !done || r.goal != "tests pass" {
		t.Fatalf("the goal was not set: %q", r.goal)
	}

	// Files go with the first message.
	x = &more{}
	x.ats.Add(nui.NewAttachment("notes.txt", []byte("hello")))
	l, err = plan(a, w, dir, prog, "read this", x)
	if err != nil || l.first == nil || len(l.first.Files) != 1 || l.first.Text != "read this" {
		t.Fatalf("files: %+v %v", l.first, err)
	}
	l.Start(a, func(string, error) {})
	if r.prompt == nil || len(r.prompt.Files) != 1 {
		t.Fatalf("the files were not sent: %+v", r.prompt)
	}

	// A pipeline: the four stages, started as a workflow.
	if _, err := plan(a, w, dir, prog, "", &more{shape: kPipeline}); err == nil {
		t.Fatal("a pipeline with no task started")
	}
	l, err = plan(a, w, dir, prog, "ship it", &more{shape: kPipeline, branch: "dev"})
	if err != nil || l.flow == nil || len(l.flow.Stages) != 4 || l.flow.Branch != "dev" || l.flow.Kind != client.WorkflowPipeline {
		t.Fatalf("pipeline: %+v %v", l.flow, err)
	}
	l.Start(a, func(string, error) {})
	if r.flow == nil || r.flow.Kind != client.WorkflowPipeline {
		t.Fatalf("no workflow started: %+v", r.flow)
	}

	// A saved team template.
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: prog}}, {Member: client.Member{Program: prog}}}, nil)
	l, err = plan(a, w, dir, prog, "go", &more{tpl: id})
	if err != nil || len(l.task.Members) != 2 || l.task.Template != kLeadWorkers {
		t.Fatalf("template: %+v %v", l.task, err)
	}
}

// The menu stays small: More options is folded, its fields show once it
// is opened. A saved template's ⋯ renames and deletes it.
func TestMoreOptionsFolded(t *testing.T) {
	a, _ := recApp(t)
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: "claude"}}, {Member: client.Member{Program: "claude"}}}, nil)
	tt := ui.NewTester(a.View, 1200, 900)
	tt.Frame()
	a.OpenNew(nui.NewAt{})
	for range 3 {
		tt.Frame()
	}
	if !IsOpen(a) {
		t.Fatal("menu not open")
	}
	// The template's ⋯: rename.
	if err := tt.Click("More: Pair"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("Rename…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	menuOf(a).name = "Trio"
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p := findPreset(a, id); p == nil || p.Name != "Trio" {
		t.Fatalf("not renamed: %+v", p)
	}

	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tt.Frame()
	}
	if tt.HasText("Branch (optional)") || tt.HasText("Add an advisor") {
		t.Fatalf("More options is not folded: %q", tt.Texts())
	}
	if err := tt.Click("More options"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tt.Frame()
	}
	for _, s := range []string{"Branch (optional)", "Work toward a goal", "Add a review", "Add an advisor", "Attach images or files", "Template"} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}

	// Back at the list, the template's ⋯ deletes it.
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("More: Trio"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("Delete template"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for range 2 {
		tt.Frame()
	}
	if findPreset(a, id) != nil {
		t.Fatal("the ⋯'s Delete template did not delete it")
	}
}

// A team started with files sends them to its lead in a message of the
// app's language, not an English line in a Chinese conversation.
func TestMoreOptionsTeamFilesZh(t *testing.T) {
	a, _ := recApp(t)
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	w := a.Workspace()
	prog := DefaultMember(w, "").Program
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: prog}}, {Member: client.Member{Program: prog}}}, nil)
	x := &more{tpl: id}
	x.ats.Add(nui.NewAttachment("notes.txt", []byte("hello")))
	l, err := plan(a, w, DefaultProject(w), DefaultMember(w, "").Program, "做吧", x)
	if err != nil || l.first == nil || len(l.first.Files) != 1 {
		t.Fatalf("team files: %+v %v", l.first, err)
	}
	if l.first.Text != "这个任务的文件。" {
		t.Fatalf("the files' message is %q", l.first.Text)
	}
}

// An option the team's type or template hides is cleared: not started
// unseen, not counted in the folded "· N".
func TestMoreOptionsHiddenCleared(t *testing.T) {
	a, _ := recApp(t)
	w := a.Workspace()
	dir, prog := DefaultProject(w), DefaultMember(w, "").Program

	// A goal, then the team becomes a pipeline: the goal goes; so do the
	// review and the advisor.
	x := &more{goal: true, check: "make test", review: true, advisor: true}
	if n := x.count(a); n != 3 {
		t.Fatalf("solo count %d", n)
	}
	x.shape = kPipeline
	if n := x.count(a); n != 1 || x.goal || x.check != "" || x.review || x.advisor {
		t.Fatalf("pipeline kept hidden options: %d %+v", n, x)
	}
	l, err := plan(a, w, dir, prog, "ship", x)
	if err != nil || l.flow == nil || l.goal != "" {
		t.Fatalf("pipeline plan %+v %v", l, err)
	}

	// A pipeline, then a template: the pipeline goes (the template says
	// who works).
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: prog}}, {Member: client.Member{Program: prog}}}, nil)
	x = &more{shape: kPipeline, goal: true}
	x.tpl = id
	if n := x.count(a); n != 1 || x.shape != "" || x.goal {
		t.Fatalf("template kept hidden options: %d %+v", n, x)
	}
	// A template since deleted is none.
	x = &more{tpl: "gone"}
	if n := x.count(a); n != 0 || x.tpl != "" {
		t.Fatalf("a deleted template counted: %d %+v", n, x)
	}
}

// goalFails is a Hub whose goal fails the first time.
type goalFails struct {
	*recorder
	creates, goals int
}

func (g *goalFails) CreateTask(ctx context.Context, nt client.NewTask) (*client.Task, error) {
	g.creates++
	return g.recorder.CreateTask(ctx, nt)
}

func (g *goalFails) ControlGoal(ctx context.Context, id, action, objective string, check ...string) error {
	g.goals++
	if g.goals == 1 {
		return context.DeadlineExceeded
	}
	return g.recorder.ControlGoal(ctx, id, action, objective, check...)
}

// Start again after the goal failed reuses the conversation it made, not
// a second: through the menu's own Start, as its button does.
func TestStartRetryAfterGoalFailure(t *testing.T) {
	nui.SetLang("en")
	g := &goalFails{recorder: &recorder{Mock: sample.New(false)}}
	b := nui.NewSourceBackend(g, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	w := a.Workspace()
	var s Menu
	s.Open()
	s.proj, s.prog, s.prompt = DefaultProject(w), DefaultMember(w, "").Program, "tests pass"
	s.x.goal = true
	try := func() (string, error) {
		var id string
		var serr error
		s.startConv(a, w, func(i string, e error) { s.busy = false; id, serr = i, e })
		return id, serr
	}
	id1, err := try()
	if err == nil || id1 == "" || s.made.id != id1 || s.made.goal {
		t.Fatalf("first start: %q %v %+v", id1, err, s.made)
	}
	id2, err := try()
	if err != nil || id2 != id1 {
		t.Fatalf("retry: %q %v (first %q)", id2, err, id1)
	}
	if g.creates != 1 || g.goals != 2 || g.recorder.goal != "tests pass" {
		t.Fatalf("creates %d goals %d goal %q", g.creates, g.goals, g.recorder.goal)
	}
	// Another program is another conversation, not the one made.
	g.goals = 0
	s.made = made{key: "elsewhere", id: id1}
	if _, err := try(); err == nil {
		t.Fatal("the goal did not fail again")
	}
	if g.creates != 2 {
		t.Fatalf("a different form reused the conversation: creates %d", g.creates)
	}
}
