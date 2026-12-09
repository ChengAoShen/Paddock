package main

// paddock term <session> [--shell | --name N] [--readonly] [--hub ID]
//              [--conversation]
//
// Attaches this terminal (raw mode) to a session's terminal: the agent's
// own interface (the session switches to terminal mode, resuming its
// conversation) or, with --shell, a shell in the session's worktree. The
// terminal keeps running when you detach (Ctrl-] or closing the window);
// run the command again to reattach. --conversation switches the session
// back to conversation mode. It goes to the local agentd, or with --hub
// (or when no agentd runs here) through a paired Hub.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"golang.org/x/term"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/pairing"
	"paddock/internal/remote"
)

func init() {
	register("term", "attach this terminal to a session's terminal (agent interface or --shell)", runTerm)
}

// detachKey (Ctrl-]) detaches without stopping the terminal.
const detachKey = 0x1d

func runTerm(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("term", flag.ExitOnError)
	shell := fs.Bool("shell", false, "a shell in the session's directory instead of the agent's interface")
	name := fs.String("name", "", "terminal name (another shell: --name shell-2)")
	readonly := fs.Bool("readonly", false, "watch without typing")
	back := fs.Bool("conversation", false, "switch the session back to conversation mode and exit")
	hubID := fs.String("hub", "", "go through this paired hub (ID or name) instead of the local agentd")
	via := fs.String("via", "", "with --hub: only try this route: lan | direct | relay")
	addr := fs.String("agentd", agentdAddr(), "the local agentd's address (default PADDOCK_AGENTD or 127.0.0.1:3536)")
	_ = fs.Parse(args)
	var session string
	if fs.NArg() > 0 {
		session = fs.Arg(0)
		_ = fs.Parse(fs.Args()[1:]) // flags may follow the session too
	}
	if session == "" || fs.NArg() != 0 {
		fatal("usage: paddock term <session> [--shell | --name N] [--readonly] [--conversation] [--hub ID] [--agentd ADDR]")
	}
	tname := *name
	if tname == "" {
		tname = agentd.TermAgent
		if *shell {
			tname = agentd.TermShell
		}
	}
	ctx := context.Background()
	c := termClient(ctx, *hubID, *via, *addr)
	defer c.Close()

	if *back {
		var meta agentd.Meta
		if err := c.Agentd().Do(ctx, "POST", "/v1/sessions/"+session+"/view", agentd.ViewRequest{View: agentd.ViewConversation}, &meta); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("session %s is back in conversation mode (%s)\n", meta.ID, meta.Status)
		return
	}

	fd := int(os.Stdin.Fd())
	cols, rows := 80, 24
	if term.IsTerminal(fd) {
		if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
			cols, rows = w, h
		}
	}
	dctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	tc, err := c.Terminal(dctx, agentd.TermOpen{Session: session, Name: tname, Cols: cols, Rows: rows, Readonly: *readonly})
	cancel()
	if err != nil {
		fatal("%v", err)
	}
	info := tc.Info()
	what := info.Command
	if info.Resumed != "" {
		what += " (resuming " + info.Resumed + ")"
	}
	fmt.Fprintf(os.Stderr, "attached to %s terminal %q: %s; Ctrl-] detaches\r\n", session, info.Name, what)
	if term.IsTerminal(fd) {
		old, err := term.MakeRaw(fd)
		if err != nil {
			fatal("raw mode: %v", err)
		}
		defer term.Restore(fd, old)
		stopResize := watchResize(func() {
			if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
				_ = tc.Resize(w, h)
			}
		})
		defer stopResize()
	}
	detached := make(chan struct{})
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(b)
			if n > 0 {
				p := b[:n]
				for i, x := range p {
					if x == detachKey {
						if i > 0 {
							_, _ = tc.Write(p[:i])
						}
						close(detached)
						return
					}
				}
				if _, werr := tc.Write(p); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	copied := make(chan struct{})
	go func() {
		_, _ = io.Copy(os.Stdout, tc)
		close(copied)
	}()
	select {
	case <-detached:
		tc.Close()
		fmt.Fprintf(os.Stderr, "\r\ndetached; the terminal keeps running (paddock term %s to come back)\r\n", session)
	case <-copied:
		if code, ok := tc.ExitCode(); ok {
			fmt.Fprintf(os.Stderr, "\r\n[%s exited with %d]\r\n", info.Command, code)
		} else {
			fmt.Fprintf(os.Stderr, "\r\n[connection closed]\r\n")
		}
		tc.Close()
	}
}

// termClient reaches agentd: the local one, or a paired Hub.
func termClient(ctx context.Context, hubID, via, addr string) *remote.Client {
	if hubID == "" && agentd.NewRemote(addr).Ping(ctx) {
		return remote.Local(remote.LocalOptions{Agentd: addr})
	}
	home := config.Home()
	store := pairing.OpenHubs(home)
	rec, err := store.Get(hubID)
	if err != nil {
		if hubID == "" {
			fatal("no agentd on %s and no paired hub (run `paddock agentd`, or `paddock join`)", addr)
		}
		fatal("%v", err)
	}
	dev, err := pairing.LoadOrCreateDevice(home)
	if err != nil {
		fatal("%v", err)
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	c, err := remote.Connect(cctx, remote.ClientOptions{Device: dev, Hub: *rec, Store: store, Only: routes(via)})
	if err != nil {
		fatal("%v", err)
	}
	return c
}
