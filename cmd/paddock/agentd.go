package main

// Agent runtime commands:
//
//	paddock agentd [--listen ADDR]          serve the agent API (default 127.0.0.1:3536)
//	        [--nodes-listen ADDR]           also accept dial-in nodes (see node.go)
//	        [--node] [--gateway-listen A]   run as a node of a Hub
//	        [--detach]                      run in the background
//	paddock run --agent ID [flags] "prompt" run an agent session in this terminal
//	paddock sessions                        list sessions

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/browser"
	"paddock/internal/config"
	"paddock/internal/library"
	"paddock/internal/nodes"
	"paddock/internal/team"
)

func init() {
	register("agentd", "serve the agent API", runAgentd)
	register("run", "run an agent session", runSession)
	register("sessions", "list agent sessions", listSessions)
}

func manager(cfg *config.Config, log *slog.Logger) *agentd.Manager {
	m, err := agentd.New(agentd.Options{Home: config.Home(), Gateway: "http://" + cfg.Listen, Log: log})
	if err != nil {
		fatal("agentd: %v", err)
	}
	m.AddRoutes(library.Routes(agentcfg.System))      // /v1/library: import, update, sync
	m.OnInstall(library.Installed(agentcfg.System))   // a program installed gets the library
	m.AddRoutes(browser.NewAPI(config.Home()).Routes) // /v1/browser: the agents' browser, for apps on other machines
	return m
}

// teamManager is a Manager with the team layer (store, `paddock` MCP bus,
// teams, conversation operations) attached. apiURL is where its API is
// served ("" when only in-process: the team layer serves one itself).
func teamManager(cfg *config.Config, log *slog.Logger, apiURL string) (*agentd.Manager, func()) {
	m, _, closeAll := teamHub(cfg, log, apiURL)
	return m, closeAll
}

// teamHub is teamManager that also returns the team layer (nil when it
// could not start).
func teamHub(cfg *config.Config, log *slog.Logger, apiURL string) (*agentd.Manager, *team.Hub, func()) {
	m := manager(cfg, log)
	h, err := team.Attach(m, team.Options{Home: config.Home(), URL: apiURL, Browser: true, Gateway: "http://" + cfg.Listen, Log: log})
	if err != nil {
		log.Warn("team layer unavailable", "err", err)
		return m, nil, m.Close
	}
	return m, h, func() { m.Close(); h.Close() }
}

func runAgentd(cfg *config.Config, log *slog.Logger, args []string) {
	fs := flag.NewFlagSet("agentd", flag.ExitOnError)
	listen := fs.String("listen", agentd.DefaultListen, "address to serve on (keep it on loopback)")
	nodeMode := fs.Bool("node", false, "run as a node of a Hub (no team layer; agents reach the Hub's gateway through --gateway-listen)")
	gwListen := fs.String("gateway-listen", fmt.Sprintf("127.0.0.1:%d", nodes.DefaultGatewayPort), "node: where agents see the Hub's gateway")
	nodesListen := fs.String("nodes-listen", "", "hub: accept dial-in nodes on this address (e.g. :3537)")
	detach := fs.Bool("detach", false, "start in the background (survives the terminal or SSH session) and return")
	_ = fs.Parse(args)
	if *detach && os.Getenv(nodes.EnvDetached) == "" {
		detachAgentd(args, *listen)
		return
	}
	if _, joined := nodes.LoadJoin(config.Home()); *nodeMode || joined {
		runNodeAgentd(log, *listen, *gwListen)
		return
	}
	m, h, closeAll := teamHub(cfg, log, "http://"+*listen)
	stopNodes := startNodeHub(cfg, log, m, h, *nodesListen)
	stopWorkflows := startWorkflows(cfg, log, m, h)
	closeTeam := closeAll
	closeAll = func() { stopWorkflows(); stopNodes(); closeTeam() }
	for _, a := range m.Agents() {
		log.Info("agent", "id", a.ID, "command", a.Command, "installed", a.Installed)
	}
	srv := &http.Server{Addr: *listen, Handler: m.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		closeAll()
		fatal("%v", err)
	}
	recordService(log, "agentd", *listen)
	log.Info("agentd listening", "addr", "http://"+*listen, "home", config.Home())
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		closeAll()
		fatal("%v", err)
	}
	closeAll()
}

type multiFlag []string

func (f *multiFlag) String() string     { return strings.Join(*f, ",") }
func (f *multiFlag) Set(v string) error { *f = append(*f, v); return nil }

// runOptions are what `paddock run` was asked for.
type runOptions struct {
	req    agentd.CreateRequest
	text   string
	images []string
	local  bool
	list   bool
}

const runUsageText = `usage: paddock run [--agent ID] [--dir D] [--worktree] [--model M] [--mode MODE] [--yes] [--image F] "prompt"
       paddock run --agent ID     (an interactive session)
       paddock run --list`

// parseRun reads `paddock run`'s arguments. With neither an agent nor a
// prompt (nor an image) it is an error: nothing is started on a guess of
// the agent, which could be someone's main account.
func parseRun(args []string, out io.Writer) (runOptions, error) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(out)
	agent := fs.String("agent", "claude", "agent id (see `paddock run --list`); either name of an agent works (agy = antigravity)")
	dir := fs.String("dir", ".", "project directory")
	wt := fs.Bool("worktree", false, "work in a new git worktree and branch")
	model := fs.String("model", "", "model to select in the agent")
	mode := fs.String("mode", "", "permission mode: ask, edit, plan, auto (the agent decides) or bypass (nothing asks), or the agent's own mode id")
	_ = fs.Bool("gateway", true, "route the agent through Paddock's gateway (the default; see --direct)")
	direct := fs.Bool("direct", false, "let the agent use its vendor directly instead of Paddock's gateway")
	yes := fs.Bool("yes", false, "run unattended: approve every permission request once, without asking")
	local := fs.Bool("local", false, "run in this process even if agentd is running")
	list := fs.Bool("list", false, "list agents and exit")
	var images multiFlag
	fs.Var(&images, "image", "attach an image file (repeatable)")
	fs.Usage = func() {
		fmt.Fprintln(out, runUsageText)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return runOptions{}, err
	}
	agentGiven := false
	fs.Visit(func(f *flag.Flag) { agentGiven = agentGiven || f.Name == "agent" })
	o := runOptions{text: strings.Join(fs.Args(), " "), images: images, local: *local, list: *list}
	o.req = agentd.CreateRequest{Agent: *agent, Dir: *dir, Worktree: *wt, Model: *model, Mode: *mode, Direct: *direct, AutoApprove: *yes}
	if !o.list && !agentGiven && strings.TrimSpace(o.text) == "" && len(images) == 0 {
		fmt.Fprintln(out, "paddock run: give a prompt or --agent ID; nothing was started")
		fs.Usage()
		return o, errRunUsage
	}
	return o, nil
}

var errRunUsage = errors.New("usage")

func runSession(cfg *config.Config, log *slog.Logger, args []string) {
	o, err := parseRun(args, os.Stderr)
	if err != nil {
		if err == flag.ErrHelp {
			return
		}
		os.Exit(2)
	}
	text, images := o.text, o.images
	local, list := &o.local, &o.list
	// Use the running agentd when there is one, so the session outlives
	// this terminal; otherwise run the session in-process.
	var b agentd.Backend
	remote := agentd.NewRemote(agentdAddr())
	var m *agentd.Manager
	if !*local && remote.Ping(context.Background()) {
		b = remote
	} else {
		var closeAll func()
		m, closeAll = teamManager(cfg, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})), "")
		b = m
		defer closeAll()
	}
	if *list {
		var agents []agentd.Agent
		if m != nil {
			agents = m.Agents()
		} else {
			agents = manager(cfg, log).Agents()
		}
		for _, a := range agents {
			mark := " "
			if a.Installed {
				mark = "*"
			}
			fmt.Printf("%s %-12s %-22s %s %s\n", mark, a.ID, a.Name, a.Command, strings.Join(a.Args, " "))
		}
		return
	}
	req := o.req
	if text != "" || len(images) > 0 {
		p, err := promptOf(text, images)
		if err != nil {
			fatal("%v", err)
		}
		req.Prompt = &p
	}
	ctx, cancelAll := context.WithCancel(context.Background())
	defer cancelAll()
	meta, err := b.Create(ctx, req)
	if err != nil {
		fatal("%v", err)
	}
	where := "in-process"
	if m == nil {
		where = "on agentd"
	}
	fmt.Fprintf(os.Stderr, "session %s (%s, %s) in %s\n", meta.ID, meta.AgentName, where, meta.Dir)
	if meta.Branch != "" {
		fmt.Fprintf(os.Stderr, "worktree branch %s\n", meta.Branch)
	}
	events, err := b.Events(ctx, meta.ID, 0)
	if err != nil {
		fatal("%v", err)
	}
	(&terminalUI{b: b, id: meta.ID, busy: req.Prompt != nil, remote: m == nil}).run(ctx, events)
}

func promptOf(text string, images []string) (agentd.PromptRequest, error) {
	p := agentd.PromptRequest{Text: text}
	for _, f := range images {
		data, err := os.ReadFile(f)
		if err != nil {
			return p, err
		}
		mt := mime.TypeByExtension(filepath.Ext(f))
		if mt == "" {
			mt = http.DetectContentType(data)
		}
		p.Images = append(p.Images, agentd.ImageInput{Data: base64.StdEncoding.EncodeToString(data), MimeType: mt})
	}
	return p, nil
}

// terminalUI prints a session's events and reads the user's answers and
// follow-up prompts from stdin.
type terminalUI struct {
	b      agentd.Backend
	id     string
	busy   bool // a turn is running or queued
	remote bool
	tools  map[string]string // tool call id -> title
	asking []agentd.Approval
	inLine bool // the cursor is mid-line
	ready  bool
}

const (
	dim   = "\x1b[2m"
	bold  = "\x1b[1m"
	reset = "\x1b[0m"
)

func (u *terminalUI) run(ctx context.Context, events <-chan agentd.Event) {
	u.tools = map[string]string{}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	eof := false
	for {
		select {
		case e, ok := <-events:
			if !ok {
				u.newline()
				fmt.Fprintln(os.Stderr, "session ended")
				return
			}
			u.show(e)
			if e.Kind == agentd.EventTurnEnd && eof && len(u.asking) == 0 {
				u.quit(ctx)
				return
			}
		case line, ok := <-lines:
			if !ok {
				lines = nil
				eof = true
				if !u.busy {
					u.quit(ctx)
					return
				}
				continue
			}
			if !u.input(ctx, strings.TrimSpace(line)) {
				u.quit(ctx)
				return
			}
		case <-sig:
			if u.busy {
				fmt.Fprintln(os.Stderr, "\ncancelling (Ctrl-C again to quit)")
				_ = u.b.Cancel(ctx, u.id)
				u.busy = false
				select {
				case <-sig:
					u.quit(ctx)
					return
				case <-time.After(2 * time.Second):
				}
				continue
			}
			u.quit(ctx)
			return
		}
	}
}

// input handles one line: an answer to the oldest pending approval, or a
// prompt. It returns false to quit.
func (u *terminalUI) input(ctx context.Context, line string) bool {
	if len(u.asking) > 0 {
		a := u.asking[0]
		choice := line
		if len(line) == 1 && line[0] >= '1' && line[0] <= '9' {
			if n := int(line[0] - '1'); n < len(a.Options) {
				choice = a.Options[n].OptionID
			}
		}
		if err := u.b.Answer(ctx, a.ID, choice); err != nil {
			fmt.Fprintf(os.Stderr, "%v; answer with a number, y, a or n\n", err)
			return true
		}
		u.asking = u.asking[1:]
		u.askNext()
		return true
	}
	switch line {
	case "":
		return true
	case "/exit", "/quit":
		return false
	case "/cancel":
		_ = u.b.Cancel(ctx, u.id)
		return true
	}
	if err := u.b.Prompt(ctx, u.id, agentd.PromptRequest{Text: line}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true
	}
	u.busy = true
	return true
}

func (u *terminalUI) quit(ctx context.Context) {
	u.newline()
	if u.remote {
		fmt.Fprintf(os.Stderr, "detached; session %s keeps running in agentd\n", u.id)
		return
	}
	_ = u.b.Stop(ctx, u.id)
}

func (u *terminalUI) newline() {
	if u.inLine {
		fmt.Println()
		u.inLine = false
	}
}

func (u *terminalUI) printf(f string, a ...any) {
	u.newline()
	fmt.Printf(f, a...)
}

func (u *terminalUI) askNext() {
	if len(u.asking) == 0 {
		return
	}
	a := u.asking[0]
	title := a.ToolCall.Title
	if title == "" {
		title = u.tools[a.ToolCall.ToolCallID]
	}
	u.printf("%s? permission: %s%s\n", bold, title, reset)
	if len(a.ToolCall.RawInput) > 0 && len(a.ToolCall.RawInput) < 400 {
		u.printf("  %s%s%s\n", dim, a.ToolCall.RawInput, reset)
	}
	for i, o := range a.Options {
		fmt.Printf("  %d) %s [%s]\n", i+1, o.Name, o.Kind)
	}
	fmt.Print("choose: ")
}

func (u *terminalUI) show(e agentd.Event) {
	switch e.Kind {
	case agentd.EventReady:
		var r struct {
			Agent *acp.Implementation `json:"agent"`
			Model string              `json:"model"`
		}
		_ = json.Unmarshal(e.Data, &r)
		name := "agent"
		if r.Agent != nil {
			name = r.Agent.Name + " " + r.Agent.Version
		}
		if r.Model != "" {
			name += ", model " + r.Model
		}
		u.ready = true
		u.printf("%s[%s ready]%s\n", dim, name, reset)
		if !u.busy {
			fmt.Print("> ")
		}
	case agentd.EventPrompt:
		var p agentd.PromptRecord
		_ = json.Unmarshal(e.Data, &p)
		extra := ""
		if len(p.Images) > 0 {
			extra = fmt.Sprintf(" (+%d image)", len(p.Images))
		}
		u.printf("%s> %s%s%s\n", bold, p.Text, extra, reset)
	case agentd.EventUpdate:
		var n acp.SessionNotification
		if json.Unmarshal(e.Data, &n) != nil {
			return
		}
		up := n.Update
		switch up.Kind {
		case acp.UpdateAgentMessage:
			if up.Content != nil && up.Content.Type == acp.BlockText {
				fmt.Print(up.Content.Text)
				u.inLine = !strings.HasSuffix(up.Content.Text, "\n")
			}
		case acp.UpdateAgentThought:
			if up.Content != nil {
				fmt.Print(dim + up.Content.Text + reset)
				u.inLine = !strings.HasSuffix(up.Content.Text, "\n")
			}
		case acp.UpdateToolCall:
			t := up.ToolCall
			u.tools[t.ToolCallID] = t.Title
			u.printf("%s[tool] %s (%s)%s\n", dim, t.Title, t.Kind, reset)
		case acp.UpdateToolCallUpdate:
			t := up.ToolCall
			if t.Title != "" {
				u.tools[t.ToolCallID] = t.Title
			}
			if t.Status == acp.ToolCompleted || t.Status == acp.ToolFailed {
				u.printf("%s[tool] %s: %s%s\n", dim, u.tools[t.ToolCallID], t.Status, reset)
			}
		case acp.UpdatePlan:
			u.printf("%s[plan]%s\n", dim, reset)
			for _, p := range up.Plan {
				fmt.Printf("%s  - [%s] %s%s\n", dim, p.Status, p.Content, reset)
			}
		case acp.UpdateCurrentMode:
			u.printf("%s[mode %s]%s\n", dim, up.ModeID, reset)
		}
	case agentd.EventPermission:
		var a agentd.Approval
		_ = json.Unmarshal(e.Data, &a)
		u.asking = append(u.asking, a)
		if len(u.asking) == 1 {
			u.askNext()
		}
	case agentd.EventResolved:
		var r agentd.Resolution
		_ = json.Unmarshal(e.Data, &r)
		for i, a := range u.asking {
			if a.ID == r.ID { // answered elsewhere (another client) or cancelled
				u.asking = append(u.asking[:i], u.asking[i+1:]...)
				u.printf("%s[permission %s %s]%s\n", dim, r.Outcome, r.Kind, reset)
				if i == 0 {
					u.askNext()
				}
				break
			}
		}
		if r.Auto {
			u.printf("%s[auto-approved %s]%s\n", dim, r.OptionID, reset)
		}
	case agentd.EventTurnEnd:
		var r map[string]string
		_ = json.Unmarshal(e.Data, &r)
		why := r["stop_reason"]
		if r["error"] != "" {
			why = "error: " + r["error"]
		}
		u.printf("%s[turn ended: %s]%s\n> ", dim, why, reset)
		u.busy = false
	case agentd.EventCheckpoint:
		var c struct {
			N int `json:"n"`
		}
		_ = json.Unmarshal(e.Data, &c)
		if c.N > 0 {
			u.printf("%s[checkpoint %d]%s\n", dim, c.N, reset)
		}
	case agentd.EventError, agentd.EventNotice:
		var r map[string]string
		_ = json.Unmarshal(e.Data, &r)
		u.newline()
		fmt.Fprintf(os.Stderr, "[%s] %s\n", e.Kind, r["message"])
	}
}

func listSessions(cfg *config.Config, log *slog.Logger, args []string) {
	var list []agentd.Meta
	var err error
	if r := agentd.NewRemote(agentdAddr()); r.Ping(context.Background()) {
		list, err = r.Sessions(context.Background())
	} else {
		list, err = manager(cfg, log).Sessions()
	}
	if err != nil {
		fatal("%v", err)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tAGENT\tSTATUS\tTURNS\tUPDATED\tDIR\tTITLE")
	for _, s := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\t%s\n", s.ID, s.Agent, s.Status, s.Turns, s.Updated.Local().Format("01-02 15:04"), s.Dir, s.Title)
	}
	_ = w.Flush()
}
