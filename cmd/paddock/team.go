package main

// Team commands:
//
//	paddock mcp-bus                     the `paddock` MCP server (agentd starts it per session)
//	paddock team start [flags] "task"   start a team on the running agentd
//	paddock team list | show ID | messages ID | watch ID

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/mcpbus"
	"paddock/internal/team"
)

func init() {
	register("mcp-bus", "the paddock MCP server (started by agentd)", func(cfg *config.Config, log *slog.Logger, args []string) {
		if err := mcpbus.Main(); err != nil {
			fatal("%v", err)
		}
	})
	register("team", "start and watch agent teams (needs agentd)", runTeam)
}

func runTeam(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 {
		fatal("usage: paddock team start|list|show|messages|watch")
	}
	base := "http://" + agentdAddr()
	if !agentd.NewRemote(agentdAddr()).Ping(context.Background()) {
		fatal("agentd is not running at %s (start it with `paddock agentd`, or set PADDOCK_AGENTD)", agentdAddr())
	}
	switch args[0] {
	case "start":
		fs := flag.NewFlagSet("team start", flag.ExitOnError)
		template := fs.String("template", "", "single | lead_workers | versions (default: lead_workers with workers, else single)")
		dir := fs.String("dir", ".", "project directory")
		lead := fs.String("lead", "claude", "lead agent")
		leadModel := fs.String("lead-model", "", "lead model")
		leadMode := fs.String("lead-mode", "", "lead mode")
		var workers multiFlag
		fs.Var(&workers, "worker", "worker agent[:model] (repeatable)")
		yes := fs.Bool("yes", false, "approve every permission request")
		_ = fs.Bool("gateway", true, "route the agents through Paddock's gateway (the default; see --direct)")
		direct := fs.Bool("direct", false, "let the agents use their vendors directly instead of Paddock's gateway")
		pool := fs.Bool("pool", false, "send the agents through the quota pool even where an agent's default is direct")
		only := fs.String("only", "", "hold the agents to one vendor's own accounts through the gateway (claude, codex)")
		title := fs.String("title", "", "task title")
		_ = fs.Parse(args[1:])
		wd, _ := os.Getwd()
		if *dir == "." {
			*dir = wd
		}
		req := team.CreateTeamRequest{Title: *title, Description: strings.Join(fs.Args(), " "), Dir: *dir, Template: *template,
			Lead: team.MemberSpec{Agent: *lead, Model: *leadModel, Mode: *leadMode}, AutoApprove: *yes, Direct: *direct, Pool: *pool, Only: *only}
		for _, w := range workers {
			a, m, _ := strings.Cut(w, ":")
			req.Workers = append(req.Workers, team.MemberSpec{Agent: a, Model: m})
		}
		var ts team.TeamStatus
		apiDo("POST", base+"/v1/teams", req, &ts)
		fmt.Printf("team %s (%s), lead session %s\n", ts.ID, ts.Template, ts.Lead)
		fmt.Printf("watch: paddock team watch %s\n", ts.ID)
	case "list":
		var list []team.TeamStatus
		apiDo("GET", base+"/v1/teams", nil, &list)
		for _, t := range list {
			fmt.Printf("%s  %-9s %-13s %d members  %s\n", t.ID, t.State, t.Template, len(t.Members), t.Name)
		}
	case "show", "messages":
		if len(args) < 2 {
			fatal("usage: paddock team %s ID", args[0])
		}
		path := "/v1/teams/" + args[1]
		if args[0] == "messages" {
			path += "/messages"
		}
		var v any
		apiDo("GET", base+path, nil, &v)
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
	case "watch":
		if len(args) < 2 {
			fatal("usage: paddock team watch ID")
		}
		res, err := http.Get(base + "/v1/teams/" + args[1] + "/events")
		if err != nil {
			fatal("%v", err)
		}
		defer res.Body.Close()
		buf := make([]byte, 64<<10)
		var line bytes.Buffer
		for {
			n, err := res.Body.Read(buf)
			line.Write(buf[:n])
			for {
				b := line.Bytes()
				i := bytes.IndexByte(b, '\n')
				if i < 0 {
					break
				}
				l := string(b[:i])
				line.Next(i + 1)
				if data, ok := strings.CutPrefix(l, "data: "); ok {
					var e struct {
						Time time.Time       `json:"time"`
						Kind string          `json:"kind"`
						Data json.RawMessage `json:"data"`
					}
					_ = json.Unmarshal([]byte(data), &e)
					d := string(e.Data)
					if len(d) > 300 {
						d = d[:300] + "…"
					}
					fmt.Printf("%s %-11s %s\n", e.Time.Local().Format("15:04:05"), e.Kind, d)
				}
			}
			if err != nil {
				return
			}
		}
	default:
		fatal("unknown team command %q", args[0])
	}
}

func apiDo(method, url string, body, out any) {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, r)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fatal("%v", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		fatal("%s %s: %s", method, url, strings.TrimSpace(string(b)))
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			fatal("%v", err)
		}
	}
}
