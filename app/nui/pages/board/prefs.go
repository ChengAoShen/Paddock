package board

import (
	"maps"

	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

// The board's preferences kept between launches through the App's
// SavePref: the right panel's width and whether it is folded, the
// timeline's folded projects and
// the graph's layout (its Prefs, read and set through graph's
// CurrentPrefs and SetPrefs).

type boardPrefs struct {
	AsideW float32         `json:"aside_w,omitempty"`
	Folded bool            `json:"aside_folded,omitempty"`
	TLFold map[string]bool `json:"tl_fold,omitempty"`
}

// graphPrefs are what is kept of graph.Prefs (not the Tidy stamp).
type graphPrefs struct {
	GroupBy graph.GroupBy                             `json:"group_by,omitempty"`
	Sort    graph.SortMode                            `json:"sort,omitempty"`
	Dir     graph.Dir                                 `json:"dir,omitempty"`
	Spacing graph.Spacing                             `json:"spacing,omitempty"`
	Base    graph.FoldBase                            `json:"base,omitempty"`
	Fold    map[string]bool                           `json:"fold,omitempty"`
	Pos     map[graph.GroupBy]map[string]graph.Offset `json:"pos,omitempty"`
	PinTop  []string                                  `json:"pin_top,omitempty"`
}

// persist loads the preferences once per App, then saves them when they
// changed (called every frame the board builds).
func persist(a *nui.App) {
	if !pageStateOf(a).prefsLoaded {
		pageStateOf(a).prefsLoaded = true
		var b boardPrefs
		if a.LoadPref("board", &b) {
			if b.AsideW >= 300 && b.AsideW <= 380 {
				pageStateOf(a).st.asideW = b.AsideW
			}
			pageStateOf(a).st.folded = b.Folded
			if b.TLFold != nil {
				pageStateOf(a).tlFold = b.TLFold
			}
		}
		var g graphPrefs
		if a.LoadPref("graph", &g) {
			graph.SetPrefs(a, func(p *graph.Prefs) {
				if g.GroupBy != "" {
					p.GroupBy = g.GroupBy
				}
				if g.Sort != "" {
					p.Sort = g.Sort
				}
				if g.Dir != "" {
					p.Dir = g.Dir
				}
				if g.Spacing != "" {
					p.Spacing = g.Spacing
				}
				if g.Base != "" {
					p.Base = g.Base
				}
				maps.Copy(p.Fold, g.Fold)
				for k, v := range g.Pos {
					p.Pos[k] = v
				}
				p.PinTop = g.PinTop
			})
		}
	}
	a.SavePref("board", boardPrefs{AsideW: pageStateOf(a).st.asideW, Folded: pageStateOf(a).st.folded, TLFold: pageStateOf(a).tlFold})
	g := graph.CurrentPrefs(a)
	a.SavePref("graph", graphPrefs{GroupBy: g.GroupBy, Sort: g.Sort, Dir: g.Dir, Spacing: g.Spacing, Base: g.Base,
		Fold: g.Fold, Pos: g.Pos, PinTop: g.PinTop})
}
