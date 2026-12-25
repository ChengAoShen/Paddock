// Package conversations is the Conversations page: every conversation of
// every project and agent in one list, filtered by project, agent, device,
// time and status and searched by the text of its messages, each opening
// as its own session; archived ones are found again here, and the agents'
// own histories are imported here (on a computer). On a phone it is reached
// from the Board.
package conversations

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "sessions", Title: "Conversations", OwnStage: true, View: view})
}

// filters are what narrows the list; arch says which of archived show.
type filters struct {
	project, program, device, status, since, arch string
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

type result struct {
	rows     []client.ConversationRow
	fullText bool
}

// page is the page while it shows.
type page struct {
	*nui.Page
	*state
	search *ui.Signal[string] // the box's text once the typing pauses
	d      *nui.Loaded[result]
}

func view(np *nui.Page) {
	st := stateOf(np.App)
	p := &page{Page: np, state: st, search: nui.Settled(np.App, func() string { return strings.TrimSpace(st.q.Get()) }, nui.SearchDelay)}
	// A newer search cancels an older one still going on.
	p.d = nui.LoadLatest(np, func() (string, nui.Fetch[result]) {
		cf, q := p.f.Get().convFilter(), p.search.Get()
		return fmt.Sprintf("convs:%+v:%s", cf, q), func(ctx context.Context, src client.Source) (result, error) {
			if cv, ok := src.(client.WorkspaceAPI); ok {
				rows, err := cv.List(ctx, cf, q)
				return result{rows, true}, err
			}
			ws, err := src.Workspace(ctx)
			if err != nil {
				return result{}, err
			}
			return result{rows: client.RowsFromWorkspace(ws, cf, q)}, nil
		}
	})
	if p.Phone {
		p.phone()
		return
	}
	// /sessions?import=1 (the palette) opens the import sheet once.
	ui.Watch(func() string { return p.Query("import") }, func(v, _ string) {
		if v != "" {
			p.Replace("/sessions")
			p.openImport()
		}
	})
	p.desk()
}

// any: something narrows the list.
func (p *page) any() bool { return p.f.Get().count() > 0 || strings.TrimSpace(p.q.Get()) != "" }

func (p *page) ready() bool { return p.Workspace() != nil }

func (p *page) searchField() ui.Element {
	return nui.SearchField(p.q, func() string {
		if d := p.d.Get(); d.Ready && !d.Value.fullText {
			return nui.T("Search titles and agents")
		}
		return nui.T("Search the text of every conversation")
	})
}

func (p *page) importBtn(size nui.BtnSize) ui.Element {
	return nui.Btn(nui.T("Import external conversations"), "import", nui.BtnDefault, size).OnClick(p.openImport)
}

// phone is the page on a phone, over the Board: to find a conversation. The
// search, the Secretary Bot, every project's; what waits for the person is
// the Board's. The filters are a sheet, and a row says they are on.
func (p *page) phone() {
	open := ui.NewSignal(false)
	nui.PhoneHead(p.Page, nui.T("All conversations"), nui.BarAction{Title: nui.T("Filters"), Symbol: "line.3.horizontal.decrease", Click: func() { open.Set(true) }})
	p.filterSheet(open)
	ui.Column().Style(s.Gap(12)).Children(func() {
		p.searchField().Style(s.Height(nui.PhoneTap), s.Radius(nui.RTile), s.FontSize(kit.PhoneTitle))
		filtered := func() bool { return p.f.Get().count() > 0 || p.f.Get().arch != "" }
		ui.Show(filtered, func() {
			k := nui.Tok()
			ui.ButtonBase().Style(s.Height(nui.PhoneTap), s.Margin(-6, 0), s.Padding(0, 14), s.Gap(6), s.AlignSelf(s.Start)).Label(nui.T("Clear filters")).Children(func() {
				kit.PhoneText(func() string { return nui.T("Only {0}", strings.Join(p.f.Get().words(p.Workspace()), nui.T(", "))) }, 14, k.AccentInk).Style(s.FontWeight(500))
				nui.Icon("xmark", 13).Style(s.TextColor(k.AccentInk), s.NoShrink(true))
			}).OnClick(func() { p.f.Set(filters{}) })
		})
		ui.Show(func() bool { return p.ready() && !p.any() && p.f.Get().arch == "" }, func() { nui.PhoneSecretaryRow(p.Page) })
		// Live, unsearched, unfiltered: the tree, as the computer's sidebar
		// (SPEC §9); else the list of what matches.
		ui.Show(func() bool { return p.ready() && p.search.Get() == "" && !p.any() && p.f.Get().arch == "" }, p.tree, p.body)
	})
}

// filterSheet is a phone's filters, from the bottom.
func (p *page) filterSheet(open *ui.Signal[bool]) {
	kit.Sheet(open, nui.T("Filters"), func(func()) {
		nui.SegFull(func() string { return p.f.Get().arch }, archOpts(), func(v string) { p.edit(func(f *filters) { f.arch = v }) })
		p.filterBar()
		ui.Show(func() bool { return p.f.Get().count() > 0 }, func() {
			ui.Row().Style(s.Margin(4, 0, 0, 0)).Children(func() { kit.PhoneBtn(nui.T("Clear filters"), nui.BtnDefault).OnClick(p.clear) })
		})
	}, nil)
}

func (p *page) desk() {
	nui.Panel().Style(s.Grow(1)).Children(func() {
		nui.PageColumn(12).Style(s.Grow(1), s.MinHeight(0), s.Gap(10)).Children(func() {
			nui.PageHeadTip(nui.T("Conversations"), nui.T("Every conversation of every project and agent"), nil, nil).Style(s.Margin(4, 0, 6, 0))
			// The search, which ones, and the page's action at the right.
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				p.searchField().Style(s.Grow(1), s.MaxWidth(560))
				p.archSeg()
				ui.Spacer()
				p.importBtn(nui.BtnSm)
			})
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Show(p.ready, p.filterBar)
				ui.Show(p.any, func() {
					nui.Btn(nui.T("Clear filters"), "", nui.BtnGhost, nui.BtnSm).OnClick(func() { p.clear(); p.q.Set("") })
				})
				ui.Spacer()
				ui.Show(p.d.Ready, func() {
					nui.Faint(func() string {
						if n := len(p.d.Value().rows); n != 1 {
							return nui.T("{0} conversations", n)
						}
						return nui.T("{0} conversation", 1)
					})
				})
			})
			p.notice()
			p.body()
		})
	})
}

// body is the list, or why there is none.
func (p *page) body() {
	loaded := func() bool { return p.ready() && p.d.Ready() }
	failed := func() string {
		if err := p.d.Get().Err; err != nil {
			return nui.ErrText(err)
		}
		return ""
	}
	ui.Show(loaded, func() {
		ui.Show(func() bool { return failed() != "" }, func() { nui.ErrorText(failed) }, func() {
			ui.Show(func() bool { return len(p.d.Value().rows) == 0 }, func() {
				ui.Show(func() bool { return p.any() || p.f.Get().arch != "" }, func() {
					nui.Empty(nui.T("No conversations match"), func() {
						nui.Btn(nui.T("Clear filters"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.f.Set(filters{}); p.q.Set("") })
					})
				}, noneYet)
			}, p.list)
		})
	}, func() { nui.Loading() })
}

// noneYet says there is no conversation, and where they come from.
func noneYet() {
	nui.Empty(nui.T("No conversations yet"), func() {
		ui.Text(nui.T("Start agents in a project, or import past conversations")).
			Style(s.TextColor(nui.Tok().Text2), s.TextAlign(s.Center), s.MaxWidth(420))
	})
}

func archOpts() []nui.Option {
	return nui.Opts("", nui.T("Not archived"), "only", nui.T("Archived"), "all", nui.T("All"))
}

func (p *page) archSeg() {
	nui.Seg(func() string { return p.f.Get().arch }, archOpts(),
		func(v string) { p.edit(func(f *filters) { f.arch = v }) })
}

// notice says what the last import brought in.
func (p *page) notice() {
	ui.Show(func() bool { return len(p.imported.Get()) > 0 }, func() {
		k := nui.Tok()
		kit.Fill(ui.Row(), k.GreenBG, nui.RTile).Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
			nui.Icon("check", 13).Style(s.TextColor(k.GreenFG))
			ui.Text(func() string {
				if n := len(p.imported.Get()); n != 1 {
					return nui.T("Imported {0} conversations.", n)
				}
				return nui.T("Imported {0} conversation.", 1)
			}).Style(s.TextColor(k.Text), s.Grow(1))
			nui.Btn(nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.Go("/session/" + p.imported.Peek()[0]) })
			nui.IconBtn("xmark", nui.T("Close"), 11).OnClick(func() { p.imported.Set(nil) })
		})
	})
}
