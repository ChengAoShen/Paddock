package home

import (
	"reflect"
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
	// The Routing widget ("routing") registers there.
	_ "paddock/app/nui/pages/routing"
)

// registered says whether a kind is registered.
func registered(kind string) bool {
	return contains(nui.WidgetKinds(), kind)
}

func kindsOf(items []nui.GridItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Kind+":"+string(it.Size))
	}
	return out
}

// The default grid (PLAN-整修 2.3): Bot taking the left column; Needs you,
// Running and the organization in the middle; Quota, Routing, Planned on the right. Phone:
// Needs you, Bot, Running, Quota. An Overview arranged before the grid
// (HomeWidgets) keeps its widgets, in its order and sizes, in place of
// Running; "none" keeps none.
func TestDefaultGrid(t *testing.T) {
	g := defaultGrid(nui.Settings{})
	want := [][]string{{"bot:full", "projects:medium"}, {"attention:medium", "running:medium", "orgchart:large"}, {"quota:medium", "routing:medium", "planned:medium"}}
	for i, col := range g.Desktop {
		if !reflect.DeepEqual(kindsOf(col), want[i]) {
			t.Errorf("desktop column %d = %v, want %v", i, kindsOf(col), want[i])
		}
	}
	if got, want := kindsOf(g.Phone), []string{"attention:medium", "bot:medium", "running:medium", "quota:medium"}; !reflect.DeepEqual(got, want) {
		t.Errorf("phone = %v, want %v", got, want)
	}
	old := defaultGrid(nui.Settings{HomeWidgets: "projects:large,running:small,projects:small,bogus:medium"})
	if got, want := kindsOf(old.Desktop[1]), []string{"attention:medium", "projects:large", "running:small", "orgchart:large"}; !reflect.DeepEqual(got, want) {
		t.Errorf("from HomeWidgets: middle = %v, want %v", got, want)
	}
	if got := kindsOf(defaultGrid(nui.Settings{HomeWidgets: "none"}).Desktop[1]); !reflect.DeepEqual(got, []string{"attention:medium", "orgchart:large"}) {
		t.Errorf("HomeWidgets none: middle = %v", got)
	}
	// Every kind in the defaults is registered.
	for _, col := range g.Desktop {
		for _, it := range col {
			if !registered(it.Kind) {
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

// The three presets: Bot first is the default before anything was
// arranged; Team first leads with the organization, the timeline and
// what needs you; Quota first with quota, what is planned and what needs
// you. Each has both sides, every kind registered, none twice.
func TestPresets(t *testing.T) {
	ps := presets()
	if len(ps) != 3 {
		t.Fatalf("%d presets", len(ps))
	}
	if !reflect.DeepEqual(ps[0].Layout, defaultGrid(nui.Settings{})) {
		t.Error("Bot first is not the default layout")
	}
	has := func(g nui.GridLayout, kinds ...string) {
		t.Helper()
		var all []string
		for _, col := range g.Desktop {
			for _, it := range col {
				all = append(all, it.Kind)
			}
		}
		for _, k := range kinds {
			if !contains(all, k) {
				t.Errorf("preset lacks %q: %v", k, all)
			}
		}
	}
	if ps[1].Layout.Desktop[0][0].Kind != "orgchart" {
		t.Errorf("Team first leads with %v", ps[1].Layout.Desktop[0])
	}
	has(ps[1].Layout, "orgchart", "timeline", "attention")
	has(ps[2].Layout, "quota", "planned", "attention")
	for _, pre := range ps {
		if pre.Title() == "" || len(pre.Layout.Phone) == 0 {
			t.Errorf("preset %q has no title or no phone list", pre.Title())
		}
		seen := map[string]bool{}
		for _, col := range pre.Layout.Desktop {
			for _, it := range col {
				if seen[it.Kind] || !registered(it.Kind) {
					t.Errorf("%s: %q repeated or not registered", pre.Title(), it.Kind)
				}
				seen[it.Kind] = true
			}
		}
		for _, it := range pre.Layout.Phone {
			if !registered(it.Kind) {
				t.Errorf("%s phone: %q not registered", pre.Title(), it.Kind)
			}
		}
	}
	// Applying replaces only the side being arranged.
	stored := nui.ApplyPreset("", ps[2].Layout, false)
	g := nui.ParseGrid(stored, defaultGrid(nui.Settings{}))
	if g.Desktop[0][0].Kind != "quota" || !reflect.DeepEqual(g.Phone, defaultGrid(nui.Settings{}).Phone) {
		t.Fatalf("applied on the computer = %+v", g)
	}
	if strings.Contains(stored, `"phone":[`) {
		t.Errorf("the phone's side was stored: %s", stored)
	}
	again := nui.ParseGrid(nui.ApplyPreset(stored, ps[1].Layout, true), defaultGrid(nui.Settings{}))
	if again.Desktop[0][0].Kind != "quota" || again.Phone[1].Kind != "orgchart" {
		t.Fatalf("applied on the phone = %+v", again)
	}
}

// The organization widget shows the project with the most needing the
// person, then the most agents at work; the others with agents count
// in "+N projects"; projects with no agents count for nothing.
func TestBusiestProject(t *testing.T) {
	w := &client.Workspace{
		Projects: []client.Project{{ID: "empty"}, {ID: "calm"}, {ID: "busy"}, {ID: "hot"}},
		Tasks:    []client.Task{{ID: "t1", ProjectID: "calm"}, {ID: "t2", ProjectID: "busy"}, {ID: "t3", ProjectID: "hot"}},
		Agents: []client.Agent{
			{ID: "a", TaskID: "t1", Status: client.StatusIdle},
			{ID: "b", TaskID: "t2", Status: client.StatusRunning}, {ID: "c", TaskID: "t2", Status: client.StatusRunning},
			{ID: "d", TaskID: "t3", Status: client.StatusIdle},
		},
	}
	if p, n := busiestProject(w); p.ID != "busy" || n != 2 {
		t.Fatalf("busiest = %q +%d, want busy +2", p.ID, n)
	}
	w.Attention = []client.AttentionItem{{ID: "x", TaskID: "t3"}}
	if p, _ := busiestProject(w); p.ID != "hot" {
		t.Fatalf("with attention: %q, want hot", p.ID)
	}
	if p, n := busiestProject(&client.Workspace{Projects: []client.Project{{ID: "empty"}}}); p.ID != "" || n != 0 {
		t.Fatalf("no agents: %q +%d", p.ID, n)
	}
}
