// Package library is the Extensions page (route /library, once the
// Library): what Paddock itself brings its agents (official.go), skills
// and MCP servers to discover in the catalog, by category, and install
// with a click (catalog.go, cards.go, install.go, detail.go), and what is
// installed, synced into every agent program (installed.go). Import, on
// every tab, brings servers and skills from elsewhere (import*.go).
package library

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "library", Title: "Extensions", MaxWidth: 100000, View: view})
}

// The page's tabs (?tab=).
const (
	tabSkills    = "skill"
	tabMCP       = "mcp"
	tabOfficial  = "official"
	tabInstalled = "installed"
)

// page is the page while it shows.
type page struct {
	*nui.Page
	d *nui.Loaded[*client.Catalog]
	q *ui.Signal[string] // the search over the whole catalog
	// cat is the category shown whole, as a grid ("" for the rows; "top"
	// and "new" for the first two rows).
	cat *ui.Signal[string]
	// work are the items installing or being removed; errs why the last try
	// at one failed.
	work    *ui.Signal[map[string]work]
	errs    *ui.Signal[map[string]string]
	forms   map[string]*form // what was filled in for items, by id
	syncing *ui.Signal[bool]
}

// work is what goes on with an item.
type work int

const (
	installing work = iota + 1
	removing
)

// put is m with v at k, or without k when v is zero.
func put[V comparable](sig *ui.Signal[map[string]V], k string, v V) {
	m := maps.Clone(sig.Peek())
	var zero V
	if v == zero {
		delete(m, k)
	} else {
		m[k] = v
	}
	sig.Set(m)
}

func newPage(np *nui.Page) *page {
	return &page{Page: np, d: loadCatalog(np), q: ui.NewSignal(""), cat: ui.NewSignal(""), work: ui.NewSignalFunc(map[string]work{}, nil),
		errs: ui.NewSignalFunc(map[string]string{}, nil), forms: map[string]*form{}, syncing: ui.NewSignal(false)}
}

func (p *page) full() bool { return nui.Can(p.Workspace(), "full") }

// api is the source's library, nil for one without.
func (p *page) api() client.LibraryAPI {
	li, _ := p.App.Backend().Source().(client.LibraryAPI)
	return li
}

func loadCatalog(p *nui.Page) *nui.Loaded[*client.Catalog] {
	return nui.Load(p, "catalog", func(ctx context.Context, src client.Source) (*client.Catalog, error) {
		cs, ok := src.(client.LibraryAPI)
		if !ok {
			return nil, nil
		}
		return cs.Catalog(ctx)
	})
}

// tab is the tab shown: the route's, else the first.
func (p *page) tab() string {
	switch v := p.Query("tab"); v {
	case tabSkills, tabMCP, tabInstalled:
		return v
	}
	return tabOfficial
}

func view(np *nui.Page) {
	if np.Rest == "browser" {
		browserPage(np)
		return
	}
	p := newPage(np)
	ui.Column().Children(func() {
		if p.Phone {
			nui.PhoneTitle(np, nui.T("Extensions"))
		} else {
			nui.PageHead(nui.T("Extensions"), "", nil)
		}
		ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, func() {
			p.toolbar()
			ui.DynamicOn(p.tab, func(tab string) {
				switch {
				case tab == tabOfficial:
					p.official()
				case tab == tabInstalled:
					p.installed()
				case p.api() == nil:
					nui.Empty(nui.T("This Hub has no catalog yet"), func() { centered(nui.T("What is installed shows under Installed.")) })
				default:
					p.catalog(tab)
				}
			})
		})
	})
}

func centered(text string) { ui.Text(text).Style(s.TextAlign(s.Center)) }

// toolbar is the page's one row of controls: the tabs, the search over the
// catalog on its two, Sync now on Installed, and Import at its end.
func (p *page) toolbar() {
	tabs := nui.Opts(tabOfficial, nui.T("Official extensions"), tabSkills, nui.T("Skills"), tabMCP, "MCP", tabInstalled, nui.T("Installed"))
	ui.Row().Style(s.Gap(10), s.Margin(0, 0, 14, 0), s.Align(s.Center), s.Wrap(true)).Children(func() {
		nui.Seg(p.tab, tabs, func(tab string) {
			p.cat.Set("")
			p.Replace("/library?tab=" + url.QueryEscape(tab))
		})
		ui.Show(func() bool { t := p.tab(); return (t == tabSkills || t == tabMCP) && p.api() != nil }, func() {
			nui.SearchField(p.q, nui.T("Search skills and MCP servers")).Style(s.Grow(1), s.MinWidth(180), s.MaxWidth(420))
			ui.Watch(p.q.Get, func(q, was string) {
				if q != was {
					p.cat.Set("")
				}
			})
		})
		ui.Show(func() bool { return p.full() && p.api() != nil }, func() {
			at := ui.Row().Style(s.Gap(8), s.NoShrink(true)) // together, where they wrap
			if !p.Phone {
				at.Style(s.Grow(1), s.Justify(s.End))
			}
			at.Children(func() {
				// The Hub syncs by itself on every change; this is for a
				// file edited by hand.
				ui.Show(func() bool { return p.tab() == tabInstalled }, func() {
					nui.Btn(nui.T("Sync now"), "loop", nui.BtnDefault, nui.BtnSm).Disabled(p.syncing).OnClick(p.sync)
				})
				nui.Btn(nui.T("Import"), "plus", nui.BtnPrimary, nui.BtnSm).OnClick(func() {
					kind := "mcp"
					if p.tab() == tabSkills {
						kind = "skill"
					}
					openImport(p.Page, kind)
				})
			})
		})
	})
}

func (p *page) sync() {
	li := p.api()
	p.syncing.Set(true)
	p.App.Background(func() {
		_, _ = li.SyncLibrary(context.Background(), false, nil)
		p.App.Update(func() { p.syncing.Set(false); p.App.Refresh() })
	})
}

// item is the catalog's entry id, as it is now; its last known, should it
// leave the catalog while it shows.
func (p *page) item(id string) *ui.Memo[client.CatalogItem] {
	var last client.CatalogItem
	return nui.PickList(p.Page, func(*client.Workspace) client.CatalogItem {
		if cat := p.d.Value(); cat != nil {
			for _, it := range cat.Items {
				if it.ID == id {
					last = it
				}
			}
		}
		return last
	})
}

// now is the catalog's entry id for a handler.
func (p *page) now(id string) client.CatalogItem {
	if cat := p.d.Value(); cat != nil {
		if i := slices.IndexFunc(cat.Items, func(it client.CatalogItem) bool { return it.ID == id }); i >= 0 {
			return cat.Items[i]
		}
	}
	return client.CatalogItem{}
}

// joined lists words as the language does.
func joined(l []string) string { return strings.Join(l, nui.T(", ")) }
