package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// watchState is what a watch has seen (kept in Run.State).
type watchState struct {
	ETags map[string]string `json:"etags,omitempty"`
	// Cached answers for conditional requests that come back unchanged.
	PR      json.RawMessage        `json:"pr,omitempty"`
	Checks  map[string]checkResult `json:"checks,omitempty"`
	Handled map[string]bool        `json:"handled,omitempty"` // event keys already given to a helper
	Last    string                 `json:"last,omitempty"`    // last observed state, for the board
	Repo    string                 `json:"repo,omitempty"`
}

// watchEvent is something a helper should handle.
type watchEvent struct {
	Key     string         `json:"key"`
	Summary string         `json:"summary"`
	Data    map[string]any `json:"data,omitempty"`
}

const defaultHelperPrompt = `{{marker}}
You were started by a watch on {{watching}} because: {{event_summary}}

Handle it: investigate, fix what is needed in your working directory, commit and push when it is fixed (if you have push access), then report with the paddock report tool.

Event details:
{{event_json}}

Overall goal: {{goal}}`

const defaultWatcherPrompt = `{{marker}}
You are a watcher node: Paddock watches {{watching}} for you and starts helper agents under you when something happens (CI failing, changes requested, a deploy failing). Their reports come to you. Reply with one short line now; later, answer helpers' reports briefly.

Goal: {{goal}}`

func runWatch(ctx context.Context, x *job) error {
	d := x.def()
	w := d.Watch
	var st watchState
	_ = json.Unmarshal(x.run().State, &st)
	if st.Handled == nil {
		st.Handled = map[string]bool{}
	}
	if st.ETags == nil {
		st.ETags = map[string]string{}
	}
	if st.Checks == nil {
		st.Checks = map[string]checkResult{}
	}
	save := func() {
		b, _ := json.Marshal(st)
		x.e.update(x.c, func(r *Run) { r.State = b })
	}
	if (w.Source == WatchPR || w.Source == WatchCI) && st.Repo == "" {
		st.Repo = w.Repo
		if st.Repo == "" {
			repo, err := RepoOf(d.Dir)
			if err != nil {
				return err
			}
			st.Repo = repo
		}
		save()
	}
	watching := describeWatch(w, st.Repo)
	// The watcher node: the root of the tree.
	if x.run().Root == "" {
		m := x.marker(0, "watch")
		p := Expand(defaultWatcherPrompt, x.vars(map[string]string{"marker": m, "watching": watching, "goal": firstNonEmpty(d.Goal, "follow it to the end")}))
		node, err := x.e.rt.NewTree(ctx, x.treeSpec(KindSingle, d.Lead, nil, p))
		if err != nil {
			return err
		}
		x.tree(node, "")
		x.e.update(x.c, func(r *Run) { r.Root = node.Session })
	}
	for {
		// A helper that was still working when the run paused.
		if i, s := x.last("event"); i >= 0 && s.Status == StepRunning {
			t, err := x.await(ctx, i)
			if err != nil {
				return err
			}
			status, sum := x.e.rt.Report(s.Session)
			x.finishStep(i, StepDone, firstNonEmpty(status, "done"), firstNonEmpty(sum, t.Text))
		}
		events, terminal, state, err := x.e.observe(ctx, w, d.Dir, &st)
		if err != nil {
			x.e.log.Info("watch check failed", "run", x.c.run.ID, "err", err)
		}
		if state != "" && state != st.Last {
			st.Last = state
			save()
			x.e.update(x.c, func(r *Run) { r.Reason = state })
		}
		for _, ev := range events {
			if st.Handled[ev.Key] {
				continue
			}
			if err := x.gate(ctx); err != nil {
				return err
			}
			st.Handled[ev.Key] = true
			save()
			r := x.run()
			n := r.Iteration + 1
			m := x.marker(n, "event")
			evj, _ := json.MarshalIndent(ev.Data, "", "  ")
			p := Expand(firstNonEmpty(w.HelperPrompt, defaultHelperPrompt), x.vars(map[string]string{"marker": m, "watching": watching,
				"event_summary": ev.Summary, "event_json": string(evj), "event": string(evj)}))
			if !strings.Contains(p, m) {
				p = m + "\n" + p
			}
			node, err := x.e.rt.Delegate(ctx, r.Root, x.node(w.Helper, "Helper", "helper", p, r.Name+" · "+ev.Summary))
			if err != nil {
				return err
			}
			i := x.addStep(Step{N: n, Kind: "event", Name: ev.Summary, Session: node.Session, Agent: w.Helper.Agent, Model: w.Helper.Model, Marker: m, Prompt: p})
			x.bump()
			t, err := x.await(ctx, i)
			if err != nil {
				return err
			}
			status, sum := x.e.rt.Report(node.Session)
			x.finishStep(i, StepDone, firstNonEmpty(status, "done"), firstNonEmpty(sum, t.Text))
		}
		if terminal != "" {
			x.reason = terminal
			if root := x.run().Root; root != "" {
				x.e.rt.Stop(context.Background(), root)
			}
			return nil
		}
		if err := x.gate(ctx); err != nil {
			if _, ok := err.(*LimitError); !ok || !strings.Contains(err.Error(), "iterations") {
				return err
			}
		}
		if err := sleep(ctx, x.e.clock, w.Interval.D()); err != nil {
			return err
		}
	}
}

func describeWatch(w *Watch, repo string) string {
	switch w.Source {
	case WatchPR:
		return fmt.Sprintf("pull request %s#%d", repo, w.PR)
	case WatchCI:
		return fmt.Sprintf("CI of %s@%s", repo, w.Ref)
	case WatchDeploy:
		return "the deploy (`" + w.Command + "`)"
	}
	return w.Source
}

// observe checks the watched thing once: events to hand to helpers, a
// terminal reason ("" while it goes on) and a short state for the board.
func (e *Engine) observe(ctx context.Context, w *Watch, dir string, st *watchState) ([]watchEvent, string, string, error) {
	switch w.Source {
	case WatchDeploy:
		out, code, err := Shell(ctx, dir, w.Command, 10*time.Minute) // in the project, as the person would run it
		if err != nil {
			return nil, "", "", err
		}
		out = strings.TrimSpace(out)
		if w.Until != "" {
			if re, err := regexp.Compile(w.Until); err == nil && re.MatchString(out) {
				return nil, "deploy done", "done", nil
			}
		} else if code == 0 {
			return nil, "deploy succeeded", "succeeded", nil
		}
		if code != 0 {
			return []watchEvent{{Key: "deploy:" + fmt.Sprint(code) + ":" + truncate(out, 200), Summary: fmt.Sprintf("the deploy check exited %d", code),
				Data: map[string]any{"exit_code": code, "output": tail(out, 4000)}}}, "", fmt.Sprintf("failing (exit %d)", code), nil
		}
		return nil, "", "in progress", nil
	case WatchPR:
		var pr struct {
			State  string `json:"state"`
			Merged bool   `json:"merged"`
			Title  string `json:"title"`
			URL    string `json:"html_url"`
			Head   struct {
				SHA string `json:"sha"`
				Ref string `json:"ref"`
			} `json:"head"`
		}
		body, err := e.ghGet(ctx, fmt.Sprintf("repos/%s/pulls/%d", st.Repo, w.PR), st, "pr")
		if err != nil {
			return nil, "", "", err
		}
		if body != nil {
			st.PR = body
		}
		if err := json.Unmarshal(st.PR, &pr); err != nil {
			return nil, "", "", err
		}
		if pr.Merged {
			return nil, "merged", "merged", nil
		}
		if pr.State == "closed" {
			return nil, "closed", "closed", nil
		}
		sha := pr.Head.SHA
		if sha == "" {
			return nil, "", "", nil
		}
		var events []watchEvent
		failed, pending, err := e.checks(ctx, st, sha)
		if err != nil {
			return nil, "", "", err
		}
		for _, f := range failed {
			events = append(events, watchEvent{Key: "ci:" + sha + ":" + f.Name, Summary: fmt.Sprintf("CI check %q failed on PR #%d (%s)", f.Name, w.PR, sha[:min(7, len(sha))]),
				Data: map[string]any{"pr": w.PR, "url": pr.URL, "branch": pr.Head.Ref, "sha": sha, "check": f.Name, "details": f.URL, "summary": f.Summary}})
		}
		var reviews []struct {
			ID    int64  `json:"id"`
			State string `json:"state"`
			Body  string `json:"body"`
			User  struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		if body, err := e.ghGet(ctx, fmt.Sprintf("repos/%s/pulls/%d/reviews?per_page=100", st.Repo, w.PR), st, "reviews"); err == nil && body != nil && json.Unmarshal(body, &reviews) == nil {
			for _, rv := range reviews {
				if rv.State == "CHANGES_REQUESTED" {
					events = append(events, watchEvent{Key: fmt.Sprintf("review:%d", rv.ID), Summary: fmt.Sprintf("%s requested changes on PR #%d", rv.User.Login, w.PR),
						Data: map[string]any{"pr": w.PR, "url": pr.URL, "branch": pr.Head.Ref, "reviewer": rv.User.Login, "body": truncate(rv.Body, 4000)}})
				}
			}
		}
		state := "open"
		switch {
		case len(failed) > 0:
			state = "open · CI failing"
		case pending > 0:
			state = "open · CI running"
		}
		return events, "", state, nil
	case WatchCI:
		failed, pending, err := e.checks(ctx, st, w.Ref)
		if err != nil {
			return nil, "", "", err
		}
		var events []watchEvent
		for _, f := range failed {
			events = append(events, watchEvent{Key: "ci:" + f.SHA + ":" + f.Name, Summary: fmt.Sprintf("CI check %q failed on %s", f.Name, w.Ref),
				Data: map[string]any{"ref": w.Ref, "sha": f.SHA, "check": f.Name, "details": f.URL, "summary": f.Summary}})
		}
		if len(failed) == 0 && pending == 0 && st.Checks[w.Ref].Total > 0 {
			return nil, "CI succeeded", "success", nil
		}
		if len(failed) > 0 {
			return events, "", "failing", nil
		}
		return nil, "", "running", nil
	}
	return nil, "", "", fmt.Errorf("unknown watch source %q", w.Source)
}

// failedCheck is a failed check run.
type failedCheck struct {
	Name    string `json:"name"`
	URL     string `json:"url,omitempty"`
	Summary string `json:"summary,omitempty"`
	SHA     string `json:"sha,omitempty"`
}

// checkResult is the last answer about a ref's checks.
type checkResult struct {
	Failed  []failedCheck `json:"failed,omitempty"`
	Pending int           `json:"pending"`
	Total   int           `json:"total"`
}

// checks reads the check runs of a ref: the failed ones and how many are
// still going.
func (e *Engine) checks(ctx context.Context, st *watchState, ref string) ([]failedCheck, int, error) {
	body, err := e.ghGet(ctx, fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", st.Repo, ref), st, "checks:"+ref)
	if err != nil {
		return nil, 0, err
	}
	if body == nil {
		c := st.Checks[ref]
		return c.Failed, c.Pending, nil
	}
	var cr struct {
		Total int `json:"total_count"`
		Runs  []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
			HeadSHA    string `json:"head_sha"`
			Output     struct {
				Title   string `json:"title"`
				Summary string `json:"summary"`
			} `json:"output"`
		} `json:"check_runs"`
	}
	if err := json.Unmarshal(body, &cr); err != nil {
		return nil, 0, err
	}
	var res checkResult
	res.Total = cr.Total
	for _, r := range cr.Runs {
		if r.Status != "completed" {
			res.Pending++
			continue
		}
		switch r.Conclusion {
		case "failure", "timed_out", "cancelled", "action_required", "startup_failure":
			res.Failed = append(res.Failed, failedCheck{Name: r.Name, URL: r.HTMLURL, SHA: r.HeadSHA,
				Summary: truncate(strings.TrimSpace(r.Output.Title+"\n"+r.Output.Summary), 2000)})
		}
	}
	st.Checks[ref] = res
	return res.Failed, res.Pending, nil
}

// ghGet GETs a GitHub resource conditionally: nil (no error) when it did
// not change since the last call.
func (e *Engine) ghGet(ctx context.Context, path string, st *watchState, key string) ([]byte, error) {
	res, err := e.opts.GitHub.Get(ctx, path, st.ETags[key])
	if err != nil {
		return nil, err
	}
	if res.Status == 304 {
		return nil, nil
	}
	st.ETags[key] = res.ETag
	return res.Body, nil
}
