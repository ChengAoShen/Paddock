package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"sort"
	"strings"

	"paddock/internal/config"
)

// command is a top-level command, registered from its own file with
// register, so features add commands without editing main.go.
type command struct {
	name    string
	group   string // groupHub, groupWork, groupSetup or groupOther; "" is hidden
	summary string // one line in the top-level help
	usage   string // `paddock help NAME`
	run     func(cfg *config.Config, log *slog.Logger, args []string)
}

// The groups of the top-level help, in order.
const (
	groupHub   = "Hub"
	groupWork  = "Work"
	groupSetup = "Setup"
	groupOther = "Other"
)

var groups = []string{groupHub, groupWork, groupSetup, groupOther}

// groupOrder is the order of the commands in their group.
var groupOrder = map[string][]string{
	groupHub:   {"hub", "devices", "update", "doctor", "logs"},
	groupWork:  {"run", "conversations", "team", "rules", "workflows"},
	groupSetup: {"agents", "accounts", "quotas", "library", "extensions"},
	groupOther: {"version", "help"},
}

var commands = map[string]*command{}

func register(c *command) {
	if _, dup := commands[c.name]; dup {
		panic("paddock: command registered twice: " + c.name)
	}
	commands[c.name] = c
}

func init() {
	register(&command{name: "version", group: groupOther, summary: "print Paddock's version",
		usage: "paddock version: print Paddock's version\n\nUsage:\n  paddock version",
		run:   func(*config.Config, *slog.Logger, []string) { fmt.Println("paddock", version) }})
	register(&command{name: "help", group: groupOther, summary: "print help for a command",
		usage: "paddock help: print help for a command\n\nUsage:\n  paddock help [COMMAND]\n  paddock COMMAND --help",
		run:   func(*config.Config, *slog.Logger, []string) {}})
}

// isHelpFlag: -h, -help or --help.
func isHelpFlag(s string) bool { return s == "-h" || s == "--help" || s == "-help" }

// wantsHelp reports a request for help: `help [COMMAND]`, or -h/--help in
// any position before a lone "--". The topic is the command named first.
// Nothing is started for it.
func wantsHelp(args []string) (topic string, ok bool) {
	if len(args) == 0 {
		return "", false
	}
	if args[0] == "help" {
		if len(args) > 1 {
			return args[1], true
		}
		return "", true
	}
	for i, a := range args {
		if a == "--" {
			break
		}
		if isHelpFlag(a) {
			if i == 0 {
				return "", true
			}
			return args[0], true
		}
	}
	return "", false
}

// helpTopic is the command whose help a topic shows: old names show
// their new command's.
func helpTopic(topic string) (*command, bool) {
	if c, ok := commands[topic]; ok {
		return c, true
	}
	if r := resolve([]string{topic}); r.now != "" {
		if c, ok := commands[r.args[0]]; ok {
			return c, true
		}
	}
	return nil, false
}

// printHelp writes the help of one command, or the top-level help. An
// unknown topic is a usage error (exit 2).
func printHelp(w io.Writer, topic, data string) int {
	if topic != "" {
		c, ok := helpTopic(topic)
		if !ok {
			fmt.Fprintf(os.Stderr, "paddock: unknown command %q (paddock help lists them)\n", topic)
			return 2
		}
		fmt.Fprintln(w, c.usage)
		return 0
	}
	fmt.Fprintln(w, "paddock: run AI agents and teams on your machines, through one Hub")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  paddock COMMAND [ARGS]")
	fmt.Fprintln(w, "  paddock help COMMAND      (or paddock COMMAND --help)")
	for _, g := range groups {
		fmt.Fprintf(w, "\n%s:\n", g)
		for _, n := range groupOrder[g] {
			if c, ok := commands[n]; ok {
				fmt.Fprintf(w, "  %-14s %s\n", n, c.summary)
			}
		}
	}
	fmt.Fprintf(w, "\nData: %s (PADDOCK_HOME names another)\n", data)
	return 0
}

// visibleCommands are the commands the top-level help lists, sorted.
func visibleCommands() []string {
	var out []string
	for n, c := range commands {
		if c.group != "" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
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

// usageFail is a usage error: the message on stderr, exit 2. A message
// that is a command line ("paddock …") is said as its usage.
func usageFail(f string, a ...any) {
	msg := fmt.Sprintf(f, a...)
	if strings.HasPrefix(msg, "paddock ") {
		msg = "usage: " + msg
	}
	fmt.Fprintln(os.Stderr, "paddock: "+msg)
	exit(2)
}

// unknownSub is the usage error for a subcommand cmd does not have.
func unknownSub(cmd, sub string) {
	fmt.Fprintf(os.Stderr, "paddock: unknown command %q for %q (paddock help %s)\n", sub, cmd, strings.Fields(cmd)[0])
	exit(2)
}
