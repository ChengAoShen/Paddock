package workflow

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Trigger kinds.
const (
	TriggerGit     = "git"     // new commits on a branch (a commit here, a push received, a fetch of a remote branch)
	TriggerGitHub  = "github"  // a pull request opened / CI failed on GitHub
	TriggerFiles   = "files"   // files changed
	TriggerWebhook = "webhook" // POST /v1/hooks/{id} with the trigger's token
)

// GitHub trigger events.
const (
	GHPROpened = "pr_opened"
	GHCIFailed = "ci_failed"
)

// Trigger starts a workflow when something happens. The run's {{event}}
// variable is the event (JSON) and event.<field> its fields.
type Trigger struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	Workflow   string            `json:"workflow,omitempty"`
	Definition *Definition       `json:"definition,omitempty"`
	Project    string            `json:"project,omitempty"`
	Dir        string            `json:"dir,omitempty"`
	Goal       string            `json:"goal,omitempty"`
	Vars       map[string]string `json:"vars,omitempty"`
	Limits     *Limits           `json:"limits,omitempty"`

	// git: the branch (or a full ref such as refs/remotes/origin/main);
	// default the checkout's current branch.
	Branch string `json:"branch,omitempty"`
	// github: owner/name (default from the origin remote) and the events
	// (pr_opened, ci_failed); polled every Interval (default 5m, at least
	// 1m) with conditional requests.
	Repo     string   `json:"repo,omitempty"`
	Events   []string `json:"events,omitempty"`
	Interval Duration `json:"interval,omitempty"`
	// files: directories to watch under the project (default the whole
	// checkout, without .git, .paddock, node_modules and hidden
	// directories), glob patterns a changed path must match (default any;
	// "**" spans directories) and the quiet time before firing (default
	// 2s).
	Watch    []string `json:"watch,omitempty"`
	Patterns []string `json:"patterns,omitempty"`
	Debounce Duration `json:"debounce,omitempty"`
	// Token authenticates webhook calls (made when the trigger is made).
	Token string `json:"token,omitempty"`
	// Overlap: "skip" (default) fires no run while the previous one is
	// going; "allow" does. Cooldown is the least time between runs.
	Overlap  string   `json:"overlap,omitempty"`
	Cooldown Duration `json:"cooldown,omitempty"`
	Paused   bool     `json:"paused,omitempty"`

	LastFired *time.Time      `json:"last_fired,omitempty"`
	LastRunID string          `json:"last_run_id,omitempty"`
	LastError string          `json:"last_error,omitempty"`
	Fired     int             `json:"fired"`
	State     json.RawMessage `json:"state,omitempty"`
	Created   time.Time       `json:"created"`
	Updated   time.Time       `json:"updated"`
}

func (t *Trigger) validate() error {
	switch t.Kind {
	case TriggerGit, TriggerFiles, TriggerWebhook:
	case TriggerGitHub:
		if len(t.Events) == 0 {
			t.Events = []string{GHPROpened, GHCIFailed}
		}
		for _, ev := range t.Events {
			if ev != GHPROpened && ev != GHCIFailed {
				return fmt.Errorf("github events are %s and %s", GHPROpened, GHCIFailed)
			}
		}
		if t.Interval.D() == 0 {
			t.Interval = Duration(5 * time.Minute)
		}
		if t.Interval.D() < time.Minute {
			t.Interval = Duration(time.Minute)
		}
	default:
		return fmt.Errorf("unknown trigger kind %q (git, github, files, webhook)", t.Kind)
	}
	if t.Kind == TriggerFiles && t.Debounce.D() == 0 {
		t.Debounce = Duration(2 * time.Second)
	}
	switch t.Overlap {
	case "", "skip", "allow":
	default:
		return fmt.Errorf("overlap must be skip or allow")
	}
	if t.Workflow == "" && t.Definition == nil {
		t.Workflow = KindSingle
	}
	return nil
}

// triggerSet runs one watcher per active trigger.
type triggerSet struct {
	e    *Engine
	mu   sync.Mutex
	live map[string]*watcher
	rows sync.Mutex // serializes trigger row updates
}

type watcher struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func newTriggerSet(e *Engine) *triggerSet {
	ts := &triggerSet{e: e, live: map[string]*watcher{}}
	list, _ := listJSON[Trigger](e.db, "triggers")
	for _, t := range list {
		ts.restart(t)
	}
	return ts
}

func (ts *triggerSet) stop(id string) {
	ts.mu.Lock()
	w := ts.live[id]
	delete(ts.live, id)
	ts.mu.Unlock()
	if w != nil {
		w.cancel()
		<-w.done
	}
}

func (ts *triggerSet) restart(t Trigger) {
	ts.stop(t.ID)
	if t.Paused {
		return
	}
	var run func(ctx context.Context, t Trigger) error
	switch t.Kind {
	case TriggerGit:
		run = ts.watchGit
	case TriggerFiles:
		run = ts.watchFiles
	case TriggerGitHub:
		run = ts.pollGitHub
	default:
		return // webhooks are served by the API
	}
	ctx, cancel := context.WithCancel(ts.e.ctx)
	w := &watcher{cancel: cancel, done: make(chan struct{})}
	ts.mu.Lock()
	ts.live[t.ID] = w
	ts.mu.Unlock()
	go func() {
		defer close(w.done)
		if err := run(ctx, t); err != nil && ctx.Err() == nil {
			ts.e.log.Warn("trigger stopped", "trigger", t.ID, "err", err)
			ts.update(t.ID, func(t *Trigger) { t.LastError = err.Error() })
		}
	}()
}

func (ts *triggerSet) close() {
	ts.mu.Lock()
	ids := make([]string, 0, len(ts.live))
	for id := range ts.live {
		ids = append(ids, id)
	}
	ts.mu.Unlock()
	for _, id := range ids {
		ts.stop(id)
	}
}

// update changes a stored trigger.
func (ts *triggerSet) update(id string, fn func(t *Trigger)) (Trigger, error) {
	ts.rows.Lock()
	defer ts.rows.Unlock()
	var t Trigger
	if err := ts.e.db.getJSON("triggers", id, &t); err != nil {
		return t, err
	}
	fn(&t)
	t.Updated = ts.e.clock.Now().UTC()
	if err := ts.e.db.putJSON("triggers", t.ID, t, t.Created); err != nil {
		return t, err
	}
	ts.e.ev.publish(EvTrigger, t)
	return t, nil
}

// fire starts the trigger's workflow for an event.
func (ts *triggerSet) fire(id string, event map[string]any) (*Run, error) {
	e := ts.e
	var t Trigger
	if err := e.db.getJSON("triggers", id, &t); err != nil {
		return nil, err
	}
	if t.Paused {
		return nil, errors.New("the trigger is paused")
	}
	now := e.clock.Now()
	if t.Cooldown > 0 && t.LastFired != nil && now.Sub(*t.LastFired) < t.Cooldown.D() {
		return nil, errors.New("cooling down")
	}
	if t.Overlap != "allow" && t.LastRunID != "" {
		if r, err := e.Run(t.LastRunID); err == nil && !r.finished() {
			return nil, fmt.Errorf("run %s from this trigger is still going", r.ID)
		}
	}
	event["trigger"] = t.ID
	evb, _ := json.Marshal(event)
	vars := map[string]string{}
	for k, v := range t.Vars {
		vars[k] = v
	}
	for k, v := range event {
		if s, ok := v.(string); ok {
			vars["event."+k] = s
		}
	}
	goal := t.Goal
	if strings.TrimSpace(goal) != "" && !strings.Contains(goal, "{{event") {
		// The agent is told what fired it (the changed files, the new
		// commit, the webhook's payload), unless the goal places it.
		goal += "\n\nWhat started this run (a " + firstNonEmpty(t.Kind, "trigger") + " trigger): {{event}}"
	}
	r, err := e.Start(StartRequest{Workflow: t.Workflow, Definition: t.Definition, Project: t.Project, Dir: t.Dir, Goal: goal,
		Title: t.Name, Vars: vars, Limits: t.Limits, Trigger: t.ID, Event: evb})
	ts.update(id, func(t *Trigger) {
		if err != nil {
			t.LastError = err.Error()
			return
		}
		n := now.UTC()
		t.LastFired, t.LastRunID, t.LastError = &n, r.ID, ""
		t.Fired++
	})
	return r, err
}

// dirOf is the trigger's checkout.
func (ts *triggerSet) dirOf(t Trigger) (string, error) {
	if t.Dir != "" {
		return t.Dir, nil
	}
	if t.Project != "" && ts.e.opts.Projects != nil {
		return ts.e.opts.Projects(t.Project)
	}
	return "", errors.New("give a project or a directory")
}

// sleep waits d on the engine's clock.
func sleep(ctx context.Context, c Clock, d time.Duration) error {
	ch := make(chan struct{})
	t := c.AfterFunc(d, func() { close(ch) })
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		t.Stop()
		return ctx.Err()
	}
}

// ---- git: refs, through fsnotify ----

type gitState struct {
	SHA string `json:"sha"`
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// watchGit fires when the branch's ref moves: it watches the loose ref's
// directory and packed-refs in the repository's common git dir, so it
// sees commits made in any worktree, pushes received and fetches.
func (ts *triggerSet) watchGit(ctx context.Context, t Trigger) error {
	dir, err := ts.dirOf(t)
	if err != nil {
		return err
	}
	common, err := git(dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return fmt.Errorf("%s is not a git checkout", dir)
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	ref := t.Branch
	if ref == "" {
		if ref, err = git(dir, "symbolic-ref", "--short", "HEAD"); err != nil {
			return errors.New("give the branch (the checkout has a detached HEAD)")
		}
	}
	if !strings.HasPrefix(ref, "refs/") {
		ref = "refs/heads/" + ref
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	refFile := filepath.Join(common, filepath.FromSlash(ref))
	if err := w.Add(common); err != nil {
		return err
	}
	// The loose ref's directory (and parents up to refs/, made when
	// missing so a first commit on a new branch is seen).
	refDir := filepath.Dir(refFile)
	_ = os.MkdirAll(refDir, 0o755)
	for d := refDir; strings.HasPrefix(d, filepath.Join(common, "refs")); d = filepath.Dir(d) {
		_ = w.Add(d)
	}
	var st gitState
	_ = json.Unmarshal(t.State, &st)
	check := func() {
		sha, _ := git(dir, "rev-parse", "--verify", "-q", ref+"^{commit}")
		if sha == "" || sha == st.SHA {
			return
		}
		old := st.SHA
		st.SHA = sha
		b, _ := json.Marshal(st)
		ts.update(t.ID, func(t *Trigger) { t.State = b })
		if old == "" {
			return // first look: remember where it is
		}
		ev := map[string]any{"kind": TriggerGit, "ref": ref, "old": old, "new": sha}
		if log, err := git(dir, "log", "--oneline", "-n", "20", old+".."+sha); err == nil {
			ev["commits"] = log
		}
		if _, err := ts.fire(t.ID, ev); err != nil {
			ts.e.log.Info("git trigger did not start a run", "trigger", t.ID, "err", err)
		}
	}
	check() // commits made while agentd was not running
	return ts.debounced(ctx, w, 300*time.Millisecond, func(name string) bool {
		return name == refFile || name == refFile+".lock" || filepath.Base(name) == "packed-refs"
	}, func([]string) { check() })
}

// debounced feeds the watcher's events that pass keep to fire, once
// things have been quiet for d.
func (ts *triggerSet) debounced(ctx context.Context, w *fsnotify.Watcher, d time.Duration, keep func(string) bool, fire func([]string)) error {
	return ts.debouncedWith(ctx, w, d, keep, nil, fire)
}

func (ts *triggerSet) debouncedWith(ctx context.Context, w *fsnotify.Watcher, d time.Duration, keep func(string) bool,
	onEvent func(fsnotify.Event), fire func([]string)) error {
	quiet := make(chan struct{}, 1)
	var timer Timer
	changed := map[string]bool{}
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.Events:
			if !ok {
				return nil
			}
			if onEvent != nil {
				onEvent(ev)
			}
			if !keep(ev.Name) {
				continue
			}
			changed[ev.Name] = true
			if timer != nil {
				timer.Stop()
			}
			timer = ts.e.clock.AfterFunc(d, func() {
				select {
				case quiet <- struct{}{}:
				default:
				}
			})
		case err, ok := <-w.Errors:
			if !ok {
				return nil
			}
			ts.e.log.Warn("file watcher", "err", err)
		case <-quiet:
			names := make([]string, 0, len(changed))
			for n := range changed {
				names = append(names, n)
			}
			sort.Strings(names)
			changed = map[string]bool{}
			fire(names)
		}
	}
}

// ---- files, through fsnotify with debounce ----

// maxWatchedDirs bounds the directories one files trigger watches
// (kqueue on macOS holds a descriptor per watched entry).
const maxWatchedDirs = 4096

func skipDir(name string) bool {
	return name == "node_modules" || name == "vendor" || (strings.HasPrefix(name, ".") && name != ".")
}

func (ts *triggerSet) watchFiles(ctx context.Context, t Trigger) error {
	dir, err := ts.dirOf(t)
	if err != nil {
		return err
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	n := 0
	add := func(root string) {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if p != root && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			if n >= maxWatchedDirs {
				return filepath.SkipAll
			}
			if w.Add(p) == nil {
				n++
			}
			return nil
		})
	}
	roots := t.Watch
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, r := range roots {
		add(filepath.Join(dir, filepath.FromSlash(r)))
	}
	if n >= maxWatchedDirs {
		ts.e.log.Warn("files trigger watches the first directories only; narrow it with watch", "trigger", t.ID, "max", maxWatchedDirs)
	}
	rel := func(name string) string {
		r, err := filepath.Rel(dir, name)
		if err != nil {
			return name
		}
		return filepath.ToSlash(r)
	}
	keep := func(name string) bool {
		r := rel(name)
		for _, seg := range strings.Split(r, "/") {
			if skipDir(seg) {
				return false
			}
		}
		if len(t.Patterns) == 0 {
			return true
		}
		for _, p := range t.Patterns {
			if MatchGlob(p, r) {
				return true
			}
		}
		return false
	}
	onEvent := func(ev fsnotify.Event) {
		// New directories are watched too.
		if ev.Has(fsnotify.Create) {
			if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() && !skipDir(fi.Name()) && n < maxWatchedDirs {
				add(ev.Name)
			}
		}
	}
	return ts.debouncedWith(ctx, w, t.Debounce.D(), keep, onEvent, func(names []string) {
		files := make([]string, 0, len(names))
		for _, nm := range names {
			files = append(files, rel(nm))
		}
		if len(files) > 100 {
			files = files[:100]
		}
		if _, err := ts.fire(t.ID, map[string]any{"kind": TriggerFiles, "files": files, "summary": strings.Join(files, ", ")}); err != nil {
			ts.e.log.Info("files trigger did not start a run", "trigger", t.ID, "err", err)
		}
	})
}

// MatchGlob matches a slash-separated path against a pattern: a pattern
// without "/" matches the base name; "**" matches any number of
// directories.
func MatchGlob(pattern, name string) bool {
	if !strings.Contains(pattern, "/") {
		ok, _ := path.Match(pattern, path.Base(name))
		return ok
	}
	return matchSegs(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchSegs(p, n []string) bool {
	for len(p) > 0 {
		if p[0] == "**" {
			for i := 0; i <= len(n); i++ {
				if matchSegs(p[1:], n[i:]) {
					return true
				}
			}
			return false
		}
		if len(n) == 0 {
			return false
		}
		if ok, _ := path.Match(p[0], n[0]); !ok {
			return false
		}
		p, n = p[1:], n[1:]
	}
	return len(n) == 0
}

// ---- GitHub: pull requests opened, CI failed ----

type ghState struct {
	ETags map[string]string  `json:"etags,omitempty"`
	Seen  map[string][]int64 `json:"seen,omitempty"` // event -> ids already seen
	Base  map[string]bool    `json:"base,omitempty"` // event -> baseline taken
}

// pollGitHub checks GitHub every Interval (GitHub's X-Poll-Interval if
// longer; doubling up to 30m on errors) with ETags. There is no webhook
// to the Hub without the relay; POST /v1/hooks/{id} lets one push events
// instead (then pause the trigger's polling by setting it to a webhook
// trigger).
func (ts *triggerSet) pollGitHub(ctx context.Context, t Trigger) error {
	repo := t.Repo
	if repo == "" {
		dir, err := ts.dirOf(t)
		if err != nil {
			return err
		}
		if repo, err = RepoOf(dir); err != nil {
			return err
		}
	}
	var st ghState
	_ = json.Unmarshal(t.State, &st)
	if st.ETags == nil {
		st.ETags, st.Seen, st.Base = map[string]string{}, map[string][]int64{}, map[string]bool{}
	}
	backoff := time.Duration(0)
	for {
		wait := t.Interval.D()
		var errs []string
		for _, ev := range t.Events {
			pi, err := ts.ghCheck(ctx, t, repo, ev, &st)
			if err != nil {
				errs = append(errs, err.Error())
			}
			if pi > wait {
				wait = pi
			}
		}
		b, _ := json.Marshal(st)
		changed := string(b) != string(t.State)
		t.State = b
		if len(errs) > 0 {
			backoff = min(max(backoff*2, wait), 30*time.Minute)
			wait = backoff
			ts.update(t.ID, func(x *Trigger) { x.State, x.LastError = b, strings.Join(errs, "; ") })
		} else {
			backoff = 0
			if changed {
				ts.update(t.ID, func(x *Trigger) { x.State = b })
			}
		}
		if err := sleep(ctx, ts.e.clock, wait); err != nil {
			return nil
		}
	}
}

func (ts *triggerSet) ghCheck(ctx context.Context, t Trigger, repo, ev string, st *ghState) (time.Duration, error) {
	var p string
	switch ev {
	case GHPROpened:
		p = "repos/" + repo + "/pulls?state=open&sort=created&direction=desc&per_page=20"
	case GHCIFailed:
		p = "repos/" + repo + "/actions/runs?status=failure&per_page=10"
		if t.Branch != "" {
			p += "&branch=" + t.Branch
		}
	}
	res, err := ts.e.opts.GitHub.Get(ctx, p, st.ETags[ev])
	if err != nil {
		return 0, err
	}
	if res.Status == 304 {
		return res.PollInterval, nil
	}
	st.ETags[ev] = res.ETag
	type item struct {
		ID, Number                                            int64
		Title, Name, HTMLURL, Branch, SHA, Author, Conclusion string
	}
	var items []item
	switch ev {
	case GHPROpened:
		var prs []struct {
			ID      int64  `json:"id"`
			Number  int64  `json:"number"`
			Title   string `json:"title"`
			HTMLURL string `json:"html_url"`
			User    struct {
				Login string `json:"login"`
			} `json:"user"`
			Head struct {
				Ref string `json:"ref"`
				SHA string `json:"sha"`
			} `json:"head"`
		}
		if err := json.Unmarshal(res.Body, &prs); err != nil {
			return 0, err
		}
		for _, pr := range prs {
			items = append(items, item{ID: pr.Number, Number: pr.Number, Title: pr.Title, HTMLURL: pr.HTMLURL, Branch: pr.Head.Ref, SHA: pr.Head.SHA, Author: pr.User.Login})
		}
	case GHCIFailed:
		var runs struct {
			Runs []struct {
				ID         int64  `json:"id"`
				Name       string `json:"name"`
				HTMLURL    string `json:"html_url"`
				HeadBranch string `json:"head_branch"`
				HeadSHA    string `json:"head_sha"`
				Conclusion string `json:"conclusion"`
			} `json:"workflow_runs"`
		}
		if err := json.Unmarshal(res.Body, &runs); err != nil {
			return 0, err
		}
		for _, r := range runs.Runs {
			items = append(items, item{ID: r.ID, Name: r.Name, HTMLURL: r.HTMLURL, Branch: r.HeadBranch, SHA: r.HeadSHA, Conclusion: r.Conclusion})
		}
	}
	seen := map[int64]bool{}
	for _, id := range st.Seen[ev] {
		seen[id] = true
	}
	baseline := !st.Base[ev]
	st.Base[ev] = true
	// Oldest first.
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if seen[it.ID] {
			continue
		}
		st.Seen[ev] = append(st.Seen[ev], it.ID)
		if baseline {
			continue // what is already there when the trigger starts does not fire
		}
		event := map[string]any{"kind": ev, "repo": repo, "url": it.HTMLURL, "branch": it.Branch, "sha": it.SHA}
		if ev == GHPROpened {
			event["number"], event["title"], event["author"] = it.Number, it.Title, it.Author
			event["summary"] = fmt.Sprintf("PR #%d opened: %s (%s)", it.Number, it.Title, it.HTMLURL)
		} else {
			event["run_id"], event["workflow"] = it.ID, it.Name
			event["summary"] = fmt.Sprintf("CI failed: %s on %s (%s)", it.Name, it.Branch, it.HTMLURL)
		}
		if _, err := ts.fire(t.ID, event); err != nil {
			ts.e.log.Info("github trigger did not start a run", "trigger", t.ID, "err", err)
		}
	}
	if s := st.Seen[ev]; len(s) > 200 {
		st.Seen[ev] = append([]int64(nil), s[len(s)-200:]...)
	}
	return res.PollInterval, nil
}

// ---- triggers API ----

// Triggers lists the triggers.
func (e *Engine) Triggers() ([]Trigger, error) { return listJSON[Trigger](e.db, "triggers") }

// TriggerByID finds a trigger.
func (e *Engine) TriggerByID(id string) (Trigger, error) {
	var t Trigger
	return t, e.db.getJSON("triggers", id, &t)
}

// SaveTrigger creates (no id) or replaces a trigger and (re)starts its
// watcher.
func (e *Engine) SaveTrigger(t Trigger) (Trigger, error) {
	if err := t.validate(); err != nil {
		return t, err
	}
	if t.Kind != TriggerWebhook && t.Dir == "" && t.Project == "" && !(t.Kind == TriggerGitHub && t.Repo != "") {
		return t, errors.New("give a project or a directory")
	}
	now := e.clock.Now().UTC()
	e.trig.rows.Lock()
	if t.ID == "" {
		t.ID = newID("trg_")
		t.Created = now
	} else if old, err := e.TriggerByID(t.ID); err == nil {
		t.Created, t.LastFired, t.LastRunID, t.Fired = old.Created, old.LastFired, old.LastRunID, old.Fired
		if t.Token == "" {
			t.Token = old.Token
		}
		if t.Kind == old.Kind && t.Branch == old.Branch && t.Repo == old.Repo && len(t.State) == 0 {
			t.State = old.State
		}
	} else {
		t.Created = now
	}
	if t.Token == "" {
		t.Token = newID("") + newID("")
	}
	if t.Name == "" {
		t.Name = t.Kind + " → " + firstNonEmpty(t.Workflow, "workflow")
	}
	t.Updated = now
	err := e.db.putJSON("triggers", t.ID, t, t.Created)
	e.trig.rows.Unlock()
	if err != nil {
		return t, err
	}
	e.ev.publish(EvTrigger, t)
	e.trig.restart(t)
	return t, nil
}

// SetTriggerPaused pauses or resumes a trigger.
func (e *Engine) SetTriggerPaused(id string, paused bool) (Trigger, error) {
	t, err := e.trig.update(id, func(t *Trigger) { t.Paused = paused })
	if err != nil {
		return t, err
	}
	e.trig.restart(t)
	return t, nil
}

// DeleteTrigger removes a trigger and stops its watcher.
func (e *Engine) DeleteTrigger(id string) error {
	e.trig.stop(id)
	if err := e.db.deleteRow("triggers", id); err != nil {
		return err
	}
	e.ev.publish(EvDeleted, map[string]string{"kind": "trigger", "id": id})
	return nil
}

// FireTrigger starts a trigger's workflow by hand (or from a webhook)
// with an event.
func (e *Engine) FireTrigger(id string, event map[string]any) (*Run, error) {
	if event == nil {
		event = map[string]any{"kind": "manual"}
	}
	return e.trig.fire(id, event)
}

// Webhook fires a trigger from POST /v1/hooks/{id} after checking its
// token.
func (e *Engine) Webhook(id, token string, event map[string]any) (*Run, error) {
	t, err := e.TriggerByID(id)
	if err != nil {
		return nil, err
	}
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(t.Token)) != 1 {
		return nil, errBadToken
	}
	return e.trig.fire(id, event)
}

var errBadToken = errors.New("bad token")
