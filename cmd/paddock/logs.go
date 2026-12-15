package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/applog"
	"paddock/internal/config"
	"paddock/internal/nodes"
)

const logsUsage = `paddock logs: print Paddock's log on this machine, or set it up

Usage:
  paddock logs [--since 15m] [--level debug|info|warn|error] [--follow]
  paddock logs setting [on|off|normal|verbose]

The log has operations and errors, redacted: no conversation, file contents
or keys. logs setting shows or changes whether this machine keeps it, and
how much.`

const doctorUsage = `paddock doctor: print this machine's diagnostics to paste into a report

Usage:
  paddock doctor [--session ID]

Versions, agent programs, the pool's accounts by state, settings, the log's
recent errors and records, the last routes (all redacted).
  --session ID   add one conversation's events by kind and time`

func init() {
	register(&command{name: "logs", group: groupHub, usage: logsUsage,
		summary: "print or set up Paddock's log on this machine", run: runLogs})
	register(&command{name: "doctor", group: groupHub, usage: doctorUsage,
		summary: "print diagnostics to paste into a report", run: runDoctor})
}

// cliLog is the CLI's logger: stderr, and for the services (hub start,
// hub join) Paddock's log on disk too. Every other command leaves the
// data folder's log alone.
func cliLog(service bool) *slog.Logger {
	stderr := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})
	if !service {
		return slog.New(stderr)
	}
	applog.Start(config.Home())
	log := slog.New(applog.Tee(stderr))
	if n := config.HomeNote(); n != "" {
		log.Info(n) // the home moved (0.0.8), or why not yet
	}
	return log
}

func runLogs(cfg *config.Config, log *slog.Logger, args []string) {
	home := config.Home()
	if len(args) > 0 && args[0] == "setting" {
		s := applog.LoadSetting(home)
		if len(args) > 1 {
			switch args[1] {
			case "on":
				s.Off = false
			case "off":
				s.Off = true
			case applog.LevelNormal, applog.LevelVerbose:
				s.Off, s.Level = false, args[1]
			default:
				usageFail("paddock logs setting [on|off|normal|verbose]")
			}
			if err := applog.SaveSetting(home, s); err != nil {
				fatal("logs setting: %v", err)
			}
		}
		size, n := applog.Size(home)
		fmt.Printf("%s · %s (%d files, %s)\n", s, applog.Dir(home), n, applog.HumanSize(size))
		return
	}
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	since := fs.Duration("since", 15*time.Minute, "how far back")
	level := fs.String("level", "debug", "the lowest level shown: debug, info, warn, error")
	follow := fs.Bool("follow", false, "keep printing what is written")
	fs.Parse(args)
	if fs.NArg() > 0 {
		usageFail("paddock logs [--since 15m] [--level L] [--follow] | logs setting [on|off|normal|verbose]")
	}
	min, ok := applog.ParseLevel(*level)
	if !ok {
		usageFail("--level is debug, info, warn or error")
	}
	for _, l := range applog.Read(home, time.Now().Add(-*since), min) {
		fmt.Println(l.Text)
	}
	if s := applog.LoadSetting(home); s.Off {
		fmt.Fprintln(os.Stderr, "(logging is off on this machine: paddock logs setting on)")
	}
	if *follow {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		applog.Follow(ctx, home, min, func(l applog.Line) { fmt.Println(l.Text) })
	}
}

func runDoctor(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	session := fs.String("session", "", "a conversation to add")
	fs.Parse(args)
	if fs.NArg() > 0 {
		usageFail("paddock doctor [--session ID]")
	}
	home := config.Home()
	role := "Role: this machine's own services"
	if j, joined := nodes.LoadJoin(home); joined {
		role = "Role: joined to a Hub as one of its machines (" + j.Hub + ")"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	fmt.Print(agentd.Diagnose(ctx, agentd.DiagnoseOptions{Home: home, Gateway: "http://" + cfg.Listen, Session: *session,
		Head: []string{fmt.Sprintf("Paddock %s (CLI, %s)", version, runtime.Version()), role}}))
}
