// Command paddock runs Paddock's local model gateway.
//
//	paddock gateway            serve the gateway
//	paddock models             list the models every provider serves
//	paddock accounts           list the accounts found and their state
//	paddock env claude MODEL   print the env that points Claude Code at the gateway
//	paddock presets            list the built-in vendors and their plans
//	paddock env codex          print the Codex config that points it at the gateway
//	paddock version            print Paddock's version
//	paddock update [--check]   update this CLI to the latest signed release
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"paddock/internal/applog"
	"paddock/internal/config"
	"paddock/internal/gateway"
	"paddock/internal/lanshare/link"
	"paddock/internal/providers"
	"paddock/internal/signin"
)

// version is Paddock's release version, stamped by the release build
// (-ldflags "-X main.version=0.0.5"); "dev" for a build from source. A Hub
// fetches the same version of this CLI for its nodes.
var version = "dev"

func main() {
	// Claude Code, signing in for Paddock, handed over the page to open
	if signin.TookOpenedURL(os.Args[1:]) {
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Println("paddock", version)
		return
	}
	if topic, ok := wantsHelp(os.Args[1:]); ok {
		printHelp(topic)
		return
	}
	cmd := "gateway"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	log := cliLog(cmd) // stderr, and the log on disk (logs.go)
	defer applog.Flush()
	cfg, err := config.Load(config.Path())
	if err != nil {
		fatal("config: %v", err)
	}
	switch cmd {
	case "gateway", "serve":
		serve(cfg, log)
	case "models":
		g := build(cfg, log)
		for _, p := range g.Providers() {
			for _, m := range p.Models(context.Background()) {
				fmt.Printf("%s/%s\n", p.ID(), m)
			}
		}
	case "accounts":
		st, err := liveStatus(cfg)
		if err != nil {
			g := build(cfg, log)
			_ = g.LoadState(filepath.Join(config.Home(), "state.json"))
			s := g.Snapshot()
			st = &s
		}
		out, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(out))
	case "env":
		env(cfg, os.Args[2:])
	case "presets":
		for _, p := range providers.Presets {
			name := p.Name
			if p.NameZH != "" {
				name += " · " + p.NameZH
			}
			fmt.Printf("%-12s %-6s %s\n", p.ID, p.Group, name)
			for _, pl := range p.Plans {
				var fs []string
				if pl.Anthropic != "" {
					fs = append(fs, "anthropic")
				}
				if pl.Responses != "" {
					fs = append(fs, "responses")
				}
				if pl.Chat != "" {
					fs = append(fs, "chat")
				}
				fmt.Printf("    plan=%-12s %-6s %-40s %v\n", pl.ID, pl.Kind, pl.Name, fs)
			}
		}
	default:
		if c, ok := commands[cmd]; ok {
			c.run(cfg, log, os.Args[2:])
			return
		}
		fatal("unknown command %q (gateway | models | accounts | env | presets%s)", cmd, extraNames())
	}
}

func build(cfg *config.Config, log *slog.Logger) *gateway.Gateway {
	g, errs := gateway.New(cfg, log)
	for _, e := range errs {
		log.Warn("provider skipped", "err", e)
	}
	return g
}

func serve(cfg *config.Config, log *slog.Logger) {
	g := build(cfg, log)
	for _, p := range g.Providers() {
		labels := []string{}
		for _, a := range p.Accounts() {
			labels = append(labels, a.Label)
		}
		log.Info("provider", "id", p.ID(), "kind", p.Kind(), "accounts", labels)
	}
	statePath := filepath.Join(config.Home(), "state.json")
	if err := g.LoadState(statePath); err != nil {
		log.Warn("saved state unreadable", "err", err)
	}
	g.SetPeerLink(link.Link{Home: config.Home()}) // other Hubs' pools, shared on the local network
	srv := &http.Server{Addr: cfg.Listen, Handler: g.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ran := make(chan struct{})
	go func() { g.Run(ctx, statePath); close(ran) }()
	defer func() { <-ran }()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		fatal("%v", err)
	}
	recordService(log, "gateway", cfg.Listen)
	log.Info("gateway listening", "addr", "http://"+cfg.Listen)
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fatal("%v", err)
	}
}

func env(cfg *config.Config, args []string) {
	base := "http://" + cfg.Listen
	if len(args) == 0 {
		fatal("usage: paddock env claude [MODEL] | codex")
	}
	switch args[0] {
	case "claude":
		fmt.Printf("export ANTHROPIC_BASE_URL=%s\n", base)
		fmt.Println("export ANTHROPIC_AUTH_TOKEN=paddock")
		if len(args) > 1 {
			m := args[1]
			for _, k := range []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
				"ANTHROPIC_DEFAULT_HAIKU_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"} {
				fmt.Printf("export %s=%s\n", k, m)
			}
		} else {
			fmt.Println("# With no model, Claude Code keeps its own sign-in; the gateway passes it through.")
			fmt.Println("unset ANTHROPIC_AUTH_TOKEN")
		}
	case "codex":
		fmt.Printf(`# Signed in to ChatGPT: keep the sign-in, route through the gateway
#   codex -c openai_base_url=%[1]s/v1
# Any other model (e.g. copilot/claude-sonnet-5.5, group/coding):
#   codex -c model_provider=paddock -c model='"group/coding"' \
#     -c 'model_providers.paddock={name="paddock",base_url="%[1]s/v1",wire_api="responses",experimental_bearer_token="paddock"}'
`, base)
	default:
		fatal("unknown agent %q", args[0])
	}
}

func fatal(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "paddock: "+f+"\n", a...)
	applog.Flush()
	os.Exit(1)
}
