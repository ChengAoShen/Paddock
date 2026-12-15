package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"paddock/internal/pool"
)

// Usage of the programs' own accounts, where the vendor says how much is
// used and Orca reads it the same way (src/main/rate-limits/providers):
// Copilot CLI's own cached reading, Kimi Code's /usages and Gemini CLI's
// Code Assist quota. Each is read with the account's own sign-in, from its
// home, and asked with Paddock's own User-Agent, never another client's.
// Cursor's is not read: its CLI keeps the token in the system keychain,
// not the home, and its usage is the web dashboard's.

// homeUsage reads the windows of the account signed in at home (dir is
// the program's folder in it); own: home is the person's own.
type homeUsage func(ctx context.Context, c *http.Client, home, dir string, own bool) (map[string]pool.Window, error)

// UsageAgent is the User-Agent the usage readers send.
var UsageAgent = "Paddock"

func usageOf(h *ProgramHome) homeUsage {
	switch h.Program {
	case "copilot":
		return copilotUsage
	case "kimi":
		return kimiUsage
	case "gemini":
		return geminiUsage
	}
	return nil
}

// Reads reports whether the program's usage is read.
func (h *ProgramHome) Reads() bool { return usageOf(h) != nil }

// PollUsage reads each account's windows, where the program's vendor says.
func (p *HomeProvider) PollUsage(ctx context.Context) error {
	if p.usage == nil {
		return nil
	}
	var last error
	for _, a := range p.Accounts() {
		home := p.AccountHome(a.ID)
		ws, err := p.usage(ctx, p.client, home, p.h.Folder(home), p.OwnLogin(a.ID))
		if err != nil {
			a.State.QuotaFailed(err.Error())
			last = err
			continue
		}
		a.State.QuotaFailed("")
		for name, w := range ws {
			a.State.SetWindow(name, w)
		}
	}
	return last
}

func getJSON(ctx context.Context, c *http.Client, method, url, bearer string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", UsageAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncateStr(string(b), 200))
	}
	return json.Unmarshal(b, out)
}

const monthMinutes = 30 * 24 * 60

// ---- Copilot CLI: its own cached /copilot_internal/user reading ----

type copilotSnap struct {
	Entitlement      *float64 `json:"entitlement"`
	Remaining        *float64 `json:"remaining"`
	PercentRemaining *float64 `json:"percent_remaining"`
	Unlimited        bool     `json:"unlimited"`
	HasQuota         *bool    `json:"has_quota"`
}

type copilotUser struct {
	Login     string `json:"login"`
	ResetUTC  string `json:"quota_reset_date_utc"`
	Reset     string `json:"quota_reset_date"`
	Snapshots struct {
		Premium     *copilotSnap `json:"premium_interactions"`
		Chat        *copilotSnap `json:"chat"`
		Completions *copilotSnap `json:"completions"`
	} `json:"quota_snapshots"`
}

// copilotCaches are the files Copilot CLI keeps its last usage reading
// in for home: the home's own, and for the person's own home the system
// cache folder's.
func copilotCaches(home string, own bool) []string {
	out := []string{filepath.Join(home, "copilot-user-cache.json")}
	if !own {
		return out
	}
	h, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		out = append(out, filepath.Join(h, "Library", "Caches", "copilot", "copilot-user-cache.json"))
	case "windows":
		l := os.Getenv("LOCALAPPDATA")
		if l == "" {
			l = filepath.Join(h, "AppData", "Local")
		}
		out = append(out, filepath.Join(l, "copilot", "copilot-user-cache.json"))
	default:
		c := os.Getenv("XDG_CACHE_HOME")
		if c == "" {
			c = filepath.Join(h, ".cache")
		}
		out = append(out, filepath.Join(c, "copilot", "copilot-user-cache.json"))
	}
	return out
}

// copilotUsage reads the newest cached reading of the home's login, a
// week old at most and not past its reset (Orca's copilot-cli-config.ts):
// no token is read and nothing is asked over the network.
func copilotUsage(_ context.Context, _ *http.Client, home, dir string, own bool) (map[string]pool.Window, error) {
	login := strings.ToLower(copilotWho(dir))
	now := time.Now()
	var best *copilotUser
	var bestAt time.Time
	for _, f := range copilotCaches(home, own) {
		var c struct {
			Cache map[string]struct {
				Retrieved string      `json:"retrievedAt"`
				Response  copilotUser `json:"response"`
			} `json:"copilotUserCache"`
		}
		if !readJSON(f, &c) {
			continue
		}
		for _, e := range c.Cache {
			r := e.Response
			if r.Login == "" || login != "" && strings.ToLower(r.Login) != login {
				continue
			}
			at, err := time.Parse(time.RFC3339, e.Retrieved)
			if err != nil || now.Sub(at) > 7*24*time.Hour {
				continue
			}
			if reset := copilotReset(r); !reset.IsZero() && !reset.After(now) {
				continue
			}
			if best == nil || at.After(bestAt) {
				rr := r
				best, bestAt = &rr, at
			}
		}
		if best != nil {
			break
		}
	}
	if best == nil {
		return nil, errors.New("no recent usage reading of Copilot CLI's: it saves one as it runs")
	}
	return copilotWindows(*best), nil
}

func copilotReset(r copilotUser) time.Time {
	s := r.ResetUTC
	if s == "" {
		s = r.Reset
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t, _ = time.Parse("2006-01-02", s)
	}
	return t
}

func copilotUsed(s *copilotSnap) (float64, bool) {
	switch {
	case s == nil:
		return 0, false
	case s.Unlimited:
		if s.HasQuota != nil && !*s.HasQuota {
			return 100, true
		}
		return 0, true
	case s.Entitlement != nil && *s.Entitlement == 0:
		return 0, false // the plan has none of it
	case s.PercentRemaining != nil:
		return min(100, max(0, 100-*s.PercentRemaining)), true
	case s.Entitlement != nil && *s.Entitlement > 0 && s.Remaining != nil:
		return min(100, max(0, (*s.Entitlement-*s.Remaining) / *s.Entitlement * 100)), true
	}
	return 0, false
}

func copilotWindows(r copilotUser) map[string]pool.Window {
	reset := copilotReset(r)
	out := map[string]pool.Window{}
	for name, s := range map[string]*copilotSnap{"premium": r.Snapshots.Premium, "chat": r.Snapshots.Chat, "completions": r.Snapshots.Completions} {
		if used, ok := copilotUsed(s); ok {
			out[name] = pool.Window{Kind: pool.KindOf(monthMinutes), Minutes: monthMinutes, UsedPercent: used, ResetAt: reset}
		}
	}
	return out
}

// ---- Kimi Code: GET <base>/usages with its own token ----

// KimiUsageBase is Kimi Code's API (its config's managed provider may
// name another; Paddock reads the default only).
var KimiUsageBase = "https://api.kimi.com/coding/v1"

func kimiUsage(ctx context.Context, c *http.Client, _, dir string, _ bool) (map[string]pool.Window, error) {
	var cred struct {
		Access  string  `json:"access_token"`
		Expires float64 `json:"expires_at"`
	}
	if !readJSON(filepath.Join(dir, "credentials", "kimi-code.json"), &cred) || cred.Access == "" {
		return nil, errors.New("not signed in to Kimi Code")
	}
	// Kimi refreshes its own token as it runs; Paddock never does, nor
	// writes its file (Orca's kimi-fetcher.ts).
	if cred.Expires > 0 && time.Unix(int64(cred.Expires), 0).Before(time.Now().Add(5*time.Second)) {
		return nil, errors.New("Kimi Code's sign-in needs refreshing: run kimi once")
	}
	var u kimiUsages
	if err := getJSON(ctx, c, http.MethodGet, KimiUsageBase+"/usages", cred.Access, nil, &u); err != nil {
		return nil, fmt.Errorf("Kimi usage: %w", err)
	}
	ws := u.windows()
	if len(ws) == 0 {
		return nil, errors.New("Kimi's usage named no window")
	}
	return ws, nil
}

type kimiDetail struct {
	Limit     json.Number `json:"limit"`
	Remaining json.Number `json:"remaining"`
	Used      json.Number `json:"used"`
	ResetTime string      `json:"resetTime"`
	ResetAt   string      `json:"resetAt"`
}

type kimiUsages struct {
	Usage  *kimiDetail `json:"usage"`
	Limits []struct {
		Window struct {
			Duration json.Number `json:"duration"`
			TimeUnit string      `json:"timeUnit"`
		} `json:"window"`
		Detail *kimiDetail `json:"detail"`
	} `json:"limits"`
	Usages struct {
		Month *struct {
			Ratio json.Number `json:"used_ratio"`
			Reset string      `json:"reset_time"`
		} `json:"limit_month_total"`
	} `json:"usages"`
}

func num(n json.Number) (float64, bool) {
	if n == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(n), 64)
	return f, err == nil
}

func (d *kimiDetail) window(minutes int) (pool.Window, bool) {
	if d == nil {
		return pool.Window{}, false
	}
	limit, ok := num(d.Limit)
	if !ok || limit <= 0 {
		return pool.Window{}, false
	}
	used, ok := num(d.Used)
	if !ok {
		rem, ok2 := num(d.Remaining)
		if !ok2 {
			return pool.Window{}, false
		}
		used = limit - rem
	}
	reset := d.ResetTime
	if reset == "" {
		reset = d.ResetAt
	}
	r, _ := time.Parse(time.RFC3339, reset)
	return pool.Window{Kind: pool.KindOf(minutes), Minutes: minutes, UsedPercent: min(100, max(0, used/limit*100)), ResetAt: r, Used: used, Limit: limit}, true
}

// windows: the top-level usage is the week's; limits carry the shorter
// rolling windows, the one nearest 5 hours taken; the month's pool is a
// ratio (Orca's kimi-usage-mapping.ts).
func (u kimiUsages) windows() map[string]pool.Window {
	out := map[string]pool.Window{}
	if w, ok := u.Usage.window(7 * 24 * 60); ok {
		out["week"] = w
	}
	best := -1
	for _, l := range u.Limits {
		minutes := 300
		if d, ok := num(l.Window.Duration); ok {
			unit := strings.ToUpper(l.Window.TimeUnit)
			switch {
			case strings.Contains(unit, "MINUTE"):
				minutes = int(d)
			case strings.Contains(unit, "HOUR"):
				minutes = int(d * 60)
			case strings.Contains(unit, "DAY"):
				minutes = int(d * 60 * 24)
			case strings.Contains(unit, "SECOND"):
				minutes = int(d / 60)
			default:
				minutes = int(d)
			}
		}
		w, ok := l.Detail.window(minutes)
		if !ok {
			continue
		}
		if best < 0 || abs(minutes-300) < abs(best-300) {
			best = minutes
			out["5h"] = w
		}
	}
	if m := u.Usages.Month; m != nil {
		if r, ok := num(m.Ratio); ok {
			reset, _ := time.Parse(time.RFC3339, m.Reset)
			out["month"] = pool.Window{Kind: pool.KindOf(monthMinutes), Minutes: monthMinutes, UsedPercent: min(100, max(0, r*100)), ResetAt: reset}
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// ---- Gemini CLI: Code Assist's retrieveUserQuota with its own token ----

func geminiUsage(ctx context.Context, c *http.Client, _, dir string, _ bool) (map[string]pool.Window, error) {
	a, err := loadGoogleFile(geminiCLIApp, filepath.Join(dir, "oauth_creds.json"))
	if err != nil {
		return nil, err
	}
	a.app, a.client = geminiCLIApp, c
	h := http.Header{}
	if err := a.Apply(ctx, h); err != nil {
		return nil, err
	}
	tok := strings.TrimPrefix(h.Get("Authorization"), "Bearer ")
	base := geminiCLIApp.loadURL()
	var load struct {
		Project json.RawMessage `json:"cloudaicompanionProject"`
	}
	meta := map[string]any{"ideType": "IDE_UNSPECIFIED", "platform": "PLATFORM_UNSPECIFIED", "pluginType": "GEMINI"}
	if err := getJSON(ctx, c, http.MethodPost, base+"/v1internal:loadCodeAssist", tok, map[string]any{"metadata": meta}, &load); err != nil {
		return nil, fmt.Errorf("Gemini usage: %w", err)
	}
	proj := projectID(load.Project)
	if proj == "" {
		return nil, errors.New("Gemini usage: the account has no Code Assist project yet")
	}
	var q struct {
		Buckets []struct {
			ModelID   string   `json:"modelId"`
			Remaining *float64 `json:"remainingFraction"`
			ResetTime string   `json:"resetTime"`
		} `json:"buckets"`
	}
	if err := getJSON(ctx, c, http.MethodPost, geminiCLIApp.baseURL()+"/v1internal:retrieveUserQuota", tok, map[string]any{"project": proj}, &q); err != nil {
		return nil, fmt.Errorf("Gemini usage: %w", err)
	}
	out := map[string]pool.Window{}
	for _, b := range q.Buckets {
		if b.ModelID == "" || strings.HasSuffix(b.ModelID, "_vertex") {
			continue
		}
		out[b.ModelID] = pool.Window{Kind: pool.KindDay, Minutes: 24 * 60, UsedPercent: usedOf(b.Remaining), ResetAt: parseTime(b.ResetTime), Model: strings.ToLower(b.ModelID)}
	}
	return out, nil
}
