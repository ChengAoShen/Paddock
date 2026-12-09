package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/pool"
)

// The flow (GET /paddock/flow): the requests routed lately, counted by
// the path each took (who asked → the model or group asked → the model
// and account that answered, or refused), by minute, for the Routing
// page's flow over the last 5 minutes, hour and today. The routing log
// keeps only the last requests; this keeps counts, a day of them.

// FlowEdge is the requests that took one path in a window.
type FlowEdge struct {
	Session      string `json:"session,omitempty"`       // the Paddock session that asked
	AgentSession string `json:"agent_session,omitempty"` // the agent's own id beside it
	Model        string `json:"model"`                   // what was asked
	Group        string `json:"group,omitempty"`
	Tier         string `json:"tier,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Upstream     string `json:"upstream,omitempty"`
	AccountID    string `json:"account_id,omitempty"`
	Account      string `json:"account,omitempty"` // its label
	Own          bool   `json:"own,omitempty"`
	// Refused: the account refused these requests and the next was tried
	// (a failover), Reason saying why; else they were answered, or failed
	// with Status when nothing could serve them.
	Refused      bool      `json:"refused,omitempty"`
	Status       int       `json:"status,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	Requests     int       `json:"requests"`
	Errors       int       `json:"errors,omitempty"`
	Canceled     int       `json:"canceled,omitempty"` // the agent gave up on them: not errors
	InputTokens  int64     `json:"input_tokens,omitempty"`
	OutputTokens int64     `json:"output_tokens,omitempty"`
	CostUSD      float64   `json:"cost_usd,omitempty"`
	Last         time.Time `json:"last"`
}

func (e FlowEdge) key() string {
	return strings.Join([]string{e.Session, e.Model, e.Group, e.Tier, e.Provider, e.Upstream, e.AccountID,
		fmt.Sprint(e.Refused), e.Reason, fmt.Sprint(e.Own)}, "\x00")
}

func (e *FlowEdge) add(o FlowEdge) {
	e.Requests += o.Requests
	e.Errors += o.Errors
	e.Canceled += o.Canceled
	e.InputTokens += o.InputTokens
	e.OutputTokens += o.OutputTokens
	e.CostUSD += o.CostUSD
	if o.Last.After(e.Last) {
		e.Last = o.Last
	}
	if o.Status != 0 {
		e.Status = o.Status
	}
	if o.AgentSession != "" {
		e.AgentSession = o.AgentSession
	}
}

// flowRefusal is an account that refused a request, which went on.
type flowRefusal struct {
	Provider, Upstream, AccountID, Account string
	Status                                 int
	Reason                                 string
}

// refusalWhy is a refusal in a few words.
func refusalWhy(e *attemptErr) string {
	switch {
	case e.kind == pool.FailQuota || e.kind == pool.FailCredit:
		return "used up"
	case e.status == http.StatusTooManyRequests:
		return "rate limited"
	case e.status == http.StatusNotFound:
		return "lacks the model"
	case e.status == http.StatusUnauthorized || e.status == http.StatusForbidden:
		return "sign-in refused"
	case e.status >= 500:
		return fmt.Sprintf("error %d", e.status)
	}
	return fmt.Sprintf("refused %d", e.status)
}

// flowKeep is how long minutes are kept: a day and a bit, for "today".
const flowKeep = 25 * time.Hour

// flowMaxEdges bounds a window's edges (the busiest kept).
const flowMaxEdges = 400

type flowLog struct {
	mu   sync.Mutex
	mins map[int64]map[string]*FlowEdge // by the minute (Unix minutes)
}

// add counts a routed request: its path, and the accounts that refused it.
func (f *flowLog) add(e RouteEntry, refused []flowRefusal) {
	at := e.Time
	if at.IsZero() {
		at = pool.Now()
	}
	base := FlowEdge{Session: e.Session, AgentSession: e.AgentSession, Model: e.Model, Group: e.Group, Tier: e.Tier, Last: at}
	var edges []FlowEdge
	for _, r := range refused {
		x := base
		x.Provider, x.Upstream, x.AccountID, x.Account, x.Refused, x.Status, x.Reason, x.Requests = r.Provider, r.Upstream, r.AccountID, r.Account, true, r.Status, r.Reason, 1
		edges = append(edges, x)
	}
	x := base
	x.Provider, x.Upstream, x.AccountID, x.Account, x.Own, x.Requests = e.Provider, e.Upstream, e.AccountID, e.Account, e.Own, 1
	x.InputTokens, x.OutputTokens, x.CostUSD = int64(e.InputTokens), int64(e.OutputTokens), e.CostUSD
	switch {
	case e.Canceled:
		x.Canceled, x.Status, x.Reason = 1, e.Status, "cancelled"
	case e.Status >= 400:
		x.Errors, x.Status = 1, e.Status
	}
	edges = append(edges, x)
	f.addEdges(at, edges)
}

func (f *flowLog) addEdges(at time.Time, edges []FlowEdge) {
	min := at.Unix() / 60
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mins == nil {
		f.mins = map[int64]map[string]*FlowEdge{}
	}
	m := f.mins[min]
	if m == nil {
		m = map[string]*FlowEdge{}
		f.mins[min] = m
		cut := at.Add(-flowKeep).Unix() / 60
		for k := range f.mins {
			if k < cut {
				delete(f.mins, k)
			}
		}
	}
	for _, e := range edges {
		if cur, ok := m[e.key()]; ok {
			cur.add(e)
		} else {
			c := e
			m[e.key()] = &c
		}
	}
}

// since is the edges counted from t on, busiest first.
func (f *flowLog) since(t time.Time) []FlowEdge {
	from := t.Unix() / 60
	f.mu.Lock()
	sum := map[string]*FlowEdge{}
	for k, m := range f.mins {
		if k < from {
			continue
		}
		for key, e := range m {
			if cur, ok := sum[key]; ok {
				cur.add(*e)
			} else {
				c := *e
				sum[key] = &c
			}
		}
	}
	f.mu.Unlock()
	out := make([]FlowEdge, 0, len(sum))
	for _, e := range sum {
		out = append(out, *e)
	}
	slices.SortFunc(out, func(a, b FlowEdge) int {
		if a.Requests != b.Requests {
			return b.Requests - a.Requests
		}
		return strings.Compare(a.key(), b.key())
	})
	if len(out) > flowMaxEdges {
		out = out[:flowMaxEdges]
	}
	return out
}

// Flow is GET /paddock/flow: the edges of each window ("5m", "1h", "today").
type Flow struct {
	Now     time.Time             `json:"now"`
	Windows map[string][]FlowEdge `json:"windows"`
}

// FlowNow is the flow of each window, now.
func (g *Gateway) FlowNow() Flow {
	now := pool.Now()
	y, m, d := now.Local().Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	return Flow{Now: now, Windows: map[string][]FlowEdge{
		"5m":    g.flow.since(now.Add(-5 * time.Minute)),
		"1h":    g.flow.since(now.Add(-time.Hour)),
		"today": g.flow.since(midnight),
	}}
}

func (g *Gateway) flowHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(g.FlowNow())
}
