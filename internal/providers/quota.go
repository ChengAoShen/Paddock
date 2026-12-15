package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"paddock/internal/pool"
)

// Quota and balance queries: the vendors that say over an API how much of
// a plan or prepaid balance is left (docs/QUOTAS.md). The gateway polls
// them with the account's own key, as Codex's wham/usage is polled.

// quotaSource is one vendor's query: where to ask and how to read it.
type quotaSource struct {
	url  string
	read func(status int, body []byte) (map[string]pool.Window, error)
}

// errRetired marks a query the vendor has withdrawn: it is not asked again.
var errRetired = errors.New("the vendor retired this query")

// quotaFor picks the query for a preset, by its endpoint's host.
func quotaFor(preset string, eps map[Format]string) quotaSource {
	var base string
	for _, f := range []Format{Chat, Anthropic, Responses} {
		if u := eps[f]; u != "" {
			base = u
			break
		}
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return quotaSource{}
	}
	origin := u.Scheme + "://" + u.Host
	switch preset {
	case "minimax":
		return quotaSource{origin + "/v1/token_plan/remains", readMiniMax}
	case "deepseek":
		return quotaSource{origin + "/user/balance", readDeepSeek}
	case "siliconflow":
		cur := "CNY"
		if strings.HasSuffix(u.Host, ".com") {
			cur = "USD"
		}
		return quotaSource{origin + "/v1/user/info", readSiliconFlow(cur)}
	}
	return quotaSource{}
}

// PollUsage asks the vendor what is left on each key, where it can say.
func (p *KeyProvider) PollUsage(ctx context.Context) error {
	if p.quota.url == "" {
		return nil
	}
	var lastErr error
	for _, a := range p.accts {
		if err := p.pollAccount(ctx, a); err != nil {
			lastErr = err
			if errors.Is(err, errRetired) {
				return err
			}
		}
	}
	return lastErr
}

// PollAccountUsage asks the vendor what is left on key id alone.
func (p *KeyProvider) PollAccountUsage(ctx context.Context, id string) error {
	if p.quota.url == "" {
		return nil
	}
	return pollOneOf(ctx, p.accts, id, p.pollAccount)
}

func (p *KeyProvider) pollAccount(ctx context.Context, a *Account) error {
	ws, err := p.pollOne(ctx, a)
	if err != nil {
		a.State.QuotaFailed(err.Error())
		if errors.Is(err, errRetired) {
			p.quota = quotaSource{}
		}
		return err
	}
	for name, w := range ws {
		a.State.SetWindow(name, w)
	}
	return nil
}

func (p *KeyProvider) pollOne(ctx context.Context, a *Account) (map[string]pool.Window, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.quota.url, nil)
	if err != nil {
		return nil, err
	}
	if err := a.Auth.Apply(ctx, req.Header); err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return p.quota.read(resp.StatusCode, b)
}

// number reads a JSON number or a string of one.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func balanceWindow(amount float64, currency string) pool.Window {
	w := pool.Window{Kind: pool.KindBalance, Balance: amount, Currency: currency}
	if amount <= 0 {
		w.UsedPercent = 100
	}
	return w
}

// readMiniMax reads MiniMax's /v1/token_plan/remains. Each bucket has a
// rolling interval and a week, told as what remains; "general" is what
// the models draw on (others, video and image, are metered apart). Status
// 3 is unlimited, 2 used up; MiniMax answers 200 to a refused key with
// the reason in base_resp. Times are seconds or milliseconds.
//
//	{"model_remains":[{"model_name":"general","start_time":…,"end_time":…,
//	  "current_interval_remaining_percent":72,"current_interval_status":1,
//	  "weekly_start_time":…,"weekly_end_time":…,
//	  "current_weekly_remaining_percent":90,"current_weekly_status":1}],
//	 "base_resp":{"status_code":0,"status_msg":"success"}}
func readMiniMax(status int, b []byte) (map[string]pool.Window, error) {
	if status != http.StatusOK {
		return nil, fmt.Errorf("minimax quota: HTTP %d", status)
	}
	type bucket struct {
		Model      string   `json:"model_name"`
		Start      int64    `json:"start_time"`
		End        int64    `json:"end_time"`
		Left       *float64 `json:"current_interval_remaining_percent"`
		Status     int      `json:"current_interval_status"`
		WeekStart  int64    `json:"weekly_start_time"`
		WeekEnd    int64    `json:"weekly_end_time"`
		WeekLeft   *float64 `json:"current_weekly_remaining_percent"`
		WeekStatus int      `json:"current_weekly_status"`
	}
	var r struct {
		Remains []bucket `json:"model_remains"`
		Base    *struct {
			Code int    `json:"status_code"`
			Msg  string `json:"status_msg"`
		} `json:"base_resp"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Base == nil {
		return nil, fmt.Errorf("minimax quota: no plan in the reply")
	}
	if r.Base.Code != 0 {
		return nil, fmt.Errorf("minimax quota: %s (%d)", r.Base.Msg, r.Base.Code)
	}
	at := func(n int64) time.Time {
		if n < 1e12 {
			return time.Unix(n, 0)
		}
		return time.UnixMilli(n)
	}
	out := map[string]pool.Window{}
	for _, k := range r.Remains {
		if !strings.EqualFold(strings.TrimSpace(k.Model), "general") {
			continue
		}
		for _, x := range []struct {
			name       string
			left       *float64
			status     int
			start, end int64
			week       bool
		}{{"interval", k.Left, k.Status, k.Start, k.End, false}, {"weekly", k.WeekLeft, k.WeekStatus, k.WeekStart, k.WeekEnd, true}} {
			if x.status == 3 || (x.left == nil && x.status != 2) {
				continue // unlimited, or nothing said
			}
			w := pool.Window{UsedPercent: 100}
			if x.status != 2 {
				w.UsedPercent = max(0, min(100, 100-*x.left))
			}
			if x.start > 0 && x.end > x.start {
				w.Minutes = int(at(x.end).Sub(at(x.start)).Minutes())
			} else if x.week {
				w.Minutes = 7 * 24 * 60
			}
			if x.end > 0 {
				w.ResetAt = at(x.end)
			}
			w.Kind = pool.KindOf(w.Minutes)
			if x.week {
				w.Kind = pool.KindWeek
			}
			out[x.name] = w
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("minimax quota: no general bucket in the reply")
	}
	return out, nil
}

// readDeepSeek reads DeepSeek's /user/balance:
//
//	{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"110.00",…}]}
func readDeepSeek(status int, b []byte) (map[string]pool.Window, error) {
	if status != http.StatusOK {
		return nil, fmt.Errorf("deepseek balance: HTTP %d", status)
	}
	var r struct {
		Available *bool `json:"is_available"`
		Infos     []struct {
			Currency string `json:"currency"`
			Total    any    `json:"total_balance"`
		} `json:"balance_infos"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	out := map[string]pool.Window{}
	for _, in := range r.Infos {
		v, ok := number(in.Total)
		if !ok {
			continue
		}
		w := balanceWindow(v, strings.ToUpper(in.Currency))
		if r.Available != nil && !*r.Available {
			w.UsedPercent = 100
		}
		name := "balance"
		if len(out) > 0 {
			name += "_" + strings.ToLower(in.Currency)
		}
		out[name] = w
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("deepseek balance: no balance in the reply")
	}
	return out, nil
}

// readSiliconFlow reads SiliconFlow's /v1/user/info:
//
//	{"code":20000,"data":{"totalBalance":"88.88",…}}
//
// SiliconFlow has announced its retirement (HTTP 410, code 20092); then the
// query is dropped and the console is where the balance is read.
func readSiliconFlow(currency string) func(int, []byte) (map[string]pool.Window, error) {
	return func(status int, b []byte) (map[string]pool.Window, error) {
		var r struct {
			Code int `json:"code"`
			Data *struct {
				Total any `json:"totalBalance"`
			} `json:"data"`
		}
		_ = json.Unmarshal(b, &r)
		if status == http.StatusGone || r.Code == 20092 {
			return nil, fmt.Errorf("siliconflow balance: %w; see the console", errRetired)
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("siliconflow balance: HTTP %d", status)
		}
		if r.Data == nil {
			return nil, fmt.Errorf("siliconflow balance: no balance in the reply")
		}
		v, ok := number(r.Data.Total)
		if !ok {
			return nil, fmt.Errorf("siliconflow balance: no balance in the reply")
		}
		return map[string]pool.Window{"balance": balanceWindow(v, currency)}, nil
	}
}

// ---- Copilot ----

// CopilotUserURL is where Copilot tells a GitHub account's plan and
// monthly allowances (AI credits, premium requests).
var CopilotUserURL = "https://api.github.com/copilot_internal/user"

// PollUsage reads each account's monthly allowances.
func (p *CopilotProvider) PollUsage(ctx context.Context) error {
	var lastErr error
	for _, a := range p.accts {
		if err := p.pollOne(ctx, a); err != nil {
			a.State.QuotaFailed(err.Error())
			lastErr = err
		}
	}
	return lastErr
}

// PollAccountUsage reads account id's monthly allowances alone.
func (p *CopilotProvider) PollAccountUsage(ctx context.Context, id string) error {
	return pollOneOf(ctx, p.Accounts(), id, func(ctx context.Context, a *Account) error {
		err := p.pollOne(ctx, a)
		if err != nil {
			a.State.QuotaFailed(err.Error())
		}
		return err
	})
}

// pollOneOf reads the usage of accts' account id with read; an id not
// among them is no error (the account left meanwhile).
func pollOneOf(ctx context.Context, accts []*Account, id string, read func(context.Context, *Account) error) error {
	for _, a := range accts {
		if a.ID == id {
			return read(ctx, a)
		}
	}
	return nil
}

// copilotNum is a JSON number or a string of one; absent is unknown.
type copilotNum struct {
	n  float64
	ok bool
}

func (c *copilotNum) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		*c = copilotNum{n, true}
	}
	return nil
}

// pollOne reads /copilot_internal/user's quota_snapshots: each allowance
// (premium_interactions, chat, AI credits…) has an entitlement and what
// remains, or a percent remaining, renewing on quota_reset_date_utc.
// Completions never stop chat and unlimited ones say nothing; both are
// left out.
func (p *CopilotProvider) pollOne(ctx context.Context, a *Account) error {
	auth := a.Auth.(*copilotAuth)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, CopilotUserURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+auth.gh)
	req.Header.Set("Accept", "application/json")
	copilotEditorHeaders(req.Header)
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("copilot usage: HTTP %d", resp.StatusCode)
	}
	var data struct {
		Plan      string `json:"copilot_plan"`
		Reset     string `json:"quota_reset_date_utc"`
		ResetDay  string `json:"quota_reset_date"`
		Snapshots map[string]struct {
			Unlimited   bool       `json:"unlimited"`
			Entitlement copilotNum `json:"entitlement"`
			Remaining   copilotNum `json:"quota_remaining"`
			Percent     *float64   `json:"percent_remaining"`
		} `json:"quota_snapshots"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return err
	}
	var reset time.Time
	if t, err := time.Parse(time.RFC3339, data.Reset); err == nil {
		reset = t
	} else if t, err := time.Parse("2006-01-02", data.ResetDay); err == nil {
		reset = t
	}
	for name, q := range data.Snapshots {
		if q.Unlimited || name == "completions" {
			continue
		}
		w := pool.Window{Kind: pool.KindMonth, ResetAt: reset}
		switch {
		case q.Entitlement.ok && q.Entitlement.n <= 0:
			continue
		case q.Entitlement.ok && q.Remaining.ok:
			w.Limit = q.Entitlement.n
			w.Used = max(0, q.Entitlement.n-q.Remaining.n)
			w.UsedPercent = min(100, 100*w.Used/w.Limit)
		case q.Percent != nil:
			w.UsedPercent = min(100, max(0, 100-*q.Percent))
		default:
			continue
		}
		a.State.SetWindow(name, w)
	}
	if data.Plan != "" {
		a.SetPlan(data.Plan)
	}
	return nil
}
