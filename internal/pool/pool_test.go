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

// A model family's own window holds back only that family's requests;
// the plan's window spent holds back every request.
func TestModelWindowIsRespected(t *testing.T) {
	now := time.Now()
	cands := mk(now, "a", 10.0, 1.0, "b", 40.0, 2.0)
	cands[0].st.SetWindow("seven_day_opus", Window{Model: "opus", UsedPercent: 100, ResetAt: now.Add(48 * time.Hour)})
	if got := names(OrderFor(Smart, cands, now, 0, "claude-opus-4-8")); got != "b" {
		t.Fatalf("opus: %s, want only b", got)
	}
	if got := names(OrderFor(Smart, cands, now, 0, "claude-sonnet-5-5")); got != "ab" {
		t.Fatalf("sonnet: %s, want ab", got)
	}
	if !cands[0].st.SpentOnly("claude-opus-4-8") || cands[0].st.SpentOnly("claude-sonnet-5-5") {
		t.Fatal("SpentOnly")
	}
	if used, _ := cands[0].st.UsedFor("claude-sonnet-5-5"); used != 10 {
		t.Fatalf("sonnet's use read from opus's window: %v", used)
	}
	cands[1].st.SetWindow("w", Window{UsedPercent: 100, ResetAt: now.Add(time.Hour)})
	if got := names(OrderFor(Smart, cands, now, 0, "claude-sonnet-5-5")); got != "a" {
		t.Fatalf("plan window spent: %s, want a", got)
	}
}

// An account used up comes back when its window renews, read against the
// pool's clock, with no restart and no new poll.
func TestSpentComesBackAtReset(t *testing.T) {
	start := time.Now()
	clock := start
	Now = func() time.Time { return clock }
	defer func() { Now = time.Now }()
	cands := mk(start, "a", 100.0, 5.0, "b", 20.0, 100.0)
	cands[1].st.Fail(FailQuota, start.Add(3*time.Hour)) // b told its reset by a 429
	if got := names(OrderFor(Smart, cands, clock, 0, "m")); got != "" {
		t.Fatalf("both spent: %q", got)
	}
	clock = start.Add(3*time.Hour + time.Second)
	if got := names(OrderFor(Smart, cands, clock, 0, "m")); got != "b" {
		t.Fatalf("after b's reset: %q", got)
	}
	clock = start.Add(5*time.Hour + time.Second)
	if got := names(OrderFor(Smart, cands, clock, 0, "m")); got != "ab" {
		t.Fatalf("after a's window renewed: %q", got)
	}
}

// Keys whose use no window tells go by what was sent to them lately,
// which counts half after an hour; under least used one whose share is
// told, with room, goes before them.
func TestUnknownUseGoesByLately(t *testing.T) {
	start := time.Now()
	clock := start
	Now = func() time.Time { return clock }
	defer func() { Now = time.Now }()
	cands := mk(start, "a", -1.0, 0.0, "b", -1.0, 0.0, "c", -1.0, 0.0)
	cands[0].st.Record("m", ModelUsage{TokensIn: 3000})
	cands[1].st.Record("m", ModelUsage{TokensIn: 1000})
	for _, s := range []string{Smart, LeastUsed, Pace} {
		if got := names(OrderBy(s, cands, clock, 0)); got != "cba" {
			t.Errorf("%s: %s, want cba", s, got)
		}
	}
	if got := names(OrderBy(Ordered, cands, clock, 0)); got != "abc" {
		t.Errorf("order: %s", got)
	}
	// two hours on, a's 3000 count 750
	clock = start.Add(2 * time.Hour)
	if tok, _ := cands[0].st.Lately(clock); tok < 749 || tok > 751 {
		t.Errorf("a lately after two hours: %v", tok)
	}
	// least used: a subscription with room goes before the keys
	sub := mk(start, "s", 40.0, 2.0)[0]
	if got := names(OrderBy(LeastUsed, []*acct{cands[2], sub}, clock, 0)); got != "sc" {
		t.Errorf("least used, told before untold: %s", got)
	}
}
