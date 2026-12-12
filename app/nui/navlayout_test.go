package nui

import (
	"reflect"
	"testing"
)

// An empty field (older settings) or one that does not read is the
// default on both sides, and stores as "" again.
func TestNavLayoutDefault(t *testing.T) {
	for _, stored := range []string{"", "not json", `{"v":99,"desktop":{"pinned":["rules"]}}`} {
		l := ParseNavLayout(stored)
		if l.Desktop != nil || l.Phone != nil {
			t.Fatalf("%q read as arranged: %+v", stored, l)
		}
		if got := l.Desktop.Effective(); !reflect.DeepEqual(got, DefaultNav()) {
			t.Fatalf("%q effective = %+v", stored, got)
		}
		if l.String() != "" {
			t.Fatalf("%q stores as %q", stored, l.String())
		}
	}
	d := DefaultNav()
	want := []string{"home", "board", "sessions", "schedule", "deliverables", "routing", "library"}
	if !reflect.DeepEqual(d.Pinned, want) || !reflect.DeepEqual(d.More, []string{"rules", "devices", "agents"}) || d.MoreOpen {
		t.Fatalf("default = %+v", d)
	}
}

// Arranging one side stores only that side; a round trip keeps it, a
// newer build's ids included; pages this one adds join their group.
func TestNavLayoutParse(t *testing.T) {
	l := ParseNavLayout("")
	s := DefaultNav().MoveNav("schedule", true, "")
	*l.Side(false) = &s
	stored := l.String()
	again := ParseNavLayout(stored)
	if again.Phone != nil {
		t.Fatalf("phone stored though never arranged: %s", stored)
	}
	if !reflect.DeepEqual(*again.Desktop, s) {
		t.Fatalf("round trip %+v != %+v", *again.Desktop, s)
	}
	old := ParseNavLayout(`{"v":1,"desktop":{"pinned":["future","board","home","board"],"more":["rules"],"more_open":true}}`)
	e := old.Desktop.Effective()
	if !reflect.DeepEqual(e.Pinned, []string{"future", "board", "home", "sessions", "schedule", "deliverables", "routing", "library"}) {
		t.Fatalf("pinned = %v", e.Pinned)
	}
	if !reflect.DeepEqual(e.More, []string{"rules", "devices", "agents"}) || !e.MoreOpen {
		t.Fatalf("more = %+v", e)
	}
	if got := Shown(e.Pinned); got[0] != "board" {
		t.Fatalf("unknown id shown: %v", got)
	}
}

func TestNavLayoutMove(t *testing.T) {
	d := DefaultNav()
	in := d.MoveNav("schedule", true, "devices")
	if in.InMore("schedule") == false || !reflect.DeepEqual(in.More, []string{"rules", "schedule", "devices", "agents"}) {
		t.Fatalf("into more = %+v", in)
	}
	if len(in.Pinned) != 6 {
		t.Fatalf("pinned kept it: %v", in.Pinned)
	}
	out := in.MoveNav("devices", false, "home")
	if out.Pinned[0] != "devices" || out.InMore("devices") {
		t.Fatalf("out of more = %+v", out)
	}
	// Reorder within the pinned group; before itself or missing: the end.
	r := d.MoveNav("library", false, "board")
	if !reflect.DeepEqual(r.Pinned[:3], []string{"home", "library", "board"}) {
		t.Fatalf("reorder = %v", r.Pinned)
	}
	if e := d.MoveNav("home", false, "nope"); e.Pinned[len(e.Pinned)-1] != "home" {
		t.Fatalf("to end = %v", e.Pinned)
	}
	// Everything tucked away leaves an empty pinned group, not nil.
	all := d
	for _, id := range d.Pinned {
		all = all.MoveNav(id, true, "")
	}
	if all.Pinned == nil || len(all.Pinned) != 0 || len(all.More) != 10 {
		t.Fatalf("all tucked = %+v", all)
	}
}

// The browser lives in Extensions now: a layout stored when it had a
// sidebar entry still reads, keeps the id and does not show it.
func TestNavLayoutOldBrowserEntry(t *testing.T) {
	old := ParseNavLayout(`{"v":1,"desktop":{"pinned":["home","browser","board"],"more":["rules","browser","devices","agents"]}}`)
	e := old.Desktop.Effective()
	for _, ids := range [][]string{Shown(e.Pinned), Shown(e.More)} {
		for _, id := range ids {
			if id == "browser" {
				t.Fatalf("the browser still shows in the sidebar: %+v", e)
			}
		}
	}
	if got := Shown(e.Pinned); !reflect.DeepEqual(got[:2], []string{"home", "board"}) {
		t.Fatalf("pinned shown = %v", got)
	}
	if got := Shown(e.More); !reflect.DeepEqual(got, []string{"rules", "devices", "agents"}) {
		t.Fatalf("more shown = %v", got)
	}
}
