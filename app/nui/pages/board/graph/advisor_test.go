package graph

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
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

func newAdvisorApp(t *testing.T) (*nui.App, *sample.Mock, *ui.Tester, *state) {
	t.Helper()
	client.SetLanguage("en", true)
	nui.SetLang("en")
	m := sample.New(false)
	m.SetTurnTime(5 * time.Millisecond)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)

	pageStateOf(a).prefsNow = defaultPrefs()
	pageStateOf(a).prefsVer++

	SetSearch(a, "", 0)
	SetPrefs(a, func(p *Prefs) { p.Fold["g:t:t-retry"] = true })
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	t.Cleanup(func() { pageStateOf(a).grab = nil })
	frames(tt, 4, 16*time.Millisecond)
	return a, m, tt, s0
}

// rightClickCard centres the view on a card at full size and opens its menu.
func rightClickCard(t *testing.T, tt *ui.Tester, s0 *state, id string) {
	t.Helper()
	n := s0.L.ByID[id]
	if n == nil {
		t.Fatalf("no card %s", id)
	}
	s0.v = viewT{k: 1, tx: s0.W/2 - (n.X + n.W/2), ty: s0.H/2 - (n.Y + n.H/2)}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	x, y := screen(s0, n.X+n.W/3, n.Y+n.H/2)
	tt.RightClickAt(x, y)
	tt.Frame()
}

// The advisor's card reads "Advisor · model"; asked from its menu, the
// answer comes in the lead's conversation.
func TestGraphAskTheAdvisor(t *testing.T) {
	_, m, tt, s0 := newAdvisorApp(t)
	n := s0.L.ByID["a-retry-adv"]
	if n == nil {
		t.Fatal("no advisor card")
	}
	s0.v = viewT{k: 1, tx: s0.W/2 - (n.X + n.W/2), ty: s0.H/2 - (n.Y + n.H/2)}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	if !tt.HasText("Advisor · claude-opus-5-5") {
		t.Fatalf("no advisor card name in %q", tt.Texts())
	}
	rightClickCard(t, tt, s0, "a-retry-adv")
	if err := tt.ChooseMenuItem("Ask the advisor…"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	frames(tt, 2, 16*time.Millisecond)
	if !s0.ask.open || s0.ask.task != "t-retry" || s0.ask.lead != "a-retry" {
		t.Fatalf("the prompt: %+v", s0.ask)
	}
	tt.Type("Is the mutex needed?")
	tt.Frame()
	if err := tt.Click("Ask"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 2, 16*time.Millisecond)
	if s0.ask.open {
		t.Fatal("the prompt stayed open")
	}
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
	_, m, tt, s0 := newAdvisorApp(t)
	advisorOf := func() *client.TaskAdvisor {
		for _, tk := range mustWS(t, m).Tasks {
			if tk.ID == "t-retry" {
				return tk.Advisor
			}
		}
		return nil
	}
	rightClickCard(t, tt, s0, "a-retry-adv")
	if err := tt.ChooseMenuItem("Review the plan before starting"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	frames(tt, 3, 16*time.Millisecond)
	if ad := advisorOf(); ad == nil || !ad.ReviewPlan || !ad.ReviewDone || ad.Cap != 5 || ad.Rounds != 2 {
		t.Fatalf("after Review the plan: %+v", ad)
	}

	rightClickCard(t, tt, s0, "a-retry-adv")
	if err := tt.ChooseMenuItem("Remove the advisor"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	frames(tt, 4, 16*time.Millisecond)
	if advisorOf() != nil || s0.L.ByID["a-retry-adv"] != nil {
		t.Fatal("the advisor is still there")
	}

	rightClickCard(t, tt, s0, "a-retry")
	if err := tt.ChooseMenuItem("Add an advisor…"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	frames(tt, 4, 16*time.Millisecond)
	ad := advisorOf()
	if ad == nil {
		t.Fatal("no advisor after Add an advisor…")
	}
	if n := s0.L.ByID[ad.Session]; n == nil || n.Kind != KindAdvisor || n.Parent != "a-retry" {
		t.Fatalf("the new advisor's card: %+v", n)
	}
	// A team with an advisor offers no second one.
	rightClickCard(t, tt, s0, "a-retry")
	for _, it := range tt.Menu() {
		if it == "Add an advisor…" {
			t.Fatal("Add an advisor… with an advisor in the team")
		}
	}
	tt.CloseMenu()
}
