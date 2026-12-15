package nui

import (
	"reflect"
	"testing"
)

var (
	navWork = []string{"home", "reports", "board", "sessions", "schedule", "deliverables"}
	navRes  = []string{"quotas", "agents", "library"}
)

// An empty field (older settings), one that does not read or a newer
// version is the default on both sides, and stores as "" again. The
// default shows everything, in two groups.
func TestNavLayoutDefault(t *testing.T) {
	for _, stored := range []string{"", "not json", `{"v":99,"desktop":{"work":["rules"]}}`} {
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
	if !reflect.DeepEqual(d.Work, navWork) || !reflect.DeepEqual(d.Res, navRes) || len(d.Hidden) != 0 {
		t.Fatalf("default = %+v", d)
	}
	if !reflect.DeepEqual(d.Visible(d.Work), navWork) || !reflect.DeepEqual(d.Visible(d.Res), navRes) {
		t.Fatalf("default hides something: %+v", d)
	}
}

// A version 1 layout converts once when read: More's pages are shown
// again in their group, the stored order kept (pinned first, then More's),
// rules and the browser gone, Quotas & Routing one entry, Quotas (0.0.22).
func TestNavLayoutFromV1(t *testing.T) {
	old := ParseNavLayout(`{"v":1,"desktop":{"pinned":["library","board","home","routing","browser"],"more":["agents","sessions","rules","devices","future"],"more_open":true}}`)
	if old.Phone != nil {
		t.Fatalf("phone arranged: %+v", old.Phone)
	}
	e := old.Desktop.Effective()
	if want := []string{"board", "home", "sessions", "future", "reports", "schedule", "deliverables"}; !reflect.DeepEqual(e.Work, want) {
		t.Fatalf("work = %v, want %v", e.Work, want)
	}
	if want := []string{"library", "quotas", "agents"}; !reflect.DeepEqual(e.Res, want) {
		t.Fatalf("res = %v, want %v", e.Res, want)
	}
	if len(e.Hidden) != 0 {
		t.Fatalf("More's pages came back hidden: %v", e.Hidden)
	}
	if got := e.Visible(e.Work); got[3] != "reports" {
		t.Fatalf("an unknown id shows: %v", got)
	}
	// Stored again it is version 2, and reads the same.
	again := ParseNavLayout(old.String())
	if again.V != 2 || !reflect.DeepEqual(again.Desktop.Effective(), e) {
		t.Fatalf("round trip %+v != %+v (%s)", again.Desktop, e, old.String())
	}
}

// A computer's and a phone's version 1 sets convert apart.
func TestNavLayoutFromV1Phone(t *testing.T) {
	l := ParseNavLayout(`{"v":1,"phone":{"pinned":["sessions","home"],"more":["devices"]}}`)
	if l.Desktop != nil {
		t.Fatalf("desktop arranged: %+v", l.Desktop)
	}
	e := l.Phone.Effective()
	if e.Work[0] != "sessions" || e.Work[1] != "home" || e.Res[0] != "quotas" {
		t.Fatalf("phone = %+v", e)
	}
	if got := l.Desktop.Effective(); !reflect.DeepEqual(got, DefaultNav()) {
		t.Fatalf("desktop = %+v", got)
	}
}

// Arranging one side stores only that side; a round trip keeps it, a
// newer build's ids and the hidden ones included; pages this build adds
// join their group, a known id in the wrong group goes back to its own.
func TestNavLayoutParse(t *testing.T) {
	l := ParseNavLayout("")
	s, ok := DefaultNav().MoveNav("schedule", false, "home")
	if !ok {
		t.Fatal("move refused")
	}
	s = s.Hide("library")
	*l.Side(false) = &s
	stored := l.String()
	again := ParseNavLayout(stored)
	if again.Phone != nil {
		t.Fatalf("phone stored though never arranged: %s", stored)
	}
	if !reflect.DeepEqual(*again.Desktop, s) {
		t.Fatalf("round trip %+v != %+v", *again.Desktop, s)
	}
	v2 := ParseNavLayout(`{"v":2,"desktop":{"work":["future","board","home","board","devices"],"res":["routing"],"hidden":["agents","devices"]}}`)
	e := v2.Desktop.Effective()
	if !reflect.DeepEqual(e.Work, []string{"future", "board", "home", "reports", "sessions", "schedule", "deliverables"}) {
		t.Fatalf("work = %v", e.Work)
	}
	// "routing" is no entry since 0.0.22 (a section of Quotas): it stays
	// stored where it was, unshown, like any id this build does not know.
	// Devices is a row of its own since 0.0.22: a layout naming it
	// leaves it out.
	if !reflect.DeepEqual(e.Res, []string{"routing", "quotas", "agents", "library"}) {
		t.Fatalf("res = %v", e.Res)
	}
	if !reflect.DeepEqual(e.Hidden, []string{"agents"}) {
		t.Fatalf("hidden = %v (devices does not hide)", e.Hidden)
	}
	if got := e.Visible(e.Res); !reflect.DeepEqual(got, []string{"quotas", "library"}) {
		t.Fatalf("res shown = %v", got)
	}
}

// Within a group an entry moves before another or to the end; into the
// other group it does not move at all.
func TestNavLayoutMove(t *testing.T) {
	d := DefaultNav()
	r, ok := d.MoveNav("deliverables", false, "board")
	if !ok || !reflect.DeepEqual(r.Work[:4], []string{"home", "reports", "deliverables", "board"}) {
		t.Fatalf("reorder = %v %v", r.Work, ok)
	}
	if e, ok := d.MoveNav("home", false, ""); !ok || e.Work[len(e.Work)-1] != "home" {
		t.Fatalf("to end = %v", e.Work)
	}
	if e, ok := d.MoveNav("home", false, "home"); !ok || e.Work[len(e.Work)-1] != "home" {
		t.Fatalf("before itself = %v", e.Work)
	}
	if e, ok := d.MoveNav("library", true, "quotas"); !ok || e.Res[0] != "library" {
		t.Fatalf("res reorder = %v", e.Res)
	}
	for _, c := range []struct {
		id     string
		res    bool
		before string
	}{
		{"home", false, "devices"}, // onto a Resources entry
		{"devices", false, "home"}, // a Resources entry onto Work
		{"devices", false, ""},     // a Resources entry to Work's end
		{"board", true, ""},        // a Work entry to Resources' end
		{"board", false, "nope"},   // before an entry that is not there
	} {
		got, ok := d.MoveNav(c.id, c.res, c.before)
		if ok || !reflect.DeepEqual(got, d) {
			t.Fatalf("%+v moved: %+v", c, got)
		}
	}
	if !reflect.DeepEqual(d, DefaultNav()) {
		t.Fatalf("a move changed the set it was made on: %+v", d)
	}
}

// Hiding takes an entry out of its group's shown ones and keeps its
// place; showing it again puts it back there. Devices does not hide.
func TestNavLayoutHide(t *testing.T) {
	d := DefaultNav()
	h := d.Hide("schedule").Hide("agents").Hide("schedule").Hide("devices")
	if !reflect.DeepEqual(h.Hidden, []string{"schedule", "agents"}) {
		t.Fatalf("hidden = %v", h.Hidden)
	}
	if got := h.Visible(h.Work); !reflect.DeepEqual(got, []string{"home", "reports", "board", "sessions", "deliverables"}) {
		t.Fatalf("work shown = %v", got)
	}
	if got := h.HiddenShown(); !reflect.DeepEqual(got, []string{"schedule", "agents"}) {
		t.Fatalf("hidden shown = %v", got)
	}
	if len(d.Hidden) != 0 {
		t.Fatal("Hide changed the set it was made on")
	}
	back := h.Unhide("schedule")
	if got := back.Visible(back.Work); !reflect.DeepEqual(got, navWork) || !back.IsHidden("agents") {
		t.Fatalf("unhide = %+v", back)
	}
	if all := h.Unhide(""); all.Hidden != nil {
		t.Fatalf("show all = %+v", all)
	}
}
