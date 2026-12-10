package newtask_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// newRecorded is the App over the sample, recording the tasks asked of it.
func newRecorded(t *testing.T) (*nui.App, *recordTasks, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	src := &recordTasks{Mock: client.NewMock(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2600)
	frames(tt, 3)
	return a, src, tt
}

// taskOf is the task the sample made for the last task asked.
func taskOf(t *testing.T, src *recordTasks) client.Task {
	t.Helper()
	w, _ := src.Workspace(context.Background())
	return w.Tasks[0] // the newest first
}

// Executor + advisor shows the executor's and the advisor's rows and the
// two switches; the advisor is on Claude's strongest model, the plan
// review off and the done review on; the task made has that advisor.
func TestExecutorAdvisor(t *testing.T) {
	_, src, tt := newRecorded(t)
	if err := tt.Click("Executor + advisor"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	for _, s := range []string{"Executor", "Advisor", "Review the plan before starting", "Add a review"} {
		if _, ok := tt.Find(s); !ok {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Add worker") || tt.HasText("Add an advisor") {
		t.Errorf("Executor + advisor offers workers or a second advisor: %q", tt.Texts())
	}
	w, _ := src.Workspace(context.Background())
	var ids []string
	for _, m := range client.RunnableModels(w, "claude") {
		ids = append(ids, m.ID)
	}
	strongest := client.StrongestModel(ids)
	if strongest == "" {
		t.Fatal("the sample offers Claude no model")
	}
	if !tt.HasText(strongest) {
		t.Errorf("the advisor's model %q is not shown: %q", strongest, tt.Texts())
	}
	typeInto(t, tt, "What should the agent do? You can leave it empty", "Add retries to the poller")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(src.made) != 1 {
		t.Fatalf("asked %d tasks, want 1", len(src.made))
	}
	nt := src.made[0]
	if nt.Template != client.TemplateAdvised || len(nt.Members) != 1 || nt.Advisor == nil {
		t.Fatalf("asked %+v, want the executor alone with an advisor", nt)
	}
	want := client.AdvisorSpec{Program: "claude", Model: strongest, ReviewPlan: false, ReviewDone: true, Cap: 5, Rounds: 2}
	if *nt.Advisor != want {
		t.Errorf("advisor %+v, want %+v", *nt.Advisor, want)
	}
	tk := taskOf(t, src)
	if tk.Template != client.TemplateAdvised || tk.Advisor == nil || !tk.Advisor.ReviewDone || tk.Advisor.ReviewPlan ||
		tk.Advisor.Program != "claude" || tk.Advisor.Model != strongest {
		t.Errorf("made %+v with advisor %+v", tk, tk.Advisor)
	}
}

// Lead + workers has no advisor unless Add an advisor is on; on, the
// switches show and the task made has one.
func TestAddAnAdvisor(t *testing.T) {
	for _, on := range []bool{false, true} {
		_, src, tt := newRecorded(t)
		if err := tt.Click("Lead + workers"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		if !tt.HasText("Add an advisor") || tt.HasText("Review the plan before starting") {
			t.Fatalf("Add an advisor is not offered, off: %q", tt.Texts())
		}
		if on {
			if err := tt.Click("Add an advisor"); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			if !tt.HasText("Review the plan before starting") || !tt.HasText("Add a review") {
				t.Fatalf("no switches with the advisor on: %q", tt.Texts())
			}
			if _, ok := tt.Find("Advisor"); !ok {
				t.Fatalf("no advisor row: %q", tt.Texts())
			}
		}
		typeInto(t, tt, "What should the agents do? Optional: left empty, the lead waits for your first message", "Add passkey sign-in")
		if err := tt.Click("Start"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		if len(src.made) != 1 {
			t.Fatalf("asked %d tasks, want 1", len(src.made))
		}
		nt, tk := src.made[0], taskOf(t, src)
		if nt.Template != "lead-workers" {
			t.Errorf("template %q, want lead-workers", nt.Template)
		}
		if !on {
			if nt.Advisor != nil || tk.Advisor != nil {
				t.Errorf("an advisor though none was added: %+v %+v", nt.Advisor, tk.Advisor)
			}
			continue
		}
		// "Add a review" stays as it was: turning the advisor on does not turn it on
		if nt.Advisor == nil || nt.Advisor.ReviewDone || nt.Advisor.ReviewPlan || nt.Advisor.Program == "" || nt.Review != nil {
			t.Fatalf("advisor asked %+v, want the defaults", nt.Advisor)
		}
		if tk.Advisor == nil || tk.Advisor.Program != nt.Advisor.Program || tk.Advisor.Model != nt.Advisor.Model {
			t.Errorf("the task's advisor %+v, want %+v", tk.Advisor, nt.Advisor)
		}
	}
}
