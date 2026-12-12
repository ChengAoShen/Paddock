package nui

import (
	"reflect"
	"testing"
)

func TestGridColumns(t *testing.T) {
	for _, c := range []struct {
		w     float32
		phone bool
		want  int
	}{{1440, false, 3}, {1300, false, 3}, {1000, false, 2}, {900, false, 2}, {800, false, 1}, {1440, true, 1}} {
		if got := GridColumns(c.w, c.phone); got != c.want {
			t.Errorf("GridColumns(%v, %v) = %d, want %d", c.w, c.phone, got, c.want)
		}
	}
}

// A stored layout keeps a newer build's kinds, drops repeats, fills what
// was never arranged from the default, and survives a round trip; a
// computer's layout and a phone's are apart.
func TestParseGrid(t *testing.T) {
	def := GridLayout{
		Desktop: [][]GridItem{{{"bot", WidgetFull}}, {{"attention", WidgetMedium}}, {}},
		Phone:   []GridItem{{"attention", WidgetMedium}, {"bot", WidgetMedium}},
	}
	if g := ParseGrid("", def); !reflect.DeepEqual(g.Desktop, def.Desktop) || !reflect.DeepEqual(g.Phone, def.Phone) {
		t.Fatalf("empty = %+v", g)
	}
	stored := `{"v":1,"desktop":[[{"kind":"future","size":"large"},{"kind":"bot","size":"small"}],[{"kind":"bot","size":"full"}]]}`
	g := ParseGrid(stored, def)
	if len(g.Desktop) != 3 || len(g.Desktop[0]) != 2 || g.Desktop[0][0].Kind != "future" || len(g.Desktop[1]) != 0 {
		t.Fatalf("stored desktop = %+v", g.Desktop)
	}
	if !reflect.DeepEqual(g.Phone, def.Phone) {
		t.Fatalf("phone not arranged should be the default: %+v", g.Phone)
	}
	if again := ParseGrid(g.String(), def); !reflect.DeepEqual(again, g) {
		t.Fatalf("round trip: %+v != %+v", again, g)
	}
	// An emptied phone stays empty.
	g.Phone = []GridItem{}
	if again := ParseGrid(g.String(), def); len(again.Phone) != 0 {
		t.Fatalf("emptied phone came back: %+v", again.Phone)
	}
	if ParseGrid("not json", def).Desktop[0][0].Kind != "bot" {
		t.Fatal("bad JSON should read as the default")
	}
}

func TestMoveWidget(t *testing.T) {
	cols := [][]GridItem{{{"a", ""}, {"b", ""}, {"c", ""}}, {{"d", ""}}, {}}
	kinds := func(cols [][]GridItem) [][]string {
		out := [][]string{}
		for _, c := range cols {
			k := []string{}
			for _, it := range c {
				k = append(k, it.Kind)
			}
			out = append(out, k)
		}
		return out
	}
	for name, c := range map[string]struct {
		from, to gridPos
		want     [][]string
	}{
		"down one":       {gridPos{0, 0}, gridPos{0, 2}, [][]string{{"b", "a", "c"}, {"d"}, {}}},
		"up one":         {gridPos{0, 2}, gridPos{0, 1}, [][]string{{"a", "c", "b"}, {"d"}, {}}},
		"to column end":  {gridPos{0, 1}, gridPos{2, 0}, [][]string{{"a", "c"}, {"d"}, {"b"}}},
		"before another": {gridPos{1, 0}, gridPos{0, 0}, [][]string{{"d", "a", "b", "c"}, {}, {}}},
	} {
		if got := kinds(moveWidget(cols, c.from, c.to)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if kinds(cols)[0][0] != "a" {
		t.Error("moveWidget changed its input")
	}
}
