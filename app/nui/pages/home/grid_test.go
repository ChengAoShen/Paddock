package home

import (
	"reflect"
	"testing"

	"paddock/app/nui"
	_ "paddock/app/nui/pages/routing" // registers the routing widget
)

func kindsOf(items []nui.GridItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Kind+":"+string(it.Size))
	}
	return out
}

// The default grid (PLAN-整修 2.3): Bot taking the left column; Needs you
// then Running in the middle; Quota, Where requests go, then Planned on the right. Phone:
// Needs you, Bot, Running, Quota. An Overview arranged before the grid
// (HomeWidgets) keeps its widgets, in its order and sizes, in place of
// Running; "none" keeps none.
func TestDefaultGrid(t *testing.T) {
	g := defaultGrid(nui.Settings{})
	want := [][]string{{"bot:full"}, {"attention:medium", "running:medium"}, {"quota:medium", "routing:medium", "planned:medium"}}
	for i, col := range g.Desktop {
		if !reflect.DeepEqual(kindsOf(col), want[i]) {
			t.Errorf("desktop column %d = %v, want %v", i, kindsOf(col), want[i])
		}
	}
	if got, want := kindsOf(g.Phone), []string{"attention:medium", "bot:medium", "running:medium", "quota:medium"}; !reflect.DeepEqual(got, want) {
		t.Errorf("phone = %v, want %v", got, want)
	}
	old := defaultGrid(nui.Settings{HomeWidgets: "projects:large,running:small,projects:small,bogus:medium"})
	if got, want := kindsOf(old.Desktop[1]), []string{"attention:medium", "projects:large", "running:small"}; !reflect.DeepEqual(got, want) {
		t.Errorf("from HomeWidgets: middle = %v, want %v", got, want)
	}
	if got := kindsOf(defaultGrid(nui.Settings{HomeWidgets: "none"}).Desktop[1]); !reflect.DeepEqual(got, []string{"attention:medium"}) {
		t.Errorf("HomeWidgets none: middle = %v", got)
	}
	// Every kind in the defaults is registered.
	for _, col := range g.Desktop {
		for _, it := range col {
			if !contains(nui.WidgetKinds(), it.Kind) {
				t.Errorf("default kind %q not registered", it.Kind)
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
