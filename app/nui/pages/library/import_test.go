package library

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

type viewOnly struct{ *sample.Mock }

func (s viewOnly) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Hub.Perm = "view"
		w = &cp
	}
	return w, err
}

const pasted = `{"mcpServers": {"notes": {"command": "npx", "args": ["-y", "notes-mcp"], "env": {"NOTES_API_KEY": "sk-live-1234567890abcdef"}}, "docs": {"url": "https://docs.example.com/mcp"}}}`

// A pasted config is planned, picked from, and imported; nothing is
// written before the yes. Back keeps what was pasted.
func TestImportPasted(t *testing.T) {
	m, tt := extApp(t, "/library?tab=mcp", nil)
	count := func() int { w, _ := m.Workspace(t.Context()); return len(w.Library) }
	was := count()
	nuitest.Click(t, tt, "Import")
	has(t, tt, "Import into the library", "Paste", "URL")
	if b, _ := tt.AccessByRole(ui.RoleButton, "Preview"); !b.Disabled {
		t.Error("Preview with nothing pasted")
	}
	tt.Type(pasted)
	nuitest.Click(t, tt, "Preview")
	has(t, tt, "Pasted config", "notes", "docs", "2 of 2 selected", "Import 2 items")
	nuitest.Click(t, tt, "Back")
	has(t, tt, "Paste")
	nuitest.Click(t, tt, "Preview")
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleCheckBox && x.Name == "docs" {
			tt.ClickAt(ui.Point{X: x.Bounds.X + x.Bounds.W/2, Y: x.Bounds.Y + x.Bounds.H/2})
			nuitest.Settle(tt)
		}
	}
	has(t, tt, "1 of 2 selected")
	if count() != was {
		t.Fatal("something was imported before the yes")
	}
	nuitest.Click(t, tt, "Import 1 item")
	has(t, tt, "Imported notes")
	if n := count(); n != was+1 {
		t.Fatalf("%d in the library, had %d", n, was)
	}
	nuitest.Click(t, tt, "Done")
	nuitest.Gone(t, tt, "Imported notes")
}

// Every way in is there, the Skills tab opening on skills; a bad source
// says why. A dropped file must be a zip.
func TestImportWays(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", nil)
	nuitest.Click(t, tt, "Import")
	has(t, tt, "Folder", "Zip", "Git", "Agents")
	nuitest.Click(t, tt, "Git")
	has(t, tt, "Branch or tag", "Folder in the repository")
	nuitest.Click(t, tt, "Agents")
	has(t, tt, "All agents")
	nuitest.Click(t, tt, "Preview")
	has(t, tt, "selected", "Select all")
	nuitest.Click(t, tt, "Back", "Zip")
	at, _ := tt.Find("Drop a zip of skills, or click to choose")
	drop := func(name string) {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		z.Close()
		f.Close()
		tt.DropFiles(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2}, path)
		nuitest.Settle(tt)
	}
	drop("skills.txt")
	has(t, tt, "Drop a .zip file")
	drop("skills.zip")
	nuitest.Gone(t, tt, "Drop a .zip file")
	has(t, tt, "skills.zip")
}

// The import's steps in pictures, light and dark, on a computer and a
// phone: NUI_SHOTS=<dir>. No page test had ever drawn them.
func TestImportShots(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, phone := range []bool{false, true} {
			name := theme
			if phone {
				name += "-phone"
			}
			t.Run(name, func(t *testing.T) {
				m := sample.New(false)
				m.SetCatalogState(false, false, 0, 0)
				a, _ := nuitest.App(t, m, "zh", "/library?tab=mcp", nui.Platform{Sample: true, ShellVersion: "test", Phone: phone, NoSampleChip: true})
				a.SaveSettings(func(st *nui.Settings) { st.Theme = theme })
				view, w, h := a.View, float32(1200), float32(900)
				if phone {
					view, w, h = a.PhoneView("/library?tab=mcp"), 402, 874
				}
				tt := nuitest.Window(t, view, w, h)
				shot := func(step string) { nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "import-"+step+"-"+name) }
				click := func(words ...string) {
					t.Helper()
					for _, x := range words {
						nuitest.Click(t, tt, nui.T(x))
					}
				}
				click("Import")
				shot("paste")
				tt.Type(pasted)
				click("Preview")
				nuitest.Click(t, tt, "npx -y notes-mcp")
				shot("plan")
				click("Back", "URL")
				shot("url")
				click("Agents")
				shot("agents")
				click("Skills", "Git")
				shot("git")
				click("Zip")
				shot("zip")
				click("Agents", "Preview")
				for _, x := range tt.AccessAll() {
					if x.Role == ui.RoleCheckBox && !x.Disabled && x.Name != nui.T("Select all") {
						nuitest.Click(t, tt, x.Name)
						break
					}
				}
				shot("plan-skills")
				for _, x := range tt.AccessAll() {
					if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, "导入 ") {
						nuitest.Click(t, tt, x.Name)
						shot("done")
						return
					}
				}
				t.Error("nothing to import")
			})
		}
	}
}
