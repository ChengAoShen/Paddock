package main

import (
	"log/slog"
	"sort"
	"strings"

	"paddock/internal/config"
)

// command is a subcommand registered from its own file with register, so
// features can add commands without editing main.go.
type command struct {
	usage string
	run   func(cfg *config.Config, log *slog.Logger, args []string)
}

var commands = map[string]command{}

func register(name, usage string, run func(cfg *config.Config, log *slog.Logger, args []string)) {
	commands[name] = command{usage: usage, run: run}
}

func extraNames() string {
	var names []string
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return ""
	}
	return " | " + strings.Join(names, " | ")
}
