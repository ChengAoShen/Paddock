package applog

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"paddock/internal/netproxy"
)

// The bounds of a bundle.
const (
	BundleMost  = 120_000 // characters, all of it
	errorLines  = 100     // the last warnings and errors of the day
	recentLines = 300     // the last records of RecentFor
	routeRows   = 50
	lineChars   = 300
	RecentFor   = 15 * time.Minute
)

// Section is one part of a bundle: a title and its lines.
type Section struct {
	Title string
	Lines []string
}

// Facts are what the caller knows that the log does not: the version,
// what this machine is, the agent programs, the pool, the conversation
// asked about.
type Facts struct {
	Head     []string
	Sections []Section
}

// Bundle is the diagnostics of this machine to copy into a report: the
// facts, the log's setting and size, the proxy's mode, the warnings and
// errors of the last day and every record of the last RecentFor, and the
// last requests the gateway routed; all redacted and at most BundleMost
// characters. No prompt, reply, file or diff is in it: the log has
// none, and the facts are counts, states, kinds and times.
func Bundle(home string, f Facts, now time.Time) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s); b.WriteByte('\n') }
	line("Paddock diagnostics · " + now.Format("2006-01-02 15:04:05 -07:00"))
	for _, h := range f.Head {
		line(h)
	}
	line(fmt.Sprintf("System: %s/%s", runtime.GOOS, runtime.GOARCH))
	size, n := Size(home)
	line(fmt.Sprintf("Log: %s · %d files, %s", LoadSetting(home), n, HumanSize(size)))
	line("Proxy: " + proxyMode(home))
	for _, s := range f.Sections {
		section(&b, s)
	}
	section(&b, Section{Title: "Warnings and errors, the last 24 hours", Lines: tail(texts(Read(home, now.Add(-24*time.Hour), slog.LevelWarn)), errorLines)})
	section(&b, Section{Title: fmt.Sprintf("Log, the last %d minutes", int(RecentFor.Minutes())), Lines: tail(texts(Read(home, now.Add(-RecentFor), slog.LevelDebug)), recentLines)})
	section(&b, Section{Title: fmt.Sprintf("Routes, the last %d requests", routeRows), Lines: Routes(home, routeRows)})
	out := Redact(b.String())
	if r := []rune(out); len(r) > BundleMost {
		out = string(r[:BundleMost]) + fmt.Sprintf("\n… (cut at %d characters)\n", BundleMost)
	}
	return out
}

func section(b *strings.Builder, s Section) {
	fmt.Fprintf(b, "\n== %s ==\n", s.Title)
	if len(s.Lines) == 0 {
		b.WriteString("(none)\n")
	}
	for _, l := range s.Lines {
		if r := []rune(l); len(r) > lineChars {
			l = string(r[:lineChars]) + "…"
		}
		b.WriteString(l)
		b.WriteByte('\n')
	}
}

func texts(ls []Line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Text
	}
	return out
}

func tail(l []string, n int) []string {
	if len(l) > n {
		return l[len(l)-n:]
	}
	return l
}

// proxyMode is the proxy setting without its credentials.
func proxyMode(home string) string {
	s, err := netproxy.Load(home)
	if err != nil {
		return "unreadable (" + err.Error() + ")"
	}
	if s.Mode != netproxy.ModeCustom {
		return s.Mode
	}
	u, err := netproxy.ParseURL(s.URL)
	if err != nil {
		return "custom (not a proxy address)"
	}
	u.User = nil
	return "custom " + u.String() + fmt.Sprintf(" · %d no-proxy entries", len(s.NoProxy))
}

// HumanSize is n bytes as people read it.
func HumanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// route is the part of a gateway RouteEntry a bundle shows.
type route struct {
	Time         time.Time `json:"time"`
	Model        string    `json:"model"`
	Group        string    `json:"group"`
	Provider     string    `json:"provider"`
	Upstream     string    `json:"upstream"`
	Account      string    `json:"account"`
	Reason       string    `json:"reason"`
	Status       int       `json:"status"`
	Latency      int       `json:"latency_ms"`
	Session      string    `json:"session"`
	Own          bool      `json:"own"`
	Canceled     bool      `json:"canceled"`
	Why          string    `json:"why"`
	SwitchedFrom string    `json:"switched_from"`
}

// Routes are the last n requests of the gateway's routing log in home
// (routes/YYYY-MM-DD.jsonl), oldest first, one line each.
func Routes(home string, n int) []string {
	dir := filepath.Join(home, "routes")
	ents, _ := os.ReadDir(dir)
	var days []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			days = append(days, e.Name())
		}
	}
	slices.Sort(days)
	var out []string
	for i := len(days) - 1; i >= 0 && len(out) < n; i-- {
		var day []string
		f, err := os.Open(filepath.Join(dir, days[i]))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			var r route
			if json.Unmarshal(sc.Bytes(), &r) == nil {
				day = append(day, r.line())
			}
		}
		f.Close()
		out = append(tail(day, n-len(out)), out...)
	}
	return out
}

func (r route) line() string {
	to := r.Provider
	if r.Upstream != "" {
		to += "/" + r.Upstream
	}
	s := fmt.Sprintf("%s %s → %s", r.Time.Local().Format("01-02 15:04:05"), r.Model, to)
	if r.Group != "" {
		s += " group=" + r.Group
	}
	if r.Account != "" {
		s += " account=" + r.Account
	}
	if r.Own {
		s += " own"
	}
	s += fmt.Sprintf(" %d %dms", r.Status, r.Latency)
	if r.Canceled {
		s += " canceled"
	}
	if r.Session != "" {
		s += " session=" + r.Session
	}
	if r.Why != "" {
		s += " why=" + r.Why
	}
	if r.SwitchedFrom != "" {
		s += " from=" + r.SwitchedFrom
	}
	if r.Reason != "" {
		s += " · " + r.Reason
	}
	return s
}
