package newtask_test

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/newtask"
)

// newApp is the App over the sample workspace (standing still), loading
// synchronously so that a Tester sees the data at once.
func newApp(t *testing.T, start string) (*nui.App, client.Source) {
	t.Helper()
	client.Language, client.EnglishRoles = "en", true
	src := client.NewMock(false)
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, src
}

func frames(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
	}
}

// typeInto clicks a field found by its label (placeholder) and types.
func typeInto(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("no field %q: %v", label, err)
	}
	tt.Type(text)
	tt.Frame()
}

func TestStartTeam(t *testing.T) {
	nui.SetLang("en")
	a, src := newApp(t, "/new")
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 3)
	for _, s := range []string{"Start agents in a project", "Project", "Workflow", "Agents", "Prompt", "Permissions",
		"Single agent", "Lead + workers", "Best of versions", "Work toward a goal", "Pipeline",
		"Team shape", "Goal", "Automatic", "Automatic rule", "Branch (optional)", "New project…"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	before, _ := src.Workspace(context.Background())
	n := len(before.Tasks)

	// Lead + workers, a prompt, then Start.
	if err := tt.Click("Lead + workers"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("Add worker") || !tt.HasText("worker") {
		t.Errorf("no workers after choosing Lead + workers: %q", tt.Texts())
	}
	if !tt.HasText("Write a prompt to start.") {
		t.Errorf("a team with no prompt does not ask for one: %q", tt.Texts())
	}
	typeInto(t, tt, "What should the agents do? Screenshots welcome", "Add passkey sign-in")
	frames(tt, 2)
	if tt.HasText("Write a prompt to start.") {
		t.Fatalf("still asks for a prompt: %q", tt.Texts())
	}
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	after, _ := src.Workspace(context.Background())
	if len(after.Tasks) != n+1 {
		t.Fatalf("%d tasks after Start, want %d", len(after.Tasks), n+1)
	}
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") {
		t.Errorf("went to %q after Start, want the lead's session", p)
	}
}

// The cards come in three groups; the automatic rule's card opens the
// Rules page's editor filled in from the form (its prompt, folder and
// agent), and saving it makes the rule.
func TestAutomaticRuleCard(t *testing.T) {
	nui.SetLang("en")
	a, src := newApp(t, "/new")
	tt := ui.NewTester(a.View, 1440, 2600)
	frames(tt, 3)
	for _, gone := range []string{"Scheduled", "Event trigger"} {
		if tt.HasText(gone) {
			t.Errorf("the %q card is still there", gone)
		}
	}
	typeInto(t, tt, "What should the agent do? You can leave it empty", "Update the dependencies")
	if err := tt.Click("Automatic rule"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if a.Router.Path() != "/rules" {
		t.Fatalf("at %s, not the Rules page", a.Router.Path())
	}
	for _, s := range []string{"New rule", "When it starts", "Where it works", "What it does", "Paddock", "Claude Code"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the editor: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	list, _ := src.(client.AutoRules).AutoRules(context.Background())
	var got *client.AutoRule
	for i := range list {
		if list[i].What.Text == "Update the dependencies" {
			got = &list[i]
		}
	}
	if got == nil || got.When.Kind != client.WhenSchedule || got.When.Cron != "0 9 * * *" || got.Where.Dir != "~/Projects/Paddock" ||
		len(got.Where.Members) == 0 || got.Where.Members[0].Program != "claude" {
		t.Fatalf("rule %+v", got)
	}
	if tt.HasText("When it starts") {
		t.Error("the editor stayed open after saving")
	}
}

func TestPipelineForm(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/new")
	tt := ui.NewTester(a.View, 1440, 3000)
	frames(tt, 3)
	if err := tt.Click("Pipeline"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	for _, s := range []string{"Stages", "Plan", "Build", "Test", "Review", "Add stage"} {
		if !tt.HasText(s) {
			t.Errorf("no %q for a pipeline: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Add stage"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
}

// TestShots renders the page to PNGs, for comparing with the web:
// NUI_SHOTS=<dir> go test ./nui/pages/newtask -run TestShots.
func TestShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, lang, pick string
		dark, phone      bool
		w, h             int
	}{
		{"new-light-1440", "en", "", false, false, 1440, 1500},
		{"new-dark-1440", "en", "Lead + workers", true, false, 1440, 1500},
		{"new-zh-dark-1440", "zh", "", true, false, 1440, 1500},
		{"new-light-1080", "en", "Lead + workers", false, false, 1080, 2400},
		{"new-zh-light-1080", "zh", "", false, false, 1080, 2600},
		{"new-zh-light-520", "zh", "", false, false, 520, 2600},
		{"new-zh-520-window", "zh", "", false, false, 520, 900},
		{"new-zh-520-window-end", "zh", "", false, false, 520, 900},
		{"new-pipeline-dark-1440", "en", "Pipeline", true, false, 1440, 2000},
		{"new-goal-light-1440", "en", "Work toward a goal", false, false, 1440, 1600},
		{"new-goal-zh-light-1440", "zh", "目标", false, false, 1440, 1600},
		{"new-goal-zh-dark-520", "zh", "目标", true, false, 520, 2000},
		{"new-versions-light-1440", "en", "Best of versions", false, false, 1440, 1700},
		{"new-phone-dark", "en", "Lead + workers", true, true, 402, 2600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, "/new")
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			view := a.View
			if tc.phone {
				view = a.PhoneView("/new")
			}
			tt := ui.NewTesterWith(view, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			frames(tt, 3)
			if tc.pick == "目标" {
				// The goal card, not its group's label of the same word.
				var hits []ui.AccessInfo
				for _, x := range tt.AccessAll() {
					if x.Name == tc.pick {
						hits = append(hits, x)
					}
				}
				if len(hits) == 0 {
					t.Fatalf("no %q", tc.pick)
				}
				b := hits[len(hits)-1].Bounds
				tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
				frames(tt, 3)
			} else if tc.pick != "" {
				if err := tt.Click(tc.pick); err != nil {
					t.Fatal(err)
				}
				frames(tt, 3)
			}
			if strings.HasSuffix(tc.name, "-end") {
				// Scrolled to the end: the start card after the steps.
				for range 20 {
					tt.Wheel(float32(tc.w)/2, float32(tc.h)/2, 0, 400)
					tt.Frame()
				}
				frames(tt, 3)
			}
			f, err := os.Create(filepath.Join(dir, "native-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The strings of this page, the workflow widgets and their shared
// widgets have their Chinese (nui's TestStringsHaveChinese checks them
// all; this runs without the other pages).
func TestOwnStringsHaveChinese(t *testing.T) {
	re := regexp.MustCompile(`\bT\(("(?:[^"\\]|\\.)*")`)
	files, _ := filepath.Glob("*.go")
	files = append(files, "../../widgets_newtask.go")
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(path)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if s, err := strconv.Unquote(m[1]); err == nil && !nui.HasZh(s) {
				t.Errorf("%s: no Chinese for %q", path, s)
			}
		}
	}
}

// A new project's folder is chosen on the machine the agents run on: the
// picker lists its folders, goes in and up, and fills the path.
func TestFolderPicker(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	client.Language, client.EnglishRoles = "en", true
	src := &recordTasks{Mock: client.NewMock(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 3)
	if tt.HasText("Browse…") {
		t.Fatal("Browse… before New project…")
	}
	if err := tt.Click("New project…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.Click("Browse…"); err != nil {
		t.Fatalf("no Browse…: %q", tt.Texts())
	}
	frames(tt, 2)
	for _, s := range []string{"Folders on Studio Mac", "/Users/demo", "Projects", "Documents", "Use this folder"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the picker: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("/Users/demo/Projects") || !tt.HasText("research") {
		t.Fatalf("not in Projects: %q", tt.Texts())
	}
	if err := tt.Click("research"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.Click("Up"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("/Users/demo/Projects") || !tt.HasText("Paddock") {
		t.Fatalf("up did not go back to Projects: %q", tt.Texts())
	}
	if err := tt.Click("Use this folder"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if tt.HasText("Folders on Studio Mac") {
		t.Fatal("the picker stays open")
	}
	typeInto(t, tt, "What should the agent do? You can leave it empty", "Look around")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(src.made) != 1 || src.made[0].ProjectPath != "/Users/demo/Projects" {
		t.Fatalf("started with %+v, want the chosen folder", src.made)
	}
}

// recordTasks is the sample, keeping the tasks asked of it.
type recordTasks struct {
	*client.Mock
	made []client.NewTask
}

func (r *recordTasks) CreateTask(ctx context.Context, nt client.NewTask) (*client.Task, error) {
	r.made = append(r.made, nt)
	return r.Mock.CreateTask(ctx, nt)
}

// oldHub is the sample as a Hub from before the folder listing, or one
// this device may only view.
type oldHub struct {
	*client.Mock
	perm string
}

func (o *oldHub) ListDirs(ctx context.Context, device, path string) (*client.DirList, error) {
	return nil, client.ErrOldHub
}

func (o *oldHub) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := o.Mock.Workspace(ctx)
	if w != nil && o.perm != "" {
		cp := *w
		cp.Hub.Perm = o.perm
		w = &cp
	}
	return w, err
}

// Without the listing, or without full permission, the path is typed as
// before.
func TestFolderPickerDegrades(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	client.Language, client.EnglishRoles = "en", true
	for _, perm := range []string{"", "view"} {
		b := nui.NewSourceBackend(&oldHub{Mock: client.NewMock(false), perm: perm}, nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/new", Sync: true})
		tt := ui.NewTester(a.View, 1440, 2400)
		frames(tt, 3)
		if err := tt.Click("New project…"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		if perm == "view" {
			if tt.HasText("Browse…") {
				t.Error("Browse… for a device that may only view")
			}
		} else {
			if err := tt.Click("Browse…"); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			if tt.HasText("Browse…") || tt.HasText("Use this folder") {
				t.Errorf("an older Hub keeps the picker: %q", tt.Texts())
			}
			if !tt.HasText("~/Projects/my-app") {
				t.Errorf("no path to type: %q", tt.Texts())
			}
		}
		a.Close()
		b.Close()
	}
}

// Start with no prompt on a single agent makes the session and opens it.
func TestStartSingleWithoutPrompt(t *testing.T) {
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	src := &recordTasks{Mock: client.NewMock(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 3)
	if !tt.HasText("What should the agent do? You can leave it empty") || tt.HasText("Write a prompt to start.") {
		t.Fatalf("the prompt is not optional: %q", tt.Texts())
	}
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if len(src.made) != 1 || src.made[0].Prompt != "" || len(src.made[0].Members) != 1 {
		t.Fatalf("started with %+v", src.made)
	}
	p := a.Router.Path()
	if !strings.HasPrefix(p, "/session/") {
		t.Fatalf("went to %q after Start, want the new session", p)
	}
	d, err := src.Session(context.Background(), strings.TrimPrefix(p, "/session/"))
	if err != nil || len(d.Items) != 0 || d.Busy {
		t.Fatalf("the session %+v %v, want idle with nothing said", d, err)
	}
	if d.Task.Title == "" {
		t.Error("the task has no title")
	}
}

// "Work toward a goal" starts one agent and sets its goal through the
// same request as "Set a goal…" in a conversation: no first prompt, the
// goal set on the lead, whose page opens.
func TestStartGoal(t *testing.T) {
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	src := &recordTasks{Mock: client.NewMock(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 3)
	if err := tt.Click("Work toward a goal"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	for _, gone := range []string{"Limits", "Stop when", "Tests pass", "minutes"} {
		if tt.HasText(gone) {
			t.Errorf("the goal still shows %q", gone)
		}
	}
	if !tt.HasText("Write a prompt to start.") {
		t.Errorf("a goal with no text can start: %q", tt.Texts())
	}
	typeInto(t, tt, "What should be true when it is done?", "The tests pass")
	if !tt.HasText("Run in this folder; the goal is met only when it exits 0.") {
		t.Errorf("no check command on the goal card: %q", tt.Texts())
	}
	typeInto(t, tt, "Check command (optional)", "go test ./...")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if len(src.made) != 1 || src.made[0].Prompt != "" || len(src.made[0].Members) != 1 || src.made[0].Template != "solo" {
		t.Fatalf("started with %+v", src.made)
	}
	p := a.Router.Path()
	if !strings.HasPrefix(p, "/session/") {
		t.Fatalf("went to %q after Start, want the agent's session", p)
	}
	d, err := src.Session(context.Background(), strings.TrimPrefix(p, "/session/"))
	if err != nil || d.Goal == nil || d.Goal.Objective != "The tests pass" || d.Goal.Status != client.GoalRunning || d.Goal.Check != "go test ./..." {
		t.Fatalf("the session's goal = %+v (%v)", d.Goal, err)
	}
}
