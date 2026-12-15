package conversations_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// A team whose title is its project's name ("Paddock", as one started
// without a title is called):
// each of its rows names the project once, in the title, not again after
// the status, on a desktop, wide and narrow, in English and Chinese (a
// phone shows the tree, project → task → member: TestPhoneConversationsTree). A worker's "Under Paddock" names its lead, not the project, and
// is not counted. NUI_SHOTS=dir saves each.
func TestProjectNamedOnce(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		for _, v := range []struct {
			phone bool
			w     int
		}{{false, 1440}, {false, 600}, {false, 480}} {
			kind := "desktop"
			if v.phone {
				kind = "phone"
			}
			t.Run(fmt.Sprintf("%s-%s-%d", lang, kind, v.w), func(t *testing.T) {
				nui.SetLang(lang)
				client.SetLanguage(lang, lang == "en")
				t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
				m := sample.New(false)
				task, err := m.CreateTask(t.Context(), client.NewTask{Title: "Paddock", Prompt: "Do x", ProjectPath: "web",
					Members: []client.Member{{Role: client.RoleLead, Program: "claude"}, {Program: "claude"}}})
				if err != nil {
					t.Fatal(err)
				}
				if task.Title != "Paddock" {
					t.Fatalf("the team is called %q", task.Title)
				}
				b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test", Phone: v.phone})
				t.Cleanup(func() { b.Close() })
				a := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
				t.Cleanup(a.Close)
				a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				view := a.View
				if v.phone {
					view = a.PhoneView("/sessions")
				}
				tt := ui.NewTester(view, v.w, 1400)
				for range 4 {
					tt.Frame()
				}
				shotTo(t, tt, fmt.Sprintf("conversations-project-once-%s-%s-%d.png", lang, kind, v.w))
				under := nui.T("Under {0}", task.Title)
				seen := map[ui.Rect]bool{}
				rows := 0
				for _, x := range tt.AccessAll() {
					if x.Role != ui.RoleButton || !strings.Contains(x.Name, task.Title) || seen[x.Bounds] {
						continue
					}
					// The rows of the new team: titled after the project.
					head, _, _ := strings.Cut(x.Name, nui.T("More"))
					if !strings.Contains(strings.ReplaceAll(head, under, ""), " "+task.Title) &&
						!strings.HasPrefix(strings.ReplaceAll(head, under, ""), task.Title) {
						continue
					}
					seen[x.Bounds] = true
					rest := strings.ReplaceAll(x.Name, under, "")
					// Only rows whose title is the project (the sample's
					// other rows name "Paddock" once, after the status).
					if !strings.Contains(rest, "· "+task.Title) && !strings.Contains(rest, " "+task.Title+" ") {
						continue
					}
					if n := strings.Count(rest, task.Title); n != 1 {
						t.Errorf("%q names the project %d times", x.Name, n)
					}
					rows++
				}
				if rows == 0 {
					t.Fatalf("no row of the new team in %q", tt.Texts())
				}
			})
		}
	}
}
