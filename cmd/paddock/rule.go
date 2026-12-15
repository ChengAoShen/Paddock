package main

// paddock rules: what starts work by itself (they talk to the running
// agentd).

import (
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"

	"paddock/internal/config"
	"paddock/internal/team"
	"paddock/internal/workflow"
)

const ruleUsage = `paddock rules: what starts work by itself: WHEN → WHERE → WHAT

Usage:
  paddock rules [list] [--json]
  paddock rules add --when KIND [FLAGS] "text"     the text is the task, the goal or the hand-off's note
  paddock rules remove|run|enable|disable ID       run: now, as if its time or event had come
  paddock rules runs ID [--json]                   its runs, newest first

They need the Hub's agent service (paddock hub start).
WHEN (--when):
  schedule  --cron "0 9 * * 1-5" [--tz Zone] [--missed skip|once|all]
  git       [--branch main]                       new commits on a branch
  github    [--repo o/r] [--events pr_opened,ci_failed] [--branch B] [--interval 5m]
  files     [--patterns "src/**/*.go,*.md"] [--dirs src] [--debounce 2s]
  webhook                                         POST /v1/hooks/ID with the rule's token
  watch     --source pr --pr 12 | --source ci --ref main | --source deploy --command CMD [--until REGEXP]
            until the PR is merged or closed, CI passes, the deploy check passes
  done      --place SESSION                       a place finished its work
WHERE: --to SESSION (a place: whoever has it now), or a new team each time:
  [--dir D | --project P] [--shape single|lead_workers|versions|review|pipeline|SAVED] [--agent A --model M …]
WHAT (--do): task (default) | goal | handoff (to --to, with the finished place's result) |
  review (--to's changes: [--review-what uncommitted|branch|commit] [--review-base B] [--review-commit C]
          [--review-by self|advisor|SESSION|agent[:model]]; the text is a note to the reviewer)
Examples:
  paddock rules add --when schedule --cron "0 9 * * 1-5" --do goal "keep the build green"
  paddock rules add --when github --events pr_opened --to SESSION --do review --review-what branch --review-by codex
  paddock rules add --when done --place s_writer --to s_reviewer --do handoff "check it"`

func init() {
	register(&command{name: "rules", group: groupWork, usage: ruleUsage,
		summary: "what starts work by itself: schedules, git, GitHub, files, webhooks", run: runRuleCmd})
}

func runRuleCmd(cfg *config.Config, log *slog.Logger, args []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		args = append([]string{"list"}, args...)
	}
	sub := args[0]
	var flags map[string]string
	if sub != "add" {
		args, flags = parseArgs(args, nil, "json")
	}
	base := agentdBase() + "/v1/workflows/rules"
	need := func() string {
		if len(args) < 2 {
			usageFail("paddock rules %s ID", args[0])
		}
		return url.PathEscape(args[1])
	}
	switch sub {
	case "list", "ls":
		var list []workflow.AutoRule
		apiDo("GET", base, nil, &list)
		if has(flags, "json") {
			if list == nil {
				list = []workflow.AutoRule{}
			}
			printJSON(list)
			return
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, r := range list {
			state := "on"
			switch {
			case r.Ended != "":
				state = "ended: " + r.Ended
			case r.Disabled:
				state = "off"
			}
			last := "-"
			if r.LastRun != nil {
				last = r.LastRun.Local().Format("01-02 15:04")
			}
			next := ""
			if r.NextRun != nil && !r.Disabled {
				next = "next " + r.NextRun.Local().Format("01-02 15:04")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s → %s → %s\t%d runs (last %s)\t%s\t%s\t%s\n", r.ID, state, whenText(r.When), whereText(r.Where), r.What.Do,
				r.Runs, last, next, r.Name, r.LastError)
		}
		tw.Flush()
	case "add":
		r := ruleFlags(args[1:])
		apiDo("POST", base, r, &r)
		fmt.Printf("rule %s: %s\n", r.ID, r.Name)
		if r.NextRun != nil {
			fmt.Printf("next run %s\n", r.NextRun.Local().Format("Mon 2006-01-02 15:04 MST"))
		}
		if r.When.Kind == workflow.WhenWebhook {
			fmt.Printf("POST %s/v1/hooks/%s with header \"Authorization: Bearer %s\"\n", agentdBase(), r.ID, r.When.Token)
		}
	case "remove", "rm", "delete":
		apiDo("DELETE", base+"/"+need(), nil, nil)
		fmt.Println("removed", args[1])
	case "run":
		var run workflow.Run
		apiDo("POST", base+"/"+need()+"/run", map[string]any{}, &run)
		if run.ID == "" {
			fmt.Println("done")
			return
		}
		fmt.Printf("run %s started\nfollow: paddock workflows show %s\n", run.ID, run.ID)
	case "enable", "disable":
		var r workflow.AutoRule
		apiDo("POST", base+"/"+need()+"/"+args[0], map[string]any{}, &r)
		fmt.Printf("rule %s: %sd\n", r.ID, args[0])
	case "runs":
		var list []workflow.Run
		apiDo("GET", base+"/"+need()+"/runs?limit=30", nil, &list)
		if has(flags, "json") {
			if list == nil {
				list = []workflow.Run{}
			}
			printJSON(list)
			return
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, r := range list {
			sess := r.Root
			if len(r.Steps) > 0 {
				sess = r.Steps[len(r.Steps)-1].Session
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.Status, r.Started.Local().Format("01-02 15:04"), sess, firstLineOf(firstNonEmptyStr(r.Reason, r.Name), 80))
		}
		tw.Flush()
	default:
		unknownSub("rules", sub)
	}
}

// ruleFlags reads rule add's flags into a rule.
func ruleFlags(args []string) workflow.AutoRule {
	fs := flag.NewFlagSet("rules add", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, ruleUsage)
		fs.PrintDefaults()
	}
	var r workflow.AutoRule
	w := &r.When
	fs.StringVar(&r.Name, "name", "", "name (default: from the text and WHEN)")
	fs.StringVar(&w.Kind, "when", "", "schedule | git | github | files | webhook | watch | done")
	fs.StringVar(&w.Cron, "cron", "", `schedule: a cron expression, e.g. "0 9 * * 1-5" or @daily`)
	fs.StringVar(&w.TZ, "tz", "", "schedule: time zone (IANA; default this machine's)")
	fs.StringVar(&w.Missed, "missed", "", "schedule: runs missed while asleep: skip | once | all")
	fs.StringVar(&w.Branch, "branch", "", "git: the branch (default the current one); github: ci_failed's branch")
	fs.StringVar(&w.Repo, "repo", "", "github, watch: owner/name (default from origin)")
	events := fs.String("events", "", "github: pr_opened,ci_failed")
	interval := fs.Duration("interval", 0, "github: poll interval (default 5m); watch: check interval (default 1m)")
	patterns := fs.String("patterns", "", "files: comma-separated globs (** spans directories)")
	dirs := fs.String("dirs", "", "files: comma-separated directories under the folder")
	debounce := fs.Duration("debounce", 0, "files: quiet time before firing (default 2s)")
	fs.StringVar(&w.Source, "source", "", "watch: pr | ci | deploy")
	fs.IntVar(&w.PR, "pr", 0, "watch: the pull request number")
	fs.StringVar(&w.Ref, "ref", "", "watch: the branch or sha whose CI to watch")
	fs.StringVar(&w.Command, "command", "", "watch: the deploy check command")
	fs.StringVar(&w.Until, "until", "", "watch: a regexp on the deploy check's output that means done (default: it exits 0)")
	fs.StringVar(&w.Place, "place", "", "done: the place (session) whose finished work starts the rule")
	fs.StringVar(&w.Overlap, "overlap", "", "skip (default: no run while its last one goes on) | allow")
	cooldown := fs.Duration("cooldown", 0, "least time between two runs")
	fs.StringVar(&r.Where.Place, "to", "", "a place (session) the work goes to, instead of a new team")
	fs.StringVar(&r.Where.Workflow, "shape", "", "a new team's shape: single | lead_workers | versions | review | pipeline | a saved workflow")
	fs.StringVar(&r.What.Do, "do", "task", "task | goal | handoff | review")
	rvWhat := fs.String("review-what", "", "review: uncommitted (default) | branch | commit")
	rvBase := fs.String("review-base", "", "review: the branch to compare with (default main)")
	rvCommit := fs.String("review-commit", "", "review: the commit")
	rvBy := fs.String("review-by", "", "review: self (default) | advisor | SESSION | agent[:model]")
	var sf startFlags
	sf.add(fs)
	_ = fs.Parse(args)
	if w.Kind == "" {
		fs.Usage()
		os.Exit(2)
	}
	w.Interval, w.Debounce, w.Cooldown = workflow.Duration(*interval), workflow.Duration(*debounce), workflow.Duration(*cooldown)
	if *events != "" {
		w.Events = strings.Split(*events, ",")
	}
	if *patterns != "" {
		w.Patterns = strings.Split(*patterns, ",")
	}
	if *dirs != "" {
		w.Dirs = strings.Split(*dirs, ",")
	}
	r.What.Text = strings.Join(fs.Args(), " ")
	if r.What.Do == workflow.DoReview {
		r.What.Review = &team.ReviewRequest{What: *rvWhat, Base: *rvBase, Commit: *rvCommit, By: reviewBy(*rvBy)}
	}
	if r.Where.Place == "" {
		r.Where.Project, r.Where.Dir = sf.where()
		r.Where.Definition = sf.definition(r.Where.Workflow)
		if d := sf.maxDur; d > 0 || sf.maxIter > 0 || sf.maxCost > 0 {
			r.What.Limits = &workflow.Limits{MaxIterations: sf.maxIter, MaxCost: sf.maxCost, MaxDuration: workflow.Duration(d)}
		}
	}
	return r
}

func whenText(w workflow.When) string {
	switch w.Kind {
	case workflow.WhenSchedule:
		return "schedule " + w.Cron
	case workflow.WhenGitHub:
		return "github " + strings.Join(w.Events, ",")
	case workflow.WhenWatch:
		switch w.Source {
		case workflow.WatchPR:
			return fmt.Sprintf("watch PR #%d", w.PR)
		case workflow.WatchCI:
			return "watch CI " + w.Ref
		}
		return "watch deploy"
	case workflow.WhenDone:
		return "done " + w.Place
	case workflow.WhenFiles:
		if len(w.Patterns) > 0 {
			return "files " + strings.Join(w.Patterns, ",")
		}
	}
	return w.Kind
}

func whereText(w workflow.Where) string {
	if w.Place != "" {
		return w.Place
	}
	shape := w.Workflow
	if w.Definition != nil && w.Definition.Kind != "" {
		shape = w.Definition.Kind
	}
	return "new " + firstNonEmptyStr(shape, "single") + " in " + firstNonEmptyStr(w.Dir, w.Project)
}
