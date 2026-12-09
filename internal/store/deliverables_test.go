package store

import "testing"

// Delivering unchanged content again upgrades its source when it is
// presented (and records who and when); a lesser source never downgrades.
func TestDeliverableUpgrade(t *testing.T) {
	s := open(t)
	d := Deliverable{Team: "t", Session: "a", Path: "/w/r.md", Kind: "markdown"}
	if _, added, _ := s.AddDeliverable(d, Version{Hash: "h", Source: "auto"}); !added {
		t.Fatal("first")
	}
	got, changed, err := s.AddDeliverable(d, Version{Hash: "h", Source: "message", PresentedBy: "a"})
	if err != nil || !changed || got.Latest != 1 || got.Versions[0].Source != "message" || got.Versions[0].Presented.IsZero() {
		t.Fatalf("message %+v %v %v", got, changed, err)
	}
	got, changed, _ = s.AddDeliverable(d, Version{Hash: "h", Source: "present", PresentedBy: "a"})
	if !changed || got.Latest != 1 || got.Versions[0].Source != "present" || got.Versions[0].PresentedBy != "a" {
		t.Fatalf("present %+v", got)
	}
	for _, src := range []string{"auto", "message", "present"} {
		if got, changed, _ = s.AddDeliverable(d, Version{Hash: "h", Source: src}); changed || got.Versions[0].Source != "present" {
			t.Errorf("%s again: changed %v, %+v", src, changed, got.Versions[0])
		}
	}
}

// The list leaves out the deliverables of archived conversations and of
// those in the bin, unless that conversation is asked for.
func TestDeliverablesHiddenConversations(t *testing.T) {
	s := open(t)
	for _, id := range []string{"live", "old", "gone"} {
		if err := s.PutSession(Session{ID: id, Agent: "claude"}); err != nil {
			t.Fatal(err)
		}
		s.AddDeliverable(Deliverable{Team: "t", Session: id, Path: "/w/" + id + ".md"}, Version{Hash: id})
	}
	s.AddDeliverable(Deliverable{Team: "t", Path: "/w/nobody.md"}, Version{Hash: "n"})
	if err := s.SetArchived([]string{"old"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SoftDelete([]string{"gone"}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Deliverables("t", "")
	if len(list) != 2 {
		t.Errorf("list %+v", list)
	}
	for _, d := range list {
		if d.Session == "old" || d.Session == "gone" {
			t.Errorf("listed %s", d.Session)
		}
	}
	if one, _ := s.Deliverables("", "old"); len(one) != 1 {
		t.Errorf("asked for the archived one: %d", len(one))
	}
}
