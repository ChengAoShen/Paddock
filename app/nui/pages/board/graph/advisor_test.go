package graph

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui/nuitest"
)

// The sample's t-retry team: Codex leads, Claude Opus advises. The advisor
// is a card of its own at the lead's level, joined by a quiet edge, and
// counts as no worker.
func TestLayoutAdvisorBesideLead(t *testing.T) {
	w := mockWorkspace(t, "")
	for _, dir := range []Dir{"lr", "tb"} {
		pr := defaultPrefs()
		pr.Dir = dir
		pr.Fold = map[string]bool{"g:t:t-retry": true}
		L := Compute(InputFrom(w, pr, nil, nil, nil, 1440, 900), nil)
		lead, adv := L.ByID["a-retry"], L.ByID["a-retry-adv"]
		if lead == nil || adv == nil {
			t.Fatalf("%s: lead %v advisor %v", dir, lead != nil, adv != nil)
		}
		if lead.Kind != KindLead || adv.Kind != KindAdvisor || adv.Parent != lead.ID {
			t.Errorf("%s: kinds %s/%s, advisor's parent %q", dir, lead.Kind, adv.Kind, adv.Parent)
		}
		// The lead's level: its column left to right, its row top down.
		if dir == "lr" {
			if adv.X < lead.X || adv.X+adv.W > lead.X+lead.W || adv.Y <= lead.Y+lead.H {
				t.Errorf("lr: the advisor %v is not below the lead %v in its column", *adv, *lead)
			}
		} else if adv.Y < lead.Y || adv.Y+adv.H > lead.Y+lead.H || adv.X <= lead.X+lead.W {
			t.Errorf("tb: the advisor %v is not right of the lead %v in its row", *adv, *lead)
		}
		var edge *Edge
		for _, e := range L.Edges {
			if e.To == adv.ID {
				edge = e
			}
		}
		if edge == nil || edge.Kind != "advise" || edge.From != lead.ID {
			t.Errorf("%s: the advisor's edge %+v", dir, edge)
		}
		for _, l := range L.Labels {
			if l.ID == "l:"+lead.ID {
				t.Errorf("%s: the lead reads as dispatching %d subtasks", dir, l.N)
			}
		}
		if bad := overlaps(L); len(bad) > 0 {
			t.Errorf("%s: overlaps %v", dir, bad)
		}
		gr := L.GroupByKey["t:t-retry"]
		if gr == nil {
			t.Fatalf("%s: no t-retry tree", dir)
		}
		if n := started(gr.Agents); n != 1 {
			t.Errorf("%s: the team counts %d agents, want 1 (its advisor is none)", dir, n)
		}
		if gr.Status != "done" {
			t.Errorf("%s: the done team reads %q (its idle advisor counted)", dir, gr.Status)
		}
	}
}

// The advisor's card reads "Advisor · model"; asked from its menu, the
// answer comes in the lead's conversation.
func TestGraphAskTheAdvisor(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
	rightClickCard(t, tt, g, "a-retry-adv")
	nuitest.Want(t, tt, "Advisor · claude-opus-5-5")
	choose(t, tt, "Ask the advisor…")
	tt.Type("Is the mutex needed?")
	nuitest.Click(t, tt, "Ask")
	nuitest.Gone(t, tt, "Question")
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, err := m.Session(context.Background(), "a-retry")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, it := range d.Items {
			if it.Note != nil && it.Note.Kind == client.NoteAdvisorAnswer && it.Note.Title == "Is the mutex needed?" {
				found = true
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no advisor answer in the lead's conversation")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Remove the advisor takes its card away; Add an advisor… on the lead
// brings one back; the review switches go through SetAdvisor.
func TestGraphAdvisorRemoveAdd(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
	advisorOf := func() *client.TaskAdvisor {
		for _, tk := range mustWS(t, m).Tasks {
			if tk.ID == "t-retry" {
				return tk.Advisor
			}
		}
		return nil
	}
	rightClickCard(t, tt, g, "a-retry-adv")
	choose(t, tt, "Review the plan before starting")
	if ad := advisorOf(); ad == nil || !ad.ReviewPlan || !ad.ReviewDone || ad.Cap != 5 || ad.Rounds != 2 {
		t.Fatalf("after Review the plan: %+v", ad)
	}

	rightClickCard(t, tt, g, "a-retry-adv")
	choose(t, tt, "Remove the advisor")
	if advisorOf() != nil || g.s.lay.Peek().ByID["a-retry-adv"] != nil {
		t.Fatal("the advisor is still there")
	}

	rightClickCard(t, tt, g, "a-retry")
	choose(t, tt, "Add an advisor…")
	ad := advisorOf()
	if ad == nil {
		t.Fatal("no advisor after Add an advisor…")
	}
	if n := g.s.lay.Peek().ByID[ad.Session]; n == nil || n.Kind != KindAdvisor || n.Parent != "a-retry" {
		t.Fatalf("the new advisor's card: %+v", n)
	}
	// A team with an advisor offers no second one.
	rightClickCard(t, tt, g, "a-retry")
	for _, it := range menu(tt) {
		if it == "Add an advisor…" {
			t.Fatal("Add an advisor… with an advisor in the team")
		}
	}
}
