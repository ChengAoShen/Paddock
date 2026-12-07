package main

// Workflow commands (they talk to the running agentd):
//
//	paddock workflow list                         built-in and saved workflows
//	paddock workflow start [flags] WORKFLOW "goal" start one (a kind or a saved id)
//	paddock workflow runs [--status S] [--workflow W]
//	paddock workflow show RUN
//	paddock workflow stop|pause|resume RUN
//	paddock workflow continue|end APPROVAL        answer a limit approval
//	paddock schedule add --cron "0 9 * * 1-5" [--tz Zone] [--missed skip|once|all] WORKFLOW "goal"
//	paddock schedule list | rm ID | run ID
//	paddock trigger add --kind git|github|files|webhook [flags] WORKFLOW "goal"
//	paddock trigger list | rm ID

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
	register("workflow", "start and follow workflows: loops, review loops, pipelines, watches (needs agentd)", runWorkflowCmd)
	register("schedule", "start workflows on a cron schedule (needs agentd)", runScheduleCmd)
	register("trigger", "start workflows on git pushes, GitHub events, file changes, webhooks (needs agentd)", runTriggerCmd)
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

func agentdBase() string {
	if !agentd.NewRemote(agentd.DefaultListen).Ping(context.Background()) {
		fatal("agentd is not running (start it with `paddock agentd`)")
	}
	return "http://" + agentd.DefaultListen
}

// startFlags are the flags shared by workflow start, schedule add and
// trigger add.
type startFlags struct {
	project, dir, agent, model, reviewer, stop, stopCmd, title string
	maxIter                                                    int
	maxCost                                                    float64
	maxDur                                                     time.Duration
	yes                                                        bool
	stages                                                     multiFlag
}

func (s *startFlags) add(fs *flag.FlagSet) {
	fs.StringVar(&s.project, "project", "", "project id (default: --dir)")
	fs.StringVar(&s.dir, "dir", ".", "project directory")
	fs.StringVar(&s.agent, "agent", "", "agent (lead / loop agent / review author)")
	fs.StringVar(&s.model, "model", "", "model for --agent")
	fs.StringVar(&s.reviewer, "reviewer", "", "review: the reviewer agent[:model] (another vendor)")
	fs.StringVar(&s.stop, "until", "", "loop: stop condition: tests | command | judge | report")
	fs.StringVar(&s.stopCmd, "cmd", "", "loop: the command (or test command) that must exit 0")
	fs.Var(&s.stages, "stage", "pipeline: name=agent[:model]=prompt (repeatable, in order)")
	fs.IntVar(&s.maxIter, "max-iterations", 0, "limit: iterations / rounds / events")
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
	if s.stop != "" || s.stopCmd != "" {
		k := s.stop
		if k == "" {
			k = workflow.StopCommand
		}
		d.Loop, set = &workflow.Loop{Stop: workflow.StopCondition{Kind: k, Command: s.stopCmd}}, true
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
  e.g. paddock workflow start loop --until tests "make the tests pass"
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
		n := fs.Int("n", 30, "how many")
		_ = fs.Parse(args[1:])
		q := url.Values{"status": {*status}, "workflow": {*wf}, "limit": {fmt.Sprint(*n)}}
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

func runScheduleCmd(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 {
		fatal("usage: paddock schedule add | list | rm | run")
	}
	base := agentdBase()
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("schedule add", flag.ExitOnError)
		cron := fs.String("cron", "", `cron expression, e.g. "0 9 * * 1-5" or @daily`)
		tz := fs.String("tz", "", "time zone (IANA, e.g. Europe/Berlin; default this machine's)")
		missed := fs.String("missed", "skip", "runs missed while asleep: skip | once | all")
		name := fs.String("name", "", "name")
		var sf startFlags
		sf.add(fs)
		_ = fs.Parse(args[1:])
		if *cron == "" || fs.NArg() < 1 {
			fatal(`usage: paddock schedule add --cron "0 9 * * 1-5" [--tz Zone] [--missed skip|once|all] WORKFLOW "goal"`)
		}
		project, dir := sf.where()
		s := workflow.Schedule{Name: *name, Cron: *cron, TZ: *tz, Missed: *missed, Workflow: fs.Arg(0), Project: project, Dir: dir,
			Goal: strings.Join(fs.Args()[1:], " "), Definition: sf.definition(fs.Arg(0))}
		apiDo("POST", base+"/v1/schedules", s, &s)
		fmt.Printf("schedule %s: next run %s\n", s.ID, s.NextRun.Local().Format("Mon 2006-01-02 15:04 MST"))
	case "list":
		var list []workflow.Schedule
		apiDo("GET", base+"/v1/schedules", nil, &list)
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, s := range list {
			next := "-"
			if s.NextRun != nil && !s.Paused {
				next = s.NextRun.Local().Format("01-02 15:04")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\tnext %s\t%d runs\t%s\n", s.ID, s.Cron, s.TZ, next, s.Runs, s.Name)
		}
		tw.Flush()
	case "rm", "remove", "delete":
		if len(args) < 2 {
			fatal("usage: paddock schedule rm ID")
		}
		apiDo("DELETE", base+"/v1/schedules/"+args[1], nil, nil)
		fmt.Println("removed", args[1])
	case "run":
		if len(args) < 2 {
			fatal("usage: paddock schedule run ID")
		}
		var r workflow.Run
		apiDo("POST", base+"/v1/schedules/"+args[1]+"/run", map[string]any{}, &r)
		fmt.Printf("run %s started\n", r.ID)
	default:
		fatal("unknown schedule command %q", args[0])
	}
}

func runTriggerCmd(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 {
		fatal("usage: paddock trigger add | list | rm")
	}
	base := agentdBase()
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("trigger add", flag.ExitOnError)
		kind := fs.String("kind", "", "git | github | files | webhook")
		branch := fs.String("branch", "", "git: branch or ref (default the current branch); github: branch for ci_failed")
		repo := fs.String("repo", "", "github: owner/name (default from origin)")
		events := fs.String("events", "", "github: pr_opened,ci_failed")
		patterns := fs.String("patterns", "", "files: comma-separated globs (** spans directories)")
		debounce := fs.Duration("debounce", 0, "files: quiet time before firing (default 2s)")
		interval := fs.Duration("interval", 0, "github: poll interval (default 5m, at least 1m)")
		name := fs.String("name", "", "name")
		var sf startFlags
		sf.add(fs)
		_ = fs.Parse(args[1:])
		if *kind == "" || fs.NArg() < 1 {
			fatal(`usage: paddock trigger add --kind git|github|files|webhook [flags] WORKFLOW "goal"`)
		}
		project, dir := sf.where()
		t := workflow.Trigger{Name: *name, Kind: *kind, Branch: *branch, Repo: *repo, Workflow: fs.Arg(0), Project: project, Dir: dir,
			Goal: strings.Join(fs.Args()[1:], " "), Definition: sf.definition(fs.Arg(0)), Debounce: workflow.Duration(*debounce), Interval: workflow.Duration(*interval)}
		if *events != "" {
			t.Events = strings.Split(*events, ",")
		}
		if *patterns != "" {
			t.Patterns = strings.Split(*patterns, ",")
		}
		apiDo("POST", base+"/v1/triggers", t, &t)
		fmt.Printf("trigger %s (%s)\n", t.ID, t.Kind)
		if t.Kind == workflow.TriggerWebhook {
			fmt.Printf("POST %s/v1/hooks/%s with header \"Authorization: Bearer %s\"\n", base, t.ID, t.Token)
		}
	case "list":
		var list []workflow.Trigger
		apiDo("GET", base+"/v1/triggers", nil, &list)
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, t := range list {
			state := "on"
			if t.Paused {
				state = "paused"
			}
			last := "-"
			if t.LastFired != nil {
				last = t.LastFired.Local().Format("01-02 15:04")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\tfired %d (last %s)\t%s\t%s\n", t.ID, t.Kind, state, t.Fired, last, t.Name, t.LastError)
		}
		tw.Flush()
	case "rm", "remove", "delete":
		if len(args) < 2 {
			fatal("usage: paddock trigger rm ID")
		}
		apiDo("DELETE", base+"/v1/triggers/"+args[1], nil, nil)
		fmt.Println("removed", args[1])
	default:
		fatal("unknown trigger command %q", args[0])
	}
}

// badgeText shows a run's badge keys after its kind: " [loop,schedule]".
func badgeText(b workflow.Badges) string {
	if len(b) == 0 {
		return ""
	}
	return " [" + strings.Join(b, ",") + "]"
}
