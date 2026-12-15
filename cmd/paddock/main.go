// Command paddock is Paddock's command line: it runs this machine's Hub
// (the model gateway, the agent service and the Hub that serves paired
// devices), and starts and follows agents, teams and rules on it.
//
//	paddock                    help; nothing starts
//	paddock hub start          run the whole Hub here (hub stop, hub status)
//	paddock devices pair       pair a phone or laptop with this Hub
//	paddock run "prompt"       run an agent in this terminal
//	paddock conversations      list conversations
//	paddock agents             the agent programs found here
//	paddock accounts           the accounts in the quota pool
//	paddock quotas             plan windows, balances and cost
//	paddock doctor             diagnostics to paste into a report
//	paddock version            print Paddock's version
//
// `paddock help` lists every command by group; `paddock help COMMAND`
// gives one. Old names (0.0.21 and before) still work and say their new
// name once (alias.go). Only the service commands (hub start, hub join
// and their old names) open the log on disk or move the data folder;
// every other command only reads what is there.
package main

import (
	"fmt"
	"log/slog"
	"os"

	"paddock/internal/applog"
	"paddock/internal/config"
	"paddock/internal/gateway"
	"paddock/internal/signin"
)

// version is Paddock's release version, stamped by the release build
// (-ldflags "-X main.version=0.0.5"); "dev" for a build from source. A Hub
// fetches the same version of this CLI for its nodes.
var version = "dev"

// exit ends the process (tests replace it).
var exit = func(code int) {
	applog.Flush()
	os.Exit(code)
}

// canonArgs is the command line in its new form (after alias.go): what
// a service records for an update to restart it with.
var canonArgs []string

// fromServiceAlias: started by a service's old name (gateway, agentd,
// hub, hub --all), which runs as it always did: it never refuses to
// start because another Hub owns the data folder.
var fromServiceAlias bool

func main() {
	// Claude Code, signing in for Paddock, handed over the page to open
	if signin.TookOpenedURL(os.Args[1:]) {
		return
	}
	exit(cli(os.Args[1:]))
}

// cli runs one command line and returns the exit code (commands that
// fail exit by themselves, through fatal).
func cli(args []string) int {
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version" || args[0] == "-v") {
		fmt.Println("paddock", version)
		return 0
	}
	if len(args) == 0 {
		return printHelp(os.Stdout, "", dataFolder())
	}
	if topic, ok := wantsHelp(args); ok {
		return printHelp(os.Stdout, topic, dataFolder())
	}
	r := resolve(args)
	if r.now != "" && !r.permanent && !r.quiet {
		fmt.Fprintln(os.Stderr, r.note())
	}
	args = r.args
	c, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(os.Stderr, "paddock: unknown command %q (paddock help lists them)\n", args[0])
		return 2
	}
	canonArgs, fromServiceAlias = args, r.permanent
	if protocolServers[args[0]] {
		// started by agentd by the dozen: no config, no log, nothing else
		c.run(nil, slog.New(slog.NewTextHandler(os.Stderr, nil)), args[1:])
		return 0
	}
	service := isService(args)
	if !service {
		// Only the services settle the data folder (and move it, the
		// first time): every other command uses it where it is.
		if os.Getenv("PADDOCK_HOME") == "" {
			os.Setenv("PADDOCK_HOME", config.PeekHome())
		}
	} else {
		applyDaemonMemoryDefaults()
	}
	log := cliLog(service) // stderr; and the log on disk, for services (logs.go)
	if r.permanent {
		log.Info(r.note())
	}
	defer applog.Flush()
	servePprof(service, log)
	cfg, err := config.Load(config.Path())
	if err != nil {
		fatal("config: %v", err)
	}
	c.run(cfg, log, args[1:])
	return 0
}

// protocolServers are the servers agentd starts for each session (the
// app's executable answers to the same names).
var protocolServers = map[string]bool{"mcp-bus": true, "acp-native": true, "mcp-browser": true}

// isService: the command line starts long-running services (hub start,
// or hub join, which then serves as the Hub's machine).
func isService(args []string) bool {
	return len(args) > 1 && args[0] == "hub" && (args[1] == "start" || args[1] == "join")
}

func build(cfg *config.Config, log *slog.Logger) *gateway.Gateway {
	g, errs := gateway.New(cfg, log)
	for _, e := range errs {
		log.Warn("provider skipped", "err", e)
	}
	return g
}

// fatal is a failure: the message on stderr, exit 1.
func fatal(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "paddock: "+f+"\n", a...)
	exit(1)
}
