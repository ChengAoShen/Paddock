// Package library is the Extensions page (route /library, once the
// Library): skills and MCP servers to discover in the catalog, by
// category, and install with a click (catalog.go, cards.go, detail.go);
// and what is installed, synced into every agent program, with importing
// from elsewhere (installed.go, libimport.go).
package library

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "library", Title: "Extensions", MaxWidth: 100000, View: view})
}

// The page's tabs.
const (
	tabSkills    = "skill"
	tabMCP       = "mcp"
	tabOfficial  = "official"
	tabInstalled = "installed"
)

type state struct {
	imp     *importSheet // the import sheet while open
	syncing bool

	tab string
	q   string // the search over the whole catalog
	// cat is the category shown whole, as a grid ("" for the rows; "top"
	// and "new" for the first two rows).
	cat string
	// open is the item whose detail shows; secrets what was typed for its
	// secrets, by item and name.
	open    string
	secrets map[string]map[string]string
	params  map[string]map[string]string
	// peek is the skill of a collection whose SKILL.md shows, by item.
	peek map[string]string
	// unpicked are the skills of a collection taken out of its install,
	// by item.
	unpicked map[string]map[string]bool
	// busy are the items installing or being removed; errs why the last
	// try at one failed.
	busy map[string]bool
	// removing: the busy items whose work is a removal.
	removing map[string]bool
	errs     map[string]string
	routed   bool // the route's ?tab= was read
	// unfolded are a phone detail's long lists opened whole, by item and
	// list ("<id> needs", "<id> skills").
	unfolded map[string]bool
}

func view(c *ui.Context, p *nui.Page) {
	if p.Rest == "browser" {
		browserPage(c, p)
		return
	}
	root := ui.Column(c)
	st := ui.Local(root, "library", func() state {
		return state{tab: tabOfficial, secrets: map[string]map[string]string{}, params: map[string]map[string]string{}, peek: map[string]string{}, unpicked: map[string]map[string]bool{}, busy: map[string]bool{}, errs: map[string]string{}}
	})
	if !st.routed {
		st.routed = true
		if q := p.Query("tab"); q != "" {
			st.tab = q // a link to a tab: /library?tab=installed
		}
	}
	w := p.Workspace()
	_, hasCatalog := p.App.Backend().Source().(client.LibraryAPI)
	root.Children(func() {
		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Extensions"))
		} else {
			nui.PageHead(c, nui.T("Extensions"), "", nil)
		}
		if w == nil {
			nui.Loading(c)
			return
		}
		toolbar(c, p, st, w, hasCatalog)
		switch {
		case st.tab == tabOfficial:
			officialView(c, p)
		case st.tab == tabInstalled:
			installedView(c, p, st, w)
		case !hasCatalog:
			nui.Empty(c, nui.T("This Hub has no catalog yet"), func() {
				ui.Text(c, nui.T("What is installed shows under Installed.")).TextAlign(ui.Center)
			})
		default:
			catalogView(c, p, st, w)
		}
		openDetail(c, p, st, w)
		if st.imp != nil {
			if !importDialog(c, p, st.imp) {
				st.imp = nil
			}
		}
	})
}

// toolbar is the page's one row of controls: the tabs, the search over
// the catalog, and on Installed its sync and import buttons.
func toolbar(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, hasCatalog bool) {
	tabs := []nui.Option{{Value: tabOfficial, Label: nui.T("Official extensions")}, {Value: tabSkills, Label: nui.T("Skills")}, {Value: tabMCP, Label: "MCP"}, {Value: tabInstalled, Label: nui.T("Installed")}}
	row := ui.Row(c).Gap(10).Margin(0, 0, 14, 0)
	if p.Phone {
		row.Wrap()
	}
	row.Children(func() {
		if nui.Seg(c, &st.tab, tabs).Changed() {
			st.cat, st.open = "", ""
		}
		if st.tab == tabOfficial {
			return
		}
		if st.tab != tabInstalled && hasCatalog {
			q := st.q
			nui.SearchField(c, &q, nui.T("Search skills and MCP servers")).Grow(1).MinWidth(180).MaxWidth(420)
			if q != st.q {
				st.q, st.cat = q, ""
			}
			return
		}
		ui.Box(c).Grow(1)
		installedButtons(c, p, st, w)
	})
}
