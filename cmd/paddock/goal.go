package main

// A conversation's goal, and review (they talk to the running agentd):
//
//	paddock goal set SESSION [--check CMD] [--rounds N] "objective"
//	paddock goal pause | resume | stop | show SESSION
//	paddock review SESSION [--what uncommitted|branch|commit] [--base B] [--commit C] [--by WHO]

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

const reviewUsage = `paddock review: have a conversation's changes reviewed (needs agentd)
  paddock review SESSION [--what uncommitted|branch|commit] [--base B] [--commit C] [--by WHO]
        --what    uncommitted (default), branch (against --base, default main) or commit (--commit)
        --by      self (default: its program's own review command, else Paddock's brief), advisor,
                  another agent's SESSION, or agent[:model] for a new reviewer (e.g. codex:gpt-5.5)
  Another agent's findings come back as a review card in the conversation, with Send back.`

func init() {
	register("goal", goalUsage, func(cfg *config.Config, log *slog.Logger, args []string) { runGoal(os.Stdout, args) })
	register("review", reviewUsage, func(cfg *config.Config, log *slog.Logger, args []string) { runReview(os.Stdout, args) })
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

// agentdAddr is the running agentd's address (host:port): PADDOCK_AGENTD
// (a URL, as agents and the dev app get it), else the default. Every
// command that talks to agentd goes through it: on a machine with a live
// Paddock the default is that one.
func agentdAddr() string {
	if u := os.Getenv(mcpbus.EnvURL); u != "" {
		u = strings.TrimRight(u, "/")
		return strings.TrimPrefix(strings.TrimPrefix(u, "http://"), "https://")
	}
	return agentd.DefaultListen
}

// agentdURL is the agentd's API base URL (agentdBase also makes sure it
// runs).
func agentdURL() string { return "http://" + agentdAddr() }

// runReview asks for one review: POST /v1/sessions/{id}/review.
func runReview(out io.Writer, args []string) {
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		fatal("usage:\n%s", reviewUsage)
	}
	id := args[0]
	fs := flag.NewFlagSet("review", flag.ExitOnError)
	what := fs.String("what", "", "uncommitted | branch | commit")
	base := fs.String("base", "", "the branch to compare with (what=branch; default main)")
	commit := fs.String("commit", "", "the commit (what=commit)")
	by := fs.String("by", "", "self | advisor | SESSION | agent[:model]")
	_ = fs.Parse(args[1:])
	if *commit != "" && *what == "" {
		*what = team.ReviewCommit
	}
	if *base != "" && *what == "" {
		*what = team.ReviewBranch
	}
	var got team.ReviewStarted
	apiDo("POST", agentdURL()+"/v1/sessions/"+id+"/review", team.ReviewRequest{What: *what, Base: *base, Commit: *commit, By: reviewBy(*by)}, &got)
	switch {
	case got.Command != "":
		fmt.Fprintf(out, "sent %s to %s\n", got.Command, id)
	case got.ID != "":
		fmt.Fprintf(out, "review %s started: %s reviews %s (its card comes in the conversation)\n", got.ID, got.Reviewer, id)
	default:
		fmt.Fprintf(out, "%s reviews its own changes\n", id)
	}
}

func runGoal(out io.Writer, args []string) {
	if len(args) < 2 {
		fatal("usage:\n%s", goalUsage)
	}
	action, id, rest := args[0], args[1], args[2:]
	base := agentdURL() + "/v1/sessions/" + id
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
