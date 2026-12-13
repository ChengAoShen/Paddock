package home

import (
	"slices"
	"testing"

	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
)

// The former HomeGrid is read once into placements: an arranged layout
// keeps its columns (each two cells wide) and order, the sizes as cells;
// kinds this grid has no widget for, and a kind a second time, are left
// out; a side never arranged
// falls back to the default; nothing is written until an edit.
func TestFromHomeGrid(t *testing.T) {
	arranged := `{"desktop":[[{"Kind":"bot","Size":"large"},{"Kind":"overview","Size":"small"},{"Kind":"orgchart","Size":"medium"}],[{"Kind":"attention","Size":"medium"},{"Kind":"bogus","Size":"full"},{"Kind":"running","Size":"weird"}],[{"Kind":"quota","Size":"small"},{"Kind":"attention","Size":"large"}]]}`
	got := fromHomeGrid(arranged, false)
	want := []grid.Placement{
		at("bot", 0, 0, 2, 4), at("org", 0, 4, 2, 3),
		at("needs", 2, 0, 2, 3), at("running", 2, 3, 2, 3),
		at("quota", 4, 0, 2, 2),
	}
	byID := func(a, b grid.Placement) int { return cmpID(a, b) }
	slices.SortFunc(got, byID)
	slices.SortFunc(want, byID)
	if !slices.Equal(got, want) {
		t.Fatalf("arranged:\n got %+v\nwant %+v", got, want)
	}
	noOverlap(t, got, deskCols)

	// The phone's side was never arranged: nil, and the default is used.
	if p := fromHomeGrid(arranged, true); p != nil {
		t.Fatalf("phone never arranged: %+v", p)
	}
	s := nui.Settings{HomeGrid: arranged}
	if l := layoutOf(s, true); !slices.Equal(l, grid.Fit(defaultPhone(), phoneCols)) {
		t.Fatalf("phone layout: %+v", l)
	}
	// Never arranged at all, or unreadable: the default.
	for _, stored := range []string{"", "{", `{"phone":[{"Kind":"bot","Size":"small"}]}`} {
		if l := fromHomeGrid(stored, false); l != nil {
			t.Errorf("%q gave %+v", stored, l)
		}
		if l := layoutOf(nui.Settings{HomeGrid: stored}, false); !slices.Equal(l, grid.Fit(defaultDesk(), deskCols)) {
			t.Errorf("%q: desk layout %+v", stored, l)
		}
	}
	// A phone list is one column, two cells wide.
	ph := fromHomeGrid(`{"phone":[{"Kind":"quota","Size":"small"},{"Kind":"nope","Size":"small"},{"Kind":"devices","Size":"medium"}]}`, true)
	if !slices.Equal(ph, []grid.Placement{at("quota", 0, 0, 2, 2), at("devices", 0, 2, 2, 3)}) {
		t.Fatalf("phone list: %+v", ph)
	}
	// The stored Overview wins over HomeGrid, and HomeGrid stays as it was.
	s = nui.Settings{HomeGrid: arranged}
	withLayout(&s, false, defaultDesk())
	if s.HomeGrid != arranged || s.Overview.Phone != nil || !slices.Equal(layoutOf(s, false), grid.Fit(defaultDesk(), deskCols)) {
		t.Fatalf("after an edit: %+v", s)
	}
}
