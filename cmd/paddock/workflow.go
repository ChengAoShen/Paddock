package main

// Workflow commands (they talk to the running agentd):
//
//	paddock workflow list                         built-in and saved workflows
//	paddock workflow start [flags] WORKFLOW "goal" start one (a kind or a saved id)
//	paddock workflow runs [--status S] [--workflow W] [--rule R]
//	paddock workflow show RUN
//	paddock workflow stop|pause|resume RUN
//	paddock workflow continue|end APPROVAL        answer a limit approval
//
// What starts work by itself is a rule (rule.go); schedule and trigger
// are their old names and only say so.

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/team"
	"paddock/internal/workflow"
)

func init() {
	register("workflow", "start and follow workflows: goals, review loops, pipelines (needs agentd)", runWorkflowCmd)
	// The old names of `paddock rule`.
	register("schedule", "schedule: an old name; use paddock rule", movedToRule)
	register("trigger", "trigger: an old name; use paddock rule", movedToRule)
}

func movedToRule(cfg *config.Config, log *slog.Logger, args []string) {
	fmt.Fprintln(os.Stderr, "schedules and triggers are rules now: paddock rule list | add | rm | run | enable | disable (paddock help rule)")
	os.Exit(2)
}

// startWorkflows opens the workflow engine on agentd (routes, scheduler,
// triggers); the returned func closes it.
func startWorkflows(cfg *config.Config, log *slog.Logger, m *agentd.Manager, h *team.Hub) func() {
	if h == nil {
		return func() {}
	}
	e, err := workflow.Install(m, h, workflow.Options{Home: config.Home(), Gateway: "http://" + cfg.Listen, Log: log})
	if err != nil {
		log.Warn("workflow engine unavailable", "err", err)
		return func() {}
	}
	return func() { _ = e.Close() }
}

// agentdBase is the running agentd's API: PADDOCK_AGENTD (as paddock goal
// has it), else the default address.
func agentdBase() string {
	addr := agentd.DefaultListen
	if u := os.Getenv("PADDOCK_AGENTD"); u != "" {
		addr = strings.TrimPrefix(strings.TrimRight(u, "/"), "http://")
	}
	if !agentd.NewRemote(addr).Ping(context.Background()) {
		fatal("agentd is not running at %s (start it with `paddock agentd`, or set PADDOCK_AGENTD)", addr)
	}
	return "http://" + addr
}

// startFlags are the flags shared by workflow start and rule add.
type startFlags struct {
	project, dir, agent, model, reviewer, title string
	maxIter                                     int
	maxCost                                     float64
	maxDur                                      time.Duration
	yes                                         bool
	stages                                      multiFlag
}

func (s *startFlags) add(fs *flag.FlagSet) {
	fs.StringVar(&s.project, "project", "", "project id (default: --dir)")
	fs.StringVar(&s.dir, "dir", ".", "project directory")
	fs.StringVar(&s.agent, "agent", "", "agent (lead / the goal's agent / review author)")
	fs.StringVar(&s.model, "model", "", "model for --agent")
	fs.StringVar(&s.reviewer, "reviewer", "", "review: the reviewer agent[:model] (another vendor)")
	fs.Var(&s.stages, "stage", "pipeline: name=agent[:model]=prompt (repeatable, in order)")
	fs.IntVar(&s.maxIter, "max-iterations", 0, "limit: review rounds / pipeline stages")
	fs.Float64Var(&s.maxCost, "max-cost", 0, "limit: cost in USD")
	fs.DurationVar(&s.maxDur, "max-time", 0, "limit: running time (e.g. 2h)")
	fs.BoolVar(&s.yes, "yes", false, "approve every permission request of the agents")
	fs.StringVar(&s.title, "title", "", "title")
}

// definition builds the overlay a start sends (nil when nothing is set).
func (s *startFlags) definition(kind string) *workflow.Definition {
	d := &workflow.Definition{AutoApprove: s.yes}
	set := s.yes
	if s.agent != "" {
		d.Lead, set = workflow.Member{Agent: s.agent, Model: s.model}, true
	}
	if s.reviewer != "" || kind == workflow.KindReview && s.agent != "" {
		a, m, _ := strings.Cut(s.reviewer, ":")
		d.Review = &workflow.Review{Author: workflow.Member{Agent: s.agent, Model: s.model}, Reviewer: workflow.Member{Agent: a, Model: m}, MaxRounds: s.maxIter}
		set = true
	}
	for _, st := range s.stages {
		parts := strings.SplitN(st, "=", 3)
		if len(parts) != 3 {
			fatal("--stage wants name=agent[:model]=prompt")
		}
		a, m, _ := strings.Cut(parts[1], ":")
		if d.Pipeline == nil {
			d.Pipeline = &workflow.Pipeline{}
		}
		d.Pipeline.Stages = append(d.Pipeline.Stages, workflow.Stage{Name: parts[0], Member: workflow.Member{Agent: a, Model: m}, Prompt: parts[2]})
		set = true
	}
	if s.maxIter > 0 || s.maxCost > 0 || s.maxDur > 0 {
		d.Limits, set = workflow.Limits{MaxIterations: s.maxIter, MaxCost: s.maxCost, MaxDuration: workflow.Duration(s.maxDur)}, true
	}
	if !set {
		return nil
	}
	return d
}

func (s *startFlags) where() (project, dir string) {
	if s.project != "" {
		return s.project, ""
	}
	dir = s.dir
	if dir == "." || dir == "" {
		dir, _ = os.Getwd()
	}
	return "", dir
}

func runWorkflowCmd(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 {
		fatal("usage: paddock workflow list | start | runs | show | stop | pause | resume | continue | end")
	}
	base := agentdBase()
	switch args[0] {
	case "list":
		var list []workflow.Definition
		apiDo("GET", base+"/v1/workflows", nil, &list)
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, d := range list {
			src := "saved"
			if d.Builtin {
				src = "built-in"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", d.ID, d.Kind, src, d.Name)
		}
		tw.Flush()
	case "start":
		fs := flag.NewFlagSet("workflow start", flag.ExitOnError)
		var sf startFlags
		sf.add(fs)
		fs.Usage = func() {
			fmt.Fprintln(os.Stderr, `usage: paddock workflow start [flags] WORKFLOW "goal"
  e.g. paddock workflow start goal "make the tests pass"
       paddock workflow start review --agent claude --reviewer codex "add retries to the client"
       paddock workflow start pipeline "add a settings page"`)
			fs.PrintDefaults()
		}
		_ = fs.Parse(args[1:])
		if fs.NArg() < 1 {
			fs.Usage()
			os.Exit(2)
		}
		wf := fs.Arg(0)
		if wf == workflow.KindLoop {
			// The loop is gone: the session goal does its work (the agent,
			// or its program's own /goal, says when it is met).
			fmt.Fprintln(os.Stderr, "a loop is a goal now: starting an agent with the goal set")
			wf = workflow.KindGoal
		}
		project, dir := sf.where()
		req := workflow.StartRequest{Workflow: wf, Project: project, Dir: dir, Goal: strings.Join(fs.Args()[1:], " "), Title: sf.title,
			Definition: sf.definition(wf)}
		var r workflow.Run
		apiDo("POST", base+"/v1/workflows/start", req, &r)
		fmt.Printf("run %s (%s) started\n", r.ID, r.Kind)
		fmt.Printf("follow: paddock workflow show %s\n", r.ID)
	case "runs":
		fs := flag.NewFlagSet("workflow runs", flag.ExitOnError)
		status := fs.String("status", "", "only runs with this status")
		wf := fs.String("workflow", "", "only runs of this workflow")
		rule := fs.String("rule", "", "only runs of this rule")
		n := fs.Int("n", 30, "how many")
		_ = fs.Parse(args[1:])
		q := url.Values{"status": {*status}, "workflow": {*wf}, "rule": {*rule}, "limit": {fmt.Sprint(*n)}}
		var list []workflow.Run
		apiDo("GET", base+"/v1/workflows/runs?"+q.Encode(), nil, &list)
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, r := range list {
			fmt.Fprintf(tw, "%s\t%s%s\t%s\t%d\t$%.2f\t%s\t%s\n", r.ID, r.Kind, badgeText(r.Badges), r.Status, r.Iteration, r.Cost, r.Started.Local().Format("01-02 15:04"), r.Name)
		}
		tw.Flush()
	case "show":
		if len(args) < 2 {
			fatal("usage: paddock workflow show RUN")
		}
		var r workflow.Run
		apiDo("GET", base+"/v1/workflows/runs/"+args[1], nil, &r)
		fmt.Printf("%s  %s%s  %s", r.ID, r.Kind, badgeText(r.Badges), r.Status)
		if r.Reason != "" {
			fmt.Printf(" (%s)", r.Reason)
		}
		fmt.Printf("\n%s\nteam %s  iteration %d  cost $%.2f  elapsed %s\n", r.Name, r.Team, r.Iteration, r.Cost, r.Elapsed.D().Round(time.Second))
		for _, s := range r.Steps {
			fmt.Printf("  %2d %-9s %-8s %-9s %s %s\n", s.N, s.Kind, s.Status, s.Verdict, s.Session, firstLineOf(s.Summary, 80))
		}
		if r.Approval != "" {
			fmt.Printf("waiting: paddock workflow continue %s   (or: paddock workflow end %s)\n", r.Approval, r.Approval)
		}
	case "stop", "pause", "resume":
		if len(args) < 2 {
			fatal("usage: paddock workflow %s RUN", args[0])
		}
		var r workflow.Run
		apiDo("POST", base+"/v1/workflows/runs/"+args[1]+"/"+args[0], map[string]any{}, &r)
		fmt.Printf("run %s: %s\n", r.ID, r.Status)
	case "continue", "end":
		if len(args) < 2 {
			fatal("usage: paddock workflow %s APPROVAL", args[0])
		}
		d := "continue"
		if args[0] == "end" {
			d = "stop"
		}
		var r workflow.Run
		apiDo("POST", base+"/v1/workflows/approvals/"+args[1]+"/answer", workflow.AnswerRequest{Decision: d}, &r)
		fmt.Printf("run %s: %s\n", r.ID, r.Status)
	default:
		fatal("unknown workflow command %q", args[0])
	}
}

// badgeText shows a run's badge keys after its kind: " [loop,schedule]".
func badgeText(b workflow.Badges) string {
	if len(b) == 0 {
		return ""
	}
	return " [" + strings.Join(b, ",") + "]"
}
