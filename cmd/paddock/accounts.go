package main

// paddock accounts: the accounts of the quota pool, the models they serve,
// the vendors Paddock knows, and the routing setup (routing.go).

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"paddock/internal/config"
	"paddock/internal/gateway"
	"paddock/internal/providers"
)

const accountsUsage = `paddock accounts: the accounts in the quota pool, their models and vendors

Usage:
  paddock accounts [list] [--json]              the accounts found and their state
  paddock accounts models [--json]              the models every provider serves
  paddock accounts vendors [--json]             the built-in vendors and their plans
  paddock accounts routing export [FILE]
  paddock accounts routing import FILE [--apply] [--map OLD=NEW]…
  paddock accounts routing undo

They read the running gateway when there is one, else the saved state.
routing exports or imports the gateway's routing setup (groups, failover,
account order, aliases; no accounts or keys); import shows what changes and
applies it with --apply. paddock quotas shows the windows and cost.`

func init() {
	register(&command{name: "accounts", group: groupSetup, usage: accountsUsage,
		summary: "the accounts in the quota pool, their models and vendors", run: runAccounts})
}

func runAccounts(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch rest := args[1:]; args[0] {
		case "list", "ls":
			listAccounts(cfg, log, rest)
		case "models":
			listModels(cfg, log, rest)
		case "vendors":
			listVendors(rest)
		case "routing":
			routingCmd(gatewayBase(cfg), rest, os.Stdout)
		default:
			unknownSub("accounts", args[0])
		}
		return
	}
	listAccounts(cfg, log, args)
}

// poolStatus is the running gateway's status, else the saved one.
func poolStatus(cfg *config.Config, log *slog.Logger) *gateway.Status {
	st, err := liveStatus(cfg)
	if err == nil {
		return st
	}
	g := build(cfg, quietLog())
	if p := filepath.Join(config.Home(), "state.json"); fileExists(p) {
		_ = g.LoadState(p)
	}
	s := g.Snapshot()
	return &s
}

// quietLog says only warnings and errors, on stderr.
func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

func listAccounts(cfg *config.Config, log *slog.Logger, args []string) {
	pos, flags := parseArgs(args, nil, "json")
	if len(pos) > 0 {
		usageFail("paddock accounts [list] [--json]")
	}
	st := poolStatus(cfg, log)
	if has(flags, "json") {
		printJSON(st)
		return
	}
	n := 0
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PROVIDER\tACCOUNT\tPLAN\tSTATE\tMOST USED\tREQUESTS")
	for _, p := range st.Providers {
		for _, a := range p.Accounts {
			n++
			state := "ready"
			if !a.RestUntil.IsZero() {
				state = fmt.Sprintf("resting (%s) until %s", a.RestWhy, a.RestUntil.Local().Format("Jan 2 15:04"))
			}
			used := "-"
			most := -1.0
			for _, w := range a.Windows {
				if w.Kind != "balance" && w.UsedPercent > most {
					most = w.UsedPercent
				}
			}
			if most >= 0 {
				used = fmt.Sprintf("%.0f%%", most)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\n", p.ID, a.Label, orDash(a.Plan), state, used, a.Requests)
		}
	}
	tw.Flush()
	if n == 0 {
		fmt.Println("No accounts yet: sign in to a program, or add a key (paddock accounts vendors lists the vendors).")
	}
}

func listModels(cfg *config.Config, log *slog.Logger, args []string) {
	pos, flags := parseArgs(args, nil, "json")
	if len(pos) > 0 {
		usageFail("paddock accounts models [--json]")
	}
	g := build(cfg, quietLog())
	out := []string{}
	for _, p := range g.Providers() {
		for _, m := range p.Models(context.Background()) {
			out = append(out, p.ID()+"/"+m)
		}
	}
	if has(flags, "json") {
		printJSON(out)
		return
	}
	for _, m := range out {
		fmt.Println(m)
	}
}

func listVendors(args []string) {
	pos, flags := parseArgs(args, nil, "json")
	if len(pos) > 0 {
		usageFail("paddock accounts vendors [--json]")
	}
	if has(flags, "json") {
		printJSON(providers.Presets)
		return
	}
	for _, p := range providers.Presets {
		name := p.Name
		if p.NameZH != "" {
			name += " · " + p.NameZH
		}
		fmt.Printf("%-12s %-6s %s\n", p.ID, p.Group, name)
		for _, pl := range p.Plans {
			var fs []string
			if pl.Anthropic != "" {
				fs = append(fs, "anthropic")
			}
			if pl.Responses != "" {
				fs = append(fs, "responses")
			}
			if pl.Chat != "" {
				fs = append(fs, "chat")
			}
			fmt.Printf("    plan=%-12s %-6s %-40s %v\n", pl.ID, pl.Kind, pl.Name, fs)
		}
	}
}
