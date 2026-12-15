package workflow

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"paddock/internal/pool"
	"paddock/internal/proc"
)

// triggerSet runs one watcher per rule that is on and fires on an event:
// git refs, files, GitHub polling, a watched PR / CI / deploy, a place's
// finished work. Schedules are the scheduler's; webhooks are served by
// the API.
type triggerSet struct {
	e    *Engine
	mu   sync.Mutex
	live map[string]*watcher
}

type watcher struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func newTriggerSet(e *Engine) *triggerSet {
	ts := &triggerSet{e: e, live: map[string]*watcher{}}
	list, _ := listJSON[AutoRule](e.db, "rules")
	for _, r := range list {
		ts.restart(r)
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

func (ts *triggerSet) restart(r AutoRule) {
	ts.stop(r.ID)
	if r.Disabled {
		return
	}
	var run func(ctx context.Context, r AutoRule) error
	switch r.When.Kind {
	case WhenGit:
		run = ts.watchGit
	case WhenFiles:
		run = ts.watchFiles
	case WhenGitHub:
		run = ts.pollGitHub
	case WhenWatch:
		run = ts.pollWatch
	case WhenDone:
		run = ts.watchDone
	case WhenIdleQuota:
		run = ts.pollIdleQuota
	case WhenDeadline:
		run = ts.watchDeadline
	default:
		return
	}
	ctx, cancel := context.WithCancel(ts.e.ctx)
	w := &watcher{cancel: cancel, done: make(chan struct{})}
	ts.mu.Lock()
	ts.live[r.ID] = w
	ts.mu.Unlock()
	go func() {
		defer close(w.done)
		if err := run(ctx, r); err != nil && ctx.Err() == nil {
			ts.e.log.Warn("rule stopped watching", "rule", r.ID, "err", err)
			ts.e.updateRule(r.ID, func(r *AutoRule) { r.LastError = err.Error() })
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

// fire fires the rule for an event a watcher saw; a firing that started
// nothing is logged.
func (ts *triggerSet) fire(r AutoRule, event map[string]any) error {
	_, err := ts.e.fire(r.ID, event, false, nil)
	if err != nil {
		ts.e.log.Info("rule did not start a run", "rule", r.ID, "when", r.When.Kind, "err", err)
	}
	return err
}

// setState saves a watcher's state on its rule.
func (ts *triggerSet) setState(id string, b []byte) {
	ts.e.updateRule(id, func(r *AutoRule) { r.State = b })
}

// dirOf is the folder a rule watches: its new team's, or its place's.
func (ts *triggerSet) dirOf(r AutoRule) (string, error) {
	if r.Where.Dir != "" {
		return r.Where.Dir, nil
	}
	if r.Where.Project != "" && ts.e.opts.Projects != nil {
		return ts.e.opts.Projects(r.Where.Project)
	}
	if p := firstNonEmpty(r.Where.Place, r.When.Place); p != "" && ts.e.rt != nil {
		cur, _ := ts.e.rt.Place(p)
		if d := ts.e.rt.Dir(cur); d != "" {
			return d, nil
		}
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

// ---- done: a place finished its work ----

func (ts *triggerSet) watchDone(ctx context.Context, r AutoRule) error {
	for f := range ts.e.rt.Finishes(ctx, r.When.Place) {
		if !f.work() {
			continue // it only took in a Paddock note
		}
		ev := map[string]any{"kind": WhenDone, "place": f.Session, "summary": firstNonEmpty(f.Report, f.Text)}
		if f.Name != "" {
			ev["name"] = f.Name
		}
		if f.Status != "" {
			ev["status"] = f.Status
		}
		if _, err := ts.e.fire(r.ID, ev, false, ts.e.chainOf(f.Prompt)); err != nil {
			ts.e.log.Info("rule did not start a run", "rule", r.ID, "when", r.When.Kind, "err", err)
		}
	}
	return nil
}

// runIDRe finds a run's id in a prompt (its marker).
var runIDRe = regexp.MustCompile(`\brun_[0-9a-f]{12}\b`)

// chainOf is the chain of rules whose run gave a place the work in
// prompt: the run's chain (its rule alone for a run from before chains),
// nil when no rule's run sent it.
func (e *Engine) chainOf(prompt string) []string {
	id := runIDRe.FindString(prompt)
	if id == "" {
		return nil
	}
	run, err := e.Run(id)
	if err != nil || run.Rule == "" {
		return nil
	}
	if len(run.Chain) > 0 {
		return run.Chain
	}
	return []string{run.Rule}
}

// ---- git: refs, through fsnotify ----

type gitState struct {
	SHA string `json:"sha"`
}

func git(dir string, args ...string) (string, error) {
	out, err := proc.Hide(exec.Command("git", append([]string{"-C", dir}, args...)...)).Output()
	return strings.TrimSpace(string(out)), err
}

// watchGit fires when the branch's ref moves: it watches the loose ref's
// directory and packed-refs in the repository's common git dir, so it
// sees commits made in any worktree, pushes received and fetches.
func (ts *triggerSet) watchGit(ctx context.Context, r AutoRule) error {
	dir, err := ts.dirOf(r)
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
	ref := r.When.Branch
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
	_ = json.Unmarshal(r.State, &st)
	check := func() {
		sha, _ := git(dir, "rev-parse", "--verify", "-q", ref+"^{commit}")
		if sha == "" || sha == st.SHA {
			return
		}
		old := st.SHA
		st.SHA = sha
		b, _ := json.Marshal(st)
		ts.setState(r.ID, b)
		if old == "" {
			return // first look: remember where it is
		}
		ev := map[string]any{"kind": WhenGit, "ref": ref, "old": old, "new": sha}
		if log, err := git(dir, "log", "--oneline", "-n", "20", old+".."+sha); err == nil {
			ev["commits"] = log
			ev["summary"] = "new commits on " + strings.TrimPrefix(ref, "refs/heads/") + ":\n" + log
		}
		ts.fire(r, ev)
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

// maxWatchedDirs bounds the directories one files rule watches (kqueue on
// macOS holds a descriptor per watched entry).
const maxWatchedDirs = 4096

func skipDir(name string) bool {
	return name == "node_modules" || name == "vendor" || (strings.HasPrefix(name, ".") && name != ".")
}

func (ts *triggerSet) watchFiles(ctx context.Context, r AutoRule) error {
	dir, err := ts.dirOf(r)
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
	roots := r.When.Dirs
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, x := range roots {
		add(filepath.Join(dir, filepath.FromSlash(x)))
	}
	if n >= maxWatchedDirs {
		ts.e.log.Warn("files rule watches the first directories only; narrow it with dirs", "rule", r.ID, "max", maxWatchedDirs)
	}
	rel := func(name string) string {
		x, err := filepath.Rel(dir, name)
		if err != nil {
			return name
		}
		return filepath.ToSlash(x)
	}
	keep := func(name string) bool {
		x := rel(name)
		for _, seg := range strings.Split(x, "/") {
			if skipDir(seg) {
				return false
			}
		}
		if len(r.When.Patterns) == 0 {
			return true
		}
		for _, p := range r.When.Patterns {
			if MatchGlob(p, x) {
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
	return ts.debouncedWith(ctx, w, r.When.Debounce.D(), keep, onEvent, func(names []string) {
		files := make([]string, 0, len(names))
		for _, nm := range names {
			files = append(files, rel(nm))
		}
		if len(files) > 100 {
			files = files[:100]
		}
		ts.fire(r, map[string]any{"kind": WhenFiles, "files": files, "summary": strings.Join(files, ", ")})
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
// to the Hub without the relay; a webhook rule (POST /v1/hooks/{id}) lets
// one push events instead.
func (ts *triggerSet) pollGitHub(ctx context.Context, r AutoRule) error {
	repo := r.When.Repo
	if repo == "" {
		dir, err := ts.dirOf(r)
		if err != nil {
			return err
		}
		if repo, err = RepoOf(dir); err != nil {
			return err
		}
	}
	var st ghState
	_ = json.Unmarshal(r.State, &st)
	if st.ETags == nil {
		st.ETags, st.Seen, st.Base = map[string]string{}, map[string][]int64{}, map[string]bool{}
	}
	backoff := time.Duration(0)
	last := string(r.State)
	for {
		wait := r.When.Interval.D()
		var errs []string
		for _, ev := range r.When.Events {
			pi, err := ts.ghCheck(ctx, r, repo, ev, &st)
			if err != nil {
				errs = append(errs, err.Error())
			}
			if pi > wait {
				wait = pi
			}
		}
		b, _ := json.Marshal(st)
		changed := string(b) != last
		last = string(b)
		if len(errs) > 0 {
			backoff = min(max(backoff*2, wait), 30*time.Minute)
			wait = backoff
			ts.e.updateRule(r.ID, func(x *AutoRule) { x.State, x.LastError = b, strings.Join(errs, "; ") })
		} else {
			backoff = 0
			if changed {
				ts.setState(r.ID, b)
			}
		}
		if err := sleep(ctx, ts.e.clock, wait); err != nil {
			return nil
		}
	}
}

func (ts *triggerSet) ghCheck(ctx context.Context, r AutoRule, repo, ev string, st *ghState) (time.Duration, error) {
	var p string
	switch ev {
	case GHPROpened:
		p = "repos/" + repo + "/pulls?state=open&sort=created&direction=desc&per_page=20"
	case GHCIFailed:
		p = "repos/" + repo + "/actions/runs?status=failure&per_page=10"
		if r.When.Branch != "" {
			p += "&branch=" + r.When.Branch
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
		for _, x := range runs.Runs {
			items = append(items, item{ID: x.ID, Name: x.Name, HTMLURL: x.HTMLURL, Branch: x.HeadBranch, SHA: x.HeadSHA, Conclusion: x.Conclusion})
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
			continue // what is already there when the rule starts does not fire
		}
		event := map[string]any{"kind": ev, "repo": repo, "url": it.HTMLURL, "branch": it.Branch, "sha": it.SHA}
		if ev == GHPROpened {
			event["number"], event["title"], event["author"] = it.Number, it.Title, it.Author
			event["summary"] = fmt.Sprintf("PR #%d opened: %s (%s)", it.Number, it.Title, it.HTMLURL)
		} else {
			event["run_id"], event["workflow"] = it.ID, it.Name
			event["summary"] = fmt.Sprintf("CI failed: %s on %s (%s)", it.Name, it.Branch, it.HTMLURL)
		}
		ts.fire(r, event)
	}
	if s := st.Seen[ev]; len(s) > 200 {
		st.Seen[ev] = append([]int64(nil), s[len(s)-200:]...)
	}
	return res.PollInterval, nil
}

// ---- idle_expiring_quota: opportunistic work before periodic quota resets ----

// GatewayIdleQuotas fetches live idle expiring quotas from a Paddock
// gateway's GET /paddock/pool/summary endpoint.
func GatewayIdleQuotas(baseURL string) func(context.Context) []pool.ExpiringQuota {
	base := strings.TrimRight(baseURL, "/")
	client := &http.Client{Timeout: 5 * time.Second}
	return func(ctx context.Context) []pool.ExpiringQuota {
		if base == "" {
			return nil
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/paddock/pool/summary", nil)
		if err != nil {
			return nil
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil
		}
		var body struct {
			IdleExpiring []pool.ExpiringQuota `json:"idle_expiring"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			return nil
		}
		return body.IdleExpiring
	}
}

type idleQuotaState struct {
	Fired map[string]int64 `json:"fired,omitempty"` // provider/account -> reset unix sec already fired
}

func (ts *triggerSet) pollIdleQuota(ctx context.Context, r AutoRule) error {
	if ts.e.opts.IdleQuotas == nil {
		return nil
	}
	var st idleQuotaState
	_ = json.Unmarshal(r.State, &st)
	if st.Fired == nil {
		st.Fired = map[string]int64{}
	}
	interval := r.When.Interval.D()
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	check := func() {
		quotas := ts.e.opts.IdleQuotas(ctx)
		changed := false
		for _, q := range quotas {
			if r.When.Provider != "" && !strings.EqualFold(q.Provider, r.When.Provider) {
				continue
			}
			if q.RemainingPct < r.When.MinRemaining || q.HoursLeft > r.When.MaxHours || q.ResetAt.IsZero() {
				continue
			}
			key := q.Provider + "/" + q.AccountID
			resetUnix := q.ResetAt.Unix()
			if st.Fired[key] == resetUnix {
				continue
			}
			st.Fired[key] = resetUnix
			changed = true
			ev := map[string]any{
				"kind":              WhenIdleQuota,
				"provider":          q.Provider,
				"account_id":        q.AccountID,
				"account":           q.Account,
				"remaining_percent": q.RemainingPct,
				"hours_left":        q.HoursLeft,
				"reset_at":          q.ResetAt.Format(time.RFC3339),
				"summary":           fmt.Sprintf("%s (%s) has %.0f%% quota expiring in %.1fh", q.Provider, q.Account, q.RemainingPct, q.HoursLeft),
			}
			_ = ts.fire(r, ev)
		}
		if changed {
			if b, err := json.Marshal(st); err == nil {
				ts.setState(r.ID, b)
			}
		}
	}
	check()
	for {
		if err := sleep(ctx, ts.e.clock, interval); err != nil {
			return err
		}
		check()
	}
}

// ---- deadline: deliver before a deadline ----

type deadlineState struct {
	Fired bool `json:"fired,omitempty"`
}

func (ts *triggerSet) watchDeadline(ctx context.Context, r AutoRule) error {
	var st deadlineState
	_ = json.Unmarshal(r.State, &st)
	if st.Fired {
		return nil
	}
	buf := time.Duration(r.When.BufferMinutes) * time.Minute
	if buf <= 0 {
		buf = time.Hour
	}
	planned := r.When.Deadline.Add(-buf)
	interval := r.When.Interval.D()
	if interval <= 0 {
		interval = time.Minute
	}
	shouldStart := func(now time.Time) (bool, string) {
		if r.When.StartPolicy == "now" {
			return true, "start_policy=now"
		}
		if !now.Before(planned) {
			return true, "buffer window reached"
		}
		if (r.When.StartPolicy == "when_quota" || r.When.StartPolicy == "before_deadline") && ts.e.opts.IdleQuotas != nil {
			if qs := ts.e.opts.IdleQuotas(ctx); len(qs) > 0 {
				return true, fmt.Sprintf("early start on expiring quota (%s)", qs[0].Provider)
			}
		}
		return false, ""
	}
	for {
		now := ts.e.clock.Now()
		if ok, why := shouldStart(now); ok {
			st.Fired = true
			if b, err := json.Marshal(st); err == nil {
				ts.setState(r.ID, b)
			}
			ev := map[string]any{
				"kind":        WhenDeadline,
				"event_id":    r.When.EventID,
				"deadline_at": r.When.Deadline.Format(time.RFC3339),
				"reason":      why,
				"summary":     fmt.Sprintf("deadline %s (%s)", r.When.Deadline.Format("2006-01-02 15:04"), why),
			}
			_ = ts.fire(r, ev)
			return nil
		}
		wait := interval
		if until := planned.Sub(now); until > 0 && until < wait {
			wait = until
		}
		if err := sleep(ctx, ts.e.clock, wait); err != nil {
			return err
		}
	}
}

// ---- webhooks ----

// Webhook fires a webhook rule from POST /v1/hooks/{id} after checking
// its token.
func (e *Engine) Webhook(id, token string, event map[string]any) (*Run, error) {
	r, err := e.RuleByID(id)
	if err != nil {
		return nil, err
	}
	if r.When.Kind != WhenWebhook || token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(r.When.Token)) != 1 {
		return nil, errBadToken
	}
	return e.fire(id, event, false, nil)
}

var errBadToken = errors.New("bad token")
