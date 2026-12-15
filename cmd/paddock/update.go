package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"time"

	"paddock/internal/config"
	"paddock/internal/nodes"
	"paddock/internal/remote"
	"paddock/internal/selfupdate"
)

const updateUsage = `paddock update: update this Paddock CLI to the latest release

Usage:
  paddock update [--check]

The release is checked with Paddock's release key before it replaces this
file; the Hub services started from it restart on the new release.
  --check    only say whether a newer release is available`

func init() {
	register(&command{name: "update", group: groupHub, usage: updateUsage,
		summary: "update Paddock to the latest signed release", run: runUpdate})
}

// checkText is what `paddock update` says before it updates, and whether
// it stops there: already the latest, a newer release that --check only
// names, or one this CLI cannot take itself (named too, so that --check
// says whether there is one).
func checkText(p selfupdate.Plan, check bool) (string, bool) {
	switch {
	case p.Manual != "" && p.Available:
		return fmt.Sprintf("Paddock %s is available; this is %s.\n%s\n", p.Latest, p.Current, p.Manual), true
	case p.Manual != "":
		return p.Manual + "\n", true
	case !p.Available:
		return fmt.Sprintf("Paddock %s is the latest release.\n", p.Current), true
	case check:
		return fmt.Sprintf("Paddock %s is available; this is %s. Run `paddock update` to update.\n", p.Latest, p.Current), true
	}
	return "", false
}

// cliUpdater is this CLI's self-update.
func cliUpdater(log *slog.Logger) *selfupdate.CLI {
	return &selfupdate.CLI{Home: config.Home(), Version: version, Log: log}
}

func runUpdate(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "only say whether a newer release is available")
	finish := fs.Bool("finish", false, "") // the update's own helper (selfupdate), never typed
	_ = fs.Parse(args)
	if plan := os.Getenv(selfupdate.EnvFinish); plan != "" {
		// the helper the old release started: the new release takes over
		if err := selfupdate.Finish(plan, log); err != nil {
			fatal("update: %v", err)
		}
		return
	}
	if *finish {
		fatal("update --finish is the update's own helper; run paddock update")
	}
	if fs.NArg() > 0 {
		usageFail("paddock update [--check]")
	}
	c := cliUpdater(log)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	p, err := c.Check(ctx)
	if err != nil {
		fatal("update: %v", err)
	}
	if msg, done := checkText(p, *check); done {
		fmt.Print(msg)
		return
	}
	fmt.Printf("Updating Paddock %s to %s…\n", p.Current, p.Latest)
	last := ""
	staged, err := c.Download(ctx, p, func(step string, pct int) {
		if step != last {
			fmt.Println(" ", step)
			last = step
		}
	})
	if err != nil {
		fatal("update: %v", err)
	}
	restarting, err := c.Install(ctx, p, staged, "paddock update")
	if err != nil {
		fatal("update: %v", err)
	}
	if !restarting {
		fmt.Printf("Paddock is now %s.\n", p.Latest)
		return
	}
	fmt.Println("  restarting the gateway, agentd and the Hub")
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if r := selfupdate.LastResult(config.Home()); r != nil && r.To == p.Latest {
			if !r.OK {
				fatal("update: %s", r.Error)
			}
			fmt.Printf("Paddock is now %s, and its services run again.\n", p.Latest)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	fatal("update: no word from the restart yet; see %s", config.Home()+"/update.log")
}

// recordService notes that this process is the service name serving on
// listen, for `paddock update` and a Hub's update to restart it.
func recordService(log *slog.Logger, name, listen string) {
	_, p, _ := net.SplitHostPort(listen)
	port, _ := strconv.Atoi(p)
	args := canonArgs
	if len(args) == 0 {
		args = os.Args[1:]
	}
	if err := selfupdate.RecordServiceArgs(config.Home(), name, port, nodes.ReleaseName(version), args); err != nil {
		log.Warn("could not note this service for updates", "service", name, "err", err)
	}
}

// hubUpdater is the Hub's update for devices (hub /v1/update): this CLI's.
type hubUpdater struct{ c *selfupdate.CLI }

func (h hubUpdater) Check(ctx context.Context) (remote.UpdateCheck, error) {
	p, err := h.c.Check(ctx)
	return remote.UpdateCheck{Current: p.Current, Latest: p.Latest, Available: p.Available, Manual: p.Manual}, err
}

func (h hubUpdater) Update(ctx context.Context, progress func(remote.UpdateStep)) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	p, err := h.c.Check(ctx)
	if err != nil {
		return err
	}
	staged, err := h.c.Download(ctx, p, func(step string, pct int) { progress(remote.UpdateStep{Step: step, Percent: pct}) })
	if err != nil {
		return err
	}
	progress(remote.UpdateStep{Step: remote.StepInstalling})
	_, err = h.c.Install(ctx, p, staged, remote.UpdateBy(ctx))
	return err
}

func (h hubUpdater) LastUpdate() *remote.UpdateResult {
	r := selfupdate.LastResult(h.c.Home)
	if r == nil {
		return nil
	}
	return &remote.UpdateResult{From: r.From, To: r.To, OK: r.OK, Error: r.Error, At: r.At, By: r.By}
}
