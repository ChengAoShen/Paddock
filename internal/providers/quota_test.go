package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// keyProvider builds a preset provider whose endpoints point at a fake.
func keyProvider(t *testing.T, preset, base string) *KeyProvider {
	t.Helper()
	p, err := NewKeyProvider(config.Provider{ID: preset, Preset: preset, Keys: []string{"sk-test-key-123456"},
		Endpoints: map[string]string{"chat": base + "/v1", "anthropic": base + "/anthropic"}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMiniMaxQuota(t *testing.T) {
	end := time.Now().Add(2 * time.Hour).UnixMilli()
	start := end - 5*3600*1000
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/token_plan/remains" || r.Header.Get("Authorization") != "Bearer sk-test-key-123456" {
			t.Errorf("request %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		fmt.Fprintf(w, `{"model_remains":[
			{"model_name":"general","start_time":%d,"end_time":%d,"current_interval_remaining_percent":72,"current_interval_status":1,
			 "weekly_start_time":0,"weekly_end_time":%d,"current_weekly_remaining_percent":90,"current_weekly_status":1},
			{"model_name":"video","current_interval_remaining_percent":0,"current_interval_status":2}],
			"base_resp":{"status_code":0,"status_msg":"success"}}`, start, end, end+86400000)
	}))
	defer up.Close()
	p := keyProvider(t, "minimax", up.URL)
	if err := p.PollUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	snap := p.accts[0].State.Snapshot()
	iv, wk := snap.Windows["interval"], snap.Windows["weekly"]
	if iv.UsedPercent != 28 || iv.Kind != pool.Kind5h || iv.Minutes != 300 || iv.ResetAt.UnixMilli() != end {
		t.Fatalf("interval %+v", iv)
	}
	if wk.UsedPercent != 10 || wk.Kind != pool.KindWeek {
		t.Fatalf("weekly %+v", wk)
	}
	if len(snap.Windows) != 2 {
		t.Fatalf("video bucket counted: %+v", snap.Windows)
	}
}

func TestMiniMaxRefusedKey(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"base_resp":{"status_code":1004,"status_msg":"invalid api key"}}`)
	}))
	defer up.Close()
	p := keyProvider(t, "minimax", up.URL)
	if err := p.PollUsage(context.Background()); err == nil || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("err %v", err)
	}
	if p.accts[0].State.Snapshot().QuotaError == "" {
		t.Fatal("quota error not kept")
	}
}

func TestDeepSeekBalance(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/balance" {
			t.Errorf("path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"110.50","granted_balance":"10.00","topped_up_balance":"100.50"}]}`)
	}))
	defer up.Close()
	p := keyProvider(t, "deepseek", up.URL)
	if err := p.PollUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	w := p.accts[0].State.Snapshot().Windows["balance"]
	if w.Kind != pool.KindBalance || w.Balance != 110.5 || w.Currency != "CNY" || w.UsedPercent != 0 {
		t.Fatalf("balance %+v", w)
	}
}

func TestSiliconFlowBalanceAndRetirement(t *testing.T) {
	var gone atomic.Bool
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/user/info" {
			t.Errorf("path %s", r.URL.Path)
		}
		if gone.Load() {
			w.WriteHeader(http.StatusGone)
			fmt.Fprint(w, `{"code":20092,"message":"This endpoint is deprecated","data":null}`)
			return
		}
		fmt.Fprint(w, `{"code":20000,"data":{"totalBalance":"0"}}`)
	}))
	defer up.Close()
	p := keyProvider(t, "siliconflow", up.URL)
	if err := p.PollUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w := p.accts[0].State.Snapshot().Windows["balance"]; w.UsedPercent != 100 || w.Balance != 0 {
		t.Fatalf("empty balance should read spent: %+v", w)
	}
	gone.Store(true)
	if err := p.PollUsage(context.Background()); err == nil {
		t.Fatal("retired query not reported")
	}
	n := calls.Load()
	_ = p.PollUsage(context.Background())
	if calls.Load() != n {
		t.Fatal("retired query asked again")
	}
}

func TestCopilotQuota(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token gho_test" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, `{"copilot_plan":"individual_pro","quota_reset_date_utc":"2027-01-01T00:00:00Z","quota_snapshots":{
			"premium_interactions":{"entitlement":"1500","quota_remaining":1200,"unlimited":false},
			"chat":{"unlimited":true},"completions":{"entitlement":100,"quota_remaining":0}}}`)
	}))
	defer up.Close()
	was := CopilotUserURL
	CopilotUserURL = up.URL
	defer func() { CopilotUserURL = was }()
	p, err := NewCopilotProvider(config.Provider{ID: "copilot", Keys: []string{"gho_test"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.PollUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	snap := p.accts[0].State.Snapshot()
	w, ok := snap.Windows["premium_interactions"]
	if !ok || w.UsedPercent != 20 || w.Used != 300 || w.Limit != 1500 || w.Kind != pool.KindMonth || w.ResetAt.Year() != 2027 {
		t.Fatalf("premium %+v", w)
	}
	if len(snap.Windows) != 1 || p.accts[0].Plan() != "individual_pro" {
		t.Fatalf("windows %+v plan %q", snap.Windows, p.accts[0].Plan())
	}
}

func TestProviderProxy(t *testing.T) {
	var proxied atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Store(r.URL.String()) // a proxy sees the absolute URL
		fmt.Fprint(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"5"}]}`)
	}))
	defer proxy.Close()
	p, err := NewKeyProvider(config.Provider{ID: "ds", Preset: "deepseek", Keys: []string{"sk-test-key-123456"},
		Endpoints: map[string]string{"chat": "http://deepseek.invalid/v1"}, Proxy: proxy.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.PollUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := proxied.Load().(string); got != "http://deepseek.invalid/user/balance" {
		t.Fatalf("proxy saw %q", got)
	}
	if ClientOf(p) == HTTPClient {
		t.Fatal("provider with a proxy uses the shared client")
	}
	if _, err := ClientFor("ftp://x"); err == nil {
		t.Fatal("bad scheme accepted")
	}
	if c, _ := ClientFor("direct"); c.Transport.(*uploadSplit).transport().Proxy != nil {
		t.Fatal("direct still proxies")
	}
}
