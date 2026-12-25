package gateway

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"paddock/internal/claudebridge"
	"paddock/internal/config"
	"paddock/internal/masking"
	"paddock/internal/pool"
	"paddock/internal/providers"
	"paddock/internal/translate"
)

// A request routed over its targets' slots (routing.go tells how).

// attemptErr is a failed attempt the next account or target may fix.
type attemptErr struct {
	status int
	msg    string
	retry  time.Time
	kind   pool.Failure // why the account refused (FailClient: the request)
	// busy: the Claude bridge's line for a process never moved (no
	// account's fault); canceled: the agent went away (nobody's fault);
	// unreached: no reply from the vendor's host at all (nobody rests,
	// and the provider's other accounts, which go the same way, are not
	// asked: magpie's unreached).
	busy, canceled, unreached bool
	// question: the account's Claude Code asks the person something
	// (claudebridge question.go): the turn ends, told so; no account rests
	// and no other is tried
	question bool
	// lacksModel: the account may not use the model; another may
	lacksModel bool
}

// slot is one account of one target: the unit routing orders.
type slot struct {
	t       Target
	a       *providers.Account
	ti      int              // index of t among the targets
	load    int              // the other conversations on the account now (plan)
	billing pool.BillingInfo // provider billing metadata for cost-tier ordering
	price   float64          // the model's list price (ListPrice), -1 unpriced
}

func (s slot) PoolState() *pool.State    { return &s.a.State }
func (s slot) Billing() pool.BillingInfo { return s.billing }

// at names slot s as where the entry's request went.
func (e *RouteEntry) at(s slot) {
	e.Provider, e.Upstream, e.Account, e.AccountID = s.t.Provider.ID(), s.t.Model, s.a.Label, s.a.ID
}

// Load and Group are pool.Loaded: new conversations spread over a model's
// accounts by how many are on each now.
func (s slot) Load() int  { return s.load }
func (s slot) Group() int { return s.ti }

// built is a target's upstream body, built once however many of its
// accounts are tried.
type built struct {
	f    providers.Format
	body []byte
	err  error
}

// routePlan is the order a request's slots are tried in (route; the
// dry run, tryRoute, makes the same).
type routePlan struct {
	ordered []slot
	ranked  bool  // an automatic group's ranking: strongest model first
	rank    []int // each target's rank (rankOf)
	stuck   bool  // the first slot is the session's sticky one
	soonest time.Time
	// skips says, by slotKey, why plan left a slot out: SkipPaused,
	// SkipSpent or SkipResting (the dry run's "skipped, because").
	skips map[string]string
	// moved says, by slotKey, why the group's thresholds put a slot
	// behind the others (MovedLow, MovedErrors).
	moved map[string]string
	// paused are the accounts ("provider/account") left out as paused.
	paused []string
	// rules is the configured group whose rules applied, if any.
	rules *config.Group
}

// allPaused is, when no slot is left and every account the request could
// have gone to is paused, those accounts; else nil.
func (p routePlan) allPaused() []string {
	if len(p.ordered) > 0 || len(p.paused) == 0 {
		return nil
	}
	for _, why := range p.skips {
		if why != SkipPaused && why != SkipNotListed && why != SkipNoModel {
			return nil
		}
	}
	out := slices.Clone(p.paused)
	slices.Sort(out)
	return slices.Compact(out)
}

// Why plan left an account out (TrySlot.Skip).
const (
	SkipPaused  = "paused"  // the person paused it (config.AccountPrefs)
	SkipSpent   = "spent"   // a window that limits the model is used up
	SkipResting = "resting" // cooling down after a failure
	// SkipNotListed (grouprules.go): the group lists other accounts.
)

// slotKey names a target's account in routePlan.skips.
func slotKey(t Target, a *providers.Account) string { return t.String() + "|" + a.ID }

// isRoutine reports whether a request is light or routine work that should
// route around long-window-protected accounts (>= 85% weekly used).
func (g *Gateway) isRoutine(in *inbound) bool {
	if in.background || in.tier == TierLight || in.tier == TierStandard {
		return true
	}
	if id, ok := strings.CutPrefix(g.unalias(in.routeAs()), "group/"); ok && (id == FastGroup || id == BalancedGroup) {
		return true
	}
	return false
}

// plan orders targets' slots for in (routing.go's steps 1–4); turn is
// rotate's.
func (g *Gateway) plan(in *inbound, targets []Target, turn uint64) routePlan {
	var p routePlan
	var slots []slot
	later := func(t time.Time) {
		if !t.IsZero() && (p.soonest.IsZero() || t.Before(p.soonest)) {
			p.soonest = t
		}
	}
	p.skips = map[string]string{}
	skip := func(t Target, a *providers.Account, why string) { p.skips[slotKey(t, a)] = why }
	on := g.load.active(pool.Now().Add(-activeFor))
	gr, hasRules := g.rulesGroup(in)
	if hasRules {
		p.rules = &gr
	}
	for i, t := range targets {
		bill := g.billingOf(t.Provider)
		price := listPrice(g.prices, t.Model)
		without := lackingModel(t)
		for _, a := range t.Provider.Accounts() {
			if without[a.ID] {
				skip(t, a, SkipNoModel)
				continue
			}
			if hasRules {
				if _, ok := slotRank(gr, t, a.ID); !ok {
					skip(t, a, SkipNotListed) // the group names other accounts of this model
					continue
				}
			}
			if pr := g.prefsOf(t.Provider.ID(), a.ID); pr.PausedAt(pool.Now()) {
				skip(t, a, SkipPaused) // no slot, no "try again at"
				name := acctKey(t.Provider.ID(), a.ID)
				if !pr.PausedUntil.IsZero() {
					name += " (until " + pr.PausedUntil.Local().Format("Jan 2 15:04") + ")"
				}
				p.paused = append(p.paused, name)
				continue
			}
			restEnd, _ := a.State.RestFor(t.Model)
			later(restEnd)
			if spent, until := a.State.Spent(t.Model); spent {
				later(until) // a window that limits this model is used up
				skip(t, a, SkipSpent)
				continue
			}
			ss := on[sessionAcct{Provider: t.Provider.ID(), Account: a.ID}.key()]
			n := len(ss)
			if slices.Contains(ss, in.logSession()) {
				n--
			}
			slots = append(slots, slot{t: t, a: a, ti: i, load: n, billing: bill, price: price})
		}
	}
	if hasRules {
		// The candidates' order: what order and rotate keep, and the
		// others' tie-break.
		slots = pickSlots(gr, slots, func(s slot, why string) { skip(s.t, s.a, why) })
	}
	p.ordered = pool.OrderWithOptions(g.orderFor(in.routeAs(), targets), slots, pool.Now(), turn, pool.OrderOptions{
		Model:          targets[0].Model,
		LightOrRoutine: g.isRoutine(in),
	})
	// What the pool's ordering dropped: resting, or spent on this model.
	kept := map[string]bool{}
	for _, s := range p.ordered {
		kept[slotKey(s.t, s.a)] = true
	}
	for _, s := range slots {
		if !kept[slotKey(s.t, s.a)] {
			why := SkipSpent
			if s.a.State.RestingFor(s.t.Model, pool.Now()) {
				why = SkipResting
			}
			skip(s.t, s.a, why)
		}
	}
	p.ranked = g.ranked(in.routeAs())
	if id, ok := strings.CutPrefix(g.unalias(in.routeAs()), "group/"); ok && id == BalancedGroup && p.ranked {
		pinned := 0
		if gr, ok := g.configured(BalancedGroup); ok && gr.Auto {
			pinned = len(gr.Models)
		}
		p.rank = bandRankOf(targets, pinned)
	} else {
		p.rank = rankOf(targets)
	}
	if p.ranked {
		p.ordered = rankSlots(p.ordered, p.rank)
	}
	p.ordered = g.byPriority(p.ordered)
	p.ordered = fallbackLast(p.ordered, targets)
	if g.shouldApplyAffinity(in) {
		p.ordered = prioritizeHarness(p.ordered, in.harness)
	}
	if hasRules {
		// When to move on: after the order, the affinity and the
		// priorities, an account past the group's thresholds goes behind
		// the others.
		p.ordered, p.moved = moveBack(gr, p.ordered)
	}
	// Prompt Cache Invariant: once a conversation lands on (provider, model,
	// account), stickiness ALWAYS beats ranking and strategy ordering, yielding
	// only to resting, spent, or >= 98% exhaustion.
	if in.stick != "" && !in.background {
		before := p.ordered
		p.ordered, p.stuck = g.sticky.first(in.stick, p.ordered)
		if p.stuck && userTurn(in.hub) && p.moved[slotKey(p.ordered[0].t, p.ordered[0].a)] != "" &&
			len(before) > 0 && p.moved[slotKey(before[0].t, before[0].a)] == "" && !before[0].t.fallback {
			// The group says move on from it, and another member is not
			// past a threshold: the conversation moves on, at a new user
			// turn; within a turn (a tool result) it stays, on what the
			// turn has cached and sealed (magpie's affinity.go). When every
			// member is (only the fallback is left), it stays where its
			// prompt cache is.
			p.ordered, p.stuck = before, false
		}
	}
	return p
}

func (g *Gateway) route(w http.ResponseWriter, r *http.Request, in *inbound, targets []Target) {
	// The plan and the claim of its first account are one step, so that
	// conversations starting together count each other (D4: twenty at
	// once all went to one account).
	g.pickMu.Lock()
	p := g.plan(in, targets, g.turn(in.routeAs()))
	if len(p.ordered) > 0 {
		s := p.ordered[0]
		g.load.set(in.logSession(), sessionAcct{Provider: s.t.Provider.ID(), Account: s.a.ID})
	}
	g.pickMu.Unlock()
	ordered, ranked, stuck, soonest := p.ordered, p.ranked, p.stuck, p.soonest
	prev, hadPrev := g.last.get(in.logSession())
	failed := map[string]pool.Failure{} // accounts that refused this request, by sessionAcct.key
	bodies := map[int]built{}
	lacking := map[int]bool{}   // targets whose provider lacks the model
	offWay := map[string]bool{} // providers whose host did not answer
	var last *attemptErr
	var lastSlot slot // the account that gave last
	start := time.Now()
	entry := RouteEntry{Time: start, Model: canonicalModel(in.model, targets), Session: in.logSession(), AgentSession: in.agentSession(), Tier: in.tier, TierReason: in.tierWhy, TierFallback: in.tierFallback,
		TierCodes: in.tierCodes, TierFallbackCode: in.tierFallbackCode}
	if strings.HasPrefix(in.model, "group/") {
		entry.Group = strings.TrimPrefix(in.model, "group/")
	}
	if in.tierGroup != "" {
		entry.Group = in.tierGroup
	}
	tried := 0
	var refused []flowRefusal
	retiered := false // the request went on to another tier: that route logs it
	defer func() {
		if retiered {
			return
		}
		entry.Latency = int(time.Since(start).Milliseconds())
		g.routes.add(entry)
		g.flow.add(entry, refused)
	}()
	if len(ordered) == 0 {
		if paused := p.allPaused(); len(paused) > 0 {
			msg := pausedText(in.routeAs(), paused)
			entry.Status, entry.Reason = http.StatusServiceUnavailable, msg
			w.Header().Set("X-Should-Retry", "false")
			writeError(w, in.format, entry.Status, "api_error", msg)
			return
		}
	}
	for i, s := range ordered {
		if lacking[s.ti] || offWay[s.t.Provider.ID()] {
			continue
		}
		b, ok := bodies[s.ti]
		if !ok {
			b.f = pickFormat(s.t.Provider.Formats(s.t.Model), in.format)
			b.body, b.err = g.upstreamBody(in, s.t, b.f)
			if b.err == nil {
				var m *masking.Masker
				var merr error
				if b.body, m, merr = g.mask(b.body, in.logSession()); merr != nil {
					writeError(w, in.format, http.StatusServiceUnavailable, "api_error", merr.Error())
					return
				} else if m != nil {
					in.masker = m
				}
			}
			bodies[s.ti] = b
		}
		if b.err != nil {
			last = &attemptErr{status: 400, msg: b.err.Error()}
			lacking[s.ti] = true
			continue
		}
		tried++
		in.keptAgain = i == 0 && stuck
		done, aerr := g.attempt(w, r, in, s.t, s.a, b.f, b.body)
		in.keptAgain = false
		if aerr != nil && aerr.busy {
			// The bridge waited in line as long as the agent did and the line
			// never moved (claudebridge room: stuck). No account's fault, and
			// every account of the provider shares the same processes: the
			// agent is told to try again by itself, as for an overloaded API.
			entry.at(s)
			entry.Status, entry.Reason = http.StatusServiceUnavailable, aerr.msg
			w.Header().Set("Retry-After", "30")
			w.Header().Set("X-Should-Retry", "true")
			writeError(w, in.format, http.StatusServiceUnavailable, "overloaded_error", "every Claude Code process on the Hub is busy; try again shortly")
			return
		}
		if aerr != nil && aerr.question {
			entry.at(s)
			entry.Status, entry.Reason = http.StatusBadRequest, "Claude Code asks the person a question"
			w.Header().Set("X-Should-Retry", "false")
			writeError(w, in.format, http.StatusBadRequest, "invalid_request_error", aerr.msg)
			return
		}
		if aerr != nil && aerr.canceled {
			// The agent went away: nobody failed (no rest, no refusal).
			entry.at(s)
			entry.Status, entry.Reason, entry.Canceled = StatusCanceled, "cancelled by the agent", true
			if in.used != (translate.Usage{}) {
				// what the upstream used before the agent went, charged
				entry.InputTokens = in.used.InputTokens + in.used.CacheReadInputTokens + in.used.CacheCreationInputTokens
				entry.OutputTokens = in.used.OutputTokens
				entry.CacheReadTokens, entry.CacheWriteTokens = in.used.CacheReadInputTokens, in.used.CacheCreationInputTokens
				entry.CostUSD = in.cost
			}
			return
		}
		if done {
			entry.at(s)
			entry.Status = http.StatusOK
			entry.InputTokens = in.used.InputTokens + in.used.CacheReadInputTokens + in.used.CacheCreationInputTokens
			entry.OutputTokens = in.used.OutputTokens
			entry.CacheReadTokens, entry.CacheWriteTokens = in.used.CacheReadInputTokens, in.used.CacheCreationInputTokens
			entry.CostUSD = in.cost
			entry.Notices = in.notes
			if aerr != nil {
				entry.Status = aerr.status
				entry.Reason = aerr.msg
				return
			}
			var why []Code
			switch {
			case tried > 1:
				why = append(why, code(ReasonFailover, fmt.Sprint(tried-1)))
			case i == 0 && stuck:
				why = append(why, code(ReasonSticky))
			case i == 0:
				why = append(why, code(ReasonFirstBy, g.orderFor(in.routeAs(), targets)))
			default:
				why = append(why, code(ReasonOthersResting))
			}
			if in.waited > 0 {
				why = append(why, code(ReasonWaited, in.waited.Round(time.Second).String()))
			}
			entry.because(why...)
			cur := sessionAcct{Provider: s.t.Provider.ID(), Account: s.a.ID, Label: s.a.Label}
			switch {
			case hadPrev && prev.key() != cur.key():
				entry.SwitchedFrom = prev.Label
				entry.Why = g.switchWhy(prev, failed, s.t.Model)
			case i == 0 && stuck:
				entry.Why = WhySticky
			default:
				entry.Why = WhyOrder
			}
			if id := entry.Group; IsAutomatic(id) {
				entry.Decision, entry.DecisionCode = g.decide(in, targets, s, i, tried, stuck, ranked)
			}
			g.last.set(in.logSession(), cur)
			g.load.set(in.logSession(), cur)
			g.holds.clear(in.logSession())
			return
		}
		if aerr != nil && aerr.unreached {
			last, lastSlot = aerr, s
			offWay[s.t.Provider.ID()] = true
			refused = append(refused, flowRefusal{Provider: s.t.Provider.ID(), Upstream: s.t.Model, AccountID: s.a.ID, Account: s.a.Label,
				Status: aerr.status, Reason: refusalWhy(aerr)})
			continue
		}
		if aerr != nil && aerr.lacksModel {
			// Not the account's failure nor the request's: the next account
			// is asked whatever the switching setting, and the end says why
			// the accounts that do have it could not.
			refused = append(refused, flowRefusal{Provider: s.t.Provider.ID(), Upstream: s.t.Model, AccountID: s.a.ID, Account: s.a.Label,
				Status: aerr.status, Reason: refusalWhy(aerr)})
			continue
		}
		if aerr != nil {
			last, lastSlot = aerr, s
			failed[sessionAcct{Provider: s.t.Provider.ID(), Account: s.a.ID}.key()] = aerr.kind
			refused = append(refused, flowRefusal{Provider: s.t.Provider.ID(), Upstream: s.t.Model, AccountID: s.a.ID, Account: s.a.Label,
				Status: aerr.status, Reason: refusalWhy(aerr)})
			if (aerr.status == http.StatusBadRequest || aerr.status == http.StatusUnprocessableEntity) && aerr.kind == pool.FailClient {
				// The request itself is wrong; no account will take it.
				// (A 400 that says the account is out of credit, Anthropic's
				// "Your credit balance is too low", rests that account and
				// goes on to the next, as magpie's fallback does.)
				entry.Provider, entry.Account, entry.Status, entry.Reason = s.t.Provider.ID(), s.a.Label, aerr.status, aerr.msg
				writeError(w, in.format, aerr.status, "invalid_request_error", aerr.msg)
				return
			}
			if aerr.status == http.StatusNotFound {
				lacking[s.ti] = true // this provider lacks the model; next target
				g.dropModel(r.Context(), in, s)
			} else if !g.mayFailover(s.t.Provider.ID(), aerr) {
				// switching is off (or only for quota): the error is the agent's
				entry.Provider, entry.Account, entry.Status = s.t.Provider.ID(), s.a.Label, aerr.status
				entry.Reason = "no failover (" + g.failoverFor(s.t.Provider.ID()) + "): " + aerr.msg
				if aerr.kind == pool.FailAuth {
					writeSignInEnded(w, in.format, []string{s.a.Label})
					return
				}
				writeError(w, in.format, aerr.status, errType(aerr.status), aerr.msg)
				return
			}
		}
	}
	// Nothing served it. A tiered request whose tier's every account
	// refused it (each now resting) goes on to a tier with room, once,
	// rather than wait for its own tier's allowance.
	if ts := g.retier(r.Context(), in); len(ts) > 0 {
		retiered = true
		g.route(w, r, in, ts)
		return
	}
	// The entry names where it was meant to go: the
	// last account that refused it, else the first the model resolves to.
	resting, freeAt := g.restingFor(targets)
	entry.Resting = resting
	if last != nil {
		entry.at(lastSlot)
	} else {
		// none was tried: the first account the model has, resting
		entry.Provider, entry.Upstream = targets[0].Provider.ID(), targets[0].Model
		if len(resting) > 0 {
			r := resting[0]
			entry.Provider, entry.Upstream, entry.Account, entry.AccountID = r.Provider, r.Model, r.Account, r.AccountID
		}
	}
	if freeAt.IsZero() {
		freeAt = soonest
	}
	outOf := last == nil || last.status == http.StatusTooManyRequests || last.status == http.StatusPaymentRequired ||
		last.kind == pool.FailQuota || last.kind == pool.FailCredit || last.kind == pool.FailRate
	if outOf && !freeAt.IsZero() && time.Until(freeAt) > farWait {
		// Out of allowance for longer than an agent should wait: the turn
		// ends now, and the session waits for allowance (allowance.go).
		msg := allowanceMessage(entry.Model, freeAt, resting)
		entry.Status, entry.Reason = http.StatusTooManyRequests, msg
		g.holds.set(Hold{Session: in.logSession(), Model: entry.Model, At: pool.Now(), Until: freeAt, Message: msg, Resting: resting})
		writeAllowance(w, in.format, msg, freeAt)
		return
	}
	if who := signInsEnded(resting); (last == nil || last.kind == pool.FailAuth) && len(who) > 0 {
		// Every account of it needs its sign-in made again: waiting will
		// not help.
		entry.Status, entry.Reason = http.StatusBadRequest, signInEndedText(who)
		writeSignInEnded(w, in.format, who)
		return
	}
	if last == nil && ownLoginOut(targets) {
		// No account at all, but this machine's own login for it is kept
		// out of the pool: retrying will not help, adding it will.
		msg := "no account in the pool serves this model. " + OwnLoginOut
		entry.Status, entry.Reason = http.StatusServiceUnavailable, OwnLoginOut
		w.Header().Set("X-Should-Retry", "false")
		writeError(w, in.format, http.StatusServiceUnavailable, "api_error", msg)
		return
	}
	if last == nil && noAccount(targets) {
		// No account at all, and no own login kept out: retrying will
		// not help, adding one will.
		entry.Status, entry.Reason = http.StatusServiceUnavailable, NoAccount
		w.Header().Set("X-Should-Retry", "false")
		writeError(w, in.format, http.StatusServiceUnavailable, "api_error", NoAccount)
		return
	}
	if last == nil {
		msg := "every account for this model is resting"
		if t := restingText(resting); t != "" {
			msg += " (" + t + ")"
		}
		if !freeAt.IsZero() {
			msg += fmt.Sprintf("; the first is free again at %s", clock(freeAt))
			w.Header().Set("Retry-After", fmt.Sprint(int(time.Until(freeAt).Seconds())+1))
		}
		entry.Status, entry.Reason = http.StatusTooManyRequests, msg
		writeError(w, in.format, http.StatusTooManyRequests, "rate_limit_error", msg)
		return
	}
	status := last.status
	if status < 400 {
		status = http.StatusBadGateway
	}
	if status == http.StatusTooManyRequests && !freeAt.IsZero() && time.Until(freeAt) > 0 {
		// the last refusal carries the reset known (magpie 4da183f3)
		w.Header().Set("Retry-After", fmt.Sprint(int(time.Until(freeAt).Seconds())+1))
	}
	entry.Status, entry.Reason = status, last.msg
	writeError(w, in.format, status, errType(status), last.msg)
}

// signInsEnded are the accounts whose refused sign-in is all that keeps a
// request from being served; none when one rests for another reason.
func signInsEnded(resting []Resting) []string {
	var who []string
	for _, r := range resting {
		if r.Why != RestSignIn {
			return nil
		}
		if !slices.Contains(who, r.Account) {
			who = append(who, r.Account)
		}
	}
	return who
}

func signInEndedText(who []string) string {
	return "The sign-in of " + strings.Join(who, ", ") + " in the pool ended. Sign in again on the Quotas page."
}

// writeSignInEnded refuses a request for sign-ins that ended, as a 400: a
// 401 has Claude Code and Codex speak of their own sign-in, which is not
// the one meant, and a 429 has them ask again and again.
func writeSignInEnded(w http.ResponseWriter, f providers.Format, who []string) {
	w.Header().Set("X-Should-Retry", "false")
	writeError(w, f, http.StatusBadRequest, "invalid_request_error", signInEndedText(who))
}

// caller is what the Claude bridge is told of a request: its session, for
// claudebridge.Bridge.Drop, and how to list it as queued (Status.Queued)
// while it waits in line for a Claude Code process, as long as the agent
// waits.
func (g *Gateway) caller(in *inbound, t Target) claudebridge.Caller {
	return claudebridge.Caller{Session: in.logSession(), Queued: func() func() {
		since := time.Now()
		key := g.queued.add(in.logSession(), t.Provider.ID(), t.Model, since)
		g.log.Info("queued for a Claude Code process", "session", in.logSession(), "target", t)
		return func() {
			g.queued.remove(key)
			in.waited += time.Since(since)
		}
	}}
}

// canonicalModel is the one spelling the logs use for a model asked for:
// provider/model. A bare model that one provider alone serves (Claude
// Code asking its own claude-opus-5-5 of the claude provider) is that
// provider's; a group, an alias or a model several providers serve stays
// as asked. A 1M suffix is kept.
func canonicalModel(model string, targets []Target) string {
	if strings.Contains(model, "/") || len(targets) == 0 {
		return model
	}
	bare := strings.TrimSuffix(model, "[1m]")
	pid := targets[0].Provider.ID()
	for _, t := range targets {
		if t.Provider.ID() != pid || t.Model != bare || t.fallback {
			return model
		}
	}
	return pid + "/" + model
}

// pausedText is the refusal for a request every account of which is
// paused: what was asked, the accounts, and where to resume one.
func pausedText(asked string, paused []string) string {
	what := "this model"
	if strings.HasPrefix(asked, "group/") {
		what = asked
	}
	return "every account for " + what + " is paused (" + strings.Join(paused, ", ") +
		"): Paddock sends it nowhere until one is resumed on the Quotas page"
}
