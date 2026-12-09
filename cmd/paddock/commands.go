package main

import (
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sort"
	"strings"

	"paddock/internal/config"
)

// command is a subcommand registered from its own file with register, so
// features can add commands without editing main.go.
type command struct {
	usage string
	run   func(cfg *config.Config, log *slog.Logger, args []string)
	// hidden: left out of the help list (an old name that only says
	// where its work went).
	hidden bool
}

var commands = map[string]command{}

func register(name, usage string, run func(cfg *config.Config, log *slog.Logger, args []string)) {
	commands[name] = command{usage: usage, run: run}
}

// registerHidden registers a command the help list leaves out.
func registerHidden(name, usage string, run func(cfg *config.Config, log *slog.Logger, args []string)) {
	commands[name] = command{usage: usage, run: run, hidden: true}
}

func extraNames() string {
	var names []string
	for n, c := range commands {
		if !c.hidden {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return ""
	}
	return " | " + strings.Join(names, " | ")
}

// builtinUsage is the usage of the commands main.go runs itself.
var builtinUsage = map[string]string{
	"gateway":  "paddock gateway: serve the model gateway (alias: serve)",
	"serve":    "paddock serve: serve the model gateway (alias of gateway)",
	"models":   "paddock models: list the models every provider serves",
	"accounts": "paddock accounts: list the accounts found and their state",
	"env":      "paddock env claude [MODEL] | codex: print the env or config that points the agent at the gateway",
	"presets":  "paddock presets: list the built-in vendors and their plans",
	"version":  "paddock version: print Paddock's version",
}

// workCommands are the commands of Paddock's nouns (team, place,
// conversation, goal, review, rule), in that order; run starts a
// conversation.
var workCommands = []string{"team", "run", "goal", "review", "rule"}

// wantsHelp reports a request for help: `help [command]`, -h or --help
// alone, or either flag right after the command (or its subcommand).
// Nothing is started for it.
func wantsHelp(args []string) (topic string, ok bool) {
	if len(args) == 0 {
		return "", false
	}
	isHelp := func(s string) bool { return s == "-h" || s == "--help" || s == "-help" }
	switch {
	case args[0] == "help":
		if len(args) > 1 {
			return args[1], true
		}
		return "", true
	case isHelp(args[0]):
		return "", true
	case len(args) > 1 && isHelp(args[1]), len(args) > 2 && isHelp(args[2]):
		return args[0], true
	}
	return "", false
}

// printHelp writes the usage of one command, or of all.
func printHelp(topic string) {
	if topic != "" {
		if u, ok := builtinUsage[topic]; ok {
			fmt.Println(u)
			return
		}
		if c, ok := commands[topic]; ok {
			fmt.Println(c.usage)
			return
		}
	}
	fmt.Println("usage: paddock <command> [args]   (paddock help <command> for one command)")
	fmt.Println("Work: a team has places, each place a conversation; a conversation can have a goal; a review looks at changes; a rule starts work by itself.")
	var work []string
	for _, n := range workCommands {
		if _, ok := commands[n]; ok {
			work = append(work, "paddock "+n)
		}
	}
	fmt.Println("  " + strings.Join(work, " · "))
	var names []string
	for n := range builtinUsage {
		names = append(names, n)
	}
	for n, c := range commands {
		if _, dup := builtinUsage[n]; !dup && !c.hidden {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if u, ok := builtinUsage[n]; ok {
			fmt.Println("  " + u)
		} else {
			fmt.Println("  " + strings.SplitN(commands[n].usage, "\n", 2)[0])
		}
	}
	fmt.Println("Data: " + dataFolder() + " (PADDOCK_HOME names another)")
}

// dataFolder is where Paddock keeps its data, as people write it.
func dataFolder() string {
	if h := os.Getenv("PADDOCK_HOME"); h != "" {
		return h
	}
	if runtime.GOOS == "windows" {
		return `%USERPROFILE%\.config\paddock`
	}
	return "~/.paddock"
}
