// Package newtask is the native start page (frontend/src/pages/
// newtask.tsx), "Start agents in a project": the user picks the project,
// a workflow (the shape of the tree it plants: a single agent, a lead
// and workers, versions, a loop, a review loop, a pipeline, a schedule,
// a trigger, a watch), its rules, its agents and the prompt, and starts
// it. A team starts as a task (Source.CreateTask); the other workflows
// through client.WorkspaceAPI.StartWorkflow.
package newtask

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "new", Title: "Start agents in a project", MaxWidth: 1080, View: view})
}

func view(c *ui.Context, p *nui.Page) {
	persistPresets(p.App)
	root := ui.Column(c)
	f := ui.Local(root, "newtask", newForm)
	f.app = p.App
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		if q := p.Query("parent"); f.inited && q != f.asked {
			// another agent's "＋" while the page shows: a form for it
			*f = newForm()
			f.app = p.App
		}
		if !f.inited {
			f.inited = true
			f.asked = p.Query("parent")
			f.members = membersFor(w, f.workflow())
			want := p.Query("project")
			if par, ok := parentOf(w, f.asked); ok && nui.Can(w, "full") { // a device that may not add agents gets the plain page
				f.parent, want = par.ID, nui.ProjectOf(w, par)
				f.members = []client.Member{DefaultMember(w, par.Program)}
			}
			// What was typed where the task was asked for (the Overview's
			// line to a Secretary Bot that is off) is the prompt.
			if q := p.Query("prompt"); q != "" && f.prompt == "" {
				f.prompt = q
			}
			f.project = "new"
			for _, pr := range w.Projects {
				if pr.NoNewWork() && pr.ID != want {
					continue // nothing new starts where its folder is gone
				}
				if f.project == "new" || pr.ID == want {
					f.project = pr.ID
				}
			}
		}
		if f.created != nil {
			created(c, p, f)
			return
		}
		if p.Phone {
			if !p.SystemBar {
				ui.Text(c, nui.T("Start agents in a project")).FontSize(26).Bold().Padding(6, 0, 10, 0).TextColor(nui.Tok(c).Text)
			}
		} else {
			nui.PageHead(c, nui.T("Start agents in a project"), "", nil)
		}
		ww, _ := c.Size()
		if !p.Phone && ww >= 1100 {
			ui.Row(c).AlignItems(ui.Start).Gap(20).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(16).Children(func() { steps(c, p, w, f) })
				// Held in view while the steps scroll: Start stays at hand
				// however many agents the team has.
				ui.Column(c).Width(nui.AsideW).Shrink(0).Gap(16).Sticky().Top(16).Children(func() { side(c, p, w, f, false) })
			})
			return
		}
		ui.Column(c).Gap(16).Children(func() {
			steps(c, p, w, f)
			side(c, p, w, f, true)
		})
	})
}

// card is a step's card (.card.pad.col).
func card(c *ui.Context, key string) ui.Element {
	return nui.Card(c.Key(key)).Padding(14, 16).Gap(8)
}

func steps(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	kind := f.kind()
	n := 0
	step := func(label string) {
		n++
		nui.StepLabel(c, n, label)
	}
	if f.parent != "" {
		// Under a running agent: its project and its team are theirs, so
		// neither a project nor a workflow is to choose.
		card(c, "parent").Children(func() { underView(c, p, w, f) })
	} else {
		card(c, "project").Children(func() {
			step(nui.T("Project"))
			// No title field: few filled it in, and a task left without one is
			// named after its prompt.
			projects(c, p, w, f)
		})
		card(c, "workflow").Children(func() {
			step(nui.T("Workflow"))
			workflowCards(c, p, w, f)
		})
	}
	// The step's head; with more than one agent, "Set all ▾" gives every
	// agent one permission.
	head := func(label string) {
		ui.Row(c).Gap(8).Children(func() {
			step(label)
			ui.Spacer(c)
			if len(f.flat()) > 1 {
				if mode := nui.SetAllMenu(c.Key("set-all")); mode != "" {
					f.setAll(w, mode)
				}
			}
		})
	}
	if f.parent != "" {
		// One agent, its task the prompt: no team, roles, advisor or
		// review to set (AddAgent takes none of them).
		card(c, "agents").Children(func() {
			step(nui.T("Agent program"))
			if len(f.members) > 0 {
				memberRow(c, p, w, &f.members[0], true, nil, nil, false)
			}
		})
	} else if kind == kPipeline {
		card(c, "stages").Children(func() {
			head(nui.T("Stages"))
			stagesView(c, p, w, f)
		})
	} else {
		card(c, "agents").Children(func() {
			head(nui.T("Agents"))
			agents(c, p, w, f, kind)
		})
	}
	card(c, "prompt").Children(func() {
		// The step says what it is for; the box under it is named the
		// prompt (promptView).
		label := nui.T("What the agents do")
		if kind == kSolo {
			label = nui.T("What the agent does")
		}
		if kind == kGoal {
			label = nui.T("Goal")
		}
		step(label)
		promptView(c, p, w, f, kind)
	})
}

// ── 1 Project ───────────────────────────────────────────────

func projects(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	k := nui.Tok(c)
	// A list, not a grid of cards: tens or hundreds of projects stay one
	// short box, searched and scrolled, the most recently used first.
	list := openProjects(w)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if len(list) > projectsSearchFrom {
			nui.SearchField(c.Key("p:q"), &f.projQ, nui.T("Search projects")).Grow(1).MinWidth(0)
		}
		add := nui.Btn(c.Key("p:new"), nui.T("New project…"), "plus", nui.BtnGhost, nui.BtnSm)
		if f.project == "new" {
			add.Background(k.AccentSoft).TextColor(k.AccentInk)
		}
		if add.Clicked() {
			f.project = "new"
		}
	})
	if f.project == "new" {
		ui.Column(c).Gap(4).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				nui.TextBox(c, &f.newPath, "~/Projects/my-app").Font(nui.Mono).AutoFocus().Tooltip(nui.T("A folder or a git repository on the Hub")).
					Grow(1).MinWidth(0)
				browseButton(c, p, w, f)
			})
			// The project takes its folder's name (the Hub names it so).
			if name := folderName(f.newPath); name != "" {
				nui.Faint(c, nui.T("The project is named {0}, as its folder", name)).Padding(0, 2)
			}
		})
		pickerDialog(c, p, w, f)
	}
	shown := filterProjects(list, f.projQ)
	if len(list) > 0 {
		box := nui.Scroll(c.Key("p:list")).MaxHeight(projectsRows*projectRowH + 8)
		box.Radius(nui.RTile).Border(1, k.FieldBorder).Background(k.FieldBG).Children(func() {
			ui.Column(c).Padding(4).Gap(1).Children(func() {
				if len(shown) == 0 {
					nui.Faint(c, nui.T("No matches")).Padding(8, 10)
				}
				for _, pr := range shown {
					projectRow(c, f, pr)
				}
			})
		})
	}
	ui.Row(c).Gap(8).MinWidth(0).Children(func() {
		nui.SectLabel(c, nui.T("Branch (optional)")).Shrink(0).SingleLine()
		nui.TextBox(c, &f.branch, "paddock/…").Font(nui.Mono).Width(260).MinWidth(0).Shrink(1)
	})
}

const (
	projectsSearchFrom = 5  // more projects than this: a search field
	projectsRows       = 6  // rows in sight before the list scrolls
	projectRowH        = 34 // a row's height
)

// openProjects are the projects new work can start in, the one used last first.
func openProjects(w *client.Workspace) []client.Project {
	last := map[string]int64{}
	for _, t := range w.Tasks {
		if u := t.Updated.Unix(); u > last[t.ProjectID] {
			last[t.ProjectID] = u
		}
	}
	var out []client.Project
	for _, pr := range w.Projects {
		if !pr.NoNewWork() { // nothing new starts where its folder is gone
			out = append(out, pr)
		}
	}
	slices.SortStableFunc(out, func(a, b client.Project) int { return cmp.Compare(last[b.ID], last[a.ID]) })
	return out
}

func filterProjects(list []client.Project, q string) []client.Project {
	q = strings.ToLower(trim(q))
	if q == "" {
		return list
	}
	var out []client.Project
	for _, pr := range list {
		if strings.Contains(strings.ToLower(pr.Name), q) || strings.Contains(strings.ToLower(pr.Path), q) {
			out = append(out, pr)
		}
	}
	return out
}

// folderName is the last part of a typed folder, as the Hub names a new project.
func folderName(path string) string {
	path = strings.TrimRight(trim(path), "/\\")
	if path == "" || path == "~" {
		return ""
	}
	return filepath.Base(filepath.FromSlash(path))
}

// projectRow is one project in the list: its name, the folder it is in
// (only where the name is not the folder's own), its branch.
func projectRow(c *ui.Context, f *form, pr client.Project) {
	k := nui.Tok(c)
	on := pr.ID == f.project
	b := ui.ButtonBase(c.Key("p:"+pr.ID)).Height(projectRowH-1).Padding(0, 10).Gap(9).Radius(nui.RItem).Justify(ui.Start).
		Tooltip(pr.Path).Label(pr.Name)
	if on {
		b.Background(k.AccentSoft)
	} else if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		ic := nui.Icon(c, "folder", 15).TextColor(k.Text3)
		if on {
			ic.TextColor(k.AccentInk)
		}
		name := ui.Text(c, pr.Name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
		if on {
			name.TextColor(k.AccentInk)
		}
		ui.Text(c, pr.Path).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1).MinWidth(0).Grow(1)
		if pr.Branch != "" {
			ui.Text(c, pr.Branch).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.Text2).Height(18).Padding(0, 7).
				Radius(nui.RTag).Background(k.Well).SingleLine().Shrink(0).AlignContent(ui.Center)
		}
		if on {
			nui.Icon(c, "check", 12).TextColor(k.AccentInk)
		}
	})
	if b.Clicked() {
		f.project = pr.ID
	}
}

// ── 2 Workflow ──────────────────────────────────────────────

func colorsOf(c *ui.Context, w *client.Workspace, ms []client.Member) []ui.Color {
	k := nui.Tok(c)
	out := make([]ui.Color, len(ms))
	for i, m := range ms {
		out[i] = vendorColor(iconOf(w, m.Program), k.Accent)
	}
	return out
}

// workflowCards are the cards in their groups, each under a quiet label:
// team shapes, a goal, an automatic rule (which opens the rule editor).
func workflowCards(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	for _, g := range groups {
		nui.SectLabel(c.Key("g:"+g), nui.T(g)).PaddingTop(4)
		cardGroup(c, p, w, f, g)
	}
}

func cardGroup(c *ui.Context, p *nui.Page, w *client.Workspace, f *form, group string) {
	k := nui.Tok(c)
	minW := float32(190)
	if ww, _ := c.Size(); ww < 600 {
		minW = 150
	}
	// In the step's card, beside the side column where there is one: its
	// columns right from the first frame (nui.Room).
	inset := float32(34)
	if ww, _ := c.Size(); !p.Phone && ww >= 1100 {
		inset += nui.AsideW + 20
	}
	nui.CardGridIn(c.Key("cards:"+group), minW, 0, 10, inset).Children(func() {
		for _, x := range allWorkflows(p.App) {
			if x.Group != group {
				continue
			}
			on := x.ID == f.wfID
			name, tip := nui.T(x.Name), nui.T(x.Desc)
			mk, colors := x.Kind, []ui.Color(nil)
			if x.Preset != nil {
				name = x.Name
				var names []string
				for _, m := range x.Preset.Members {
					names = append(names, nameOf(w, m.Program))
				}
				tip = strings.Join(names, ", ")
				colors = colorsOf(c, w, x.Preset.Members)
				if len(x.Preset.Members) <= 1 && isTeam(x.Kind) && x.Kind != kAdvised {
					mk = kSolo
				}
			}
			b := nui.Frost(c, ui.ButtonBase(c.Key("wf:"+x.ID)).Padding(12).Gap(8).Radius(nui.RCard)).
				Column().AlignItems(ui.Stretch).Tooltip(tip).Label(name)
			if on {
				b.BorderColor(k.Accent).Shadow(0, 0, 0, 1, k.Accent)
			} else if b.Hovered() {
				b.Shadow(0, 4, 18, 0, ui.RGBA(30, 40, 80, .1))
			}
			xx := x
			b.Children(func() {
				nui.Well(c).Height(72).Margin(-2, -2, 0, -2).Radius(nui.RTag).Center().Children(func() {
					MiniTree(c, mk, colors)
				})
				ui.Row(c).Gap(4).Children(func() {
					ui.Text(c, name).FontSize(nui.FSSm).Bold().TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
					if xx.Preset != nil {
						if nui.IconBtn(c.Key("tpl-rename:"+xx.Preset.ID), "edit", nui.T("Rename template"), 10).Size(18, 18).Clicked() {
							f.renaming = &rename{id: xx.Preset.ID, name: xx.Preset.Name}
						}
						if nui.IconBtn(c.Key("tpl-drop:"+xx.Preset.ID), "xmark", nui.T("Delete template"), 10).Size(18, 18).Clicked() {
							dropPreset(p.App, f, xx.Preset.ID)
						}
					}
				})
			})
			if b.Clicked() {
				if xx.Kind == kAuto {
					autoRule(p, w, f)
					continue
				}
				choose(w, f, xx)
			}
		}
	})
	if group == gShape {
		renameRow(p.App, c, f)
	}
}

// rename is a template being renamed.
type rename struct{ id, name string }

// renameRow is the field that renames a template (its card's pencil).
func renameRow(a *nui.App, c *ui.Context, f *form) {
	r := f.renaming
	if r == nil {
		return
	}
	if findPreset(a, r.id) == nil {
		f.renaming = nil
		return
	}
	done := func() {
		if p := findPreset(a, r.id); p != nil && trim(r.name) != "" {
			p.Name = trim(r.name)
		}
		f.renaming = nil
	}
	ui.Row(c.Key("tpl-renaming")).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, nui.T("Rename template")).FontSize(nui.FSSm).TextColor(nui.Tok(c).Text2).Shrink(0)
		in := nui.TextBox(c, &r.name, nui.T("Template name")).AutoFocus().Width(220).MinHeight(28).Height(28)
		if in.Submitted() {
			done()
			return
		}
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(trim(r.name) == "").Clicked() {
			done()
			return
		}
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
			f.renaming = nil
		}
	})
}

func choose(w *client.Workspace, f *form, x workflow) {
	f.wfID, f.saving = x.ID, nil
	f.members = membersFor(w, x)
	if x.Preset != nil {
		// A template keeps its advisor; one saved without (or before
		// advisors) has none.
		f.adv.on = x.Preset.Advisor != nil
		if a := x.Preset.Advisor; a != nil {
			f.adv.spec = *a
			f.rev = reviewWhen{on: a.ReviewDone, set: true, by: client.ReviewByAdvisor} // review.go
		} else if x.Kind == kAdvised {
			f.adv.spec = client.DefaultAdvisorSpec()
		}
		fillAdvisor(w, f)
	}
	if x.Kind == kPipeline {
		f.stages = stagesFor(w, x)
	}
}

func dropPreset(a *nui.App, f *form, id string) {
	kind := f.kind()
	removePreset(a, id)
	if f.wfID == "preset:"+id {
		f.wfID = kind
	}
	if f.renaming != nil && f.renaming.id == id {
		f.renaming = nil
	}
}

func savePreset(a *nui.App, f *form) {
	if f.saving == nil {
		return
	}
	name := trim(*f.saving)
	if name == "" {
		return
	}
	shape := f.team()
	if shape == "" {
		shape = f.kind()
	}
	pr := preset{ID: newPresetID(), Name: name, Shape: shape, Members: append([]client.Member{}, f.members...)}
	if f.kind() == kPipeline {
		pr.Stages = copyStages(f.stages)
	}
	pr.Advisor = f.advisorSpec()
	pageStateOf(a).presets = append(pageStateOf(a).presets, pr)
	f.wfID, f.saving = "preset:"+pr.ID, nil
}

// updatePreset writes the form's agents (or stages) and advisor over the
// template chosen; the names and duties stay while the agents are as many.
func updatePreset(a *nui.App, f *form) {
	p := findPreset(a, strings.TrimPrefix(f.wfID, "preset:"))
	if p == nil {
		return
	}
	shape := f.team()
	if shape == "" {
		shape = f.kind()
	}
	if len(f.members) != len(p.Members) {
		p.Names, p.Duties = nil, nil
	}
	p.Shape, p.Members, p.Stages = shape, append([]client.Member{}, f.members...), nil
	if f.kind() == kPipeline {
		p.Stages = copyStages(f.stages)
	}
	p.Advisor = f.advisorSpec()
	f.note = nui.T("Template updated")
}

// saveAs is the Save as template button, then its name field; with a
// template chosen, Update template beside it.
func saveAs(a *nui.App, c *ui.Context, f *form, disabled bool) {
	if f.saving == nil {
		ui.Row(c).Gap(4).Children(func() {
			if strings.HasPrefix(f.wfID, "preset:") && findPreset(a, strings.TrimPrefix(f.wfID, "preset:")) != nil &&
				nui.Btn(c, nui.T("Update template"), "sync", nui.BtnGhost, nui.BtnSm).Disabled(disabled).
					Tooltip(nui.T("Save these agents over the template chosen")).Clicked() {
				updatePreset(a, f)
			}
			if nui.Btn(c, nui.T("Save as template"), "plus", nui.BtnGhost, nui.BtnSm).Disabled(disabled).Clicked() {
				s := ""
				f.saving = &s
			}
		})
		return
	}
	ui.Row(c).Gap(4).Children(func() {
		in := nui.TextBox(c, f.saving, nui.T("e.g. Frontend + backend + tests")).AutoFocus().Width(200).MinHeight(28).Height(28)
		if in.Submitted() {
			savePreset(a, f)
			return
		}
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(trim(*f.saving) == "").Clicked() {
			savePreset(a, f)
			return
		}
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
			f.saving = nil
		}
	})
}

// ── The prompt ──────────────────────────────────────────────

func promptView(c *ui.Context, p *nui.Page, w *client.Workspace, f *form, kind string) {
	k := nui.Tok(c)
	if kind != kGoal {
		nui.SectLabel(c, nui.T("Prompt"))
	}
	ph := nui.T("What should the agents do? Optional: left empty, the lead waits for your first message")
	switch {
	case kind == kSolo || kind == kAdvised:
		ph = nui.T("What should the agent do? You can leave it empty")
	case kind == kVariants || kind == kPipeline:
		ph = nui.T("What should the agents do? Screenshots welcome")
	case kind == kGoal:
		ph = nui.T("What should be true when it is done?")
	}
	if f.parent != "" {
		ph = nui.T("What to change, where, and how to know it is done") // it starts on it
	}
	svc := c.Services()
	area := nui.TextAreaBox(c, &f.prompt, ph).Lines(6, 16).FontSize(nui.FS)
	area.OnTextKey(func(tk ui.TextKey) bool {
		if tk.Key == ui.KeyEnter && (tk.Mods&(ui.Cmd|ui.Ctrl)) != 0 {
			svc.Invalidate()
			p.App.Update(func() { start(p, w, f) })
			return true
		}
		return false
	})
	if f.parent != "" {
		return // an agent added to a team takes its task as text only
	}
	area.OnPaste(func(string) bool {
		d := svc.ReadClipboardData(transfer.PNG, transfer.FileList)
		if b, err := d.Read(transfer.PNG); err == nil && len(b) > 0 {
			addImage(f, b, "image/png")
			svc.Invalidate()
			return true
		}
		if files, _ := d.Files(); len(files) > 0 {
			addFiles(f, files)
			svc.Invalidate()
			return true
		}
		return false
	})
	files, over := nui.DropFiles(area)
	if len(files) > 0 {
		addFiles(f, files)
	}
	if over {
		area.BorderColor(k.Accent).Shadow(0, 0, 0, 3, k.AccentSoft)
	}
	if f.note != "" {
		nui.Faint(c, f.note)
	}
	if kind == kGoal {
		nui.TextBox(c.Key("check"), &f.check, nui.T("Check command (optional)")).Font(nui.Mono)
		nui.Faint(c, nui.T("Run in this folder; the goal is met only when it exits 0."))
	}
	if len(f.images) > 0 {
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for i, im := range f.images {
				if im.img == nil {
					continue
				}
				h := float32(52)
				bw, bh := ui.ImageSize(im.img)
				if bh <= 0 {
					bh = 1
				}
				wdt := h * bw / bh
				b := ui.ButtonBase(c.Key(fmt.Sprint("img", i))).Size(wdt, h).Radius(6).Clip().Border(1, k.BtnBorder).
					Tooltip(nui.T("Remove")).Label(nui.T("Remove"))
				b.Children(func() { ui.Image(c, im.img).Size(wdt, h) })
				if b.Clicked() {
					f.images = append(f.images[:i:i], f.images[i+1:]...)
				}
			}
		})
	}
}

func addImage(f *form, data []byte, mt string) {
	img, _, err := nui.DecodePicture(data, 400)
	if err != nil || img == nil {
		return
	}
	f.images = append(f.images, image{data: base64.StdEncoding.EncodeToString(data), mime: mt, img: img})
}

// addFiles takes the pictures of files dropped or pasted; a new task
// takes no other files.
func addFiles(f *form, paths []string) {
	f.note = ""
	for _, path := range paths {
		mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
		if !strings.HasPrefix(mt, "image/") {
			f.note = nui.T("Only images can be attached here. Add other files in the conversation.")
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			f.note = nui.ErrText(err)
			continue
		}
		addImage(f, b, mt)
	}
}

// ── The right column ────────────────────────────────────────

// side is the preview and the start card; pin keeps the start card at the
// bottom of the view while the steps above it scroll (one column).
func side(c *ui.Context, p *nui.Page, w *client.Workspace, f *form, pin bool) {
	k := nui.Tok(c)
	kind, team := f.kind(), f.team()
	if team == "" {
		team = kSolo
	}
	wf := f.workflow()
	if f.parent == "" { // under a parent there is no team shape to preview
		previewCard(c, w, f, kind, team, wf)
	}
	startCard := card(c, "start")
	if pin {
		startCard.Sticky().Bottom(8).Background(k.SheetBG) // the sheet: what scrolls behind does not show through
	}
	startCard.Children(func() { startView(c, p, w, f) })
}

func previewCard(c *ui.Context, w *client.Workspace, f *form, kind, team string, wf workflow) {
	k := nui.Tok(c)
	card(c, "preview").Children(func() {
		proj := ""
		if f.project == "new" {
			proj = nui.T("New project")
			if path := f.path(w); path != "" {
				parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
				if len(parts) > 0 {
					proj = parts[len(parts)-1]
				}
			}
		} else {
			for _, pr := range w.Projects {
				if pr.ID == f.project {
					proj = pr.Name
				}
			}
		}
		wfName := nui.T(builtinName(kind))
		if wf.Preset != nil {
			wfName = wf.Name
		}
		ui.Row(c).Gap(0).Children(func() {
			ui.Text(c, proj).FontSize(nui.FSSm).Bold().TextColor(k.Text).SingleLine().Shrink(1)
			ui.Text(c, " · "+wfName).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(1)
		})
		nui.Well(c).Padding(6, 0, 2, 0).AlignItems(ui.Center).Clip().Children(func() {
			preview(c, w, f, kind, team)
		})
	})
}

func startView(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	k := nui.Tok(c)
	// The agents' permissions, as their rows set them.
	// One line; a narrow card breaks it between the parts only.
	if parts := f.permParts(); len(parts) > 0 {
		nui.SectLabel(c, nui.T("Permissions"))
		ui.Row(c).Wrap().Gap(4).Label(strings.Join(parts, " · ")).Children(func() {
			for i, s := range parts {
				if i < len(parts)-1 {
					s += " ·"
				}
				ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
			}
		})
	}
	if f.err != "" {
		nui.ErrorText(c, f.err)
	}
	missing := f.missing(w)
	label, icon := nui.T("Start"), "play"
	if f.busy {
		icon = ""
	}
	tip2 := missing
	if tip2 == "" {
		tip2 = nui.T("⌘⏎ also starts it.")
	}
	b := nui.Btn(c, label, icon, nui.BtnPrimary, nui.BtnMd).Radius(nui.RBtnLg).Padding(0, 14).Justify(ui.Center).
		Disabled(f.busy || missing != "").Tooltip(tip2)
	if b.Clicked() {
		start(p, w, f)
	}
	if missing != "" {
		nui.Faint(c, missing)
	}
}

// start starts the team or the workflow, then opens its lead.
func start(p *nui.Page, w *client.Workspace, f *form) {
	if f.busy || f.missing(w) != "" {
		return
	}
	f.busy, f.err = true, ""
	f.fixModes(w)
	if f.parent != "" {
		startUnder(p, f)
		return
	}
	kind := f.kind()
	app := p.App
	var lead string
	var info *client.WorkflowInfo
	nt := client.NewTask{Title: f.title, Prompt: f.prompt, Images: f.imageInputs(), ProjectPath: f.path(w),
		Branch: trim(f.branch), Template: kind, Members: f.members, Advisor: f.advisorSpec(), Review: f.reviewRule()}
	goal := ""
	var goalImages []client.ImageInput
	if kind == kGoal {
		// One agent, its goal set at start: the same goal as "Set a
		// goal…" in a conversation (its first turn is the goal's, and the
		// pictures go with it).
		nt.Template, nt.Prompt, goal = kSolo, "", trim(f.prompt)
		nt.Images, goalImages = nil, nt.Images
	}
	spec := f.spec(w)
	app.Do(func(ctx context.Context, s client.Source) error {
		var err error
		if isTeam(kind) || goal != "" {
			var t *client.Task
			if t, err = s.CreateTask(ctx, nt); err == nil && t != nil {
				lead = t.Lead
			}
			if err == nil && goal != "" {
				b, ok := s.(client.SessionAPI)
				switch {
				case !ok:
					err = client.ErrUnsupported
				case lead == "":
					err = errors.New(nui.T("The agent did not start."))
				case len(goalImages) > 0:
					if gi, ok := s.(client.SessionAPI); ok {
						err = gi.SetGoalWithImages(ctx, lead, goal, trim(f.check), goalImages)
					} else {
						err = b.ControlGoal(ctx, lead, client.GoalSet, goal, trim(f.check))
					}
				default:
					err = b.ControlGoal(ctx, lead, client.GoalSet, goal, trim(f.check))
				}
			}
		} else if wf, ok := s.(client.WorkspaceAPI); !ok {
			err = client.ErrUnsupported
		} else if info, err = wf.StartWorkflow(ctx, spec); err == nil && info != nil && info.TaskID != "" {
			if ws, err2 := s.Workspace(ctx); err2 == nil {
				for _, t := range ws.Tasks {
					if t.ID == info.TaskID {
						lead = t.Lead
					}
				}
			}
		}
		app.Update(func() {
			f.busy = false
			if err != nil {
				f.err = nui.ErrText(err)
				if strings.Contains(err.Error(), "has not allowed Paddock to read") {
					_, machine := pickMachine(w, f)
					f.err = folderErrText(err, machine)
				}
				return
			}
			switch {
			case info != nil && info.WebhookURL != "":
				f.created = info
			case lead != "":
				p.Go("/session/" + lead)
			default:
				p.Go("/board")
			}
		})
		return nil
	}, nil)
}

// created shows a trigger's webhook once it is made.
func created(c *ui.Context, p *nui.Page, f *form) {
	k := nui.Tok(c)
	ui.Column(c).MaxWidth(640).Children(func() {
		nui.PageHead(c, f.created.Title, "", nil)
		card(c, "created").Children(func() {
			nui.SectLabel(c, nui.T("Webhook URL"))
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, f.created.WebhookURL).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Selectable().
					Grow(1).MinWidth(0).Height(32).Padding(0, 10).Radius(nui.RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).AlignContent(ui.Center)
				if nui.Btn(c, nui.T("Copy"), "link", nui.BtnDefault, nui.BtnMd).Clicked() {
					c.WriteClipboard(f.created.WebhookURL)
				}
			})
			ui.Row(c).Children(func() {
				ui.Spacer(c)
				if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
					p.Go("/board")
				}
			})
		})
	})
}
