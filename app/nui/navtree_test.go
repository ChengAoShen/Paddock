package nui_test

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

type guideSample struct {
	*sample.Mock
	lead, member string
}

func (s guideSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	w.Projects = slices.DeleteFunc(w.Projects, func(p client.Project) bool { return p.ID != "web" })
	w.Tasks = slices.DeleteFunc(w.Tasks, func(t client.Task) bool { return t.ID != "t-passkey" })
	w.Agents = slices.DeleteFunc(w.Agents, func(a client.Agent) bool {
		return a.ID != "a-lead" && a.ID != "a-backend" && a.ID != "a-frontend"
	})
	for i := range w.Agents {
		switch w.Agents[i].ID {
		case "a-lead":
			w.Agents[i].Name, w.Agents[i].NameSource = s.lead, "user"
		case "a-backend":
			w.Agents[i].Name = s.member
		}
	}
	return w, err
}

func TestSidebarTreeGuides(t *testing.T) {
	checkSidebarTree(t, "", true)
}

// NUI_SHOTS=<dir> saves the same mock tree in both languages and themes.
func TestSidebarTreeGuideShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	checkSidebarTree(t, dir, false)
	checkSidebarSectionScroll(t, dir, 1440, 900)
}

func checkSidebarTree(t *testing.T, dir string, check bool) {
	t.Helper()
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	for _, lang := range []string{"en", "zh"} {
		for _, theme := range []string{"light", "dark"} {
			if check && testing.Short() && (lang == "en") != (theme == "light") {
				continue // -short: en-light and zh-dark
			}
			t.Run(lang+"-"+theme, func(t *testing.T) {
				nui.SetLang(lang)
				client.SetLanguage(lang, lang == "en")
				member := "Backend implementation with a long name that needs to fit inside the sidebar"
				if lang == "zh" {
					member = "负责后端实现的成员，他的名字很长，需要在侧栏中完整保留行的宽度"
				}
				lead := nui.T("Lead")
				b := nui.NewSourceBackend(guideSample{sample.New(false), lead, member}, nui.Platform{Sample: true})
				defer b.Close()
				st := b.Settings()
				st.Language, st.Theme = lang, theme
				_, _ = b.SaveSettings(st) // the sample is made in the language it starts in
				a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
				defer a.Close()
				tt := tester(t, a.View, 1440, 900)
				for range 4 {
					tt.Frame()
				}
				row := func(name string) ui.Rect {
					for _, e := range tt.AccessAll() {
						if (e.Name == name || name == "Paddock" && e.Bounds.H == 30 && strings.Contains(e.Name, name)) && e.Role == ui.RoleButton && e.Bounds.X < nui.NavW {
							return e.Bounds
						}
					}
					return ui.Rect{}
				}
				find := func(name string) ui.Rect {
					t.Helper()
					r := row(name)
					if r.W == 0 {
						t.Fatalf("missing sidebar row %q", name)
					}
					return r
				}
				project, parent, selected := find("Paddock"), find(lead), find(member)
				other := find(map[string]string{"en": "Sign-in page", "zh": "登录页"}[lang])
				last := other
				if selected.Y > other.Y {
					last = selected
				}
				save := func(state string) {
					if dir != "" {
						nuitest.SavePNG(t, filepath.Join(dir, lang+"-"+theme+"-"+state+".png"), tt.Image())
					}
				}
				hover := func(r ui.Rect) {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					tt.Frame()
				}
				hover(other)
				save("expanded")
				if check {
					heading, headerOK := tt.Find(nui.T("Projects"))
					folder, folderOK := tt.Find("Paddock")
					if !headerOK || !folderOK || folder.Y < project.Y || folder.Y >= project.Y+project.H || math.Abs(float64(heading.H-folder.H)) > .1 {
						t.Errorf("folder label %v and Projects heading %v should use the same font size", folder, heading)
					}
					for _, r := range []ui.Rect{parent, selected, other} {
						if r.X != project.X || r.W != project.W {
							t.Errorf("row %v has a different hit area from project %v", r, project)
						}
					}
					img := tt.Image()
					const memberIndent, guideOffset = 34, 28
					guideX, tickY := int(project.X)+guideOffset, int(last.Y+last.H/2)-1
					guide := img.At(guideX, tickY)
					if img.At(guideX+3, tickY) != guide || img.At(guideX, tickY-3) != guide || img.At(guideX, tickY+3) == guide {
						t.Error("the last branch must join its tick and end at the row center")
					}
					hover(selected)
					hovered := tt.Image()
					for _, x := range []int{guideX, guideX + 3, int(selected.X) + memberIndent + 2, int(selected.X+selected.W) - 2} {
						y := int(selected.Y+selected.H/2) - 1
						if img.At(x, y) != hovered.At(x, y) {
							t.Errorf("hover changed the selected row or its guide at (%d, %d)", x, y)
						}
					}
					// Clicking the indentation still opens the row, while its
					// hover fill starts to the right of the guide.
					hoverOther := tt.Image()
					tt.MoveTo(ui.Point{X: other.X + 2, Y: other.Y + other.H/2})
					tt.Frame()
					indentHover := tt.Image()
					y := int(other.Y + other.H/2)
					if indentHover.At(int(other.X)+2, y) != hoverOther.At(int(other.X)+2, y) ||
						indentHover.At(int(other.X)+memberIndent+3, y) == hoverOther.At(int(other.X)+memberIndent+3, y) {
						t.Error("hover from the indent should shade the content bounds")
					}
					tt.ClickAt(ui.Point{X: other.X + 2, Y: other.Y + other.H/2})
					tt.Frame()
					if a.Router.Path() != "/session/a-frontend" {
						t.Errorf("clicking the indent did not open the row: %s", a.Router.Path())
					}
				}
				fold := func(r ui.Rect, x float32) {
					tt.ClickAt(ui.Point{X: x, Y: r.Y + r.H/2})
					tt.MoveTo(ui.Point{X: 700, Y: 20})
					tt.Frame()
				}
				fold(parent, project.X+28)
				save("lead-collapsed")
				if row(member).W != 0 {
					t.Error("member visible after collapsing the lead")
				}
				fold(project, project.X+10)
				hover(find("Paddock"))
				save("project-collapsed")
				if row(lead).W != 0 {
					t.Error("lead visible after collapsing the project")
				}
				tt.ClickAt(ui.Point{X: project.X + project.W/2, Y: project.Y + project.H/2})
				tt.Frame()
				save("project-selected")
			})
		}
	}
}

type crowdedNavSample struct{ *sample.Mock }

func (s crowdedNavSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		for i := range 30 {
			id := fmt.Sprintf("extra-%02d", i)
			w.Projects = append(w.Projects, client.Project{ID: id, Name: "Workspace " + id})
			w.Devices = append(w.Devices, client.Device{ID: id, Name: "Machine " + id, Online: true})
		}
	}
	return w, err
}

func TestSidebarSectionScroll(t *testing.T) {
	for _, size := range [][2]int{{1440, 900}, {1000, 640}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			checkSidebarSectionScroll(t, "", size[0], size[1])
		})
	}
}

func checkSidebarSectionScroll(t *testing.T, dir string, width, height int) {
	t.Helper()
	nui.SetLang("zh")
	client.SetLanguage("zh", false)
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	b := nui.NewSourceBackend(crowdedNavSample{sample.New(false)}, nui.Platform{Sample: true})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/library/browser", Sync: true})
	defer a.Close()
	a.SaveSettings(func(st *nui.Settings) { st.Language, st.Theme = "zh", "light" })
	tt := tester(t, a.View, width, height)
	for range 4 {
		tt.Frame()
	}
	find := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %q", name)
		}
		return r
	}
	if width == 1000 {
		if err := tt.Click(nui.T("Projects")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		p := find("Paddock")
		tt.Scroll(ui.Point{X: p.X + 20, Y: p.Y + p.H/2}, 0, 180)
		tt.Frame()
		if find("Paddock").Y >= p.Y {
			t.Error("the Projects flyout did not scroll")
		}
		tt.Key(0, ui.KeyEscape)
		a.ToggleNav()
		tt.Frame()
	}
	// The sidebar lists no machines any more (Devices has its own entry).
	if tt.HasText("Machine extra-00") || tt.HasText("build-server") {
		t.Error("the sidebar still lists machines")
	}
	projectHead, overview := find(nui.T("Projects")), find(nui.T("Overview"))
	project := find("Paddock")
	tt.Scroll(ui.Point{X: projectHead.X + 30, Y: projectHead.Y + 30}, 0, 210)
	tt.Frame()
	if dir == "" {
		if find("Paddock").Y >= project.Y {
			t.Error("scrolling projects did not move the project list")
		}
		if find(nui.T("Projects")) != projectHead || find(nui.T("Overview")) != overview {
			t.Error("the page entries or the Projects header moved while scrolling")
		}
	}
	if dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "zh-light-projects-scrolled.png"), tt.Image())
	}
	if dir == "" {
		if err := tt.Click(nui.T("Projects")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("Workspace extra-00") {
			t.Error("Projects collapse left project rows")
		}
	}
}
