package gateway

// When no account can serve a model until much later (every account of it
// used up, or resting for hours), the agent is told so in the words it
// stops on, and Paddock remembers that the session waits for allowance.
//
// An agent told a plain 429 with a Retry-After hours away waits it out:
// Codex reads a 429 it has no type for as a rate limit and sleeps the
// whole Retry-After with nothing in flight, so the conversation showed
// "working" for hours (reproduced on codex-cli 0.172 through this
// gateway). The same refusal is therefore said, past farWait, as
//   - every format: X-Should-Retry: false, which the Anthropic and OpenAI
//     SDKs (Claude Code's among them) read before the status;
//   - Responses: error type usage_limit_reached with resets_at, which
//     Codex never retries, and the words in x-codex-promo-message;
//   - Chat: code insufficient_quota;
//   - Gemini: a google.rpc.RetryInfo with the wait.
// (After Magpie's far_reset.go, where the same fault was found.)
//
// The session's hold (GET /paddock/holds/{session}) says until when and
// who rests why; agentd reads it when a turn ends in an error, ends the
// turn there and goes on by itself at that time.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/pool"
	"paddock/internal/providers"
)

// farWait is the longest wait a 429 is a moment's rate limit for; past it
// the allowance is out and the turn ends.
const farWait = 5 * time.Minute

// Resting is one account that cannot serve a model now: why and until
// when (zero: not known).
type Resting struct {
	Provider  string    `json:"provider"`
	AccountID string    `json:"account_id"`
	Account   string    `json:"account"`
	Model     string    `json:"model,omitempty"`
	Why       string    `json:"why"` // used_up, rate_limited, sign_in, error, refused
	Until     time.Time `json:"until,omitzero"`
	// NoCredits: used up, and its vendor said it has no credits to go on
	// with past the window (a ChatGPT account's, pool.Credits).
	NoCredits bool `json:"no_credits,omitempty"`
}

// Rest reasons, as Resting.Why says them.
const (
	RestUsedUp  = "used_up"      // a plan window or the credit is spent
	RestRate    = "rate_limited" // too many requests for now
	RestSignIn  = "sign_in"      // the sign-in was refused
	RestError   = "error"        // the vendor failed
	RestRefused = "refused"      // refused this request otherwise
)

func restWhy(f pool.Failure) string {
	switch f {
	case pool.FailQuota, pool.FailCredit:
		return RestUsedUp
	case pool.FailRate:
		return RestRate
	case pool.FailAuth:
		return RestSignIn
	case pool.FailServer:
		return RestError
	}
	return RestRefused
}

// restingFor lists the accounts of targets that cannot serve now, and the
// soonest time one of them can again (zero: one can now, or none says).
// An account is listed once for each cause, under the first target it
// serves.
func (g *Gateway) restingFor(targets []Target) ([]Resting, time.Time) {
	now := pool.Now()
	var out []Resting
	var soonest time.Time
	free := false
	seen := map[string]bool{}
	for _, t := range targets {
		for _, a := range t.Provider.Accounts() {
			r := Resting{Provider: t.Provider.ID(), AccountID: a.ID, Account: a.Label, Model: t.Model}
			until, f := a.State.RestFor(t.Model)
			if f != pool.FailNone {
				r.Why, r.Until = restWhy(f), until
			}
			if spent, sp := a.State.Spent(t.Model); spent {
				r.Why = RestUsedUp
				if c, told := a.State.Credits(); told && !c.On {
					r.NoCredits = true
				}
				if sp.After(r.Until) {
					r.Until = sp
				}
			}
			if r.Why == "" {
				free = true
				continue
			}
			// once per account and cause: a rest holds the account for
			// every model of it, a model family's window for that family
			key := r.Provider + "/" + r.AccountID + "/" + r.Why + "/" + r.Until.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, r)
			if !r.Until.IsZero() && r.Until.After(now) && (soonest.IsZero() || r.Until.Before(soonest)) {
				soonest = r.Until
			}
		}
	}
	if free {
		soonest = time.Time{}
	}
	return out, soonest
}

// restingText says who rests, why and until when, in a line:
// "claude …ke-1: used up until 23:05; codex a@x: rate limited until 21:10".
func restingText(rs []Resting) string {
	var parts []string
	for _, r := range rs {
		s := r.Provider + " " + r.Account + ": " + strings.ReplaceAll(r.Why, "_", " ")
		if r.NoCredits {
			s += ", no credits left"
		}
		if !r.Until.IsZero() {
			s += " until " + clock(r.Until)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

// clock is a time as a person reads it: 15:04 today, else Jan 2 15:04.
func clock(t time.Time) string {
	t = t.Local()
	now := pool.Now().Local()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

// Hold is a session waiting for allowance: nothing could serve Model
// before Until.
type Hold struct {
	Session string    `json:"session"`
	Model   string    `json:"model"`
	At      time.Time `json:"at"`
	Until   time.Time `json:"until"`
	Message string    `json:"message"`
	Resting []Resting `json:"resting,omitempty"`
}

type holds struct {
	mu sync.Mutex
	m  map[string]Hold
}

func (h *holds) set(x Hold) {
	if x.Session == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[string]Hold{}
	}
	now := pool.Now()
	for k, v := range h.m {
		if now.After(v.Until.Add(time.Hour)) {
			delete(h.m, k)
		}
	}
	h.m[x.Session] = x
}

func (h *holds) clear(session string) {
	if session == "" {
		return
	}
	h.mu.Lock()
	delete(h.m, session)
	h.mu.Unlock()
}

func (h *holds) get(session string) (Hold, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	x, ok := h.m[session]
	return x, ok
}

func (h *holds) all() []Hold {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Hold, 0, len(h.m))
	now := pool.Now()
	for _, x := range h.m {
		if x.Until.After(now) {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b Hold) int { return strings.Compare(a.Session, b.Session) })
	return out
}

// HoldOf is the session's hold, if it waits for allowance.
func (g *Gateway) HoldOf(session string) (Hold, bool) { return g.holds.get(session) }

// holdsHandler is GET /paddock/holds (every one) and
// GET /paddock/holds/{session} (404 when the session waits for nothing).
func (g *Gateway) holdsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s := r.PathValue("session"); s != "" {
		x, ok := g.holds.get(s)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "no hold"})
			return
		}
		_ = json.NewEncoder(w).Encode(x)
		return
	}
	_ = json.NewEncoder(w).Encode(g.holds.all())
}

// allowanceMessage is what the agent is told when nothing serves model
// before until.
func allowanceMessage(model string, until time.Time, rs []Resting) string {
	msg := fmt.Sprintf("Out of allowance for %s: no account can serve it", model)
	if !until.IsZero() {
		msg += " before " + clock(until)
	}
	if t := restingText(rs); t != "" {
		msg += " (" + t + ")"
	}
	return msg + ". Paddock goes on with the conversation when the allowance is back."
}

// writeAllowance answers a request nothing can serve before until (past
// farWait) in the words f's agents end the turn on, not wait.
func writeAllowance(w http.ResponseWriter, f providers.Format, msg string, until time.Time) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Should-Retry", "false")
	wait := time.Until(until)
	secs := int64(wait.Seconds()) + 1
	if !until.IsZero() && wait > 0 {
		h.Set("Retry-After", strconv.FormatInt(secs, 10))
	}
	var body any
	switch f {
	case providers.Anthropic:
		body = map[string]any{"type": "error", "error": map[string]string{"type": "rate_limit_error", "message": msg}}
	case providers.Responses:
		e := map[string]any{"type": "usage_limit_reached", "message": msg, "code": "insufficient_quota"}
		if !until.IsZero() {
			e["resets_at"] = until.Unix()
			e["resets_in_seconds"] = max(secs, 0)
		}
		h.Set("X-Codex-Promo-Message", promoWords(msg))
		body = map[string]any{"error": e}
	case providers.Gemini:
		e := map[string]any{"code": http.StatusTooManyRequests, "message": msg, "status": "RESOURCE_EXHAUSTED"}
		if !until.IsZero() {
			e["details"] = []any{map[string]any{"@type": "type.googleapis.com/google.rpc.RetryInfo", "retryDelay": strconv.FormatInt(max(secs, 0), 10) + "s"}}
		}
		body = map[string]any{"error": e}
	default:
		body = map[string]any{"error": map[string]any{"type": "insufficient_quota", "message": msg, "code": "insufficient_quota"}}
	}
	w.WriteHeader(http.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(body)
}

// promoWords fits msg in a header: one line of printable ASCII, at most
// 600 bytes (Codex shows it after "You've hit your usage limit.").
func promoWords(msg string) string {
	var b strings.Builder
	for _, r := range msg {
		if r == '…' {
			b.WriteString("...")
			continue
		}
		if r < 0x20 || r > 0x7e {
			r = ' '
		}
		b.WriteRune(r)
		if b.Len() >= 600 {
			break
		}
	}
	// Codex goes on ", or try again at <time>": no full stop before it
	return strings.TrimRight(strings.TrimSpace(b.String()), ".")
}
