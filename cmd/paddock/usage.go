package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"paddock/internal/config"
	"paddock/internal/gateway"
	"paddock/internal/pool"
	"paddock/internal/team"
)

const quotasUsage = `paddock quotas: plan windows, balances, tokens and list-price cost

Usage:
  paddock quotas [--refresh] [--json]
  paddock quotas warmup [--yes]

quotas asks the running gateway, else reads the saved state; --refresh then
asks the vendors' quota and balance APIs too. warmup starts every
subscription's window now (Claude, Codex) with a small request each: it
spends a little of each, so it asks first unless --yes. The daily schedule is
gateway.json's "warmup".`

func init() {
	register(&command{name: "quotas", group: groupSetup, usage: quotasUsage,
		summary: "plan windows, balances, tokens and cost; warm up windows", run: runQuotas})
}

func runQuotas(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) > 0 && args[0] == "warmup" {
		runWarmup(cfg, log, args[1:])
		return
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		unknownSub("quotas", args[0])
	}
	runUsage(cfg, log, args)
}

// runWarmup sends each warm-capable account its warm-up now, once the
// person says yes (or --yes); the daily schedule is gateway.json's
// "warmup".
func runWarmup(cfg *config.Config, log *slog.Logger, args []string) {
	pos, flags := parseArgs(args, nil, "yes")
	if len(pos) > 0 {
		usageFail("paddock quotas warmup [--yes]")
	}
	if !has(flags, "yes") && !confirm("Send each Claude and Codex subscription a small request now, to start its window?") {
		fmt.Println("Nothing sent.")
		return
	}
	g := build(cfg, log)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res := g.WarmNow(ctx)
	names := make([]string, 0, len(res))
	for n := range res {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if res[n] != nil {
			fmt.Printf("%-40s failed: %v\n", n, res[n])
		} else {
			fmt.Printf("%-40s warmed\n", n)
		}
	}
}

// runUsage shows each account's windows, balance, tokens and cost. It asks
// the running gateway first; with none running it reads the saved state,
// and with --refresh asks the vendors' quota APIs too.
func runUsage(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("quotas", flag.ExitOnError)
	refresh := fs.Bool("refresh", false, "ask the vendors' quota and balance APIs now (when no gateway is running)")
	asJSON := fs.Bool("json", false, "print the status as JSON")
	_ = fs.Parse(args)
	if fs.NArg() > 0 {
		usageFail("paddock quotas [--refresh] [--json]")
	}

	st, err := liveStatus(cfg)
	if err != nil {
		quiet := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		g := build(cfg, quiet)
		if p := filepath.Join(config.Home(), "state.json"); fileExists(p) {
			if err := g.LoadState(p); err != nil {
				log.Warn("saved state unreadable", "err", err)
			}
		}
		if *refresh {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			g.PollUsage(ctx)
			cancel()
		}
		s := g.Snapshot()
		st = &s
	}
	direct := directUsage()
	if *asJSON {
		out, _ := json.MarshalIndent(struct {
			*gateway.Status
			Direct *team.DirectUsage `json:"direct,omitempty"`
		}{st, direct}, "", "  ")
		fmt.Println(string(out))
		return
	}
	printUsage(st)
	printDirect(direct)
}

// directUsage asks a running agentd what the --direct sessions used (they
// go around the gateway, so its figures do not have them); nil when agentd
// is not running or none used anything.
func directUsage() *team.DirectUsage {
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(agentdURL() + "/v1/usage/direct")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var u team.DirectUsage
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&u) != nil || u.Sessions == 0 {
		return nil
	}
	return &u
}

func printDirect(u *team.DirectUsage) {
	if u == nil {
		return
	}
	fmt.Printf("\ndirect sessions (their own sign-in, not through the gateway)\n  %d sessions, %s in (%s cached), %s out",
		u.Sessions, short(u.InputTokens), short(u.CachedTokens), short(u.OutputTokens))
	if u.Priced > 0 {
		fmt.Printf(", $%.2f", u.CostUSD)
		if u.Priced < u.Sessions {
			fmt.Printf(" (%d of %d priced)", u.Priced, u.Sessions)
		}
	}
	fmt.Println()
}

func liveStatus(cfg *config.Config) (*gateway.Status, error) {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://" + cfg.Listen + "/paddock/status")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status: HTTP %d", resp.StatusCode)
	}
	var st gateway.Status
	return &st, json.NewDecoder(resp.Body).Decode(&st)
}

func printUsage(st *gateway.Status) {
	for _, p := range st.Providers {
		head := p.ID + " (" + p.Kind
		if p.Strategy != "" {
			head += ", " + p.Strategy
		}
		fmt.Println(head + ")")
		for _, a := range p.Accounts {
			line := "  " + a.Label
			if a.Plan != "" {
				line += " [" + a.Plan + "]"
			}
			if !a.RestUntil.IsZero() {
				line += fmt.Sprintf("  resting (%s) until %s", a.RestWhy, a.RestUntil.Local().Format("Jan 2 15:04"))
			}
			fmt.Println(line)
			names := make([]string, 0, len(a.Windows))
			for n := range a.Windows {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				fmt.Println("    " + windowLine(n, a.Windows[n]))
			}
			if a.QuotaError != "" {
				fmt.Println("    quota: " + a.QuotaError)
			}
			fmt.Printf("    %d requests, %s in, %s out", a.Requests, short(a.TokensIn), short(a.TokensOut))
			if a.CostUSD > 0 {
				fmt.Printf(", $%.2f / ¥%.2f at list price", a.CostUSD, a.CostCNY)
			}
			fmt.Println()
		}
	}
	if len(st.Models) > 0 {
		fmt.Println("\nmodels")
		names := make([]string, 0, len(st.Models))
		for m := range st.Models {
			names = append(names, m)
		}
		sort.Slice(names, func(i, j int) bool { return st.Models[names[i]].CostUSD > st.Models[names[j]].CostUSD })
		for _, m := range names {
			u := st.Models[m]
			fmt.Printf("  %-28s %6d req  %8s in (%s cached)  %8s out  $%.2f / ¥%.2f\n",
				m, u.Requests, short(u.TokensIn), short(u.CacheRead), short(u.TokensOut), u.CostUSD, u.CostCNY)
		}
		fmt.Printf("  %-28s $%.2f / ¥%.2f\n", "total", st.CostUSD, st.CostCNY)
	}
	if m := st.Masking; m != nil {
		var kinds []string
		for k, n := range m.Found {
			kinds = append(kinds, fmt.Sprintf("%s %d", strings.ToLower(k), n))
		}
		sort.Strings(kinds)
		fmt.Printf("\nmasking: %d requests masked (%s), %d restored\n", m.Requests, strings.Join(kinds, ", "), m.Restored)
	}
}

func windowLine(name string, w pool.Window) string {
	kind := w.Kind
	if kind == "" || (name != kind && name != "primary" && name != "secondary") {
		kind = name // a named window (a model's, a pool's) says which
	}
	if w.Kind == pool.KindBalance {
		return fmt.Sprintf("%-8s %.2f %s", kind, w.Balance, w.Currency)
	}
	s := fmt.Sprintf("%-18s %5.1f%% used", kind, w.UsedPercent)
	if w.Limit > 0 {
		s += fmt.Sprintf(" (%g / %g)", w.Used, w.Limit)
	}
	if !w.ResetAt.IsZero() {
		if d := time.Until(w.ResetAt); d > 0 {
			s += ", resets in " + d.Round(time.Minute).String()
		} else {
			s += ", renewed since read"
		}
	}
	return s
}

func short(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// confirm asks a yes/no question on the terminal; not on a terminal, it
// fails, saying to pass --yes.
func confirm(q string) bool {
	if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		fatal("not a terminal: pass --yes to go ahead")
	}
	fmt.Print(q + " [y/N] ")
	ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(ans))
	return a == "y" || a == "yes"
}
