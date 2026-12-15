package main

// paddock conversations: the conversations on this Hub's agent service.

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"text/tabwriter"

	"paddock/internal/agentd"
	"paddock/internal/config"
)

const conversationsUsage = `paddock conversations: list conversations, attach to one, set its goal, review its changes

Usage:
  paddock conversations [list] [--json]
  paddock conversations attach SESSION [--shell | --name N] [--readonly] [--conversation] [--hub ID]
  paddock conversations goal set SESSION [--check CMD] [--rounds N] "objective"
  paddock conversations goal pause|resume|stop SESSION
  paddock conversations goal show SESSION [--json]
  paddock conversations review SESSION [--what uncommitted|branch|commit] [--base B] [--commit C] [--by WHO]

attach puts this terminal on a conversation's terminal: the agent's own
interface, or with --shell a shell in its folder. Ctrl-] detaches; the
terminal keeps running. --conversation switches it back to conversation
mode. It goes to the agent service here, or with --hub through a paired Hub.

goal: the conversation works on its goal until it is met.
  --check    a shell command run in its folder when the agent says it is done;
             only its exit 0 makes the goal done
  --rounds   how many rounds (or failed checks) before it pauses (default 10)
  Claude Code and Codex run it as their own /goal; other programs in Paddock's rounds.

review: have a conversation's changes reviewed.
  --what     uncommitted (default), branch (against --base, default main) or commit (--commit)
  --by       self (default: its program's own review command, else Paddock's brief),
             advisor, another conversation's SESSION, or agent[:model] for a new
             reviewer (e.g. codex:gpt-5.5)
  Another agent's findings come back as a review card in the conversation.

goal, review and list need the Hub's agent service (paddock hub start).`

func init() {
	register(&command{name: "conversations", group: groupWork, usage: conversationsUsage,
		summary: "list conversations; attach, set a goal, review changes", run: runConversations})
}

func runConversations(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 || args[0] == "list" || args[0] == "ls" {
		if len(args) > 0 {
			args = args[1:]
		}
		listSessions(cfg, log, args)
		return
	}
	switch args[0] {
	case "attach":
		runTerm(args[1:])
	case "goal":
		runGoal(os.Stdout, args[1:])
	case "review":
		runReview(os.Stdout, args[1:])
	default:
		if args[0][0] == '-' {
			listSessions(cfg, log, args)
			return
		}
		unknownSub("conversations", args[0])
	}
}

func listSessions(cfg *config.Config, log *slog.Logger, args []string) {
	pos, flags := parseArgs(args, nil, "json")
	if len(pos) > 0 {
		usageFail("paddock conversations [list] [--json]")
	}
	var list []agentd.Meta
	var err error
	if r := agentd.NewRemote(agentdAddr()); r.Ping(context.Background()) {
		list, err = r.Sessions(context.Background())
	} else {
		list, err = storedSessions()
	}
	if err != nil {
		fatal("%v", err)
	}
	if has(flags, "json") {
		if list == nil {
			list = []agentd.Meta{}
		}
		printJSON(list)
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tAGENT\tSTATUS\tTURNS\tUPDATED\tDIR\tTITLE")
	for _, s := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\t%s\n", s.ID, s.Agent, s.Status, s.Turns, s.Updated.Local().Format("01-02 15:04"), s.Dir, s.Title)
	}
	_ = w.Flush()
}

// storedSessions are the conversations saved in this home, read without
// an agent service (which would mark the live ones exited, a write): any
// that was live shows as exited.
func storedSessions() ([]agentd.Meta, error) {
	dir := filepath.Join(config.Home(), "sessions")
	if !fileExists(dir) {
		return nil, nil
	}
	st, err := agentd.NewStore(dir)
	if err != nil {
		return nil, err
	}
	list, err := st.Index()
	for i := range list {
		switch list[i].Status {
		case agentd.StatusStarting, agentd.StatusIdle, agentd.StatusRunning, agentd.StatusWaiting:
			list[i].Status = agentd.StatusExited
		}
	}
	return list, err
}
