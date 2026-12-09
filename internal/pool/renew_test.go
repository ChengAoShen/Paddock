package pool

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

// What puts an account to rest, and what ends the rest (the owner's "冷却中
// after the allowance came back"), on a fake clock.
func TestRestEndsWhenTheAllowanceIsBack(t *testing.T) {
	start := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	clock := start
	Now = func() time.Time { return clock }
	defer func() { Now = time.Now }()

	// (a) Untold, a quota error rested until the fullest window's reset:
	// read before the limit hit, that was the week's, days later than the
	// five hours that ran out. Now a short guess.
	var a State
	a.SetWindow("five_hour", Window{Kind: Kind5h, Minutes: 300, UsedPercent: 70, ResetAt: start.Add(2 * time.Hour)})
	a.SetWindow("seven_day", Window{Kind: KindWeek, Minutes: 10080, UsedPercent: 90, ResetAt: start.Add(4 * 24 * time.Hour)})
	if d := a.Fail(FailQuota, time.Time{}); d > time.Hour {
		t.Fatalf("(a) untold quota rests %v, past the five hours", d)
	}
	// a window read as used up says when
	var a2 State
	a2.SetWindow("five_hour", Window{Kind: Kind5h, Minutes: 300, UsedPercent: 100, ResetAt: start.Add(2 * time.Hour)})
	if d := a2.Fail(FailQuota, time.Time{}); d != 2*time.Hour {
		t.Fatalf("(a) spent window: rests %v", d)
	}

	// (b) The vendor told 3h; the window renews earlier (Anthropic's five
	// hours start again unused, a reset moved): the next read ends the rest.
	var b State
	b.SetWindow("five_hour", Window{Kind: Kind5h, Minutes: 300, UsedPercent: 100, ResetAt: start.Add(3 * time.Hour)})
	b.Fail(FailQuota, start.Add(3*time.Hour))
	clock = start.Add(10 * time.Minute)
	b.SetWindow("seven_day", Window{Kind: KindWeek, Minutes: 10080, UsedPercent: 60, ResetAt: start.Add(48 * time.Hour)})
	if !b.Resting(clock) {
		t.Fatal("(b) the five hours still used up, yet not resting")
	}
	b.SetWindow("five_hour", Window{Kind: Kind5h, Minutes: 300, UsedPercent: 3}) // renewed: no reset told
	if b.Resting(clock) {
		t.Fatalf("(b) resting after the window renewed: %v", b.RestUntil())
	}
	if until, f := b.Rest(); f != FailNone || !until.IsZero() {
		t.Fatalf("(b) rest %v %v", until, f)
	}
	// a balance, or a family's own window, does not end a plan's rest
	var b2 State
	b2.SetWindow("five_hour", Window{Kind: Kind5h, Minutes: 300, UsedPercent: 100, ResetAt: clock.Add(time.Hour)})
	b2.Fail(FailQuota, clock.Add(time.Hour))
	b2.SetWindow("seven_day_opus", Window{Kind: KindWeek, Model: "opus", UsedPercent: 10})
	if !b2.Resting(clock) {
		t.Fatal("(b) a family's window ended the plan's rest")
	}

	// (c) The week at 100 % read before its reset: once the reset time
	// passes it no longer counts, and that moment is when to read again.
	var c State
	c.SetWindow("seven_day", Window{Kind: KindWeek, Minutes: 10080, UsedPercent: 100, ResetAt: clock.Add(time.Hour)})
	if spent, _ := c.Spent(""); !spent {
		t.Fatal("(c) not spent")
	}
	if r := c.Renews(clock); !r.Equal(clock.Add(time.Hour)) {
		t.Fatalf("(c) renews %v", r)
	}
	clock = clock.Add(time.Hour + time.Second)
	if spent, _ := c.Spent(""); spent {
		t.Fatal("(c) spent after its reset passed")
	}
	if r := c.Renews(clock); !r.IsZero() {
		t.Fatalf("(c) renews again %v", r)
	}

	// (e) A guessed rest ends with a request the account served; a told
	// one waits for its time or a read (b).
	var e State
	e.Fail(FailServer, time.Time{})
	e.Succeed()
	if e.Resting(clock) {
		t.Fatal("(e) a guessed rest outlived a served request")
	}
	e.Fail(FailQuota, clock.Add(time.Hour))
	e.Succeed() // a request sent before the limit, finishing after it
	if !e.Resting(clock) {
		t.Fatal("(e) a told rest ended by a request already under way")
	}

	// A 429 telling two used-up windows: the later is when it serves again.
	h := http.Header{}
	h.Set("anthropic-ratelimit-unified-5h-status", "rejected")
	h.Set("anthropic-ratelimit-unified-5h-reset", strconv.FormatInt(clock.Add(time.Hour).Unix(), 10))
	h.Set("anthropic-ratelimit-unified-7d-status", "rejected")
	h.Set("anthropic-ratelimit-unified-7d-reset", strconv.FormatInt(clock.Add(50*time.Hour).Unix(), 10))
	h.Set("anthropic-ratelimit-unified-7d_sonnet-status", "allowed")
	h.Set("anthropic-ratelimit-unified-7d_sonnet-reset", strconv.FormatInt(clock.Add(90*time.Hour).Unix(), 10))
	for range 5 {
		if _, r := Classify(429, h, nil); r.Unix() != clock.Add(50*time.Hour).Unix() {
			t.Fatalf("reset %v", r)
		}
	}
}
