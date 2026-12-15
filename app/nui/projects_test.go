package nui_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/all"
)

// projectApps are two devices on one Hub (the sample): a desktop and a
// phone.
func projectApps(t *testing.T, m *sample.Mock, start string, w int) (*nui.App, *ui.Tester) {
	t.Helper()
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, w, 1300)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

func phoneBoard(t *testing.T, m *sample.Mock) *ui.Tester {
	t.Helper()
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.PhoneView("/board"), 402, 2400)
	for range 3 {
		tt.Frame()
	}
	return tt
}

// newTaskCards are the projects the "＋ New" menu's New conversation
// offers.
func newTaskCards(t *testing.T, m *sample.Mock) []string {
	t.Helper()
	a, _ := projectApps(t, m, "/settings", 1440)
	var out []string
	for _, p := range newmenu.Projects(a.Workspace()) {
		out = append(out, p.Name)
	}
	return out
}

// whereListed says in which lists a project's name shows: the sidebar,
// New task's cards and ⌘K on a desktop, the board on a phone.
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
	if slices.Contains(newTaskCards(t, m), name) {
		out = append(out, "new task")
	}
	if phoneBoard(t, m).HasText(name) {
		out = append(out, "phone")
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
	if got := whereListed(t, m, "Research"); len(got) != 4 {
		t.Fatalf("before: Research is listed in %v", got)
	}
	a, tt := projectApps(t, m, "/settings", 1440)
	if err := tt.RightClick("Research"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Menu(), "Start agents in this project") {
		t.Fatalf("menu %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("Remove from list…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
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
	if got := whereListed(t, m, "Platform"); len(got) != 4 {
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
		tt.Frame()
		if !slices.Contains(tt.Menu(), "Remove from list…") {
			t.Fatalf("%s: menu %q", state, tt.Menu())
		}
		if err := tt.ChooseMenuItem("Start agents in this project"); err == nil {
			t.Fatalf("%s: new work can start where the folder is not there", state)
		}
		if cards := newTaskCards(t, m); slices.Contains(cards, "Platform") {
			t.Fatalf("%s: New task offers Platform: %v", state, cards)
		}
		if p := phoneBoard(t, m); !p.HasText(mark) {
			t.Fatalf("%s: the phone has no mark: %q", state, p.Texts())
		}
	}
}

// Pictures (zh): the project menu, the confirm and the gone mark at 1440,
// the gone mark on a phone:
// NUI_SHOTS=dir go test ./nui -run TestProjectShots.
func TestProjectShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
	}()
	m := sample.New(false)
	m.SetProjectFolder("paddock", "gone")
	m.SetProjectFolder("web", "away")
	a, tt := projectApps(t, m, "/settings", 1440)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt.Frame()
	save := func(tt *ui.Tester, name string) {
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
		tt.SetScale(1)
		tt.Frame()
	}
	if err := tt.RightClick("Platform"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	save(tt, "project-menu-zh-1440.png")
	if err := tt.ChooseMenuItem("从列表移除…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	save(tt, "project-remove-confirm-zh-1440.png")
	pb := nui.NewSourceBackend(m, nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	pa := nui.New(pb, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(func() { pa.Close(); pb.Close() })
	pa.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	pt := ui.NewTester(pa.PhoneView("/board"), 402, 1400)
	for range 3 {
		pt.Frame()
	}
	save(pt, "project-gone-zh-phone.png")
}
