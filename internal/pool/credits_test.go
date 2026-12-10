package pool

import (
	"testing"
	"time"
)

// A ChatGPT account with credits goes on past a used-up window: the
// vendor spends them. It is not dropped as spent nor kept resting for
// it; one whose credits are spent is (the tester's Codex account with
// credits, blocked once its month was used up).
func TestCreditsKeepSpentAccount(t *testing.T) {
	now := Now()
	week := Window{Kind: KindWeek, Minutes: 7 * 24 * 60, UsedPercent: 100, ResetAt: now.Add(72 * time.Hour)}
	a := &acct{name: "a"}
	a.st.SetWindow("secondary", week)
	if spent, _ := a.st.Spent("gpt-5.5"); !spent {
		t.Fatal("no credits: the week used up should hold it")
	}
	if got := OrderFor(Smart, []*acct{a}, now, 0, "gpt-5.5"); len(got) != 0 {
		t.Fatal("no credits: ordered though spent")
	}
	a.st.Fail(FailQuota, time.Time{})
	if !a.st.Resting(now) {
		t.Fatal("quota failure: not resting")
	}
	// told it holds credits: the rest ends, the week holds it no more
	a.st.SetCredits(GoesOnCredits(true, false, "120"))
	if a.st.Resting(now) {
		t.Error("credits on: still resting for the used-up week")
	}
	if spent, _ := a.st.Spent("gpt-5.5"); spent {
		t.Error("credits on: still spent")
	}
	if a.st.SpentOnly("gpt-5.5") {
		t.Error("credits on: SpentOnly")
	}
	b := &acct{name: "b"}
	b.st.SetWindow("secondary", Window{Kind: KindWeek, UsedPercent: 10, ResetAt: now.Add(time.Hour)})
	if got := names(OrderFor(Smart, []*acct{a, b}, now, 0, "gpt-5.5")); got != "ba" {
		t.Errorf("order %q, want b with room first, a on its credits after", got)
	}
	// renewedLocked: a quota rest with the week still at 100% ends on credits
	a.st.Fail(FailQuota, time.Time{})
	a.st.SetWindow("secondary", week)
	if a.st.Resting(now) {
		t.Error("credits on: a read of the full week kept the rest")
	}
	// the credits spent: held again
	a.st.SetCredits(GoesOnCredits(true, false, "0"))
	if spent, _ := a.st.Spent("gpt-5.5"); !spent {
		t.Error("balance 0: not spent")
	}
	c, ok := a.st.Credits()
	if !ok || c.On || !c.Told || c.Balance != 0 {
		t.Errorf("credits %+v %v", c, ok)
	}
	// kept across a restart
	a.st.SetCredits(GoesOnCredits(true, false, "42.5"))
	var r State
	r.Restore(a.st.Snapshot())
	if c, _ := r.Credits(); !c.On || c.Balance != 42.5 {
		t.Errorf("restored credits %+v", c)
	}
}

func TestGoesOnCredits(t *testing.T) {
	for _, c := range []struct {
		has, unlimited bool
		balance        string
		on, told       bool
	}{
		{true, false, "1234.5", true, true},
		{false, false, "0", false, true},
		{true, false, "0", false, true},
		{true, true, "", true, false},
		{true, false, "lots", true, false},
		{false, false, "", false, false},
	} {
		got := GoesOnCredits(c.has, c.unlimited, c.balance)
		if got.On != c.on || got.Told != c.told {
			t.Errorf("%+v: %+v", c, got)
		}
	}
}
