// Package pool keeps the state of every account: when it may be used again
// after a failure, and what is left of its plan's limits. It also orders the
// accounts of a provider for the next request and classifies upstream errors.
package pool

import (
	"math"
	"math/rand/v2"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Now is the pool's clock: a cooldown's end and a window's renewal are
// read against it. Tests move it on.
var Now = time.Now

// Failure is why an upstream refused a request.
type Failure int

const (
	FailNone   Failure = iota
	FailRate           // too many requests right now
	FailQuota          // the plan's window is spent
	FailCredit         // out of paid credit
	FailAuth           // the credential is bad
	FailServer         // upstream 5xx or overloaded
	FailClient         // the request itself is bad; another account won't help
)

func (f Failure) String() string {
	return [...]string{"none", "rate", "quota", "credit", "auth", "server", "client"}[f]
}

// Window kinds.
const (
	Kind5h      = "5h"
	KindDay     = "day"
	KindWeek    = "week"
	KindMonth   = "month"
	KindBalance = "balance" // prepaid credit: Balance is what is left
)

// Window is one usage window of a plan (e.g. 5 h, weekly), or a prepaid
// balance. A balance window is 100 % used when nothing is left, else 0 %,
// so ordering treats an empty balance like a spent window.
type Window struct {
	Kind        string    `json:"kind,omitempty"`
	UsedPercent float64   `json:"used_percent"`
	Minutes     int       `json:"window_minutes,omitempty"`
	ResetAt     time.Time `json:"reset_at,omitzero"`
	// Used and Limit are counts (requests, credits), when the vendor says.
	Used  float64 `json:"used,omitempty"`
	Limit float64 `json:"limit,omitempty"`
	// Balance and Currency describe a balance window.
	Balance  float64 `json:"balance,omitempty"`
	Currency string  `json:"currency,omitempty"`
	// Model, when set, is the model family the window counts alone
	// (Claude's "Week · Opus" is "opus"; families one pool holds are
	// joined by "|", Antigravity's "claude|gpt"): it limits only requests
	// for a model of that family. Without it the window limits every
	// request.
	Model string `json:"model,omitempty"`
}

// Counts reports whether the window limits a request for model: a
// window of the whole plan does, a model family's only that family's.
func (w Window) Counts(model string) bool {
	if w.Model == "" {
		return true
	}
	model = strings.ToLower(model)
	for _, f := range strings.Split(w.Model, "|") {
		if f != "" && strings.Contains(model, f) {
			return true
		}
	}
	return false
}

// KindOf names a window by its length in minutes.
func KindOf(minutes int) string {
	switch {
	case minutes <= 0:
		return ""
	case minutes <= 6*60:
		return Kind5h
	case minutes <= 24*60:
		return KindDay
	case minutes <= 8*24*60:
		return KindWeek
	}
	return KindMonth
}

// Credits is what a plan account holds besides its windows, as ChatGPT
// tells a Codex account's (/wham/usage's "credits", the x-codex-credits-*
// headers): once a window is used up, the vendor spends them and the
// account goes on answering (magpie's CodexGoesOnCredits).
type Credits struct {
	// On: the account goes on past a used-up window on them (it holds
	// some, or they are unlimited).
	On        bool `json:"on"`
	Unlimited bool `json:"unlimited,omitempty"`
	// Balance is what is left, when Told.
	Balance float64 `json:"balance,omitempty"`
	Told    bool    `json:"told,omitempty"`
}

// GoesOnCredits is whether an account goes on past its allowance on
// credits, as Codex reads them: unlimited, or holding them (has) with a
// balance not said, not a number, or above 0. A balance said and spent
// is none left, whatever has says.
func GoesOnCredits(has, unlimited bool, balance string) Credits {
	c := Credits{Unlimited: unlimited}
	n, err := strconv.ParseFloat(strings.TrimSpace(balance), 64)
	if err == nil {
		c.Balance, c.Told = n, true
	}
	c.On = unlimited || (has && (err != nil || n > 0))
	return c
}

// ModelUsage counts one model's requests on an account.
type ModelUsage struct {
	Requests   int64   `json:"requests"`
	TokensIn   int64   `json:"tokens_in"`
	TokensOut  int64   `json:"tokens_out"`
	CacheRead  int64   `json:"cache_read,omitempty"`
	CacheWrite int64   `json:"cache_write,omitempty"`
	CostUSD    float64 `json:"cost_usd,omitempty"`
}

// Add folds o into u.
func (u *ModelUsage) Add(o ModelUsage) {
	u.Requests += o.Requests
	u.TokensIn += o.TokensIn
	u.TokensOut += o.TokensOut
	u.CacheRead += o.CacheRead
	u.CacheWrite += o.CacheWrite
	u.CostUSD += o.CostUSD
}

// State is an account's live state.
type State struct {
	mu        sync.Mutex
	restUntil time.Time
	restWhy   Failure
	restTold  bool // the vendor said when the rest ends
	// streak is the rung of the ladder restWhy's kind climbs (Refuse);
	// errs is the failures in a row of any kind, for a group's "after N
	// errors" (FailStreak).
	streak   int
	errs     int
	lastFail time.Time
	// overloads are the models their vendor said it was too busy for on
	// this account: each rests alone, on a ladder of its own (Refuse).
	overloads map[string]*overload
	windows   map[string]Window
	updated   time.Time
	requests  int64
	tokensIn  int64
	tokensOut int64
	models    map[string]*ModelUsage
	costUSD   float64
	quotaErr  string
	// credits, when the vendor told them: with credits On, a used-up
	// window of the whole plan holds the account back no more.
	credits *Credits
	// lateTok and lateReq are what was sent to the account lately: its
	// tokens and requests, decayed by an hour's half-life, as of lateAt.
	lateTok, lateReq float64
	lateAt           time.Time
}

// lateHalfLife is how long until what was sent to an account counts half.
const lateHalfLife = time.Hour

// decayLocked brings lateTok and lateReq to now.
func (s *State) decayLocked(now time.Time) {
	if !s.lateAt.IsZero() && now.After(s.lateAt) {
		f := math.Exp2(-float64(now.Sub(s.lateAt)) / float64(lateHalfLife))
		s.lateTok *= f
		s.lateReq *= f
	}
	s.lateAt = now
}

// Lately is what was sent to the account lately (tokens, requests),
// each request counting half after an hour: how much an account was used
// when its vendor tells no share of a window (an API key).
func (s *State) Lately(now time.Time) (tokens, requests float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lateAt.IsZero() || !now.After(s.lateAt) {
		return s.lateTok, s.lateReq
	}
	f := math.Exp2(-float64(now.Sub(s.lateAt)) / float64(lateHalfLife))
	return s.lateTok * f, s.lateReq * f
}

// Snapshot is a copy of State for display.
type Snapshot struct {
	RestUntil time.Time             `json:"rest_until,omitzero"`
	RestWhy   string                `json:"rest_why,omitempty"`
	Windows   map[string]Window     `json:"windows,omitempty"`
	Updated   time.Time             `json:"updated,omitzero"`
	Requests  int64                 `json:"requests"`
	TokensIn  int64                 `json:"tokens_in"`
	TokensOut int64                 `json:"tokens_out"`
	CostUSD   float64               `json:"cost_usd,omitempty"`
	Models    map[string]ModelUsage `json:"models,omitempty"`
	// QuotaError is why the last quota or balance query failed.
	QuotaError string `json:"quota_error,omitempty"`
	// Credits is what the account holds besides its windows (Codex).
	Credits *Credits `json:"credits,omitempty"`
}

// Snapshot returns a copy of the state.
func (s *State) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := Snapshot{Requests: s.requests, TokensIn: s.tokensIn, TokensOut: s.tokensOut, Updated: s.updated,
		CostUSD: s.costUSD, QuotaError: s.quotaErr}
	if s.credits != nil {
		c := *s.credits
		snap.Credits = &c
	}
	if len(s.models) > 0 {
		snap.Models = map[string]ModelUsage{}
		for k, v := range s.models {
			snap.Models[k] = *v
		}
	}
	if Now().Before(s.restUntil) {
		snap.RestUntil, snap.RestWhy = s.restUntil, s.restWhy.String()
	}
	if len(s.windows) > 0 {
		snap.Windows = map[string]Window{}
		for k, v := range s.windows {
			snap.Windows[k] = v
		}
	}
	return snap
}

// Restore loads a snapshot saved by an earlier run.
func (s *State) Restore(snap Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests, s.tokensIn, s.tokensOut, s.updated = snap.Requests, snap.TokensIn, snap.TokensOut, snap.Updated
	s.costUSD = snap.CostUSD
	if snap.Credits != nil {
		c := *snap.Credits
		s.credits = &c
	}
	if len(snap.Models) > 0 {
		s.models = map[string]*ModelUsage{}
		for k, v := range snap.Models {
			s.models[k] = &v
		}
	}
	if Now().Before(snap.RestUntil) {
		s.restUntil, s.restTold = snap.RestUntil, true // whether it was told is not kept: as if
		for f := FailNone; f <= FailClient; f++ {
			if f.String() == snap.RestWhy {
				s.restWhy = f
			}
		}
	}
	if len(snap.Windows) > 0 {
		s.windows = map[string]Window{}
		for k, v := range snap.Windows {
			s.windows[k] = v
		}
	}
}

// Resting reports whether the account is cooling down at now.
func (s *State) Resting(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.restUntil)
}

// RestUntil is when the cooldown ends (zero if none).
func (s *State) RestUntil() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restUntil
}

// overload is one model's run of "too busy" refusals on an account.
type overload struct {
	until time.Time // its rest's end
	n     int       // overloads in a row, as the ladder counts them
	at    time.Time // the last one
}

// Rests, after magpie's routing.go.
const (
	// forgetAfter: a failure this long after the last rest of its kind
	// ended starts its ladder again (magpie's rateForget).
	forgetAfter = 30 * time.Minute
	// overloadFirst and overloadMost: a model its vendor is too busy for
	// rests overloadFirst, twice as long each time it is overloaded again
	// once that rest is over, up to overloadMost (magpie's overloadRest,
	// overloadRestMost).
	overloadFirst = 30 * time.Second
	overloadMost  = 10 * time.Minute
)

// creditLadder is how long an API key out of money sits out, by how many
// times in a row it was refused so, each rung once the last rest ended: a
// spent balance comes back when someone tops it up, not in half an hour
// (magpie's creditLadder).
var creditLadder = []time.Duration{30 * time.Minute, 2 * time.Hour, 8 * time.Hour, 24 * time.Hour, 3 * 24 * time.Hour, 7 * 24 * time.Hour}

// OverloadJitter spreads an overload rest ±20 %, so a pool's accounts
// don't all come back in the same second (magpie's overloadJitter). Tests
// hold it at 1.
var OverloadJitter = func() float64 { return 0.8 + 0.4*rand.Float64() }

// Refusal is what an upstream's refusal said beyond its kind.
type Refusal struct {
	// Reset is when the vendor said the limit lifts (zero: it didn't).
	Reset time.Time
	// Model is the model asked for; an overload rests it alone.
	Model string
	// Overloaded: the vendor was too busy for anyone (Overloaded), not
	// the account's fault.
	Overloaded bool
	// Key: an API key, not a signed-in plan. Out of credit, a key climbs
	// creditLadder; a plan rests the first rung each time.
	Key bool
	// Soon: an out-of-credit refusal that says it passes soon (Retry-After,
	// "try again in 30 seconds"): the first rung, no climbing.
	Soon bool
}

// Fail records a failure and starts a cooldown. resetAt, when known, is the
// time the vendor said the limit lifts.
func (s *State) Fail(f Failure, resetAt time.Time) time.Duration {
	return s.Refuse(f, Refusal{Reset: resetAt})
}

// Refuse records a refusal and starts a cooldown, as magpie's routing
// does: a failure again while the account still rests for one of its kind
// (asked all the same, as the last one left) keeps its ladder's rung, which
// climbs only once a rest has ended; a failure of another kind starts its
// own ladder, and one long after the last rest ended starts it over
// (out of credit excepted: a balance does not refill by itself). An
// overload rests the model alone, on a ladder of its own.
func (s *State) Refuse(f Failure, r Refusal) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := Now()
	resetAt := r.Reset
	if now.Sub(s.lastFail) > 30*time.Minute {
		s.errs = 0
	}
	s.errs++
	s.lastFail = now
	if f == FailServer && r.Overloaded && r.Model != "" {
		return s.overloadLocked(r.Model, resetAt, now)
	}
	resting := now.Before(s.restUntil) && s.restWhy == f
	switch {
	case f != s.restWhy, s.restUntil.IsZero():
		s.streak = 0 // another kind, or its rest lifted: a new run
	case !resting && f != FailCredit && now.Sub(s.restUntil) > forgetAfter:
		s.streak = 0
	}
	if !resting || s.streak == 0 {
		s.streak++
	}
	var d time.Duration
	switch f {
	case FailRate:
		// as long as the vendor said, up to an hour, and never shorter
		// than its rung: a "try again in 2s" asked again at once was
		// refused again (magpie's rateRest)
		d = ladder(s.streak, time.Minute, 30*time.Minute)
		if w := resetAt.Sub(now); !resetAt.IsZero() && w >= d {
			d = min(w, time.Hour)
		}
	case FailQuota:
		// Untold, a window read as used up says when; else a short guess
		// the next usage read corrects (renewedLocked, the windows' Spent).
		// The fullest window is no answer: read before the limit hit, it
		// may be the week's, days later than the five hours that ran out.
		d = 15 * time.Minute
		if !resetAt.IsZero() {
			d = min(resetAt.Sub(now), 8*24*time.Hour)
		} else if w, ok := s.fullestWindowLocked(func(w Window) bool { return w.Model == "" }); ok && w.UsedPercent >= 100 && !w.ResetAt.IsZero() {
			// the plan's own windows: one family's spent window (a Gemini
			// 429 beside Antigravity's spent Claude week) is no answer
			d = min(w.ResetAt.Sub(now), 8*24*time.Hour)
		}
	case FailCredit:
		// a Retry-After on it says "soon", not when the balance is back:
		// the first rung (magpie's creditBackoff reads only a reset)
		switch {
		case r.Soon:
			d = creditLadder[0]
		case resetAt.After(now):
			d = min(resetAt.Sub(now), 35*24*time.Hour)
		case r.Key:
			d = creditLadder[min(s.streak, len(creditLadder))-1]
		default:
			d = creditLadder[0]
		}
	case FailAuth:
		d = 5 * time.Minute
	case FailServer:
		// a failure that says nothing of why: a minute, doubling to ten
		// (magpie's failOther backoff, fallbackCooldown<<n to longestRetry)
		d = ladder(s.streak, time.Minute, 10*time.Minute)
	default:
		return 0
	}
	if d <= 0 {
		d = 30 * time.Second
	}
	s.restUntil, s.restWhy, s.restTold = onWall(now.Add(d)), f, !resetAt.IsZero()
	return d
}

// overloadLocked rests model alone: overloadFirst the first time, twice
// as long for each overload after a rest of it ended, up to overloadMost,
// each ±20 % (OverloadJitter); never shorter than a Retry-After, up to
// overloadMost. Overloaded again while it still rests keeps the count, so
// one request's tries don't climb it; an overload forgetAfter after the
// last one starts a new run (magpie's restOverload).
func (s *State) overloadLocked(model string, resetAt, now time.Time) time.Duration {
	if s.overloads == nil {
		s.overloads = map[string]*overload{}
	}
	o := s.overloads[model]
	if o == nil {
		o = &overload{}
		s.overloads[model] = o
	}
	if now.Sub(o.at) >= forgetAfter {
		o.n = 0
	}
	if !now.Before(o.until) || o.n == 0 {
		o.n++
	}
	o.at = now
	d := min(overloadFirst<<min(o.n-1, 10), overloadMost)
	d = time.Duration(float64(d) * OverloadJitter())
	if w := resetAt.Sub(now); !resetAt.IsZero() && w > d {
		d = min(w, overloadMost)
	}
	o.until = onWall(now.Add(d))
	return d
}

// RestFor is when the account may be sent a request for model again and
// why not before (FailNone: it may now): the account's own rest, or the
// model's after an overload (FailServer), whichever ends later.
func (s *State) RestFor(model string) (time.Time, Failure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := Now()
	until, why := time.Time{}, FailNone
	if now.Before(s.restUntil) {
		until, why = s.restUntil, s.restWhy
	}
	if o := s.overloads[model]; o != nil && now.Before(o.until) && o.until.After(until) {
		until, why = o.until, FailServer
	}
	return until, why
}

// RestingFor reports whether the account cools down at now for model: it
// rests, or its vendor was too busy for model on it lately.
func (s *State) RestingFor(model string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Before(s.restUntil) {
		return true
	}
	o := s.overloads[model]
	return o != nil && now.Before(o.until)
}

// FailStreak is how many times in a row the account has failed, of any
// kind: 0 once it served, or 30 minutes after its last failure.
func (s *State) FailStreak(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.errs == 0 || now.Sub(s.lastFail) > 30*time.Minute {
		return 0
	}
	return s.errs
}

// Succeed clears the failure streak, and a rest whose end was a guess
// (the vendor told none): the account just served a request.
func (s *State) Succeed() { s.SucceedFor("") }

// SucceedFor is Succeed for a request for model: an overload run of
// model ends too (magpie's servedCandidate).
func (s *State) SucceedFor(model string) {
	s.mu.Lock()
	s.streak, s.errs = 0, 0
	if !s.restTold {
		s.restUntil, s.restWhy = time.Time{}, FailNone
	}
	delete(s.overloads, model)
	s.mu.Unlock()
}

// SignInWorks ends a rest for a refused sign-in: it was just seen to work.
func (s *State) SignInWorks() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.restWhy == FailAuth {
		s.restUntil, s.restWhy, s.streak = time.Time{}, FailNone, 0
	}
}

// Count adds a finished request's tokens.
func (s *State) Count(in, out int) {
	s.Record("", ModelUsage{TokensIn: int64(in), TokensOut: int64(out)})
}

// Record adds a finished request on model: u's tokens (TokensIn counting
// every input token, cached or not) and cost. Requests is counted here.
func (s *State) Record(model string, u ModelUsage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	s.tokensIn += u.TokensIn
	s.tokensOut += u.TokensOut
	s.costUSD += u.CostUSD
	s.decayLocked(Now())
	s.lateTok += float64(u.TokensIn + u.TokensOut)
	s.lateReq++
	if model == "" {
		return
	}
	if s.models == nil {
		s.models = map[string]*ModelUsage{}
	}
	m := s.models[model]
	if m == nil {
		m = &ModelUsage{}
		s.models[model] = m
	}
	u.Requests = 1
	m.Add(u)
}

// SetWindow records a usage window read from the upstream.
func (s *State) SetWindow(name string, w Window) {
	s.mu.Lock()
	if s.windows == nil {
		s.windows = map[string]Window{}
	}
	s.windows[name] = w
	s.updated = Now()
	s.quotaErr = ""
	s.renewedLocked()
	s.mu.Unlock()
}

// renewedLocked ends a used-up plan's rest once the windows read since
// say the plan has room again: a window renewed before the rest's guess
// (Anthropic's five hours start again when unused) or its reset moved.
// A rest the vendor's windows never showed is left to its time.
func (s *State) renewedLocked() {
	now := Now()
	if s.restWhy != FailQuota || !now.Before(s.restUntil) {
		return
	}
	timed := false
	for _, w := range s.windows {
		if w.Model != "" || w.Kind == "" {
			continue // a family's own window, a balance: not the plan's time window
		}
		timed = true
		if w.UsedPercent >= 100 && (w.ResetAt.IsZero() || w.ResetAt.After(now)) && !s.onCreditsLocked(w) {
			return // still used up
		}
	}
	if timed {
		s.restUntil, s.restWhy, s.restTold = time.Time{}, FailNone, false
	}
}

// Renews is the next moment after now at which the account's state
// changes by itself: its rest ends or a used-up window renews (zero if
// none). Its usage is worth reading again then.
func (s *State) Renews(now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var next time.Time
	soonest := func(t time.Time) {
		if t.After(now) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	soonest(s.restUntil)
	for _, w := range s.windows {
		if w.UsedPercent >= 100 {
			soonest(w.ResetAt)
		}
	}
	return next
}

// SetCredits records the credits the vendor told the account holds. Found
// to go on on credits it was not known to, a rest for a used-up plan
// ends: what held it holds it no more (magpie's OnCredits).
func (s *State) SetCredits(c Credits) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.credits != nil && s.credits.On
	s.credits = &c
	if c.On && !was && s.restWhy == FailQuota {
		s.restUntil, s.restWhy, s.restTold = time.Time{}, FailNone, false
	}
}

// Credits is what the account was last told it holds besides its
// windows, and whether anything was told.
func (s *State) Credits() (Credits, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.credits == nil {
		return Credits{}, false
	}
	return *s.credits, true
}

// onCreditsLocked is whether w, used up, holds the account back no more:
// a window of the whole plan while the account goes on on credits.
func (s *State) onCreditsLocked(w Window) bool {
	return s.credits != nil && s.credits.On && w.Model == "" && w.Kind != KindBalance
}

// QuotaFailed notes why a quota query failed; "" clears it.
func (s *State) QuotaFailed(why string) {
	s.mu.Lock()
	s.quotaErr = why
	s.mu.Unlock()
}

// Used is the fullest window's used percent, -1 if unknown: every
// window, a model family's too.
func (s *State) Used() (float64, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.fullestWindowLocked(nil)
	if !ok {
		return -1, time.Time{}
	}
	return w.UsedPercent, w.ResetAt
}

// UsedFor is Used for a request for model: the plan's windows and those
// of model's family, not another family's ("" is the plan's alone).
func (s *State) UsedFor(model string) (float64, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.fullestWindowLocked(func(w Window) bool { return w.Counts(model) })
	if !ok {
		return -1, time.Time{}
	}
	return w.UsedPercent, w.ResetAt
}

// Spent reports whether a window that limits model is used up and not yet
// renewed, and when the last such window renews (zero if none says). A
// window of the whole plan does not hold back an account that goes on on
// credits (SetCredits): the vendor spends them past it.
func (s *State) Spent(model string) (bool, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := Now()
	spent := false
	var until time.Time
	for _, w := range s.windows {
		if !w.Counts(model) || w.UsedPercent < 100 || (!w.ResetAt.IsZero() && !w.ResetAt.After(now)) || s.onCreditsLocked(w) {
			continue
		}
		spent = true
		if w.ResetAt.After(until) {
			until = w.ResetAt
		}
	}
	return spent, until
}

// SpentOnly reports whether model is held back by a window of its own
// family alone, the plan's windows having room: another family's model
// may still be sent to the account.
func (s *State) SpentOnly(model string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := Now()
	own := false
	for _, w := range s.windows {
		if !w.Counts(model) || w.UsedPercent < 100 || (!w.ResetAt.IsZero() && !w.ResetAt.After(now)) || s.onCreditsLocked(w) {
			continue
		}
		if w.Model == "" {
			return false
		}
		own = true
	}
	return own
}

// Rest is the cooldown's end and its cause (FailNone when not resting).
func (s *State) Rest() (time.Time, Failure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !Now().Before(s.restUntil) {
		return time.Time{}, FailNone
	}
	return s.restUntil, s.restWhy
}

// fullestWindowLocked is the fullest window not yet renewed among those
// keep takes (every one when keep is nil).
func (s *State) fullestWindowLocked(keep func(Window) bool) (Window, bool) {
	var best Window
	ok := false
	now := Now()
	for _, w := range s.windows {
		if !w.ResetAt.IsZero() && w.ResetAt.Before(now) {
			continue // renewed since we read it
		}
		if keep != nil && !keep(w) {
			continue
		}
		if !ok || w.UsedPercent > best.UsedPercent {
			best, ok = w, true
		}
	}
	return best, ok
}

func ladder(n int, base, cap time.Duration) time.Duration {
	d := base
	for i := 1; i < n && d < cap; i++ {
		d *= 2
	}
	return min(d, cap)
}

// Candidate is anything with a State, ordered by Order.
type Candidate interface {
	PoolState() *State
}

// Routing strategies (see config.Group.Strategy).
const (
	Smart     = "smart"
	Ordered   = "order"
	Rotate    = "rotate"
	LeastUsed = "usage"
	Pace      = "pace"
	Cheapest  = "cheap"
)

// Strategies lists every accepted strategy name (including legacy "usage").
var Strategies = []string{Smart, Ordered, Rotate, LeastUsed, Pace, Cheapest}

// PrimaryStrategies lists the strategies shown in the Routing UI.
var PrimaryStrategies = []string{Smart, Pace, Ordered, Rotate, Cheapest}

// Priced is a Candidate that knows its model's list price (USD per
// million tokens, input and output together; < 0 when unknown), which
// Cheapest orders by.
type Priced interface {
	ListPrice() float64
}

// cheapKey is what Cheapest sorts by: what one more request costs (0 on a
// subscription or a local model, already paid for; the list price on
// pay-as-you-go), then the list price itself; unknown prices last.
func cheapKey(c any, cost AccountCost) (marginal, list float64) {
	list = -1
	if p, ok := c.(Priced); ok {
		list = p.ListPrice()
	}
	if list < 0 {
		list = 1e9
	}
	if cost.Tier == CostPaygCredits {
		return list, list
	}
	return 0, list
}

// NormalizeStrategy maps accepted aliases ("auto" -> "smart") to their
// canonical strategy name.
func NormalizeStrategy(s string) string {
	if s == "auto" {
		return Smart
	}
	return s
}

// OrderBy is OrderFor a request whose model no window of a model family
// limits.
func OrderBy[T Candidate](strategy string, cands []T, now time.Time, turn uint64) []T {
	return OrderFor(strategy, cands, now, turn, "")
}

// OrderFor sorts candidates for the next request, for model, by strategy,
// keeping config order among equals.
func OrderFor[T Candidate](strategy string, cands []T, now time.Time, turn uint64, model string) []T {
	return OrderWithOptions(strategy, cands, now, turn, OrderOptions{Model: model})
}

// OrderWithOptions sorts candidates for the next request by strategy and
// opts, keeping config order among equals. Under every strategy resting
// accounts are dropped, and so are those a window that limits opts.Model has
// used up (the plan's, or model's family's: an account whose "Week · Opus" is
// spent still serves Sonnet); nearly spent ones (≥98 %) go last. Among the
// rest:
//
//   - smart: four-tier cost ladder (expiring_sub → regular_sub → payg_credits
//     → local), scoring verified expiring subscriptions by
//     (remaining% / hoursToReset) / offPeakMultiplier, with long-window ≥85%
//     protection for light/routine traffic;
//   - order: config order;
//   - rotate: config order turned by turn, so each call starts one later;
//   - usage: the least used first, those whose use no window tells after
//     those it does;
//   - pace: the most allowance left per hour until reset first, so each
//     window lasts until it renews (unknown goes after known).
//   - cheap: subscriptions and local models (nothing more to pay) before
//     pay-as-you-go, each by its model's list price (Priced), the cheapest
//     first; config order among equals.
//
// Under smart, usage and pace, accounts whose use no window tells (API
// keys) go among themselves by what was sent to them lately (State.Lately),
// the least first, rather than always the first listed.
func OrderWithOptions[T Candidate](strategy string, cands []T, now time.Time, turn uint64, opts OrderOptions) []T {
	strategy = NormalizeStrategy(strategy)
	model := opts.Model
	type ranked struct {
		c       T
		tier    int
		cost    AccountCost
		used    float64
		known   bool // a window tells its use
		reset   time.Time
		score   float64
		lateTok float64
		lateReq float64
		cheap   [2]float64
		i       int
	}
	var rs []ranked
	for i, c := range cands {
		st := c.PoolState()
		if st.RestingFor(model, now) {
			continue
		}
		if spent, _ := st.Spent(model); spent {
			continue
		}
		var binfo BillingInfo
		if cs, ok := any(c).(Costed); ok {
			binfo = cs.Billing()
		}
		cost := ClassifyAccount(st, binfo, model, now)
		used, reset := st.UsedFor(model)
		r := ranked{c: c, tier: 1, cost: cost, used: used, known: used >= 0, reset: reset, i: i}
		r.lateTok, r.lateReq = st.Lately(now)
		if strategy == Cheapest {
			r.cheap[0], r.cheap[1] = cheapKey(c, cost)
		}
		switch {
		case used >= 98 && !st.OnOverflowCredits(model, now):
			r.tier = 3
		case strategy != Ordered && strategy != Rotate && ((used >= 90 && !st.OnOverflowCredits(model, now)) || (opts.LightOrRoutine && cost.LongWindowProtected)):
			r.tier = 2
		case used < 0:
			r.reset, r.used = time.Time{}, 0
		}
		if strategy == Pace {
			r.score = -1 // unknown: after every known one
			if used >= 0 && !st.OnOverflowCredits(model, now) {
				hours := 7 * 24.0
				if !reset.IsZero() {
					hours = max(reset.Sub(now).Hours(), 0.1)
				}
				mult := cost.Discount
				if mult <= 0 {
					mult = 1.0
				}
				r.score = ((100 - used) / hours) / mult
			}
		}
		rs = append(rs, r)
	}
	if strategy == Rotate && len(rs) > 0 {
		// Turn the list among the unspent; spent ones stay at the back.
		var live []int
		for j, r := range rs {
			if r.tier == 1 {
				live = append(live, j)
			}
		}
		if n := len(live); n > 0 {
			k := int(turn % uint64(n))
			for pos, j := range live {
				rs[j].i = (pos - k + n) % n
			}
		}
	}
	sort.SliceStable(rs, func(a, b int) bool {
		x, y := rs[a], rs[b]
		if x.tier != y.tier {
			return x.tier < y.tier
		}
		switch strategy {
		case LeastUsed:
			// A share told with room goes before one not told: an
			// unknown read as 0 % would spend a paid key first.
			if x.known != y.known {
				return x.known
			}
			if x.used != y.used {
				return x.used < y.used
			}
		case Pace:
			if x.score != y.score {
				return x.score > y.score
			}
		case Ordered, Rotate:
			return x.i < y.i
		case Cheapest:
			if x.cheap != y.cheap {
				if x.cheap[0] != y.cheap[0] {
					return x.cheap[0] < y.cheap[0]
				}
				return x.cheap[1] < y.cheap[1]
			}
			return x.i < y.i
		default: // smart: 4-tier cost ladder + expiry urgency + off-peak
			if x.cost.Rank != y.cost.Rank {
				return x.cost.Rank < y.cost.Rank
			}
			if x.cost.Score != y.cost.Score {
				return x.cost.Score > y.cost.Score
			}
			if !x.reset.IsZero() && !y.reset.IsZero() && !x.reset.Equal(y.reset) {
				return x.reset.Before(y.reset)
			}
		}
		// Neither tells its use (API keys): the one sent least lately
		// first, so the accounts share the work.
		if !x.known && !y.known {
			if x.lateTok != y.lateTok {
				return x.lateTok < y.lateTok
			}
			if x.lateReq != y.lateReq {
				return x.lateReq < y.lateReq
			}
		}
		return x.i < y.i
	})
	if strategy != Ordered && strategy != Rotate {
		spread(rs, func(r ranked) (T, int, int) { return r.c, r.tier, r.cost.Rank })
	}
	out := make([]T, len(rs))
	for i, r := range rs {
		out[i] = r.c
	}
	return out
}

// Loaded is a Candidate that knows how many conversations are on it now
// (Load) and which candidates it is weighed against (Group: the accounts
// of one model).
type Loaded interface {
	Load() int
	Group() int
}

// LoadStep is how many conversations an account takes before one with
// fewer goes ahead of it. Kept low (2) so concurrent sub-agents spread
// across healthy accounts immediately rather than piling onto one.
const LoadStep = 2

// spread puts, among the candidates of each (Group, costRank) with room
// (tier 1), those with fewer conversations on them (in steps of LoadStep)
// first, keeping the strategy's order otherwise and each group's places in
// the list. Grouping by costRank ensures spreading never pulls a PAYG or
// overflow-credits account ahead of a healthy periodic subscription.
func spread[R any, T Candidate](rs []R, of func(R) (T, int, int)) {
	type bucket struct{ group, rank int }
	type pos struct {
		at   int
		b    bucket
		step int
	}
	var ps []pos
	for i, r := range rs {
		c, tier, rank := of(r)
		l, ok := any(c).(Loaded)
		if !ok {
			return
		}
		if tier == 1 {
			ps = append(ps, pos{i, bucket{l.Group(), rank}, l.Load() / LoadStep})
		}
	}
	groups := map[bucket][]pos{}
	for _, p := range ps {
		groups[p.b] = append(groups[p.b], p)
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		items := make([]R, len(g))
		for k, p := range g {
			items[k] = rs[p.at]
		}
		order := make([]int, len(g))
		for k := range order {
			order[k] = k
		}
		sort.SliceStable(order, func(a, b int) bool { return g[order[a]].step < g[order[b]].step })
		for k, p := range g {
			rs[p.at] = items[order[k]]
		}
	}
}

// ---- classifying upstream errors ----

var (
	reUnixReset = regexp.MustCompile(`limit reached\|(\d{10})`)
	reResetsAt  = regexp.MustCompile(`"resets_at"\s*:\s*(\d{10})`)
	reResetsIn  = regexp.MustCompile(`"resets_in_seconds"\s*:\s*(\d+)`)
	// a vendor that doesn't serve where the request comes from (OpenAI's
	// 403 unsupported_country_region_territory, Google's "User location
	// is not supported for the API use.")
	regionWords = regexp.MustCompile(`(?i)\buser location is not supported for the api use\b|unsupported_country_region_territory|country, region,? or territory not supported`)
	// Google's 429: "Your quota will reset after 3h19m30s.", agy's
	// "Resets in 1h18m40s" (magpie's routing.go, ef1a203d)
	// Zhipu's 1308/1310 (GLM Coding Plan, bigmodel.cn and Z.ai): "Your
	// limit will reset at 2026-09-22 01:18:11", "您的限额将在 … 重置", a
	// time with no zone, Beijing's (magpie's zhipuResets, 82127a85)
	reZhipuReset = regexp.MustCompile(`(?:\bYour limit will reset at|您的限额将在)\s*(\d{4}-\d{2}-\d{2})[ T](\d{2}:\d{2}(?::\d{2})?)`)
	reResetAfter = regexp.MustCompile(`(?i)(?:reset after|resets in)\s+((?:\d+h)?(?:\d+m)?(?:\d+(?:\.\d+)?s)?)\b`)
)

// Classify reads an error response's status, headers and body.
func Classify(status int, h http.Header, body []byte) (Failure, time.Time) {
	text := strings.ToLower(string(body))
	reset := resetFrom(h, body)
	switch {
	case status == 401:
		return FailAuth, reset
	case status == 402 || strings.Contains(text, "insufficient_quota") || strings.Contains(text, "credit balance") ||
		strings.Contains(text, "余额不足") || strings.Contains(text, "请充值"):
		// Zhipu's 1113 "余额不足或无可用资源包,请充值", a 429: out of
		// credit, not a rate limit (magpie's brokeWords)
		return FailCredit, reset
	case strings.Contains(text, "usage_limit_reached") || strings.Contains(text, "resource_exhausted") ||
		reUnixReset.Match(body) || strings.Contains(text, "usage_not_included"):
		return FailQuota, reset
	case status == 429:
		// A reset further than a few minutes away is a plan window, not a rate.
		if !reset.IsZero() && reset.Sub(Now()) > 5*time.Minute {
			return FailQuota, reset
		}
		return FailRate, reset
	case status == 403 && regionWords.Match(body):
		// where the request leaves from, not the account: resting each
		// account in turn for it left none (magpie's regionRefused, #5182)
		return FailClient, reset
	case status == 403:
		return FailAuth, reset
	case status == 529 || status == 503 || status == 502 || status == 500 || status == 504:
		return FailServer, reset
	case status >= 400 && status < 500:
		return FailClient, reset
	}
	return FailServer, reset
}

func resetFrom(h http.Header, body []byte) time.Time {
	now := Now()
	if m := reUnixReset.FindSubmatch(body); m != nil {
		if n, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil {
			return time.Unix(n, 0)
		}
	}
	if m := reResetsAt.FindSubmatch(body); m != nil {
		if n, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil {
			return time.Unix(n, 0)
		}
	}
	if m := reResetsIn.FindSubmatch(body); m != nil {
		if n, err := strconv.Atoi(string(m[1])); err == nil {
			return onWall(now.Add(time.Duration(n) * time.Second))
		}
	}
	if m := reZhipuReset.FindSubmatch(body); m != nil {
		at := string(m[2])
		if len(at) == 5 {
			at += ":00"
		}
		if t, err := time.Parse("2006-01-02 15:04:05 -0700", string(m[1])+" "+at+" +0800"); err == nil {
			return t
		}
	}
	if m := reResetAfter.FindSubmatch(body); m != nil && len(m[1]) > 0 {
		if d, err := time.ParseDuration(string(m[1])); err == nil && d > 0 {
			return onWall(now.Add(d))
		}
	}
	if h == nil {
		return time.Time{}
	}
	// Retry-After-Ms, then Retry-After in seconds (a fraction too) or as a
	// date, then any *ratelimit*reset* header (OpenAI's
	// x-ratelimit-reset-requests "6m0s", Anthropic's RFC 3339 and epoch
	// ones); an allowance window Anthropic did not reject says only when
	// it renews (magpie's retryAfterSaid)
	if v := h.Get("Retry-After-Ms"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 && n < 1e12 {
			return onWall(now.Add(time.Duration(n * float64(time.Millisecond))))
		}
	}
	if v := h.Get("Retry-After"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n >= 0 && n < 1e9 {
			return onWall(now.Add(time.Duration(n * float64(time.Second))))
		}
		if t, err := http.ParseTime(v); err == nil {
			return t
		}
	}
	var latest time.Time
	for k, vs := range h {
		lk := strings.ToLower(k)
		if len(vs) == 0 || !strings.Contains(lk, "ratelimit") || !strings.Contains(lk, "reset") {
			continue
		}
		if base, ok := strings.CutSuffix(lk, "-reset"); ok && strings.Contains(base, "ratelimit-unified") && h.Get(base+"-status") != "rejected" {
			continue
		}
		v := strings.TrimSpace(vs[0])
		var t time.Time
		if at, err := time.Parse(time.RFC3339, v); err == nil {
			t = at
		} else if d, err := time.ParseDuration(v); err == nil {
			t = onWall(now.Add(d))
		} else if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 1e12 {
			t = time.UnixMilli(n) // OpenRouter's X-RateLimit-Reset: epoch ms
		} else if err == nil && n > 1e9 {
			t = time.Unix(n, 0)
		}
		if t.After(latest) {
			latest = t
		}
	}
	if !latest.After(now) {
		return time.Time{}
	}
	return latest
}
