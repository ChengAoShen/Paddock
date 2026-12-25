package nui_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// projectApps are two devices on one Hub (the sample): a desktop and a
// phone.
func projectApps(t *testing.T, m *sample.Mock, start string, w int) (*nui.App, *ui.Tester) {
	t.Helper()
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := tester(t, a.View, w, 1300)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

// whereListed says in which lists a project's name shows: the sidebar and
// ⌘K.
func whereListed(t *testing.T, m *sample.Mock, name string) []string {
	t.Helper()
	var out []string
	_, tt := projectApps(t, m, "/settings", 1440)
	if tt.HasText(name) {
		out = append(out, "sidebar")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("#" + name[:4])
	tt.Frame()
	if strings.Contains(strings.Join(paletteTexts(tt), " "), name) {
		out = append(out, "⌘K")
	}
	return out
}

// "Remove from list" in a project's menu: the confirm says how many
// conversations it archives; afterwards the project is in no list on
// any device (sidebar, New task, ⌘K, the phone's board), and its
// conversations are in the archive.
func TestProjectRemoveFromList(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := sample.New(false)
	if got := whereListed(t, m, "Research"); len(got) != 2 {
		t.Fatalf("before: Research is listed in %v", got)
	}
	a, tt := projectApps(t, m, "/settings", 1440)
	choose(t, tt, "Research", "Remove from list…")
	tt.Frame()
	ids, _ := client.ProjectConversations(a.Workspace(), "paddock")
	if len(ids) < 2 {
		t.Fatalf("Research has %v", ids)
	}
	for _, s := range []string{"Remove “Research” from the list?", "Its " + strconv.Itoa(len(ids)) + " conversations are archived. You can restore them from Conversations.", "Files on disk stay as they are."} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the confirm: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tt.HasText("Remove “Research” from the list?") {
		t.Fatal("the confirm stayed open")
	}
	if slices.ContainsFunc(a.Workspace().Projects, func(p client.Project) bool { return p.ID == "paddock" }) || tt.HasText("Research") {
		t.Fatalf("Research still listed: %q", tt.Texts())
	}
	if got := whereListed(t, m, "Research"); len(got) != 0 {
		t.Fatalf("after: Research is listed in %v", got)
	}
	if got := whereListed(t, m, "Platform"); len(got) != 2 {
		t.Fatalf("Platform went too: listed in %v", got)
	}
	rows, _ := m.List(t.Context(), client.ConvFilter{Archived: "only"}, "")
	n := 0
	for _, r := range rows {
		if slices.Contains(ids, r.ID) {
			n++
		}
	}
	if n == 0 {
		t.Fatal("the archive does not have Research's conversations")
	}
}

// A project whose folder is not there (deleted, or on a disk that is not
// connected) says so in one line under its row (and on the phone),
// offers no new work in it and keeps "Remove from list".
func TestProjectFolderGone(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	for state, mark := range map[string]string{"gone": "Folder no longer exists", "away": "Disk not connected"} {
		m := sample.New(false)
		m.SetProjectFolder("infra", state)
		_, tt := projectApps(t, m, "/settings", 1440)
		if !tt.HasText(mark) {
			t.Fatalf("%s: no mark: %q", state, tt.Texts())
		}
		if err := tt.RightClick("Platform"); err != nil {
			t.Fatal(err)
		}
		if item, ok := tt.AccessByRole(ui.RoleMenuItem, "Start agents in this project"); !ok || !item.Disabled {
			t.Fatalf("%s: new work can start where the folder is not there: %+v", state, item)
		}
		if item, ok := tt.AccessByRole(ui.RoleMenuItem, "Remove from list…"); !ok || item.Disabled {
			t.Fatalf("%s: it cannot be taken off the list: %+v", state, item)
		}
	}
}
