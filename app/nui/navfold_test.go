package nui_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/all"
)

// foldSample is the sample with finished members: three more under the
// passkey team's lead (asleep or done), and the pricing team's variants
// done and asleep.
type foldSample struct{ *sample.Mock }

func (s foldSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	for i := range w.Agents {
		switch w.Agents[i].ID {
		case "a-pv-agy":
			w.Agents[i].Status, w.Agents[i].Asleep, w.Agents[i].ReportStatus = client.StatusStopped, true, "done"
		case "a-pv-kimi":
			w.Agents[i].Status, w.Agents[i].ReportStatus = client.StatusIdle, "done"
		}
	}
	lead := w.Agents[0]
	for i, name := range []string{"Docs", "Migration", "Lint"} {
		x := lead
		x.ID, x.Name, x.ParentID, x.Role, x.ReportStatus = "a-fin-"+strconv.Itoa(i), name, lead.ID, client.RoleWorker, "done"
		x.Status, x.Asleep = client.StatusStopped, i != 1
		if i == 1 {
			x.Status = client.StatusIdle
		}
		w.Agents = append(w.Agents, x)
	}
	return w, err
}

func foldApp(t *testing.T, w int) (*nui.App, *ui.Tester) {
	t.Helper()
	b := nui.NewSourceBackend(foldSample{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	// a page that names no agent: the Graph shows a team open, whose cards
	// would answer for the sidebar's rows
	a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, w, 900)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

// A team with something waiting for the person is open, its finished
// members in one "N finished" row that opens them; a team with nothing
// waiting is folded, its row giving the count. The person's fold wins.
func TestSidebarFoldsTeams(t *testing.T) {
	client.SetLanguage("en", true)
	nui.SetLang("en")
	_, tt := foldApp(t, 1440)
	if !tt.HasText("Backend") || !tt.HasText("3 finished") {
		t.Fatalf("the waiting team is not open with its finished row: %q", tt.Texts())
	}
	for _, s := range []string{"Docs", "Migration", "Variant B", "Variant C"} {
		if tt.HasText(s) {
			t.Fatalf("%q shown: %q", s, tt.Texts())
		}
	}
	if r, ok := tt.Find("Projects"); ok {
		tt.Scroll(r.X+40, r.Y+65, 0, 90)
		tt.Frame()
	}
	if err := tt.Click("3 finished"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Docs") || !tt.HasText("Lint") {
		t.Fatalf("the finished row did not open: %q", tt.Texts())
	}
}

// Pictures of the sidebar with folded teams and "N finished", in Chinese:
// NUI_SHOTS=dir go test ./nui -run TestSidebarFoldShots.
func TestSidebarFoldShots(t *testing.T) {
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
	for _, w := range []int{1440, 1000} {
		a, tt := foldApp(t, w)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt.Frame()
		save := func(name string) {
			tt.SetScale(2)
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, name+"-"+strconv.Itoa(w)+".png"), tt.Image())
			tt.SetScale(1)
			tt.Frame()
		}
		save("sidebar-folded-zh")
		if tt.Click("3 个已完成") == nil {
			tt.Frame()
			save("sidebar-finished-open-zh")
		}
	}
}
