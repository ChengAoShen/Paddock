// Package conversations is the native Conversations page (frontend/src/
// pages/conversations.tsx): every conversation of every project and agent
// in one list, filtered by project, agent, device, time and status and
// searched by the text of its messages, each opening as its own session;
// archived ones are found again here, and the agents' own histories are
// imported here. On a phone it is the Conversations tab.
package conversations

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "sessions", Title: "Conversations", OwnStage: true, View: view})
}

// filters are the page's choices, kept while the app runs (the web keeps
// them in sessionStorage).
type filters struct {
	q, project, program, device, status, since, arch string
}

var statuses = []client.Status{client.StatusRunning, client.StatusWaiting, client.StatusError, client.StatusIdle,
	client.StatusDone, client.StatusStopped, client.StatusQueued}

// count is how many dropdowns narrow the list.
func (f filters) count() int {
	n := 0
	for _, v := range []string{f.project, f.program, f.device, f.status, f.since} {
		if v != "" {
			n++
		}
	}
	return n
}

func (f filters) any() bool {
	return f.project != "" || f.program != "" || f.device != "" || f.status != "" || f.since != "" || strings.TrimSpace(f.q) != ""
}

// convFilter is the source's filter; since is rounded to the minute so
// that the list (and its cache key) holds still.
func (f filters) convFilter() client.ConvFilter {
	cf := client.ConvFilter{Project: f.project, Program: f.program, Device: f.device, Status: f.status, Archived: f.arch}
	days := map[string]int{"1d": 1, "7d": 7, "30d": 30}[f.since]
	if days > 0 {
		cf.Since = time.Now().Truncate(time.Minute).Add(-time.Duration(days) * 24 * time.Hour)
	}
	return cf
}

type rowsResult struct {
	rows     []client.ConversationRow
	fullText bool
}

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	w := p.Workspace()
	// /sessions?import=1 (the palette) or ?import=first (after setting up)
	// opens the import sheet once.
	// ?import=first: after setting up, closed again if nothing is found.
	if q := p.Query("import"); q != "" {
		p.Replace("/sessions")
		openImport(p, q == "first")
	}
	f := &pageStateOf(p.App).saved
	// searched for when the typing pauses; a newer search cancels an
	// older one still going on
	q := p.App.Settle("convs.q", strings.TrimSpace(f.q), nui.SearchDelay)
	cf := f.convFilter()
	key := fmt.Sprintf("convs:%+v:%s", cf, q)
	d := nui.LoadLatest(p.App, "convs", key, func(ctx context.Context, s client.Source) (rowsResult, error) {
		if cv, ok := s.(client.WorkspaceAPI); ok {
			rows, err := cv.List(ctx, cf, q)
			return rowsResult{rows: rows, fullText: true}, err
		}
		ws, err := s.Workspace(ctx)
		if err != nil {
			return rowsResult{}, err
		}
		return rowsResult{rows: client.RowsFromWorkspace(ws, cf, q)}, nil
	})
	body := func() {
		switch {
		case w == nil || !d.Ready:
			nui.Loading(c)
		case d.Err != nil:
			nui.ErrorText(c, nui.ErrText(d.Err))
		case len(d.Value.rows) == 0:
			if f.any() || f.arch != "" {
				nui.Empty(c, nui.T("No conversations match"), func() {
					if nui.Btn(c, nui.T("Clear filters"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						*f = filters{}
					}
				})
			} else {
				nui.Empty(c, nui.T("No conversations yet"), func() {
					ui.Text(c, nui.T("Start agents in a project, or import past conversations")).
						TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(420)
				})
			}
		default:
			rows(c, p, w, d.Value.rows, q)
		}
	}
	placeholder := nui.T("Search titles and agents")
	if !d.Ready || d.Value.fullText {
		placeholder = nui.T("Search the text of every conversation")
	}
	if p.Phone {
		nui.PhoneTitle(c, p, nui.T("Conversations"))
		// The Secretary Bot pinned at the top, as the computer's tree pins it.
		if w != nil {
			nui.PhoneSecretaryRow(c, p, w)
		}
		if !f.any() {
			inbox(c, p)
		}
		nui.SearchField(c, &f.q, placeholder)
		// One row: which conversations, and the button that unfolds the
		// dropdowns, which says how many of them narrow the list.
		ui.Row(c).Gap(8).Padding(4, 0).Children(func() {
			archSeg(c, f)
			ui.Spacer(c)
			label := nui.T("Filters")
			if n := f.count(); n > 0 {
				label += fmt.Sprintf(" · %d", n)
			}
			b := nui.Btn(c, label, "filter", nui.BtnDefault, nui.BtnSm)
			if pageStateOf(p.App).phoneFilters || f.count() > 0 {
				b.Background(k.AccentSoft)
			}
			if b.Clicked() {
				pageStateOf(p.App).phoneFilters = !pageStateOf(p.App).phoneFilters
			}
		})
		if pageStateOf(p.App).phoneFilters && w != nil {
			nui.Card(c).Padding(12).Gap(8).Children(func() {
				filterBar(c, w, f, d.Value.rows, true)
				if f.count() > 0 {
					ui.Row(c).Justify(ui.End).Children(func() {
						if nui.Btn(c, nui.T("Clear filters"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
							*f = filters{arch: f.arch, q: f.q}
						}
					})
				}
			})
		}
		notice(c, p)
		// Live, unsearched, unfiltered: the tree, as the computer's sidebar
		// (SPEC §9); else the list of what matches.
		if w != nil && q == "" && !f.any() && f.arch == "" {
			phoneTreeView(c, p, w)
		} else {
			body()
		}
		if nui.Btn(c, nui.T("Import external conversations"), "import", nui.BtnDefault, nui.BtnMd).Margin(12, 0).Clicked() {
			openImport(p, false)
		}
		return
	}
	nui.Panel(c).Grow(1).Children(func() {
		nui.PageColumn(c, 12).Grow(1).MinHeight(0).Gap(10).Children(func() {
			nui.PageHead(c, nui.T("Conversations"), "", nil).Margin(4, 0, 6, 0).Tooltip(nui.T("Every conversation of every project and agent"))
			if !f.any() {
				inbox(c, p)
			}
			// The search, which ones, and the page's action at the right.
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				nui.SearchField(c, &f.q, placeholder).Grow(1).MaxWidth(560)
				archSeg(c, f)
				ui.Spacer(c)
				if nui.Btn(c, nui.T("Import external conversations"), "import", nui.BtnDefault, nui.BtnSm).Clicked() {
					openImport(p, false)
				}
			})
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if w != nil {
					filterBar(c, w, f, d.Value.rows, false)
				}
				if f.any() {
					if nui.Btn(c, nui.T("Clear filters"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
						*f = filters{arch: f.arch}
					}
				}
				ui.Spacer(c)
				if d.Ready {
					n := len(d.Value.rows)
					s := nui.T("{0} conversations", n)
					if n == 1 {
						s = nui.T("{0} conversation", n)
					}
					nui.Faint(c, s)
				}
			})
			notice(c, p)
			body()
		})
	})
	importDialog(c, p)
}

func archSeg(c *ui.Context, f *filters) {
	nui.Seg(c, &f.arch, nui.Opts("", nui.T("Active"), "only", nui.T("Archived"), "all", nui.T("All")))
}

// filterBar is the dropdowns: project, agent, device, time, status. On a
// phone they are fields of equal width, two to a row.
func filterBar(c *ui.Context, w *client.Workspace, f *filters, rows []client.ConversationRow, phone bool) {
	all := nui.T("All")
	withAll := func(opts []nui.Option) []nui.Option { return append([]nui.Option{{Value: "", Label: all}}, opts...) }
	var projects []nui.Option
	for _, p := range w.Projects {
		projects = append(projects, nui.Option{Value: p.ID, Label: p.Name, Icon: "folder"})
	}
	programs := map[string]nui.Option{}
	for _, a := range w.Agents {
		if a.Program != "" {
			programs[a.Program] = nui.Option{Value: a.Program, Label: a.ProgramName, Logo: a.Icon}
		}
	}
	for _, r := range rows {
		if _, ok := programs[r.Program]; !ok && r.Program != "" {
			programs[r.Program] = nui.Option{Value: r.Program, Label: r.ProgramName, Logo: r.Icon}
		}
	}
	devices := map[string]nui.Option{}
	for _, a := range w.Agents {
		if a.Device != "" {
			devices[a.Device] = nui.Option{Value: a.Device, Label: a.Device}
		}
	}
	for _, d := range w.Devices {
		if d.Kind != "phone" && d.Perm == "" && d.Name != "" {
			devices[d.Name] = nui.Option{Value: d.Name, Label: d.Name}
		}
	}
	sorted := func(m map[string]nui.Option) []nui.Option {
		var o []nui.Option
		for _, v := range m {
			if v.Label == "" {
				v.Label = v.Value
			}
			o = append(o, v)
		}
		sort.Slice(o, func(i, j int) bool { return o[i].Label < o[j].Label })
		return o
	}
	var sts []nui.Option
	for _, s := range statuses {
		sts = append(sts, nui.Option{Value: string(s), Label: nui.StatusText(s)})
	}
	cell := func(e ui.Element) {
		if phone {
			e.Grow(1).Basis(0).MinWidth(0)
		}
	}
	dd := func(v *string, label string, opts []nui.Option) {
		cell(nui.Dropdown(c, v, opts, nui.DropdownOpts{Label: label, Placeholder: all, Small: !phone, Field: phone}))
	}
	// Project, agent and device choose several (the web's multi
	// dropdowns); the filter keeps them comma-separated.
	multi := func(v *string, label string, opts []nui.Option) {
		var vals []string
		if *v != "" {
			vals = strings.Split(*v, ",")
		}
		e := nui.MultiDropdown(c.Key("f-"+label), &vals, opts, all, nui.DropdownOpts{Label: label, Small: !phone, Field: phone})
		cell(e)
		if e.Changed() {
			*v = strings.Join(vals, ",")
		}
	}
	since := []nui.Option{{Value: "", Label: nui.T("Any time")}, {Value: "1d", Label: nui.T("Last 24 hours")},
		{Value: "7d", Label: nui.T("Last 7 days")}, {Value: "30d", Label: nui.T("Last 30 days")}}
	// A phone offers the devices only where there is more than one.
	devs := sorted(devices)
	if phone {
		ui.Row(c).Gap(8).Children(func() {
			multi(&f.project, nui.T("Project"), projects)
			multi(&f.program, nui.T("Agent"), sorted(programs))
		})
		ui.Row(c).Gap(8).Children(func() {
			dd(&f.status, nui.T("Status"), withAll(sts))
			dd(&f.since, nui.T("Time"), since)
		})
		if len(devs) > 1 || f.device != "" {
			ui.Row(c).Gap(8).Children(func() { multi(&f.device, nui.T("Machine"), devs) })
		}
		return
	}
	multi(&f.project, nui.T("Project"), projects)
	multi(&f.program, nui.T("Agent"), sorted(programs))
	multi(&f.device, nui.T("Machine"), devs)
	dd(&f.since, nui.T("Time"), since)
	dd(&f.status, nui.T("Status"), withAll(sts))
}

// notice says what the last import brought in.
func notice(c *ui.Context, p *nui.Page) {
	if len(pageStateOf(p.App).imported) == 0 {
		return
	}
	k := nui.Tok(c)
	kit.Fill(ui.Row(c).Padding(8, 12).Gap(8), k.GreenBG, nui.RTile).Children(func() {
		nui.Icon(c, "check", 13).TextColor(k.GreenFG)
		s := nui.T("Imported {0} conversations.", len(pageStateOf(p.App).imported))
		if len(pageStateOf(p.App).imported) == 1 {
			s = nui.T("Imported {0} conversation.", len(pageStateOf(p.App).imported))
		}
		ui.Text(c, s).TextColor(k.Text).Grow(1)
		if nui.Btn(c, nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			p.Go("/session/" + pageStateOf(p.App).imported[0])
		}
		if nui.IconBtn(c, "xmark", nui.T("Close"), 11).Clicked() {
			pageStateOf(p.App).imported = nil
		}
	})
}

// ── The list ────────────────────────────────────────────────

type entry struct {
	head string
	row  *client.ConversationRow
}

// bucket groups by when a conversation last moved.
func bucket(t time.Time) string {
	now := time.Now()
	day := func(x time.Time) time.Time {
		y, m, d := x.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	diff := int(day(now).Sub(day(t)).Hours()/24 + 0.5)
	switch {
	case diff <= 0:
		return "Today"
	case diff == 1:
		return "Yesterday"
	case diff < 7:
		return "This week"
	}
	return "Earlier"
}

func flat(rows []client.ConversationRow) []entry {
	var out []entry
	last := ""
	for i := range rows {
		b := bucket(rows[i].Updated)
		if b != last {
			out = append(out, entry{head: b})
			last = b
		}
		out = append(out, entry{row: &rows[i]})
	}
	return out
}

func rows(c *ui.Context, p *nui.Page, w *client.Workspace, rows []client.ConversationRow, q string) {
	items := flat(rows)
	pageStateOf(p.App).list.Key = func(i int) any {
		if i >= len(items) {
			return i
		}
		if items[i].row == nil {
			return "h:" + items[i].head
		}
		return items[i].row.ID
	}
	// The list spans the page's content: its width is known before it is
	// built (nui.PageRoom), so its rows choose their layout right from the
	// first frame. (They went by the width the list had the last time it
	// was drawn: after the window or the sidebar changed, the page opened
	// on the old layout and jumped.)
	if w := nui.PageRoom(); w > 0 && !p.Phone {
		pageStateOf(p.App).listW = w
	}
	build := func() ui.Element {
		return ui.List(c, &pageStateOf(p.App).list, len(items), func(i int) {
			e := items[i]
			if e.row == nil {
				nui.SectLabel(c, nui.T(e.head)).Padding(12, 14, 4, 14)
				return
			}
			if p.Phone {
				phoneRow(c, p, w, *e.row, q)
			} else {
				desktopRow(c, p, w, *e.row, q)
			}
		})
	}
	if p.Phone {
		nui.Card(c).Children(func() { build() })
		return
	}
	kit.Frost(c, build().Grow(1).MinHeight(0), nui.RCard).Padding(4, nui.ScrollGutter-4, 4, 4)
}

// The list's widths at which a desktop row gives up room: under
// rowNarrow the project chip goes in the title's line and the statuses
// no longer line up; under rowTight (a narrow window with the sidebar
// open) the project joins the line under the title and the status is its
// dot, so that the title keeps a readable part.
const (
	rowNarrow = 640
	rowTight  = 500
)

// where says where a conversation sits in its tree; "" for under the
// task its row already names beside it (登录页 Passkey… · 在 Passkey… 下面
// said the task twice).
func where(r client.ConversationRow, w *client.Workspace) string {
	name := func(id string) string {
		for _, a := range w.Agents {
			if a.ID == id {
				if a.ParentID != "" || a.Origin != "" {
					return a.Name
				}
				for _, t := range w.Tasks {
					if t.ID == a.TaskID {
						return t.Title
					}
				}
				return a.Name
			}
		}
		return id
	}
	// Origin is a conversation's id when it was forked, else how it began
	// ("handoff", "delegate", "review", "team"): that is no place to name
	// (a real list read "分叉自 handoff").
	forked := false
	for _, a := range w.Agents {
		if r.Origin != "" && a.ID == r.Origin {
			forked = true
		}
	}
	switch {
	case forked:
		return nui.T("Forked from {0}", name(r.Origin))
	case r.ParentID != "" && r.Title != "" && name(r.ParentID) == r.Title:
		return ""
	case r.ParentID != "" && r.Role == client.RoleSubagent:
		return nui.T("Sub-agent of {0}", name(r.ParentID))
	case r.ParentID != "":
		return nui.T("Under {0}", name(r.ParentID))
	case r.Children == 1:
		return nui.T("{0} conversation under it", r.Children)
	case r.Children > 1:
		return nui.T("{0} conversations under it", r.Children)
	}
	return nui.T("Independent tree")
}

// rowTip holds what the row leaves out: ids, full times, usage.
func rowTip(r client.ConversationRow) string {
	parts := []string{r.ID, nui.T("Started {0}", r.Started.Local().Format("2006-01-02 15:04")),
		nui.T("Updated {0}", r.Updated.Local().Format("2006-01-02 15:04")), nui.T("{0} msgs", r.Messages)}
	if r.Device != "" {
		parts = append(parts, r.Device)
	}
	if r.CostUSD > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", r.CostUSD))
	}
	return strings.Join(parts, "\n")
}

func chip(c *ui.Context, icon, label string) ui.Element {
	k := nui.Tok(c)
	return kit.Well(c, ui.Row(c).Height(20).Padding(0, 7).Gap(4), nui.RTag).Shrink(0).Children(func() {
		if icon != "" {
			nui.Icon(c, icon, 10).TextColor(k.Text3)
		}
		ui.Text(c, label).FontSize(nui.FS2xs).FontWeight(500).TextColor(k.Text2).SingleLine()
	})
}

func linkChip(c *ui.Context, p *nui.Page, label, to string) {
	k := nui.Tok(c)
	b := kit.Fill(ui.ButtonBase(c.Key("l:"+to)).Height(20).Padding(0, 7), k.AccentSoft, nui.RTag).Shrink(1).MinWidth(0)
	b.Children(func() { ui.Text(c, label).FontSize(nui.FS2xs).FontWeight(500).TextColor(k.AccentInk).SingleLine() })
	if b.Clicked() {
		p.Go(to)
	}
}

func tags(c *ui.Context, p *nui.Page, w *client.Workspace, r client.ConversationRow) {
	if r.Archived {
		chip(c, "archive", nui.T("Archived"))
	}
	if r.Imported != "" {
		chip(c, "import", nui.T("Imported"))
	}
	if r.SplitFrom != "" {
		name := r.SplitFrom
		for _, a := range w.Agents {
			if a.ID == r.SplitFrom {
				name = a.Name
			}
		}
		linkChip(c, p, nui.T("Split from {0}", name), "/session/"+r.SplitFrom)
	}
	for _, id := range r.SplitTo {
		name := id
		for _, a := range w.Agents {
			if a.ID == id {
				name = a.Name
				for _, t := range w.Tasks {
					if t.ID == a.TaskID {
						name = t.Title
					}
				}
			}
		}
		linkChip(c, p, nui.T("Split out →")+" "+name, "/session/"+id)
	}
}

// projectTag is the project a row names beside its title, "" when the
// title is it: a team started without a title is called after its
// project, and its rows read "Frontend · Paddock" with "Paddock" again
// after the status.
func projectTag(r client.ConversationRow) string {
	if r.ProjectName == "" {
		return nui.T("Other")
	}
	if strings.TrimSpace(r.Title) == r.ProjectName {
		return ""
	}
	return r.ProjectName
}

func desktopRow(c *ui.Context, p *nui.Page, w *client.Workspace, r client.ConversationRow, q string) {
	k := nui.Tok(c)
	node := nui.NodeOfRow(r)
	row := ui.ButtonBase(c).Height(52).Padding(0, 10, 0, 14).Gap(12).Radius(nui.RTile).Margin(0, 4).Justify(ui.Start).Tooltip(rowTip(r))
	if row.Hovered() {
		row.Background(k.Hover)
	}
	if r.Archived {
		row.Opacity(.72)
	}
	row.PopoverMenu(p.App.NodeMenu(node), nui.ContextLook(c))
	// In a narrow window the project chip goes in the title's line: a
	// column of its own left the texts too little room.
	lw := pageStateOf(p.App).listW
	if lw <= 0 { // before the list's first frame: by the window
		ww, _ := c.Size()
		lw = ww - 120
	}
	narrow, tight := lw < rowNarrow, lw < rowTight
	projectName := projectTag(r)
	project := func() {
		if !tight && projectName != "" {
			chip(c, "folder", projectName).MaxWidth(140).Shrink(0)
		}
	}
	row.Children(func() {
		m := ui.Box(c).Shrink(0).Children(func() { nui.Mark(c, r.Icon, r.ProgramName, 28) })
		p.App.HoverCard(c, m, node)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).MinWidth(0).Children(func() {
				nested := r.ParentID != "" || r.Origin != ""
				title := r.Title
				if nested || title == "" {
					title = nui.RowName(r)
				}
				nui.Highlight(c, title, q, ui.Span{Weight: 600, Color: k.Text}).SingleLine().Shrink(1)
				if nested {
					nui.Highlight(c, r.Title, q, ui.Span{Color: k.Text3}).SingleLine().Shrink(2)
				}
				tags(c, p, w, r)
				if narrow {
					project()
				}
			})
			ui.Row(c).Gap(4).MinWidth(0).Children(func() {
				who := r.ProgramName
				if r.Model != "" {
					who += " · " + r.Model
				}
				if tight {
					// Too narrow for more than a few words: the project,
					// the program and model (a search's match after them).
					if projectName != "" {
						who = projectName + " · " + who
					}
					ui.Text(c, who).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1).MinWidth(0)
					if r.Snippet != "" {
						nui.Highlight(c, "· "+r.Snippet, q, ui.Span{Size: nui.FSSm, Color: k.Text2}).SingleLine().Shrink(4).MinWidth(0)
					}
					return
				}
				// The activity gives way first, then where it sits, then the
				// program and model (at their end): in a narrow column they
				// would otherwise run under the project chip.
				ui.Text(c, who).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1).MinWidth(0)
				if s := where(r, w); s != "" {
					ui.Text(c, "· "+s).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(2).MinWidth(0)
				}
				if r.Snippet != "" {
					nui.Highlight(c, "· "+r.Snippet, q, ui.Span{Size: nui.FSSm, Color: k.Text2}).SingleLine().Shrink(4).MinWidth(0)
				} else if r.Activity != "" {
					ui.Text(c, "· "+r.Activity).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(4).MinWidth(0)
				}
			})
		})
		if !narrow {
			project()
		}
		st := ui.Box(c).Shrink(0).Children(func() {
			if tight {
				nui.StatusDot(c, r.Status, 7).Tooltip(nui.StatusText(r.Status))
			} else {
				nui.Status(c, r.Status, "")
			}
		})
		if !narrow {
			st.Width(84) // the statuses line up in a wide list
		}
		if r.Resumable && !r.Archived {
			if nui.Btn(c.Key("resume:"+r.ID), nui.T("Resume"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				p.App.ResumeNode(r.ID)
			}
		} else if r.HandedTo != "" {
			if nui.Btn(c.Key("handed:"+r.ID), nui.HandedOffText(r.HandedToName), "", nui.BtnGhost, nui.BtnSm).Clicked() {
				p.Go("/session/" + r.HandedTo)
			}
		}
		ago := ui.Text(c, nui.AgoText(r.Updated)).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(0).TextAlign(ui.End)
		if !tight {
			ago.Width(72) // the times line up
		}
		p.App.NodeMenuButton(c, node, 24)
	})
	if row.Clicked() && !nui.Beside(p.App, row, r.ID) {
		p.Go("/session/" + r.ID)
	}
}

func phoneRow(c *ui.Context, p *nui.Page, w *client.Workspace, r client.ConversationRow, q string) {
	k := nui.Tok(c)
	node := nui.NodeOfRow(r)
	row := ui.ButtonBase(c).MinHeight(78).Padding(10, 8, 10, 14).Gap(12).Justify(ui.Start).AlignItems(ui.Start).
		BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline)
	if r.Archived {
		row.Opacity(.72)
	}
	row.PopoverMenu(p.App.NodeMenu(node), nui.ContextLook(c))
	row.Children(func() {
		nui.Mark(c, r.Icon, r.ProgramName, 30)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				title := r.Title
				if r.ParentID != "" || r.Origin != "" {
					title = nui.RowName(r) + " · " + r.Title
				} else if title == "" {
					title = nui.RowName(r)
				}
				nui.Highlight(c, title, q, ui.Span{Weight: 600, Color: k.Text, Size: 15}).SingleLine().Grow(1).Shrink(1)
				nui.Faint(c, nui.Ago(r.Updated)).Shrink(0)
			})
			if r.Snippet != "" {
				nui.Highlight(c, r.Snippet, q, ui.Span{Size: nui.FSSm, Color: k.Text2}).SingleLine()
			} else {
				parts := []string{r.ProgramName}
				if s := where(r, w); s != "" {
					parts = append(parts, s)
				}
				if r.Activity != "" {
					parts = append(parts, r.Activity)
				}
				ui.Text(c, strings.Join(parts, " · ")).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
			}
			ui.Row(c).Gap(6).Children(func() {
				nui.Status(c, r.Status, "")
				if r.Resumable && !r.Archived {
					if nui.Btn(c.Key("resume:"+r.ID), nui.T("Resume"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
						p.App.ResumeNode(r.ID)
					}
				} else if r.HandedTo != "" {
					if nui.Btn(c.Key("handed:"+r.ID), nui.HandedOffText(r.HandedToName), "", nui.BtnGhost, nui.BtnXs).Clicked() {
						p.Go("/session/" + r.HandedTo)
					}
				}
				if name := projectTag(r); name != "" {
					nui.Faint(c, name).SingleLine().Shrink(1)
				}
				if r.Archived {
					chip(c, "", nui.T("Archived"))
				}
				if r.Imported != "" {
					chip(c, "", nui.T("Imported"))
				}
			})
		})
		p.App.NodeMenuButton(c, node, 28)
	})
	if row.Clicked() && !nui.Beside(p.App, row, r.ID) {
		p.Go("/session/" + r.ID)
	}
}
