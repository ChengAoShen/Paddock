package pool

import (
	"testing"
	"time"
)

type acct struct {
	name string
	st   State
}

func (a *acct) PoolState() *State { return &a.st }

func names(as []*acct) string {
	s := ""
	for _, a := range as {
		s += a.name
	}
	return s
}

func mk(now time.Time, spec ...any) []*acct {
	// spec: name, used percent (-1 unknown), hours to reset
	var out []*acct
	for i := 0; i < len(spec); i += 3 {
		a := &acct{name: spec[i].(string)}
		if used := spec[i+1].(float64); used >= 0 {
			a.st.SetWindow("w", Window{UsedPercent: used, ResetAt: now.Add(time.Duration(spec[i+2].(float64) * float64(time.Hour)))})
		}
		out = append(out, a)
	}
	return out
}

func TestStrategies(t *testing.T) {
	now := time.Now()
	// a: 50 % used, resets in 100 h; b: 10 %, resets in 1 h; c: 80 %, in 2 h; d: spent.
	cands := mk(now, "a", 50.0, 100.0, "b", 10.0, 1.0, "c", 80.0, 2.0, "d", 99.0, 1.0)
	cases := map[string]string{
		Smart:     "bcad", // soonest reset first
		Ordered:   "abcd",
		LeastUsed: "bacd",
		// pace: b 90/1 = 90/h, c 20/2 = 10/h, a 50/100 = 0.5/h
		Pace: "bcad",
	}
	for strat, want := range cases {
		if got := names(OrderBy(strat, cands, now, 0)); got != want {
			t.Errorf("%s: got %s want %s", strat, got, want)
		}
	}
	// pace prefers the account with more left per hour even if it resets later.
	cands = mk(now, "x", 90.0, 1.0, "y", 0.0, 24.0)
	if got := names(OrderBy(Pace, cands, now, 0)); got != "yx" {
		t.Errorf("pace: %s", got)
	}
}

func TestRotateSkipsRestingAndSpent(t *testing.T) {
	now := time.Now()
	cands := mk(now, "a", -1.0, 0.0, "b", 99.0, 1.0, "c", -1.0, 0.0, "d", -1.0, 0.0)
	cands[3].st.Fail(FailRate, time.Time{}) // d rests
	var got []string
	for turn := uint64(0); turn < 3; turn++ {
		got = append(got, names(OrderBy(Rotate, cands, now, turn)))
	}
	want := []string{"acb", "cab", "acb"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rotate turns: %v want %v", got, want)
		}
	}
}

func TestRecordPerModel(t *testing.T) {
	var s State
	s.Record("m1", ModelUsage{TokensIn: 10, TokensOut: 2, CacheRead: 5, CostUSD: 0.5})
	s.Record("m1", ModelUsage{TokensIn: 1, TokensOut: 1, CostUSD: 0.25})
	s.Record("m2", ModelUsage{TokensIn: 3})
	snap := s.Snapshot()
	if snap.Requests != 3 || snap.TokensIn != 14 || snap.CostUSD != 0.75 {
		t.Fatalf("totals %+v", snap)
	}
	if m := snap.Models["m1"]; m.Requests != 2 || m.CacheRead != 5 || m.CostUSD != 0.75 {
		t.Fatalf("m1 %+v", m)
	}
	var r State
	r.Restore(snap)
	if r.Snapshot().Models["m2"].TokensIn != 3 {
		t.Fatal("restore lost models")
	}
}

func TestBalanceWindowCountsAsSpent(t *testing.T) {
	var s State
	s.SetWindow("balance", Window{Kind: KindBalance, Balance: 0, UsedPercent: 100, Currency: "CNY"})
	if used, _ := s.Used(); used != 100 {
		t.Fatalf("used %v", used)
	}
	if KindOf(300) != Kind5h || KindOf(10080) != KindWeek || KindOf(43200) != KindMonth {
		t.Fatal("KindOf")
	}
}
