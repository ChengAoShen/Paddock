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
		"Single agent", "Lead + workers", "Best of versions", "Loop until done", "Implement + review loop", "Pipeline",
		"Scheduled", "Event trigger", "Watch", "Branch (optional)", "New project…", "Write a prompt to start."} {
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
	typeInto(t, tt, "What should the agents do? Paste screenshots or mockups — every agent sees them.", "Add passkey sign-in")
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

func TestStartSchedule(t *testing.T) {
	nui.SetLang("en")
	a, src := newApp(t, "/new")
	tt := ui.NewTester(a.View, 1440, 2600)
	frames(tt, 3)
	if err := tt.Click("Scheduled"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	for _, s := range []string{"Rules", "Repeat", "Next runs", "Missed runs", "Time zone", "Each run starts", "What each run does", "Create"} {
		if !tt.HasText(s) {
			t.Errorf("no %q for a schedule: %q", s, tt.Texts())
		}
	}
	typeInto(t, tt, "Title (optional)", "Nightly dependency check")
	if err := tt.Click("Create"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	wf := src.(client.Workflows)
	list, _ := wf.Workflows(context.Background())
	found := false
	for _, f := range list {
		if f.Title == "Nightly dependency check" && f.Kind == client.WorkflowSchedule && f.Cron == "0 3 * * *" {
			found = true
		}
	}
	if !found {
		t.Errorf("no schedule made: %+v", list)
	}
}

func TestPipelineAndWatchForms(t *testing.T) {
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
	if err := tt.Click("Watch"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	typeInto(t, tt, "Title (optional)", "Babysit the PR")
	if !tt.HasText("Say what to watch.") {
		t.Errorf("a watch without a target does not say so: %q", tt.Texts())
	}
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
		{"new-zh-light-1080", "zh", "定时", false, false, 1080, 2600},
		{"new-schedule-light-1440", "en", "Scheduled", false, false, 1440, 1700},
		{"new-pipeline-dark-1440", "en", "Pipeline", true, false, 1440, 2000},
		{"new-loop-light-1440", "en", "Loop until done", false, false, 1440, 1600},
		{"new-review-dark-1440", "en", "Implement + review loop", true, false, 1440, 1600},
		{"new-trigger-light-1440", "en", "Event trigger", false, false, 1440, 1600},
		{"new-watch-dark-1440", "en", "Watch", true, false, 1440, 1600},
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
			if tc.pick != "" {
				if err := tt.Click(tc.pick); err != nil {
					t.Fatal(err)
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
	more, _ := filepath.Glob("../workflows/*.go")
	files = append(append(files, more...), "../../widgets_newtask.go")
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
