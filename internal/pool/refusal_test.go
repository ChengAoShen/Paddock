package pool

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// clockAt holds the pool's clock at *now for the test.
func clockAt(t *testing.T, now *time.Time) {
	old := Now
	Now = func() time.Time { return *now }
	t.Cleanup(func() { Now = old })
	oj := OverloadJitter
	OverloadJitter = func() float64 { return 1 }
	t.Cleanup(func() { OverloadJitter = oj })
}

// A key out of credit climbs magpie's credit ladder once each rest has
// ended; a plan's stays at the first rung, and so does one that says it
// passes soon.
func TestCreditLadderClimbsForKeys(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clockAt(t, &now)
	var s State
	for i, want := range []time.Duration{30 * time.Minute, 2 * time.Hour, 8 * time.Hour, 24 * time.Hour} {
		if d := s.Refuse(FailCredit, Refusal{Key: true}); d != want {
			t.Fatalf("refusal %d: %v, want %v", i+1, d, want)
		}
		now = now.Add(want + time.Minute) // the rest ended, refused again
	}
	// again while it still rests: the same rung
	d := s.Refuse(FailCredit, Refusal{Key: true})
	if d2 := s.Refuse(FailCredit, Refusal{Key: true}); d2 != d {
		t.Fatalf("climbed while resting: %v then %v", d, d2)
	}
	var plan State
	plan.Refuse(FailCredit, Refusal{})
	now = now.Add(31 * time.Minute)
	if d := plan.Refuse(FailCredit, Refusal{}); d != 30*time.Minute {
		t.Fatalf("plan: %v", d)
	}
	var soon State
	soon.Refuse(FailCredit, Refusal{Key: true, Soon: true})
	now = now.Add(31 * time.Minute)
	if d := soon.Refuse(FailCredit, Refusal{Key: true, Soon: true}); d != 30*time.Minute {
		t.Fatalf("soon: %v", d)
	}
}

// A failure that says nothing rests a minute, doubling to ten; a request
// asking a resting account again does not climb it (magpie's failOther).
func TestServerFailureLadder(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clockAt(t, &now)
	var s State
	if d := s.Fail(FailServer, time.Time{}); d != time.Minute {
		t.Fatal(d)
	}
	if d := s.Fail(FailServer, time.Time{}); d != time.Minute {
		t.Fatalf("climbed while resting: %v", d)
	}
	for _, want := range []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute} {
		now = now.Add(11 * time.Minute)
		if d := s.Fail(FailServer, time.Time{}); d != want {
			t.Fatalf("%v, want %v", d, want)
		}
	}
	if s.FailStreak(now) != 7 {
		t.Fatalf("errors in a row: %d", s.FailStreak(now))
	}
	// long after the last rest ended: a minute again
	now = now.Add(time.Hour)
	if d := s.Fail(FailServer, time.Time{}); d != time.Minute {
		t.Fatalf("not forgotten: %v", d)
	}
}

// An overload rests the model alone, 30 s doubling to 10 min, a
// Retry-After honoured up to that; the account's other models go on.
func TestOverloadRestsTheModel(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clockAt(t, &now)
	var s State
	if d := s.Refuse(FailServer, Refusal{Model: "opus", Overloaded: true}); d != 30*time.Second {
		t.Fatal(d)
	}
	if s.Resting(now) || !s.RestingFor("opus", now) || s.RestingFor("sonnet", now) {
		t.Fatal("the account, not the model, rests")
	}
	if until, why := s.RestFor("opus"); why != FailServer || !until.Equal(now.Add(30*time.Second)) {
		t.Fatalf("RestFor %v %v", until, why)
	}
	now = now.Add(31 * time.Second)
	if d := s.Refuse(FailServer, Refusal{Model: "opus", Overloaded: true}); d != time.Minute {
		t.Fatal(d)
	}
	now = now.Add(61 * time.Second)
	if d := s.Refuse(FailServer, Refusal{Model: "opus", Overloaded: true, Reset: now.Add(time.Hour)}); d != 10*time.Minute {
		t.Fatalf("retry-after past the most: %v", d)
	}
	s.SucceedFor("opus")
	if s.RestingFor("opus", now) {
		t.Fatal("an answer did not end the overload")
	}
}

// A rate limit rests as long as the vendor said, never shorter than its
// rung (magpie's rateRest).
func TestRateRestHasAFloor(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clockAt(t, &now)
	var s State
	if d := s.Fail(FailRate, now.Add(2*time.Second)); d != time.Minute {
		t.Fatalf("2 s said: %v", d)
	}
	var l State
	if d := l.Fail(FailRate, now.Add(7*time.Minute)); d != 7*time.Minute {
		t.Fatalf("7 min said: %v", d)
	}
}

// Retry-After in fractions, OpenAI's x-ratelimit-reset-* durations and
// Anthropic's RFC 3339 resets are read (magpie's retryAfterSaid).
func TestResetHeaders(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clockAt(t, &now)
	for _, c := range []struct {
		h    http.Header
		want time.Duration
	}{
		{http.Header{"Retry-After": {"1.5"}}, 1500 * time.Millisecond},
		{http.Header{"Retry-After-Ms": {"2500.5"}}, 2500*time.Millisecond + 500*time.Microsecond},
		{http.Header{"X-Ratelimit-Reset-Requests": {"6m0s"}, "X-Ratelimit-Reset-Tokens": {"20s"}}, 6 * time.Minute},
		{http.Header{"Anthropic-Ratelimit-Tokens-Reset": {now.Add(90 * time.Second).Format(time.RFC3339)}}, 90 * time.Second},
		{http.Header{"Anthropic-Ratelimit-Unified-5h-Reset": {"1900000000"}, "Anthropic-Ratelimit-Unified-5h-Status": {"allowed"}}, 0},
	} {
		got := resetFrom(c.h, nil)
		if c.want == 0 {
			if !got.IsZero() {
				t.Errorf("%v: %v", c.h, got)
			}
			continue
		}
		if got.Sub(now) != c.want {
			t.Errorf("%v: %v, want %v", c.h, got.Sub(now), c.want)
		}
	}
}

// An error inside a stream stands for the status the vendor would have
// answered with (magpie's streamStatus).
func TestStreamStatus(t *testing.T) {
	for msg, want := range map[string]int{
		"context_length_exceeded: Your input exceeds the context window of this model": 400,
		"overloaded_error: Overloaded":                          529,
		"We're experiencing high demand right now":              529,
		"insufficient_quota: You exceeded your current quota":   402,
		"rate_limit_error: Number of requests has exceeded":     429,
		"usage_limit_reached: The usage limit has been reached": 429,
		"invalid_request_error: tools.0: bad schema":            400,
		"api_error: Internal server error":                      502,
	} {
		if got := StreamStatus(msg); got != want {
			t.Errorf("%q: %d, want %d", msg, got, want)
		}
	}
}

func TestOverloaded(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   bool
	}{
		{529, `{"error":{"type":"overloaded_error"}}`, true},
		{503, `{"error":{"message":"The model is overloaded. Please try again later."}}`, true},
		{429, `{"error":{"message":"We're experiencing high demand right now"}}`, true},
		{429, `{"error":{"message":"high demand: your quota is exceeded"}}`, false},
		{500, `{"error":{"message":"internal"}}`, false},
		{402, `{"error":{"message":"overloaded"}}`, false},
	} {
		if got := Overloaded(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%d %s: %v", c.status, c.body, got)
		}
	}
}

// Out of credit with a Retry-After of a second rests the first rung, not
// the second (magpie's creditBackoff: a Retry-After says "soon"); a reset
// already past does not leave the account unrested.
func TestCreditRetryAfterIsSoon(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clockAt(t, &now)
	h := http.Header{"Retry-After": {"1"}}
	var s State
	if d := s.Refuse(FailCredit, Refusal{Reset: resetFrom(h, nil), Key: true, Soon: CreditSoon(h, nil)}); d != 30*time.Minute {
		t.Fatalf("Retry-After 1: %v", d)
	}
	var p State
	if d := p.Refuse(FailCredit, Refusal{Reset: now.Add(-time.Hour), Key: true}); d != 30*time.Minute {
		t.Fatalf("past reset: %v", d)
	}
}

// An epoch in milliseconds (OpenRouter's X-RateLimit-Reset) is read as
// such, not as a time thousands of years away.
func TestResetHeaderEpochMillis(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	clockAt(t, &now)
	h := http.Header{"X-Ratelimit-Reset": {fmt.Sprint(now.Add(40 * time.Second).UnixMilli())}}
	if got := resetFrom(h, nil).Sub(now); got != 40*time.Second {
		t.Fatalf("ms epoch: %v", got)
	}
}
