package main

// A conversation's goal, and review (they talk to the running agentd):
//
//	paddock goal set SESSION [--check CMD] [--rounds N] "objective"
//	paddock goal pause | resume | stop | show SESSION
//	paddock review                      not available yet

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/mcpbus"
	"paddock/internal/team"
)

const goalUsage = `paddock goal: a conversation works on its goal until it is met (needs agentd)
  paddock goal set SESSION [--check CMD] [--rounds N] "objective"
        --check   a shell command run in the session's folder when the agent says it is done;
                  only its exit 0 makes the goal done
        --rounds  how many rounds (or failed checks) before it pauses (default 10)
  paddock goal pause | resume | stop | show SESSION
  Claude Code and Codex run it as their own /goal; other programs in Paddock's rounds.`

const reviewUsage = `paddock review: not available yet. Review from the app (the Review button on a conversation's changes),
  or type /review in a Codex conversation (/code-review in Claude Code).`

func init() {
	register("goal", goalUsage, func(cfg *config.Config, log *slog.Logger, args []string) { runGoal(os.Stdout, args) })
	register("review", reviewUsage, func(cfg *config.Config, log *slog.Logger, args []string) {
		fmt.Fprintln(os.Stderr, reviewUsage)
		os.Exit(2)
	})
}

// reviewBy reads who reviews: self (or ""), advisor, a session id, or
// agent[:model] for a new reviewer (a built-in program's id alone is the
// program, not a session).
func reviewBy(s string) team.ReviewBy {
	s = strings.TrimSpace(s)
	switch {
	case s == "" || s == "self":
		return team.ReviewBy{Self: true}
	case s == team.ByAdvisor:
		return team.ReviewBy{Session: team.ByAdvisor}
	}
	agent, model, _ := strings.Cut(s, ":")
	if strings.Contains(s, ":") || knownProgram(agent) {
		return team.ReviewBy{Agent: agent, Model: model}
	}
	return team.ReviewBy{Session: s}
}

// knownProgram: an agent program's id Paddock runs.
func knownProgram(id string) bool {
	for _, a := range agentd.Builtins() {
		if a.ID == id {
			return true
		}
	}
	return false
}

// goalAgentd is the running agentd's API: PADDOCK_AGENTD (as the team
// bus has it), else the default address.
func goalAgentd() string {
	if u := os.Getenv(mcpbus.EnvURL); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "http://" + agentd.DefaultListen
}

func runGoal(out io.Writer, args []string) {
	if len(args) < 2 {
		fatal("usage:\n%s", goalUsage)
	}
	action, id, rest := args[0], args[1], args[2:]
	base := goalAgentd() + "/v1/sessions/" + id
	switch action {
	case "set":
		fs := flag.NewFlagSet("goal set", flag.ExitOnError)
		check := fs.String("check", "", "shell command that must exit 0 for the goal to be done")
		rounds := fs.Int("rounds", 0, "rounds (or failed checks) before it pauses")
		_ = fs.Parse(rest)
		objective := strings.TrimSpace(strings.Join(fs.Args(), " "))
		if objective == "" {
			fatal("usage: paddock goal set SESSION [--check CMD] [--rounds N] \"objective\"")
		}
		apiDo("POST", base+"/goal", agentd.GoalRequest{Action: "set", Objective: objective, MaxRounds: *rounds, Check: *check}, nil)
		fmt.Fprintf(out, "goal set on %s\n", id)
	case "pause", "resume", "stop", "clear":
		apiDo("POST", base+"/goal", agentd.GoalRequest{Action: action}, nil)
		fmt.Fprintf(out, "goal %s: %s\n", action, id)
	case "show":
		var meta agentd.Meta
		apiDo("GET", base, nil, &meta)
		printGoal(out, meta.Goal)
	default:
		fatal("unknown goal action %q (set, pause, resume, stop, show)", action)
	}
}

func printGoal(out io.Writer, g *agentd.SessionGoal) {
	if g == nil {
		fmt.Fprintln(out, "no goal")
		return
	}
	fmt.Fprintf(out, "goal:   %s\nstate:  %s", g.Objective, g.State)
	if g.Reason != "" {
		fmt.Fprintf(out, " (%s)", g.Reason)
	}
	fmt.Fprintln(out)
	if g.By != "" {
		fmt.Fprintf(out, "by:     %s\n", g.By)
	}
	if g.Round > 0 {
		fmt.Fprintf(out, "round:  %d of %d\n", g.Round, g.MaxRounds)
	}
	if g.Check != "" {
		fmt.Fprintf(out, "check:  %s", g.Check)
		switch {
		case g.Checking:
			fmt.Fprint(out, " (running)")
		case g.Checks > 0:
			fmt.Fprintf(out, " (failed %d times)", g.Checks)
		}
		fmt.Fprintln(out)
	}
	if g.Note != "" {
		fmt.Fprintf(out, "note:   %s\n", g.Note)
	}
}
