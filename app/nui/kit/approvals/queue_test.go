package approvals_test

import (
	"os"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit/approvals"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }

func init() {
	nui.Register(nui.PageDef{Head: "queue", View: func(p *nui.Page) { approvals.Queue(p, approvals.Opts{Keys: true}) }})
	nui.Register(nui.PageDef{Head: "needs", View: func(p *nui.Page) {
		n := approvals.NewNeeds(p, nil)
		ui.For(n.List, func(it client.AttentionItem) string { return it.ID }, func(it client.AttentionItem) { approvals.NeedRow(p, it, n.Open) })
	}})
	nui.Register(nui.PageDef{Head: "one", View: func(p *nui.Page) {
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.For(nui.PickList(p, func(w *client.Workspace) []client.Approval { return w.Approvals }), func(ap client.Approval) string { return ap.ID },
				func(ap client.Approval) { approvals.Item(p, ap) })
		})
	}})
}

func open(t *testing.T, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true})
	a := nui.New(b, nui.Options{Start: path, Sync: true})
	tt := ui.NewTester(a.View, 1200, 2600)
	t.Cleanup(func() {
		if u, w := tt.Untracked(), tt.OwnedWrites(); len(u)+len(w) > 0 {
			t.Errorf("read once: %q; written while made: %q", u, w)
		}
		tt.Close()
		a.Close()
		b.Close()
	})
	tt.Frame()
	tt.Frame()
	return a, tt
}

func click(t *testing.T, tt *ui.Tester, what string) {
	t.Helper()
	if err := tt.Click(what); err != nil {
		t.Fatal(err)
	}
}

func waiting(a *nui.App) []string {
	var ids []string
	for _, ap := range approvals.Waiting(a, a.Workspace(), nil) {
		ids = append(ids, ap.ID)
	}
	return ids
}

// The queue shows every kind of card, and answering one takes it alone
// away: a reason being written on another stays.
func TestQueueAnswers(t *testing.T) {
	a, tt := open(t, "/queue")
	before := waiting(a)
	if len(before) < 4 || !tt.HasText("Allow once") || !tt.HasText("Question") {
		t.Fatalf("%d waiting: %q", len(before), tt.Texts())
	}
	click(t, tt, "Deny") // opens where a reason is written
	tt.Type("use the other")
	click(t, tt, "Allow once")
	after := waiting(a)
	if len(after) != len(before)-1 {
		t.Fatalf("answered one: %v, then %v", before, after)
	}
	if len(after) > 0 && !tt.HasText("use the other") && slices.Contains(after, before[0]) {
		t.Errorf("a card answered beside it lost the reason being written: %q", tt.Texts())
	}
}

// The keys act on the card selected while no field takes text, and leave
// Enter and Backspace to one that does.
func TestQueueKeys(t *testing.T) {
	a, tt := open(t, "/queue")
	n := len(waiting(a))
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	if got := len(waiting(a)); got != n-1 {
		t.Fatalf("⏎ answered %d of %d", n-got, n)
	}
	click(t, tt, "Deny")
	tt.Type("no")
	tt.Key(0, ui.KeyBackspace)
	if got := len(waiting(a)); got != n-1 || !tt.HasText("n") {
		t.Fatalf("⌫ in the reason answered a card: %d of %d", n-got, n)
	}
}

// A question's answers can go once each is given.
func TestQuestionCard(t *testing.T) {
	a, tt := open(t, "/one")
	var q client.Approval
	for _, ap := range a.Workspace().Approvals {
		if ap.Kind == "question" {
			q = ap
		}
	}
	if len(q.Questions) == 0 {
		t.Skip("the sample asks nothing")
	}
	send, ok := tt.AccessByRole(ui.RoleButton, "Send answers")
	if !ok || !send.Disabled {
		t.Fatalf("answers can go before they are given: %+v", send)
	}
	for _, x := range q.Questions {
		if len(x.Options) > 0 {
			click(t, tt, x.Options[0].Label)
		}
	}
	click(t, tt, "Send answers")
	if slices.Contains(waiting(a), q.ID) {
		t.Fatal("the answers did not go")
	}
}
