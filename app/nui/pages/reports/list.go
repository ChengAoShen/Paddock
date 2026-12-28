package reports

import (
	"cmp"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

const (
	// twoPanes is the least width of the page's content for the list and
	// the one chosen side by side; listW is the list's.
	twoPanes = 760
	listW    = 340
	// readW is the widest a report's text runs.
	readW = 900
)

// entry is a line of the list: a group's head, or one thing to read or
// answer (one of need, goal, secretary and report).
type entry struct {
	head      string
	key       string
	need      *need
	goal      *client.SecretaryGoal
	secretary string // its row's line
	report    *client.Report
}

type list struct {
	*nui.Page
	all     *ui.Memo[kit.ReportList]
	entries *ui.Memo[[]entry]
}

func newList(p *nui.Page) *list {
	l := &list{Page: p, all: kit.Reports(p)}
	l.entries = nui.PickList(p, func(w *client.Workspace) []entry { return entriesOf(w, l.all.Get().List) })
	return l
}

// entriesOf are the page's lines, in the order the page is for.
func entriesOf(w *client.Workspace, rs []client.Report) []entry {
	var out, done []entry
	head := func(text string) { out = append(out, entry{head: text, key: "h-" + text}) }
	add := func(r client.Report) entry { return entry{key: "r-" + r.ID, report: &r} }
	for _, r := range rs {
		if r.Open() {
			done = append(done, add(r))
		}
	}
	// The Bot's proposals are its row's, which stands here while they wait.
	ns := slices.DeleteFunc(needs(w, rs), func(n need) bool { return n.ap.Proposal != nil })
	sec := secretaryLine(w)
	if asks := len(client.ProposalItems(w)) > 0; len(done)+len(ns) > 0 || asks {
		// Its count is the one number the sidebar shows.
		text := nui.T("Needs you")
		if n := client.NeedsYouOf(w); n > 0 {
			text += " · " + strconv.Itoa(n)
		}
		out = append(out, entry{head: text, key: "h-needs"})
		out = append(out, done...)
		for _, n := range ns {
			out = append(out, entry{key: "n-" + n.ID, need: &n})
		}
		if asks {
			out, sec = append(out, entry{key: "secretary", secretary: sec}), ""
		}
	}
	if gs := goalsOf(w); len(gs) > 0 {
		head(nui.T("Goals"))
		for _, g := range gs {
			out = append(out, entry{key: "g-" + g.ID, goal: &g})
		}
	}
	if sec != "" {
		head(nui.T("Secretary Bot"))
		out = append(out, entry{key: "secretary", secretary: sec})
	}
	var ids []string
	by, names := map[string][]entry{}, map[string]string{}
	for _, r := range rs {
		if r.Open() {
			continue
		}
		id, name := projectOf(w, r)
		if _, ok := by[id]; !ok {
			ids = append(ids, id)
		}
		by[id], names[id] = append(by[id], add(r)), name
	}
	for _, id := range ids {
		out = append(out, entry{head: names[id], key: "p-" + id})
		out = append(out, by[id]...)
	}
	return out
}

// projectOf is the project r's work is in, as the workspace has it: the
// Hub's record names none for a folder that is no repository.
func projectOf(w *client.Workspace, r client.Report) (id, name string) {
	for _, a := range w.Agents {
		if a.ID != r.SessionID {
			continue
		}
		for _, t := range w.Tasks {
			if t.ID != a.TaskID {
				continue
			}
			for _, p := range w.Projects {
				if p.ID == t.ProjectID {
					return p.ID, p.Name
				}
			}
		}
	}
	return r.ProjectID + "/" + r.Project, cmp.Or(r.Project, nui.T("Other"))
}

// secretaryLine is what the Bot's row says: what waits for a yes, else its
// last answer's first line.
func secretaryLine(w *client.Workspace) string {
	n := len(client.ProposalItems(w))
	sec := w.Secretary
	if sec == nil {
		sec = &client.Secretary{}
	}
	switch {
	case !secretaryShows(sec, n > 0):
		return ""
	case n > 0:
		return nui.T("For you to confirm") + " · " + strconv.Itoa(n)
	}
	said, _ := client.SecretaryParts(sec.Last)
	for _, x := range said {
		if len(x.Lines) > 0 {
			return plain(x.Lines[0])
		}
	}
	return plain(nui.FirstLine(sec.Last))
}

// whole is the page's content once it is read, or why there is none.
func (l *list) whole(content func()) {
	ui.Show(func() bool { return l.Workspace() == nil || !l.all.Get().Read }, func() { nui.Loading() }, func() {
		ui.Show(func() bool { return len(l.entries.Get()) == 0 }, func() {
			kit.Empty(nui.T("No reports yet"), func() {
				nui.Muted(nui.T("When an agent finishes, fails or gets stuck, its report shows here."))
			})
		}, content)
	})
}

// panes are the list and, beside it, the one chosen.
func (l *list) panes() {
	st := stateOf(l.App)
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(14), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Width(listW), s.NoShrink(true), s.MinHeight(0)).Children(func() {
			scroll().Children(func() { l.rows(true) })
		})
		chosen := func() []entry { return l.at(st.sel.Get()) }
		ui.For(chosen, func(e entry) string { return e.key }, func(e entry) {
			scroll().Children(func() { l.detail(e) })
		})
	})
}

// scroll is a column of the page that scrolls by itself.
func scroll() ui.Element {
	return nui.Vertical(ui.ScrollView(), nil).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.MinWidth(0), s.Padding(0, nui.ScrollGutter, 12, 0))
}

// at is the entry of key, else the first there is; none when there is none.
func (l *list) at(key string) []entry {
	es := l.entries.Get()
	i := slices.IndexFunc(es, func(e entry) bool { return e.head == "" && e.key == key })
	if i < 0 {
		i = slices.IndexFunc(es, func(e entry) bool { return e.head == "" })
	}
	if i < 0 {
		return nil
	}
	return es[i : i+1]
}

// one is an entry on a page of its own.
func (l *list) one() {
	key, err := url.PathUnescape(l.Rest)
	if err != nil {
		key = l.Rest
	}
	body := func() {
		l.whole(func() {
			ui.For(ui.NewMemoFunc(func() []entry {
				if e := l.at(key); len(e) > 0 && e[0].key == key {
					return e
				}
				return nil
			}, func(a, b []entry) bool { return reflect.DeepEqual(a, b) }), func(e entry) string { return e.key }, l.detail)
		})
	}
	if l.Phone {
		nui.PhoneHead(l.Page, nui.T("Report"))
		body()
		return
	}
	nui.Panel().Style(s.Grow(1)).Children(func() {
		nui.PageColumn(12).Style(s.Grow(1), s.MinHeight(0), s.Gap(10)).Children(func() {
			nui.Btn(nui.T("Reports"), "chevron.left", nui.BtnGhost, nui.BtnSm).Label(nui.T("Back to Reports")).Style(s.AlignSelf(s.Start)).OnClick(func() { l.Go("/reports") })
			scroll().Children(body)
		})
	})
}

// rows is the list; beside: the one chosen shows next to it.
func (l *list) rows(beside bool) {
	if l.Phone {
		l.groups()
		return
	}
	ui.Column().Style(s.Gap(2), s.MinWidth(0)).Children(func() {
		ui.For(l.entries, func(e entry) string { return e.key }, func(e entry) {
			if e.head != "" {
				nui.GroupHead(e.head).Style(s.Padding(14, 10, 4, 10), s.FontWeight(650), s.SingleLine(true))
				return
			}
			l.row(e, beside)
		})
	})
}

// groups is a phone's list: a card of rows for each head.
func (l *list) groups() {
	heads := func() []string {
		var out []string
		for _, e := range l.entries.Get() {
			if e.head != "" {
				out = append(out, e.key)
			}
		}
		return out
	}
	of := func(key string) (head string, rows []entry) {
		in := false
		for _, e := range l.entries.Get() {
			switch {
			case e.head != "":
				if in = e.key == key; in {
					head = e.head
				}
			case in:
				rows = append(rows, e)
			}
		}
		return head, rows
	}
	ui.For(heads, func(k string) string { return k }, func(k string) {
		kit.PhoneGroup(func() string { h, _ := of(k); return h }, func() {
			ui.For(func() []entry { _, r := of(k); return r }, func(e entry) string { return e.key }, func(e entry) { l.row(e, false) })
		})
	})
}

// row is an entry in the list: what it is, and what came of it or what the
// person has to do.
func (l *list) row(e entry, beside bool) {
	k, st := nui.Tok(), stateOf(l.App)
	on := func() bool {
		if !beside {
			return false
		}
		at := l.at(st.sel.Get())
		return len(at) > 0 && at[0].key == e.key
	}
	title, line, todo := rowText(e)
	b := ui.ButtonBase().Style(s.Padding(8, 10), s.Gap(10), s.Radius(nui.RTile), s.Justify(s.Start), s.Align(s.Start), s.MinWidth(0), s.Hover(s.Background(k.Hover)),
		s.When(on, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft))))
	if l.Phone {
		b.Style(s.MinHeight(60), s.Padding(10, 14), s.Radius(0), s.Align(s.Center))
	}
	b.Label(title).Tooltip(title).OnClick(func() {
		if e.report != nil {
			l.App.ReportRead(*e.report)
		}
		if beside {
			st.sel.Set(e.key)
			return
		}
		l.Go("/reports/" + url.PathEscape(e.key))
	}).Children(func() {
		ui.Box().Style(s.NoShrink(true), s.Margin(1, 0, 0, 0)).Children(func() {
			switch {
			case e.report != nil:
				kit.Avatar(e.report.Icon, e.report.Agent, 20)
			case e.need != nil:
				kit.Avatar(e.need.icon, e.need.Agent, 20)
			case e.goal != nil:
				nui.Icon("stars_2", 18).Style(s.TextColor(k.Text2))
			default:
				kit.SecretaryAvatar(20)
			}
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			kit.Row().Style(s.Gap(6)).Children(func() {
				ui.Text(title).Style(name, s.Grow(1), s.Shrink(1), s.MinWidth(0))
				if e.report != nil {
					unreadMark(l.Page, *e.report, 8)
				}
				if e.goal != nil {
					kit.GoalPill(*e.goal) // at risk or late is seen without opening it
				}
				if at := when(e); !at.IsZero() {
					kit.Faint(l.Ago(at)).Style(s.NoShrink(true))
				}
			})
			if line != "" {
				lines := 2
				if l.Phone {
					lines = 1
				}
				t := ui.Text(line).Style(s.FontSize(nui.FSXs), s.LineHeight(1.4), s.TextColor(k.Text2), s.MaxLines(lines), s.MinWidth(0))
				if todo {
					t.Style(s.TextColor(k.OrangeFG))
				}
			}
		})
	})
}

// when is the time an entry is of, zero for none.
func when(e entry) time.Time {
	switch {
	case e.report != nil:
		return e.report.Time
	case e.need != nil:
		return e.need.Created
	}
	return time.Time{}
}

// rowText is a row's title and the line under it; todo: the line is what
// the person has to do.
func rowText(e entry) (title, line string, todo bool) {
	switch {
	case e.report != nil:
		b := e.report.Lines4()
		title, line = e.report.Title(), b.Result
		if b.Next != "" {
			return title, nui.T("For you: {0}", b.Next), true
		}
		if line == title {
			line = ""
		}
		return title, line, false
	case e.need != nil:
		n := e.need
		title = cmp.Or(n.Title, n.Detail, n.Agent)
		if n.ap.ID != "" {
			title = cmp.Or(n.ap.Title, n.ap.Command, title)
		}
		line = cmp.Or(n.Agent, n.ProjectName)
		if n.Agent != "" && n.ProjectName != "" {
			line += " · " + n.ProjectName
		}
		return title, line, false
	case e.goal != nil:
		return e.goal.Title, e.goal.ProjectName, false
	}
	return nui.T("Secretary Bot"), e.secretary, false
}

// detail is the entry chosen.
func (l *list) detail(e entry) {
	ui.Column().Style(s.Gap(10), s.MinWidth(0)).Children(func() {
		switch {
		case e.report != nil:
			card(l.Page, *e.report)
		case e.need != nil:
			needCard(l.Page, *e.need)
		case e.goal != nil:
			kit.GoalCard(l.Page, *e.goal, false)
		default:
			secretarySection(l.Page)
		}
	})
}
