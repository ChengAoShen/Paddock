// Package deliverables is the native Deliverables page (frontend/src/
// pages/deliverables.tsx): what the agents produced, a grid of cards with
// thumbnails, and the file viewed in place beside it in an inset pane:
// images, markdown, code, diffs, and, on the desktop, PDFs in a web view
// that reaches nothing of the app. Web pages and links open in the
// browser.
//
// By default it shows what agents presented (the formal deliverables);
// "Other files" adds what tools wrote by themselves. One row filters by
// type, project and conversation, finds by name and sorts. A card's "⋯"
// and a right-click give one menu (menu.go).
package deliverables

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "deliverables", Title: "Deliverables", OwnStage: true, View: view})
}

// The control row's choices, kept while the app runs.

// types are the type filter's groups (client.DeliverableType), in the
// order the type sort uses.
var types = []struct{ id, label string }{
	{"doc", "Documents"}, {"code", "Code and patches"}, {"image", "Images"},
	{"data", "Spreadsheets and data"}, {"web", "Web pages"}, {"other", "Other"},
}

func typeRank(t string) int {
	for i, x := range types {
		if x.id == t {
			return i
		}
	}
	return len(types)
}

// kindIcon is a kind's icon on its card (session.tsx kindIcon).
var kindIcon = map[string]string{"image": "image", "pdf": "doc", "markdown": "doc", "code": "code", "diff": "code", "html": "globe", "url": "globe"}

// kindLabel is a deliverable's word on its card.
func kindLabel(d client.Deliverable) string {
	switch d.Kind {
	case "image":
		return nui.T("Image")
	case "pdf":
		return "PDF"
	case "html":
		return nui.T("Web page")
	case "markdown":
		return nui.T("Document")
	case "diff":
		return nui.T("Changes")
	case "url":
		return nui.T("Link")
	}
	switch client.DeliverableType(d) {
	case "doc":
		return nui.T("Document")
	case "data":
		return nui.T("Data")
	case "code":
		return nui.T("Code")
	}
	return nui.T("File")
}

// title is a deliverable's title; the Hub's own English names for a tool's
// screenshot are translated.
func title(d client.Deliverable) string {
	switch d.Title {
	case "Screenshot":
		return nui.T(d.Title)
	}
	return d.Title
}

func view(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil {
		if p.Phone {
			nui.Loading(c)
			return
		}
		nui.Panel(c).Grow(1).Children(func() { nui.Loading(c) })
		return
	}
	if s := p.Query("session"); s != "" && s != pageStateOf(p.App).fromConv {
		pageStateOf(p.App).convF, pageStateOf(p.App).fromConv = s, s
	}
	if t := p.Query("task"); t != pageStateOf(p.App).taskF {
		// Opened from a board card's count: that task's, every other filter
		// cleared, so the page shows as many as the card counted.
		st := pageStateOf(p.App)
		st.taskF = t
		if t != "" {
			st.typeF, st.projectF, st.convF, st.query, st.others, st.fromConv = "all", "all", "all", "", false, ""
		}
	}
	var sel *client.Deliverable
	for i := range w.Deliverables {
		if w.Deliverables[i].ID == p.Rest && p.Rest != "" {
			sel = &w.Deliverables[i]
		}
	}
	renameDialog(c, p)
	shareDialog(c, p, "")
	kit.ImageViewer(c, p, &pageStateOf(p.App).viewer, imageSet(p, w, shown(p.App, w)), kit.ViewerOpts{Load: imageLoader(p, w), InDeliverables: true})
	if p.Phone {
		if sel != nil {
			viewer(c, p, *sel, false)
			return
		}
		list(c, p, w, nil)
		return
	}
	nui.Panel(c).Grow(1).Children(func() {
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			left := ui.Column(c).MinWidth(0).MinHeight(0)
			if sel != nil {
				left.WidthPercent(42)
			} else {
				left.Grow(1)
			}
			left.Children(func() {
				nui.PageColumn(c, 0).Grow(1).MinHeight(0).Children(func() { list(c, p, w, sel) })
			})
			if sel != nil {
				// The file in an inset pane whose corners sit inside the
				// panel's (.dsplit .dview).
				k := nui.Tok(c)
				ui.Column(c.Key("view:"+sel.ID)).Grow(1).MinWidth(0).MinHeight(0).Margin(10, 10, 10, 0).
					Radius(nui.RPanel-8).Clip().Border(1, k.Hairline).Background(k.FrostBG).Children(func() {
					viewer(c, p, *sel, true)
				})
			}
		})
	})
}

// projectOf is the project of a deliverable's task.
func projectOf(w *client.Workspace, d client.Deliverable) string {
	for _, t := range w.Tasks {
		if t.ID == d.TaskID {
			return t.ProjectID
		}
	}
	return ""
}

// shown is what the page lists: not removed, presented unless other
// files are on, matching the row's filters, sorted.
func shown(app *nui.App, w *client.Workspace) []client.Deliverable {
	q := strings.ToLower(strings.TrimSpace(pageStateOf(app).query))
	var items []client.Deliverable
	for _, d := range w.Deliverables {
		switch {
		case !client.ShownDeliverable(d, pageStateOf(app).others),
			pageStateOf(app).typeF != "all" && client.DeliverableType(d) != pageStateOf(app).typeF,
			pageStateOf(app).projectF != "all" && projectOf(w, d) != pageStateOf(app).projectF,
			pageStateOf(app).convF != "all" && d.SessionID != pageStateOf(app).convF,
			pageStateOf(app).taskF != "" && d.TaskID != pageStateOf(app).taskF,
			q != "" && !strings.Contains(strings.ToLower(title(d)+"\n"+d.AgentTitle+"\n"+path.Base(d.Path)), q):
			continue
		}
		items = append(items, d)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch pageStateOf(app).sortBy {
		case "type":
			if ra, rb := typeRank(client.DeliverableType(a)), typeRank(client.DeliverableType(b)); ra != rb {
				return ra < rb
			}
		case "name":
			if na, nb := strings.ToLower(title(a)), strings.ToLower(title(b)); na != nb {
				return na < nb
			}
		}
		return a.Created.After(b.Created)
	})
	return items
}

// controls is the page's one row: type, project and conversation, the
// name search, other files, the sort and the count.
func controls(c *ui.Context, p *nui.Page, w *client.Workspace, n int) {
	ui.Row(c).Gap(8).Wrap().Margin(0, 0, 12, 0).Children(func() {
		opts := []nui.Option{{Value: "all", Label: nui.T("All types")}}
		for _, t := range types {
			opts = append(opts, nui.Option{Value: t.id, Label: nui.T(t.label)})
		}
		if t := pageStateOf(p.App).taskF; t != "" {
			taskChip(c, p, w, t)
		}
		nui.Dropdown(c.Key("type"), &pageStateOf(p.App).typeF, opts, nui.DropdownOpts{Label: nui.T("Type")})
		if !p.Phone {
			projects := []nui.Option{{Value: "all", Label: nui.T("All projects")}}
			has := map[string]bool{}
			for _, d := range w.Deliverables {
				has[projectOf(w, d)] = true
			}
			for _, pr := range w.Projects {
				if has[pr.ID] {
					projects = append(projects, nui.Option{Value: pr.ID, Label: pr.Name})
				}
			}
			if len(projects) > 1 {
				nui.Dropdown(c.Key("project"), &pageStateOf(p.App).projectF, projects, nui.DropdownOpts{Label: nui.T("Project")})
			}
			if nui.Dropdown(c.Key("conv"), &pageStateOf(p.App).convF, convOptions(p.App, w), nui.DropdownOpts{Label: nui.T("Conversation"), Width: 0}).Changed() {
				pageStateOf(p.App).fromConv = ""
				if p.Query("session") != "" {
					p.Replace("/deliverables")
				}
			}
			nui.SearchField(c, &pageStateOf(p.App).query, nui.T("Search by name")).Width(190)
		}
		othersToggle(p.App, c)
		if !p.Phone {
			nui.Dropdown(c.Key("sort"), &pageStateOf(p.App).sortBy, []nui.Option{
				{Value: "time", Label: nui.T("Time")}, {Value: "type", Label: nui.T("Type")}, {Value: "name", Label: nui.T("Name")},
			}, nui.DropdownOpts{Label: nui.T("Sort"), Icon: "unfold_more"})
		}
		label := nui.T("{0} items", n)
		if n == 1 {
			label = nui.T("{0} item", n)
		}
		nui.Faint(c, label).AlignSelf(ui.Center)
	})
}

// convOptions are the conversations that made deliverables: the agent's
// name and its task.
func convOptions(a *nui.App, w *client.Workspace) []nui.Option {
	opts := []nui.Option{{Value: "all", Label: nui.T("All conversations")}}
	tasks := map[string]string{}
	for _, t := range w.Tasks {
		tasks[t.ID] = t.Title
	}
	seen := map[string]bool{}
	for _, d := range w.Deliverables {
		if d.SessionID == "" || seen[d.SessionID] {
			continue
		}
		seen[d.SessionID] = true
		opts = append(opts, nui.Option{Value: d.SessionID, Label: d.Agent, Logo: d.Icon, Hint: tasks[d.TaskID]})
	}
	if pageStateOf(a).convF != "all" && !seen[pageStateOf(a).convF] {
		// Opened from a conversation that has none yet.
		opts = append(opts, nui.Option{Value: pageStateOf(a).convF, Label: nui.T("This conversation")})
	}
	return opts
}

// othersToggle is the quiet switch that adds what tools wrote by
// themselves: a box and a word.
func othersToggle(a *nui.App, c *ui.Context) {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Height(32).Padding(0, 10, 0, 8).Gap(6).Radius(nui.RBtn).Shrink(0).
		Label(nui.T("Other files")).Tooltip(nui.T("Files tools wrote, images from tools"))
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		box := ui.Box(c).Size(14, 14).Radius(4).Center()
		if pageStateOf(a).others {
			box.Background(k.Accent).Children(func() { nui.Icon(c, "check", 11).TextColor(k.AccentFG) })
		} else {
			box.Border(1, k.BtnBorder).Background(k.FieldBG)
		}
		ui.Text(c, nui.T("Other files")).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
	})
	if b.Clicked() {
		pageStateOf(a).others = !pageStateOf(a).others
	}
}

func list(c *ui.Context, p *nui.Page, w *client.Workspace, sel *client.Deliverable) {
	k := nui.Tok(c)
	items := shown(p.App, w)
	if p.Phone {
		nui.PhoneTitle(c, p, nui.T("Deliverables"))
		nui.Muted(c, nui.T("Screenshots, documents and pages the agents shared")).Wrap()
	} else {
		// What they are is the head's hover tip (SPEC §11.3); the count is
		// in the row of filters.
		nui.PageHead(c, nui.T("Deliverables"), "", nil).Tooltip(nui.T("Screenshots, documents and pages the agents shared"))
	}
	controls(c, p, w, len(items))
	if len(items) == 0 {
		filtered := pageStateOf(p.App).taskF != "" || pageStateOf(p.App).typeF != "all" || pageStateOf(p.App).projectF != "all" || pageStateOf(p.App).convF != "all" || strings.TrimSpace(pageStateOf(p.App).query) != ""
		switch {
		case filtered:
			nui.Empty(c, nui.T("Nothing matches these filters"), nil)
		case !pageStateOf(p.App).others && len(w.Deliverables) > 0:
			nui.Empty(c, nui.T("No agent has presented a file yet"), func() {
				ui.Text(c, nui.T("Files tools wrote are under Other files")).
					TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(420)
			})
		default:
			nui.Empty(c, nui.T("Nothing delivered yet"), func() {
				ui.Text(c, nui.T("Files agents share show up here and in the conversation")).
					TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(420)
			})
		}
		return
	}
	titles := map[string]string{}
	for _, t := range w.Tasks {
		titles[t.ID] = t.Title
	}
	card := func(i int) {
		d := items[i]
		on := sel != nil && sel.ID == d.ID
		b := kit.CardButton(c.Key(d.ID)).Padding(0).Gap(0).Grow(1).Height(206).Label(title(d))
		if on {
			b.BorderColor(k.Accent).Shadow(0, 0, 0, 1, k.Accent)
		} else if b.Hovered() {
			b.Shadow(0, 4, 16, 0, k.GlassShadow)
		}
		b.PopoverMenu(menu(c, p, w, d), nui.ContextLook(c)) // right-click: the "⋯" menu
		b.Children(func() {
			ui.Box(c).Height(128).Shrink(0).Background(k.Well).Center().Clip().BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
				thumb(c, p, d)
			})
			ui.Column(c).Padding(7, 6, 9, 11).Gap(3).Children(func() {
				ui.Row(c).Gap(4).Children(func() {
					ui.Text(c, title(d)).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(title(d))
					more := ui.ButtonBase(c).Size(22, 22).Radius(nui.RBtn - 2).Center().Shrink(0).TextColor(k.Text3).
						Label(nui.T("More")).Tooltip(nui.T("More"))
					if more.Hovered() {
						more.Background(k.Hover).TextColor(k.Text)
					}
					more.Children(func() { nui.Icon(c, "more", 15) })
					more.PopoverMenuButton(menu(c, p, w, d), nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
				})
				ui.Row(c).Gap(6).PaddingRight(5).Children(func() {
					nui.Logo(c, d.Icon, d.Agent, 12)
					nui.Faint(c, d.Agent+" · "+titles[d.TaskID]).SingleLine().Shrink(1)
					eventTag(c, w, d)
				})
				ui.Row(c).Gap(6).PaddingRight(5).Children(func() {
					if d.Missing {
						ui.Text(c, nui.T("File gone")).FontSize(nui.FSXs).TextColor(k.OrangeFG).SingleLine().
							Tooltip(nui.T("The original file is gone; this is the saved copy."))
					} else {
						nui.Faint(c, kindLabel(d)).SingleLine()
					}
					if d.Version > 1 {
						nui.Faint(c, nui.T("{0} versions", d.Version)).SingleLine()
					}
					ui.Spacer(c)
					nui.Faint(c, nui.AgoText(d.Created)).SingleLine().Shrink(0)
				})
			})
		})
		if b.Clicked() {
			open(c, p, w, d, sel != nil)
		}
	}
	if p.Phone {
		// Two columns in the tab's scroll.
		ui.Column(c).Gap(12).Children(func() {
			for i := 0; i < len(items); i += 2 {
				ui.Row(c.Key(items[i].ID)).Gap(12).Height(206).AlignItems(ui.Stretch).Children(func() {
					card(i)
					if i+1 < len(items) {
						card(i + 1)
					} else {
						ui.Box(c).Grow(1)
					}
				})
			}
		})
		return
	}
	// A grid whose columns share the width alike, so no row's cards differ
	// from another's by a pixel (GridView shares a row's width by its own
	// count).
	nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		nui.CardGrid(c, 210, 0, 12).Padding(2, 2, 24, 2).Children(func() {
			for i := range items {
				card(i)
			}
		})
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// file reads a deliverable's bytes.
func file(p *nui.Page, d client.Deliverable) nui.Data[fileData] {
	ref := "dlv:" + d.ID
	return nui.Load(p.App, "file:"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (fileData, error) {
		mime, b, err := s.File(ctx, ref)
		return fileData{mime: mime, data: b}, err
	})
}

type fileData struct {
	mime string
	data []byte
}

// image decodes an image deliverable, off the main thread.
func image(p *nui.Page, d client.Deliverable) nui.Data[ui.ImageSource] {
	ref := "dlv:" + d.ID
	return nui.Load(p.App, "image:"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (ui.ImageSource, error) {
		_, b, err := s.File(ctx, ref)
		if err != nil {
			return nil, err
		}
		img, _, err := nui.DecodePicture(b, 0)
		return img, err
	})
}

func thumb(c *ui.Context, p *nui.Page, d client.Deliverable) {
	k := nui.Tok(c)
	if d.Kind == "image" {
		if img := image(p, d); img.Ready && img.Err == nil && img.Value != nil {
			ui.Image(c, img.Value).Fit(ui.Cover).Grow(1).AlignSelf(ui.Stretch)
			return
		}
	}
	icon := kindIcon[d.Kind]
	switch client.DeliverableType(d) {
	case "data":
		icon = "square.grid.2x2"
	case "doc":
		icon = "doc"
	}
	if icon == "" || nui.Glyph(icon, "") == nil {
		icon = "doc"
	}
	nui.Icon(c, icon, 34).TextColor(k.Text3)
}

// saveName is the file name a deliverable saves as.
func saveName(d client.Deliverable) string {
	if d.Path != "" && !strings.Contains(d.Path, "://") {
		return path.Base(d.Path)
	}
	return d.Title
}

// taskChip is the ?task= filter: the task's title and a × that clears it.
func taskChip(c *ui.Context, p *nui.Page, w *client.Workspace, id string) {
	k := nui.Tok(c)
	title := nui.T("This task")
	for _, t := range w.Tasks {
		if t.ID == id && t.Title != "" {
			title = t.Title
		}
	}
	ui.Row(c).Height(32).Padding(0, 4, 0, 12).Gap(6).Radius(nui.RBtn).Background(k.Well).Shrink(0).MaxWidth(260).Children(func() {
		ui.Text(c, title).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0).Tooltip(nui.T("Task") + " · " + title)
		if nui.IconBtn(c, "xmark", nui.T("Show all tasks"), 12).Clicked() {
			pageStateOf(p.App).taskF = ""
			p.Replace("/deliverables")
		}
	})
}
