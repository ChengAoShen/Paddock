package home

import (
	"encoding/json"
	"fmt"
	"slices"

	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
)

// The grid's measures (SPEC §2): six columns on a computer, two on a
// phone; rows 86 high, 14 apart.
const (
	deskCols  = 6
	phoneCols = 2
	rowH      = 86
	gap       = 14
)

func colsOf(phone bool) int {
	if phone {
		return phoneCols
	}
	return deskCols
}

func at(kind string, x, y, w, h int) grid.Placement {
	return grid.Placement{ID: kind, Kind: kind, X: x, Y: y, W: w, H: h}
}

// defaultDesk is SPEC §2's computer layout, with the reports (汇报,
// PLAN-0.0.22 二.8) the largest widget: four columns wide at the top,
// beside the Secretary; SPEC §2's other widgets under them.
func defaultDesk() []grid.Placement {
	return []grid.Placement{
		at("bot", 0, 0, 2, 5),
		at("reports", 2, 0, 4, 3),
		at("needs", 2, 3, 2, 2), at("quota", 4, 3, 2, 2),
		at("org", 0, 5, 2, 2), at("routes", 2, 5, 2, 2), at("running", 4, 5, 2, 1), at("plan", 4, 6, 2, 1),
	}
}

// defaultPhone is the prototype's phone layout (DEFAULT_PHONE).
func defaultPhone() []grid.Placement {
	return []grid.Placement{
		at("reports", 0, 0, 2, 4), at("bot", 0, 4, 2, 2),
		at("needs", 0, 6, 2, 3), at("quota", 0, 9, 1, 1), at("deliv", 1, 9, 1, 1),
		at("running", 0, 10, 2, 3), at("plan", 0, 13, 2, 2), at("routes", 0, 15, 2, 2),
		at("devices", 0, 17, 1, 1), at("boardcols", 1, 17, 1, 1),
	}
}

func defaultOf(phone bool) []grid.Placement {
	if phone {
		return defaultPhone()
	}
	return defaultDesk()
}

// layoutOf is the side's layout as stored, or its default; fitted to its
// columns. Kinds this build does not know are kept (a newer build's) and
// left out when drawn.
func layoutOf(s nui.Settings, phone bool) []grid.Placement {
	var l []grid.Placement
	if o := s.Overview; o != nil {
		l = o.Desk
		if phone {
			l = o.Phone
		}
	}
	if l == nil {
		if old := fromHomeGrid(s.HomeGrid, phone); old != nil {
			l = old
		} else {
			l = defaultOf(phone)
		}
	}
	return grid.Fit(slices.Clone(l), colsOf(phone))
}

// withLayout is s with the side's layout set to l (a fresh OverviewLayout:
// settings are copied by value, and a shared one would change both).
// HomeGrid is left as it is: an older build still reads its own layout.
// The side not being arranged stays unset (read from HomeGrid or the
// default, as before).
func withLayout(s *nui.Settings, phone bool, l []grid.Placement) {
	next := nui.OverviewLayout{}
	if s.Overview != nil {
		next = *s.Overview
	}
	if phone {
		next.Phone = slices.Clone(l)
	} else {
		next.Desk = slices.Clone(l)
	}
	s.Overview = &next
}

// resetLayout is s with the side back to its default.
func resetLayout(s *nui.Settings, phone bool) { withLayout(s, phone, defaultOf(phone)) }

// oldKinds are the former grid's kinds as widgets of this one; those not
// here (the project overview) have no widget now.
var oldKinds = map[string]string{
	"bot": "bot", "attention": "needs", "running": "running", "quota": "quota",
	"planned": "plan", "deliverables": "deliv", "devices": "devices",
	"routing": "routes", "orgchart": "org", "timeline": "timeline", "board": "boardcols",
}

// oldSizes are the former sizes as cells: a column was two of these wide.
var oldSizes = map[string][2]int{"small": {2, 2}, "medium": {2, 3}, "large": {2, 4}, "full": {2, 6}}

// fromHomeGrid converts the former grid (Settings.HomeGrid: three columns
// of kinds and sizes on a computer, a list on a phone) into placements,
// each column side by side, nil when that side was never arranged.
func fromHomeGrid(stored string, phone bool) []grid.Placement {
	if stored == "" {
		return nil
	}
	type item struct{ Kind, Size string }
	var g struct {
		Desktop [][]item `json:"desktop"`
		Phone   []item   `json:"phone"`
	}
	if json.Unmarshal([]byte(stored), &g) != nil {
		return nil
	}
	cols := g.Desktop
	if phone {
		if g.Phone == nil {
			return nil
		}
		cols = [][]item{g.Phone}
	} else if g.Desktop == nil {
		return nil
	}
	out := []grid.Placement{}
	seen := map[string]bool{}
	for ci, col := range cols {
		y := 0
		for _, it := range col {
			kind, ok := oldKinds[it.Kind]
			if !ok || seen[kind] {
				continue
			}
			seen[kind] = true
			sz, ok := oldSizes[it.Size]
			if !ok {
				sz = oldSizes["medium"]
			}
			out = append(out, grid.Placement{ID: kind, Kind: kind, X: ci * 2, Y: y, W: sz[0], H: sz[1]})
			y += sz[1]
		}
	}
	return grid.Fit(out, colsOf(phone))
}

// newID is an id for one more widget of kind in l.
func newID(l []grid.Placement, kind string) string {
	id := kind
	for n := 2; slices.ContainsFunc(l, func(p grid.Placement) bool { return p.ID == id }); n++ {
		id = fmt.Sprintf("%s-%d", kind, n)
	}
	return id
}
