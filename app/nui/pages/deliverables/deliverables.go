// Package deliverables is the Deliverables page: what the agents produced,
// a grid of cards with thumbnails, and the file viewed in place beside it
// in an inset pane: images, markdown, code, diffs, and, on the desktop,
// PDFs in a web view that reaches nothing of the app. Web pages and links
// open in the browser.
//
// By default it shows what agents presented (the formal deliverables);
// "Other files" adds what tools wrote by themselves. One row filters by
// type, project and conversation, finds by name and sorts. A card's "⋯"
// and a right-click give one menu (deliverview.Menu).
package deliverables

import (
	"path"
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/deliverview"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "deliverables", Title: "Deliverables", OwnStage: true, View: view})
}

// page is the page while it shows.
type page struct {
	*nui.Page
	*state
	items *ui.Memo[[]client.Deliverable] // what it lists
}

func view(np *nui.Page) {
	p := &page{Page: np, state: stateOf(np.App)}
	p.items = nui.PickList(np, p.shown)
	p.opened()
	ready := func() bool { return p.Workspace() != nil }
	if p.Phone {
		ui.Column().Children(func() {
			ui.Show(ready, func() {
				p.viewer()
				ui.Show(p.viewing(), func() { deliverview.Viewer(np, p.Rest, nil, nil) }, p.list)
			}, func() { nui.Loading() })
		})
		return
	}
	nui.Panel().Style(s.Grow(1)).Children(func() {
		ui.Show(ready, func() {
			p.viewer()
			open := p.viewing()
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
				ui.Column().Style(s.MinWidth(0), s.MinHeight(0), s.Dynamic(func() s.Attr {
					if open() {
						return s.Width(s.Percent(42))
					}
					return s.Grow(1)
				})).Children(func() {
					nui.PageColumn(0).Style(s.Grow(1), s.MinHeight(0)).Children(p.list)
				})
				ui.Show(open, func() {
					// The file in an inset pane whose corners sit inside the
					// panel's (.dsplit .dview).
					k := nui.Tok()
					kit.Fill(ui.Column(), k.FrostBG, nui.RPanel-8).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Margin(10, 10, 10, 0),
						s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(k.Hairline)).Children(func() {
						deliverview.Viewer(np, p.Rest, func() { p.Go("/deliverables") }, nil)
					})
				})
			})
		}, func() { nui.Loading() })
	})
}

// viewing: the path names a deliverable there is.
func (p *page) viewing() func() bool {
	return nui.Pick(p.Page, func(w *client.Workspace) bool {
		return p.Rest != "" && slices.ContainsFunc(w.Deliverables, func(d client.Deliverable) bool { return d.ID == p.Rest })
	}).Get
}

// viewer is the large view over the page, paging through the images the
// filters show.
func (p *page) viewer() {
	set := func() []kit.ViewerItem { return deliverview.ImageSet(p.Page, p.Workspace(), p.items.Get()) }
	kit.ImageViewer(p.Page, deliverview.ImageViewer(p.App), set, kit.ViewerOpts{Load: deliverview.ImageLoader(p.Page), InDeliverables: true})
}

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
func (f *state) shown(w *client.Workspace) []client.Deliverable {
	q := strings.ToLower(strings.TrimSpace(f.query.Get()))
	typeF, projectF, convF, taskF, others, sortBy := f.typeF.Get(), f.projectF.Get(), f.convF.Get(), f.taskF.Get(), f.others.Get(), f.sortBy.Get()
	var items []client.Deliverable
	for _, d := range w.Deliverables {
		switch {
		case !client.ShownDeliverable(d, others),
			typeF != "all" && client.DeliverableType(d) != typeF,
			projectF != "all" && projectOf(w, d) != projectF,
			convF != "all" && d.SessionID != convF,
			taskF != "" && d.TaskID != taskF,
			q != "" && !strings.Contains(strings.ToLower(deliverview.Title(d)+"\n"+d.AgentTitle+"\n"+path.Base(d.Path)), q):
			continue
		}
		items = append(items, d)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch sortBy {
		case "type":
			if ra, rb := typeRank(client.DeliverableType(a)), typeRank(client.DeliverableType(b)); ra != rb {
				return ra < rb
			}
		case "name":
			if na, nb := strings.ToLower(deliverview.Title(a)), strings.ToLower(deliverview.Title(b)); na != nb {
				return na < nb
			}
		}
		return a.Created.After(b.Created)
	})
	return items
}

// filtered: a filter of the row narrows the list.
func (f *state) filtered() bool {
	return f.taskF.Get() != "" || f.typeF.Get() != "all" || f.projectF.Get() != "all" || f.convF.Get() != "all" || strings.TrimSpace(f.query.Get()) != ""
}

// controls is the page's one row: type, project and conversation, the
// name search, other files, the sort and the count. A phone has the type,
// the search and, opened from a conversation, whose the list is.
func (p *page) controls() {
	pick := func(sig *ui.Signal[string], label string, opts func(w *client.Workspace) []nui.Option) {
		nui.Dropdown(sig, nui.PickList(p.Page, opts), nui.DropdownOpts{Label: label}, nil)
	}
	kinds := func() {
		pick(p.typeF, nui.T("Type"), func(*client.Workspace) []nui.Option {
			opts := []nui.Option{{Value: "all", Label: nui.T("All types")}}
			for _, t := range types {
				opts = append(opts, nui.Option{Value: t.id, Label: nui.T(t.label)})
			}
			return opts
		})
	}
	count := func() {
		nui.Faint(func() string {
			if n := len(p.items.Get()); n != 1 {
				return nui.T("{0} items", n)
			}
			return nui.T("{0} item", 1)
		}).Style(s.AlignSelf(s.Center))
	}
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Margin(0, 0, 12, 0)).Children(func() {
		ui.Show(func() bool { return p.taskF.Get() != "" }, func() {
			p.only(func() string { return p.taskTitle() }, func() string { return nui.T("Task") + " · " + p.taskTitle() }, nui.T("Show all tasks"), func() {
				p.taskF.Set("")
				p.Replace("/deliverables")
			})
		})
		if p.Phone {
			ui.Show(func() bool { return p.convF.Get() != "all" }, func() {
				who := func() string { return nui.T("Only {0}", p.convName()) }
				p.only(who, who, nui.T("Show all conversations"), func() { p.setConv("all") })
			})
			nui.SearchField(p.query, nui.T("Search by name")).Style(s.Width(s.Fill))
			kinds()
			p.othersToggle()
			count()
			return
		}
		kinds()
		projects := nui.PickList(p.Page, projectOptions)
		ui.Show(func() bool { return len(projects.Get()) > 1 }, func() {
			nui.Dropdown(p.projectF, projects, nui.DropdownOpts{Label: nui.T("Project")}, nil)
		})
		nui.Dropdown(p.convF.Get, nui.PickList(p.Page, p.convOptions), nui.DropdownOpts{Label: nui.T("Conversation")}, p.setConv)
		nui.SearchField(p.query, nui.T("Search by name")).Style(s.Width(190))
		p.othersToggle()
		nui.Dropdown(p.sortBy, nui.Opts("time", nui.T("Time"), "type", nui.T("Type"), "name", nui.T("Name")), nui.DropdownOpts{Label: nui.T("Sort"), Icon: "unfold_more"}, nil)
		count()
	})
}

// only is a filter the page was opened with: what is shown, and a × that
// shows all again.
func (p *page) only(text, tip func() string, all string, clear func()) {
	kit.Well(ui.Row(), nui.RBtn).Style(s.Height(32), s.Padding(0, 4, 0, 12), s.Gap(6), s.NoShrink(true), s.MaxWidth(260)).Children(func() {
		ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(tip)
		nui.IconBtn("xmark", all, 12).OnClick(clear)
	})
}

func (p *page) taskTitle() string {
	for _, t := range p.Workspace().Tasks {
		if t.ID == p.taskF.Get() && t.Title != "" {
			return t.Title
		}
	}
	return nui.T("This task")
}

func (p *page) convName() string {
	for _, o := range p.convOptions(p.Workspace()) {
		if o.Value == p.convF.Get() {
			return o.Label
		}
	}
	return nui.T("This conversation")
}

// projectOptions are the projects that have deliverables.
func projectOptions(w *client.Workspace) []nui.Option {
	has := map[string]bool{}
	for _, d := range w.Deliverables {
		has[projectOf(w, d)] = true
	}
	opts := []nui.Option{{Value: "all", Label: nui.T("All projects")}}
	for _, pr := range w.Projects {
		if has[pr.ID] {
			opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name})
		}
	}
	return opts
}

// convOptions are the conversations that made deliverables: the agent's
// name and its task.
func (f *state) convOptions(w *client.Workspace) []nui.Option {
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
	if at := f.convF.Get(); at != "all" && !seen[at] {
		// Opened from a conversation that has none yet.
		name := nui.T("This conversation")
		for _, a := range w.Agents {
			if a.ID == at {
				name = a.Name
			}
		}
		opts = append(opts, nui.Option{Value: at, Label: name})
	}
	return opts
}

// othersToggle is the quiet switch that adds what tools wrote by
// themselves.
func (p *page) othersToggle() {
	ui.Row().Style(s.Height(32), s.Padding(0, 6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		nui.CheckRow(p.others.Get, nui.T("Other files"), p.others.Set)
	}).Tooltip(nui.T("Files tools wrote, images from tools"))
}

func (p *page) list() {
	if p.Phone {
		nui.PhoneTitle(p.Page, nui.T("Deliverables"))
	} else {
		// What they are is the title's hover tip (SPEC §11.3); the count is
		// in the row of filters.
		nui.PageHeadTip(nui.T("Deliverables"), nui.T("Screenshots, documents and pages the agents shared"), nil, nil)
	}
	p.controls()
	ui.Show(func() bool { return len(p.items.Get()) == 0 }, p.none, func() {
		if p.Phone {
			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(12)).Children(p.cards)
			return
		}
		nui.Vertical(ui.ScrollView(), p.scroll).Style(s.Padding(0, nui.ScrollGutter, 0, 0), s.Grow(1), s.MinHeight(0)).Children(func() {
			nui.CardGrid(210, 0, 12).Style(s.Padding(2, 2, 24, 2)).Children(p.cards)
		})
	})
}

// none says why nothing is listed.
func (p *page) none() {
	hidden := nui.Pick(p.Page, func(w *client.Workspace) bool { return !p.others.Get() && len(w.Deliverables) > 0 })
	say := func(title, more string) {
		nui.Empty(title, func() {
			if more != "" {
				ui.Text(more).Style(s.TextColor(nui.Tok().Text2), s.TextAlign(s.Center), s.MaxWidth(420))
			}
		})
	}
	ui.Show(p.filtered, func() { say(nui.T("Nothing matches these filters"), "") }, func() {
		ui.Show(hidden, func() {
			say(nui.T("No agent has presented a file yet"), nui.T("Files tools wrote are under Other files"))
		}, func() {
			say(nui.T("Nothing delivered yet"), nui.T("Files agents share show up here and in the conversation"))
		})
	})
}
