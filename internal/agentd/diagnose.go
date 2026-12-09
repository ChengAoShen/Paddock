package agentd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/applog"
)

// DiagnoseOptions say whose diagnostics to gather.
type DiagnoseOptions struct {
	Home    string // Paddock's home
	Gateway string // the gateway's base URL; "" leaves the pool out
	Session string // a conversation to add, "" for none
	Head    []string
}

// Diagnose is this machine's diagnostics (applog.Bundle) with what agentd
// knows: the agent programs and their versions, the run defaults, the
// pool's providers and accounts by state, and for a conversation its
// events' kinds, times and errors. What the events say (prompts, replies,
// tool input and output, diffs) is left out: an update shows its kind,
// a turn's end its stop reason and error.
func Diagnose(ctx context.Context, o DiagnoseOptions) string {
	f := applog.Facts{Head: o.Head}
	var wg sync.WaitGroup
	var programs, pool []string
	wg.Add(2)
	go func() { defer wg.Done(); programs = diagPrograms() }()
	go func() { defer wg.Done(); pool = diagPool(ctx, o.Gateway) }()
	wg.Wait()
	f.Sections = append(f.Sections, applog.Section{Title: "Agent programs", Lines: programs})
	f.Sections = append(f.Sections, applog.Section{Title: "Run defaults", Lines: diagDefaults(o.Home)})
	if o.Gateway != "" {
		f.Sections = append(f.Sections, applog.Section{Title: "Pool", Lines: pool})
	}
	if o.Session != "" {
		f.Sections = append(f.Sections, applog.Section{Title: "Conversation " + o.Session, Lines: diagSession(o.Home, o.Session)})
	}
	return applog.Bundle(o.Home, f, time.Now())
}

// diagnoseRoutes is GET /v1/diagnose[?session=ID]: this machine's
// diagnostics as text. A device asks it of the Hub with full permission
// only (remote.AgentdPolicy).
func (m *Manager) diagnoseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/diagnose", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		text := Diagnose(ctx, DiagnoseOptions{Home: m.opts.Home, Gateway: m.opts.Gateway, Session: r.URL.Query().Get("session")})
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(text))
	})
}

func diagPrograms() []string {
	e := agentcfg.System()
	out := make([]string, len(agentcfg.Agents))
	var wg sync.WaitGroup
	for i, a := range agentcfg.Agents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := agentcfg.Detect(e, a)
			switch {
			case !d.Installed:
				out[i] = ""
			case d.Version == "":
				out[i] = a.ID + ": installed, version unknown"
			default:
				out[i] = a.ID + ": " + d.Version
			}
		}()
	}
	wg.Wait()
	return slices.DeleteFunc(out, func(s string) bool { return s == "" })
}

func diagDefaults(home string) []string {
	e := agentcfg.System()
	e.Paddock = home
	d, err := agentcfg.LoadDefaults(e)
	if err != nil {
		return []string{"unreadable: " + err.Error()}
	}
	var out []string
	for _, id := range slices.Sorted(func(yield func(string) bool) {
		for k := range d {
			if !yield(k) {
				return
			}
		}
	}) {
		v := d[id]
		var parts []string
		add := func(k, s string) {
			if s != "" {
				parts = append(parts, k+"="+s)
			}
		}
		add("model", v.Model)
		add("mode", v.Mode)
		add("effort", v.Effort)
		add("driver", v.Driver)
		add("device", v.Device)
		if v.Direct {
			parts = append(parts, "direct")
		}
		if v.Switch {
			parts = append(parts, "switch")
		}
		out = append(out, id+": "+strings.Join(parts, " "))
	}
	return out
}

// diagPool is the gateway's providers and their accounts by state.
func diagPool(ctx context.Context, gateway string) []string {
	if gateway == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(gateway, "/")+"/paddock/status", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return []string{"the gateway did not answer: " + err.Error()}
	}
	defer resp.Body.Close()
	var st struct {
		Providers []struct {
			ID       string `json:"id"`
			Kind     string `json:"kind"`
			Strategy string `json:"strategy"`
			Accounts []struct {
				Label      string    `json:"label"`
				Plan       string    `json:"plan"`
				Own        bool      `json:"own"`
				Machine    string    `json:"machine"`
				RestUntil  time.Time `json:"rest_until"`
				RestWhy    string    `json:"rest_why"`
				QuotaError string    `json:"quota_error"`
				Requests   int64     `json:"requests"`
			} `json:"accounts"`
		} `json:"providers"`
		Failover string `json:"failover"`
		Masking  *struct {
			Requests int64 `json:"requests"`
		} `json:"masking"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return []string{fmt.Sprintf("the gateway's status: %d, %v", resp.StatusCode, err)}
	}
	out := []string{fmt.Sprintf("%d providers · failover %q · masking %v", len(st.Providers), st.Failover, st.Masking != nil)}
	now := time.Now()
	for _, p := range st.Providers {
		resting := 0
		for _, a := range p.Accounts {
			if a.RestUntil.After(now) {
				resting++
			}
		}
		kind := p.Kind
		if p.Strategy != "" {
			kind += ", " + p.Strategy
		}
		out = append(out, fmt.Sprintf("%s (%s): %d accounts, %d ready, %d resting", p.ID, kind, len(p.Accounts), len(p.Accounts)-resting, resting))
		for _, a := range p.Accounts {
			s := "  " + a.Label
			if a.Plan != "" {
				s += " · " + a.Plan
			}
			if a.Own {
				s += " · own sign-in"
			}
			if a.RestUntil.After(now) {
				s += " · resting until " + a.RestUntil.Local().Format("01-02 15:04") + " (" + a.RestWhy + ")"
			} else {
				s += " · ready"
			}
			if a.QuotaError != "" {
				s += " · quota: " + a.QuotaError
			}
			s += fmt.Sprintf(" · %d requests", a.Requests)
			out = append(out, s)
		}
	}
	return out
}

// sessionLines bounds a conversation's part.
const sessionLines = 150

// diagSession is a conversation's description and its events as kinds
// and times; a run of the same kind is one line with its count.
func diagSession(home, id string) []string {
	st, err := NewStore(filepath.Join(home, "sessions"))
	if err != nil {
		return []string{err.Error()}
	}
	meta, err := st.Load(id)
	if err != nil {
		return []string{"not on this machine: " + err.Error()}
	}
	out := []string{fmt.Sprintf("agent=%s model=%s driver=%q gateway=%v only=%q mode=%s status=%s worktree=%v",
		meta.Agent, meta.Model, meta.Driver, meta.Gateway, meta.Only, meta.PermissionMode, meta.Status, meta.Worktree != "")}
	evs, err := st.ReadEvents(id, 0)
	if err != nil {
		return append(out, "events unreadable: "+err.Error())
	}
	type run struct {
		first, last time.Time
		what        string
		n           int
	}
	var runs []run
	for _, e := range evs {
		w := eventWhat(e)
		if n := len(runs); n > 0 && runs[n-1].what == w {
			runs[n-1].n++
			runs[n-1].last = e.Time
			continue
		}
		runs = append(runs, run{e.Time, e.Time, w, 1})
	}
	out = append(out, fmt.Sprintf("%d events", len(evs)))
	if len(runs) > sessionLines {
		out = append(out, fmt.Sprintf("… %d earlier runs of events left out", len(runs)-sessionLines))
		runs = runs[len(runs)-sessionLines:]
	}
	for _, r := range runs {
		s := r.first.Local().Format("01-02 15:04:05") + " " + r.what
		if r.n > 1 {
			s += fmt.Sprintf(" ×%d (%s)", r.n, r.last.Sub(r.first).Round(time.Millisecond))
		}
		out = append(out, s)
	}
	return out
}

// eventWhat is an event's kind and what may be said of it: an update's
// kind, a status, a stop reason, an error's text; never a prompt, a reply,
// a tool's input or output.
func eventWhat(e Event) string {
	var d struct {
		Status     string `json:"status"`
		StopReason string `json:"stop_reason"`
		Error      string `json:"error"`
		Message    string `json:"message"`
		View       string `json:"view"`
	}
	_ = json.Unmarshal(e.Data, &d)
	short := func(s string) string {
		if r := []rune(s); len(r) > 200 {
			return string(r[:200]) + "…"
		}
		return s
	}
	switch e.Kind {
	case EventUpdate:
		var n acp.SessionNotification
		if json.Unmarshal(e.Data, &n) == nil && n.Update.Kind != "" {
			return "update:" + n.Update.Kind
		}
	case EventStatus:
		return "status:" + d.Status
	case EventTurnEnd:
		s := "turn_end:" + d.StopReason
		if d.Error != "" {
			s += " error=" + short(d.Error)
		}
		return s
	case EventError:
		return "error: " + short(d.Message)
	case EventTerminal:
		return "terminal:" + d.View
	}
	return e.Kind
}
