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

const logsUsage = `paddock logs [--since 15m] [--level debug|info|warn|error] [--follow]
    print Paddock's log on this machine (internal/applog: operations and errors, redacted;
    no conversation, file contents or keys)
paddock logs setting [on|off|normal|verbose]
    show or change whether this machine keeps the log, and how much`

const diagnoseUsage = `paddock diagnose [--session ID]
    print this machine's diagnostics to paste into a report: versions, agent programs,
    the pool's accounts by state, settings, the log's recent errors and records, the last
    routes (redacted); with --session, one conversation's events by kind and time`

func init() {
	register("logs", logsUsage, runLogs)
	register("diagnose", diagnoseUsage, runDiagnose)
}

// cliLog is the CLI's logger: stderr, and Paddock's log on disk for the
// commands that do work (not those that read the log, nor the protocol
// servers agentd starts by the dozen).
func cliLog(cmd string) *slog.Logger {
	stderr := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})
	switch cmd {
	case "logs", "diagnose", "mcp-bus", "acp-native", "mcp-browser", "version", "help":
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
				fatal("logs setting: on, off, normal or verbose")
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
	min, ok := applog.ParseLevel(*level)
	if !ok {
		fatal("logs: --level is debug, info, warn or error")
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

func runDiagnose(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("diagnose", flag.ExitOnError)
	session := fs.String("session", "", "a conversation to add")
	fs.Parse(args)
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
