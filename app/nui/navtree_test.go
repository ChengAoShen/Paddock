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
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

type guideSample struct {
	*client.Mock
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
			t.Run(lang+"-"+theme, func(t *testing.T) {
				nui.SetLang(lang)
				client.SetLanguage(lang, lang == "en")
				member := "Backend implementation with a long name that needs to fit inside the sidebar"
				if lang == "zh" {
					member = "负责后端实现的成员，他的名字很长，需要在侧栏中完整保留行的宽度"
				}
				lead := nui.T("Lead")
				b := nui.NewSourceBackend(guideSample{client.NewMock(false), lead, member}, nui.Platform{Sample: true})
				defer b.Close()
				a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
				defer a.Close()
				a.SaveSettings(func(st *nui.Settings) { st.Language, st.Theme = lang, theme })
				tt := ui.NewTester(a.View, 1440, 900)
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
					tt.Move(r.X+r.W/2, r.Y+r.H/2)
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
					var machine ui.Rect
					for _, e := range tt.AccessAll() {
						if e.Role == ui.RoleButton && e.Bounds.H == 32 && strings.Contains(e.Name, "build-server") && e.Bounds.X < nui.NavW {
							machine = e.Bounds
							break
						}
					}
					if machine.X != project.X || machine.W != project.W {
						t.Errorf("project %v and machine %v have different widths or insets", project, machine)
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
					tt.Move(other.X+2, other.Y+other.H/2)
					tt.Frame()
					indentHover := tt.Image()
					y := int(other.Y + other.H/2)
					if indentHover.At(int(other.X)+2, y) != hoverOther.At(int(other.X)+2, y) ||
						indentHover.At(int(other.X)+memberIndent+3, y) == hoverOther.At(int(other.X)+memberIndent+3, y) {
						t.Error("hover from the indent should shade the content bounds")
					}
					tt.ClickAt(other.X+2, other.Y+other.H/2)
					tt.Frame()
					if a.Router.Path() != "/session/a-frontend" {
						t.Errorf("clicking the indent did not open the row: %s", a.Router.Path())
					}
				}
				fold := func(r ui.Rect, x float32) {
					tt.ClickAt(x, r.Y+r.H/2)
					tt.Move(700, 20)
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
				tt.ClickAt(project.X+project.W/2, project.Y+project.H/2)
				tt.Frame()
				save("project-selected")
			})
		}
	}
}

type crowdedNavSample struct{ *client.Mock }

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
	b := nui.NewSourceBackend(crowdedNavSample{client.NewMock(false)}, nui.Platform{Sample: true})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/browser", Sync: true})
	defer a.Close()
	a.SaveSettings(func(st *nui.Settings) { st.Language, st.Theme = "zh", "light" })
	tt := ui.NewTester(a.View, width, height)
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
		tt.Scroll(p.X+20, p.Y+p.H/2, 0, 180)
		tt.Frame()
		if find("Paddock").Y >= p.Y {
			t.Error("the Projects flyout did not scroll")
		}
		tt.Key(0, ui.KeyEscape)
		a.ToggleNav()
		tt.Frame()
	}
	projectHead, machineHead := find(nui.T("Projects")), find(nui.T("Machines"))
	project, machine := find("Paddock"), find("build-server")
	tt.Scroll(projectHead.X+30, projectHead.Y+30, 0, 210)
	tt.Frame()
	if dir == "" {
		if find("Paddock").Y >= project.Y || find("build-server").Y != machine.Y {
			t.Error("scrolling projects must move only the project list")
		}
	}
	if dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "zh-light-projects-scrolled.png"), tt.Image())
	}
	if machineHead.Y+38 < float32(height)-45 {
		tt.Scroll(machineHead.X+30, machineHead.Y+38, 0, 200)
		tt.Frame()
	}
	if dir == "" {
		if find("build-server").Y >= machine.Y {
			t.Error("scrolling machines must move its list")
		}
		if find(nui.T("Projects")) != projectHead || find(nui.T("Machines")) != machineHead {
			t.Error("the Projects and Machines headers moved while scrolling")
		}
	}
	if dir == "" {
		click := func(name string) {
			t.Helper()
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		click(nui.T("Projects"))
		if tt.HasText("Workspace extra-00") {
			t.Error("Projects collapse left project rows")
		}
		click(nui.T("Machines"))
		if tt.HasText("Machine extra-00") {
			t.Error("Machines collapse left machine rows")
		}
		click(nui.T("Projects"))
		if !tt.HasText("Workspace extra-00") || tt.HasText("Machine extra-00") {
			t.Error("reopening Projects changed the collapsed Machines section")
		}
	}

	if dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "zh-light-machines-scrolled.png"), tt.Image())
	}
}
