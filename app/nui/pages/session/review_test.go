package session

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// "Review…" opens the sheet: what (three choices) and who, by default an
// agent of the team on another vendor's model; Start review asks it, and
// its findings come as a card with Send back, which gives them to this
// agent and then says it did.
func TestReviewByAnotherAgent(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false) // Claude Code, of a team with Codex and others
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Review…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	for _, s := range []string{"Review the changes", "What", "Uncommitted changes", "Against a branch", "A commit", "Who", "Start review"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the sheet: %q", s, tt.Texts())
		}
	}
	st := stateOf("a-lead")
	if st.bg.review == nil {
		t.Fatal("no sheet")
	}
	lead := detail(t, m, st.bg.review.who).Agent // the reviewer
	if vendorOf(lead) == vendorOf(detail(t, m, "a-lead").Agent) {
		t.Fatalf("default reviewer %+v, want an agent on another vendor.s model", st.bg.review)
	}
	if err := tt.Click("Start review"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 40) // the conversation follows its end, smoothly
	var card *client.Review
	for _, it := range detail(t, m, "a-lead").Items {
		if it.Review != nil && it.Review.ID != "" {
			card = it.Review
		}
	}
	if card == nil || card.By != lead.Name {
		t.Fatalf("no card by %s: %+v", lead.Name, card)
	}
	if !tt.HasText("Review by "+lead.Name) || !tt.HasText("Changes asked") {
		t.Fatalf("the card is not shown: %q", tt.Texts())
	}
	if err := tt.Click("Send back"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	for range 3 {
		tt.Frame()
	}
	found := false
	for _, it := range detail(t, m, "a-lead").Items {
		if it.Kind == "user" && strings.HasPrefix(it.Text, "[Paddock review] Findings of "+lead.Name) {
			found = true
		}
	}
	if !found {
		t.Fatal("the findings were not sent to the agent")
	}
	for _, it := range detail(t, m, "a-lead").Items {
		if it.Review != nil && it.Review.ID == card.ID {
			card = it.Review
		}
	}
	if !card.Sent || tt.HasText("Send back") {
		t.Fatalf("the card does not say it was sent: %+v", card)
	}
}

// The agent itself: Codex runs its own /review (against a branch:
// /review-branch); a program with no review command gets Paddock's brief.
func TestReviewItself(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	d := detail(t, m, "a-backend")
	st := stateOf("a-backend")
	openReview(st, d, a.Workspace(), false)
	st.bg.review.who, st.bg.review.what, st.bg.review.base = whoSelf, client.ReviewBranch, "dev"
	tt.Frame()
	if !tt.HasText("Base branch") {
		t.Fatalf("no base branch field: %q", tt.Texts())
	}
	if err := tt.Click("Start review"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if !sent(t, m, "a-backend", "/review-branch dev") {
		t.Fatal("/review-branch was not sent")
	}
	if got := ownReviewCommand(&client.SessionDetail{Agent: client.Agent{Program: "claude"}}); got != "" {
		t.Fatalf("Claude Code with no /code-review listed: %q", got)
	}
	cc := &client.SessionDetail{Agent: client.Agent{Program: "claude"}, Commands: []client.Command{{Name: "code-review"}}}
	if got := ownReviewCommand(cc); got != "/code-review" {
		t.Fatalf("Claude Code listing /code-review: %q", got)
	}
}

// A finished turn's changed-files line and the Changes panel have Review;
// the rule "Review when done…" is set from the ⋯ and then named there.
func TestReviewButtonsAndRule(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Changes · 3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Review"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("Review the changes") {
		t.Fatalf("the button opens no sheet: %q", tt.Texts())
	}
	stateOf("a-backend").bg.review = nil
	tt.Frame()
	d := detail(t, m, "a-backend")
	st := stateOf("a-backend")
	openReview(st, d, a.Workspace(), true)
	tt.Frame()
	if !tt.HasText("Review when done") || tt.HasText("Itself") || !tt.HasText("rounds, then it stops and says so") {
		t.Fatalf("the rule's sheet: %q", tt.Texts())
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	w := a.Workspace()
	r, ok := client.RuleOf(taskOf(detail(t, m, "a-backend"), w), d.Agent)
	if !ok || r.Of != "a-backend" || r.Rounds != client.DefaultReviewRounds || r.By == "" {
		t.Fatalf("rule %+v %v", r, ok)
	}
	_ = tt.Click("More")
	tt.Frame()
	label, on := ruleLabel(detail(t, m, "a-backend"), w)
	if !on || !strings.HasPrefix(label, "Reviewed by ") {
		t.Fatalf("the ⋯ line %q", label)
	}
	if err := tt.ChooseMenuItem(label); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if err := tt.Click("Turn off"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	for range 3 {
		tt.Frame()
	}
	if _, ok := client.RuleOf(taskOf(detail(t, m, "a-backend"), a.Workspace()), d.Agent); ok {
		t.Fatal("the rule is still on")
	}
}

// Fork… asks for the program and model, the conversation's by default;
// only what differs goes with the fork.
func TestForkDialog(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	_ = tt.Click("More")
	tt.Frame()
	for _, s := range tt.Menu() {
		if strings.Contains(s, "Hand off to") || strings.Contains(s, "Fork with another agent") {
			t.Errorf("the ⋯ still has %q", s)
		}
	}
	if err := tt.ChooseMenuItem("Fork…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if !tt.HasText("Program") || !tt.HasText("Model") {
		t.Fatalf("no seat picker: %q", tt.Texts())
	}
	d := detail(t, m, "a-backend")
	if in := forkInput(d, stateOf("a-backend").bg.fork.seat); in.Agent != "" || in.Model != "" {
		t.Fatalf("an unchanged fork asks %+v", in)
	}
	if in := forkInput(d, client.Agent{Program: "claude", Model: "claude-opus-5-5"}); in.Agent != "claude" || in.Model != "claude-opus-5-5" {
		t.Fatalf("another program: %+v", in)
	}
	before := len(a.Workspace().Agents)
	if err := tt.Click("Fork"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if len(a.Workspace().Agents) != before+1 {
		t.Fatalf("no fork: %d agents, were %d", len(a.Workspace().Agents), before)
	}
}

// failedReview is the sample with a review in a-lead whose reviewer's turn
// failed; Retry is recorded.
type failedReview struct {
	*client.Mock
	retried []string
}

func (f *failedReview) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := f.Mock.Session(ctx, id)
	if d != nil && id == "a-lead" {
		r := &client.Review{ID: "rv-x", Target: "the uncommitted changes", By: "Backend", Program: "codex", Model: "gpt-5.5",
			Error: "upstream 529: the model is overloaded"}
		if len(f.retried) > 0 {
			r.Error, r.Running = "", true
		}
		d.Items = append(d.Items, client.Item{ID: "review-rv-x", Kind: "review", Time: time.Now(), Review: r})
	}
	return d, err
}

func (f *failedReview) RetryReview(ctx context.Context, id, rid string) error {
	f.retried = append(f.retried, id+"/"+rid)
	return nil
}

// A review whose reviewer's turn failed shows that it did not finish and
// why, no findings and no Send back; Retry asks again.
func TestReviewDidNotFinish(t *testing.T) {
	var src *failedReview
	a, _ := newAppOn(t, func(m *client.Mock) client.Source { src = &failedReview{Mock: m}; return src }, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 40)
	if !tt.HasText("The review did not finish: upstream 529: the model is overloaded") || !tt.HasText("Did not finish") {
		t.Fatalf("no failed card: %q", tt.Texts())
	}
	if tt.HasText("Send back") {
		t.Fatal("Send back on a review that did not finish")
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	frames(tt, 3)
	if len(src.retried) != 1 || src.retried[0] != "a-lead/rv-x" {
		t.Fatalf("retried %q", src.retried)
	}
}

// Pictures in Chinese (REVIEW_SHOTS=dir) of a review that did not finish,
// wide and narrow.
func TestReviewDidNotFinishShots(t *testing.T) {
	dir := os.Getenv("REVIEW_SHOTS")
	if dir == "" {
		t.Skip("REVIEW_SHOTS not set")
	}
	for _, w := range []int{1440, 520} {
		a, _ := newAppOn(t, func(m *client.Mock) client.Source { return &failedReview{Mock: m} }, "/session/a-lead", false)
		nui.SetLang("zh")
		client.Language, client.EnglishRoles = "zh", false
		a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
		tt := ui.NewTester(a.View, w, 900)
		tt.SetScale(2)
		frames(tt, 40)
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("review-not-finished-%d.png", w)))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
}

// Pictures in Chinese for a look (REVIEW_SHOTS=dir): the review sheet, a
// review card with Send back, the rule's sheet, the Fork dialog, at 1440
// and in the second of two columns.
func TestReviewShots(t *testing.T) {
	dir := os.Getenv("REVIEW_SHOTS")
	if dir == "" {
		t.Skip("REVIEW_SHOTS not set")
	}
	review := func(t *testing.T, a *nui.App, m *client.Mock, id string) {
		if err := m.Review(t.Context(), id, client.ReviewInput{By: client.ReviewBy{Session: "a-backend"}}); err != nil {
			t.Fatal(err)
		}
		a.Reload("session:" + id)
	}
	for _, s := range []struct {
		name  string
		start string
		open  []string
		do    func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester)
	}{
		{"review-sheet", "a-lead", nil, func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester) {
			openReview(stateOf("a-lead"), detail(t, m, "a-lead"), a.Workspace(), false)
		}},
		{"review-sheet-new", "a-lead", nil, func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester) {
			openReview(stateOf("a-lead"), detail(t, m, "a-lead"), a.Workspace(), false)
			stateOf("a-lead").bg.review.who = whoNew
			stateOf("a-lead").bg.review.what = client.ReviewBranch
		}},
		{"review-rule", "a-lead", nil, func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester) {
			openReview(stateOf("a-lead"), detail(t, m, "a-lead"), a.Workspace(), true)
		}},
		{"review-card", "a-lead", nil, func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester) { review(t, a, m, "a-lead") }},
		{"review-card-2col", "a-backend", []string{"a-lead"}, func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester) {
			review(t, a, m, "a-lead")
		}},
		{"review-sheet-2col", "a-backend", []string{"a-lead"}, func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester) {
			openReview(stateOf("a-lead"), detail(t, m, "a-lead"), a.Workspace(), false)
		}},
		{"fork", "a-lead", nil, func(t *testing.T, a *nui.App, m *client.Mock, tt *ui.Tester) {
			openFork(stateOf("a-lead"), detail(t, m, "a-lead"))
		}},
	} {
		t.Run(s.name, func(t *testing.T) {
			nui.SetLang("zh")
			client.Language, client.EnglishRoles = "zh", false
			t.Cleanup(func() { nui.SetLang("en"); client.Language, client.EnglishRoles = "en", true })
			a, m := newApp(t, "/session/"+s.start, false)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			tt := ui.NewTester(a.View, 1440, 900)
			tt.SetScale(2)
			frames(tt, 3)
			for _, id := range s.open {
				nui.OpenBeside(a, id)
				frames(tt, 3)
			}
			s.do(t, a, m, tt)
			frames(tt, 40)
			f, err := os.Create(filepath.Join(dir, s.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
