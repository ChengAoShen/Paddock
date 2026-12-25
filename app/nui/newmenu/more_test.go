package newmenu

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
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
	r := &recorder{Mock: sample.New(false)}
	a, _ := nuitest.App(t, r, "en", "/settings")
	return a, r
}

// What the task's options start: a branch, a goal, a reviewer and an
// advisor, a pipeline, a saved template; untouched, one agent.
func TestMoreOptionsPlan(t *testing.T) {
	a, r := recApp(t)
	w := a.Workspace()
	dir := DefaultProject(w)
	prog, lead := DefaultMember(w, "").Program, DefaultMember(w, "")

	l, err := plan(a, w, dir, lead, "fix it", more{})
	if err != nil || l.task == nil || len(l.task.Members) != 1 || l.task.Template != kSolo || l.task.Branch != "" {
		t.Fatalf("folded: %+v %v", l.task, err)
	}

	x := more{branch: " feature ", review: true, advisor: true}
	l, err = plan(a, w, dir, lead, "build it", x)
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
	if _, err := plan(a, w, dir, lead, "", more{goal: true}); err == nil {
		t.Fatal("a goal with nothing said started")
	}
	l, err = plan(a, w, dir, lead, "tests pass", more{goal: true, check: "go test ./..."})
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
	x = more{}
	x.ats = []nui.Attachment{nui.NewAttachment("notes.txt", []byte("hello"))}
	l, err = plan(a, w, dir, lead, "read this", x)
	if err != nil || l.first == nil || len(l.first.Files) != 1 || l.first.Text != "read this" {
		t.Fatalf("files: %+v %v", l.first, err)
	}
	l.Start(a, func(string, error) {})
	if r.prompt == nil || len(r.prompt.Files) != 1 {
		t.Fatalf("the files were not sent: %+v", r.prompt)
	}

	// A pipeline: the four stages, started as a workflow.
	if _, err := plan(a, w, dir, lead, "", more{shape: kPipeline}); err == nil {
		t.Fatal("a pipeline with no task started")
	}
	l, err = plan(a, w, dir, lead, "ship it", more{shape: kPipeline, branch: "dev"})
	if err != nil || l.flow == nil || len(l.flow.Stages) != 4 || l.flow.Branch != "dev" || l.flow.Kind != client.WorkflowPipeline {
		t.Fatalf("pipeline: %+v %v", l.flow, err)
	}
	l.Start(a, func(string, error) {})
	if r.flow == nil || r.flow.Kind != client.WorkflowPipeline {
		t.Fatalf("no workflow started: %+v", r.flow)
	}

	// A saved team template.
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: prog}}, {Member: client.Member{Program: prog}}}, nil)
	l, err = plan(a, w, dir, lead, "go", more{tpl: id})
	if err != nil || len(l.task.Members) != 2 || l.task.Template != kLeadWorkers {
		t.Fatalf("template: %+v %v", l.task, err)
	}
}

// Each way to do a task starts its own team, run as the form's agent does.
func TestHowStarts(t *testing.T) {
	a, _ := recApp(t)
	w := a.Workspace()
	lead := DefaultMember(w, "codex")
	lead.Model, lead.Effort, lead.Mode, lead.Device = "gpt-x", "high", "plan", "build-server"
	for _, c := range []struct {
		shape, tmpl string
		x           more
		agents      int
	}{
		{kSolo, "solo", more{}, 1},
		{kLeadWorkers, "lead-workers", more{}, 3},
		{kLeadWorkers, "lead-workers", more{count: 4}, 5},
		{kVariants, "variants", more{count: 3}, 4},
		{kAdvised, "solo", more{}, 1},
	} {
		c.x.how(c.shape)
		l, err := plan(a, w, "/p", lead, "do it", c.x)
		if err != nil || l.task == nil || l.task.Template != c.tmpl || len(l.task.Members) != c.agents {
			t.Fatalf("%s: %+v %v", c.shape, l.task, err)
		}
		if (l.task.Advisor != nil) != (c.shape == kAdvised) {
			t.Errorf("%s: advisor %+v", c.shape, l.task.Advisor)
		}
		for i, m := range l.task.Members {
			want := lead
			if want.Role = client.RoleWorker; i == 0 {
				want.Role = client.RoleLead
			}
			if m != want {
				t.Errorf("%s: agent %d is %+v, want %+v", c.shape, i, m, want)
			}
		}
	}
	for _, shape := range []string{kLeadWorkers, kVariants, kPipeline} {
		if _, err := plan(a, w, "/p", lead, "", more{shape: shape}); err == nil {
			t.Errorf("%s started with nothing to do", shape)
		}
	}
	// The advisor that came with a way goes with it.
	x := more{}
	x.how(kAdvised)
	x = x.pruned(a)
	if x.how(kSolo); x.pruned(a).advisor {
		t.Error("the advisor stayed after One agent was chosen")
	}
}

// A template chosen fills the task: its lead's program, its team by their
// names, what each does, its advisor with its model.
func TestTemplateFillsTheTask(t *testing.T) {
	a, r := recApp(t)
	id := SaveTemplate(a, "Crew", []TemplateAgent{
		{Member: client.Member{Program: "codex", Model: "gpt-6.2-sol"}, Name: "Boss", Duty: "Runs it"},
		{Member: client.Member{Program: "claude", Role: client.RoleReviewer}, Name: "Check"},
	}, &client.AdvisorSpec{Program: "claude", Model: "opus"})
	tt := nuitest.Window(t, a.View, 1440, 900)
	a.OpenNew(nui.NewAt{Prompt: "ship it"})
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Use a template")
	nuitest.Want(t, tt, "A lead with members", "Several versions", "With an advisor", "Pipeline", "Your templates", "Crew", "Paste a shared template…")
	nuitest.Click(t, tt, "Crew")
	nuitest.Want(t, tt, "Boss · Check · Advisor", "Codex")
	nuitest.Click(t, tt, "Start")
	nt := r.task
	if nt == nil || len(nt.Members) != 2 || nt.Members[0].Program != "codex" || nt.Members[0].Name != "Boss" || nt.Members[1].Name != "Check" ||
		nt.Members[1].Role != client.RoleReviewer || nt.Advisor == nil || nt.Advisor.Model != "opus" {
		t.Fatalf("started %+v", nt)
	}
	if nt.Prompt != "ship it\n\nWho does what:\n- Boss: Runs it" {
		t.Errorf("the prompt is %q", nt.Prompt)
	}
	if findPreset(a, id) == nil {
		t.Error("the template is gone")
	}
}

// The form stays small: More is folded, its fields show once it is opened,
// and folded again it says how many are set. A saved template's ⋯ renames
// and deletes it.
func TestMoreOptionsFolded(t *testing.T) {
	a, _ := recApp(t)
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: "claude"}}, {Member: client.Member{Program: "claude"}}}, nil)
	tt := nuitest.Window(t, a.View, 1200, 900)
	a.OpenNew(nui.NewAt{})
	nuitest.Settle(tt)
	nuitest.Gone(t, tt, "Branch (optional)", "Add an advisor", "Deadline (optional)")
	nuitest.Click(t, tt, "More options")
	nuitest.Want(t, tt, "Branch (optional)", "Work toward a goal", "Add a review", "Add an advisor", "Attach images or files", "Deadline (optional)", "Runs with")
	nuitest.Click(t, tt, "Add a review", "Add an advisor", "More options")
	nuitest.Want(t, tt, "· 2")

	nuitest.Click(t, tt, "Use a template", "More: Pair", "Rename…")
	rename(t, tt, a, id)
	nuitest.Click(t, tt, "More: Trio", "Delete template")
	if findPreset(a, id) != nil {
		t.Fatal("the ⋯'s Delete template did not delete it")
	}
	nuitest.Gone(t, tt, "Trio")
}

// rename types Trio in the field open on the template id, and saves it.
func rename(t *testing.T, tt *ui.Tester, a *nui.App, id string) {
	t.Helper()
	if !tt.Focused("Template name") {
		t.Fatalf("the name is not being edited: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Trio")
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Save")
	if p := findPreset(a, id); p == nil || p.Name != "Trio" {
		t.Fatalf("not renamed: %+v", p)
	}
}

// A team started with files sends them to its lead in a message of the
// app's language, not an English line in a Chinese conversation.
func TestMoreOptionsTeamFilesZh(t *testing.T) {
	a, _ := recApp(t)
	nuitest.SetLang(t, "zh")
	w := a.Workspace()
	prog := DefaultMember(w, "").Program
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: prog}}, {Member: client.Member{Program: prog}}}, nil)
	x := more{tpl: id}
	x.ats = []nui.Attachment{nui.NewAttachment("notes.txt", []byte("hello"))}
	l, err := plan(a, w, DefaultProject(w), DefaultMember(w, ""), "做吧", x)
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
	dir, lead := DefaultProject(w), DefaultMember(w, "")
	prog := lead.Program

	// A goal, then the team becomes a pipeline: the goal goes; so do the
	// review and the advisor.
	x := more{goal: true, check: "make test", review: true, advisor: true}
	if n := x.set(a); n != 3 {
		t.Fatalf("solo count %d", n)
	}
	x.shape = kPipeline
	x = x.pruned(a)
	if n := x.set(a); n != 0 || x.goal || x.check != "" || x.review || x.advisor {
		t.Fatalf("pipeline kept hidden options: %d %+v", n, x)
	}
	l, err := plan(a, w, dir, lead, "ship", x)
	if err != nil || l.flow == nil || l.goal != "" {
		t.Fatalf("pipeline plan %+v %v", l, err)
	}

	// A pipeline, then a template: the pipeline goes (the template says
	// who works).
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: prog}}, {Member: client.Member{Program: prog}}}, nil)
	x = more{shape: kPipeline, goal: true}
	x.tpl = id
	x = x.pruned(a)
	if n := x.set(a); n != 0 || x.shape != "" || x.goal {
		t.Fatalf("template kept hidden options: %d %+v", n, x)
	}
	// A template since deleted is none.
	x = more{tpl: "gone"}.pruned(a)
	if n := x.set(a); n != 0 || x.tpl != "" {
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
	g := &goalFails{recorder: &recorder{Mock: sample.New(false)}}
	a, _ := nuitest.App(t, g, "en", "/settings")
	m := newMenu(pageOf(t, a), nui.NewAt{Prompt: "tests pass"}, Hooks{}, func() {})
	m.x.edit(func(x *more) { x.goal = true })
	try := func() (string, error) {
		var id string
		var serr error
		m.startConv(func(i string, e error) { m.busy.Set(false); id, serr = i, e })
		return id, serr
	}
	id1, err := try()
	if err == nil || id1 == "" || m.made.id != id1 || m.made.goal {
		t.Fatalf("first start: %q %v %+v", id1, err, m.made)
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
	m.made = made{key: "elsewhere", id: id1}
	if _, err := try(); err == nil {
		t.Fatal("the goal did not fail again")
	}
	if g.creates != 2 {
		t.Fatalf("a different form reused the conversation: creates %d", g.creates)
	}
}
