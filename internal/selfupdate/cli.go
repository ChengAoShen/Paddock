package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"paddock/internal/applog"
	"paddock/internal/nodes"
	"paddock/internal/proc"
	"paddock/internal/relver"
)

// The CLI's self-update. A release's CLI is fetched as a Hub fetches its
// nodes' CLI (nodes.BinarySource), and taken only when the release's
// SHA256SUMS is signed with the release key compiled in here (sig.go) and
// lists the CLI's SHA-256. Releases before 0.0.6 publish no signature: a
// CLI never updates itself to one of them.
//
// Installing it, when services run from it (the gateway, agentd and the
// Hub, as their records say: service.go): the running release starts a
// helper of itself (`paddock update --finish`, out of the services'
// process tree), which puts the new binary in place of the old one (kept
// as <exe>.old), stops
// the services and starts them again as they ran. If they have not all come
// back on the new release within StartWait, it puts the old binary back and
// starts them again: the Hub stays on its version, and the result says why.

// CLI updates this Paddock CLI.
type CLI struct {
	Home    string // the Paddock home
	Version string // this CLI's release (main.version)
	// Exe is the binary to replace; default this executable.
	Exe string
	// Source is where releases come from (Releases, HTTP); its Home and
	// Version are not used.
	Source nodes.BinarySource
	// Key checks SHA256SUMS; default Key().
	Key          ed25519.PublicKey
	GOOS, GOARCH string // default this machine's
	// StartWait is how long the services have to come back (default 60s).
	StartWait time.Duration
	Log       *slog.Logger
}

func (c *CLI) defaults() {
	if c.Exe == "" {
		c.Exe, _ = os.Executable()
	}
	if real, err := filepath.EvalSymlinks(c.Exe); err == nil {
		c.Exe = real
	}
	if c.Key == nil {
		c.Key = Key()
	}
	if c.GOOS == "" {
		c.GOOS, c.GOARCH = runtime.GOOS, runtime.GOARCH
	}
	if c.StartWait <= 0 {
		c.StartWait = 60 * time.Second
	}
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	if TestBuild && testReleases != "" && c.Source.Releases == "" && c.Source.Mirror == "" {
		c.Source.Mirror, c.Source.Releases = testReleases, testReleases
	}
}

// Plan is what an update would do.
type Plan struct {
	Current   string `json:"current"`
	Latest    string `json:"latest,omitempty"`
	Available bool   `json:"available"`
	// Manual, when set: this CLI cannot update itself here, and what
	// someone at the machine does instead.
	Manual string `json:"manual,omitempty"`
}

// Check asks for the latest release and whether this CLI can take it.
func (c *CLI) Check(ctx context.Context) (Plan, error) {
	c.defaults()
	p := Plan{Current: nodes.ReleaseName(c.Version)}
	if relver.IsDev(c.Version) {
		p.Manual = "This is a development build of Paddock: build it again from its source."
		return p, nil
	}
	latest, err := c.Source.LatestRelease(ctx)
	if err != nil {
		return p, err
	}
	p.Latest = latest
	p.Available = relver.Older(c.Version, latest)
	if !p.Available {
		return p, nil
	}
	if m := c.manual(); m != "" {
		p.Manual = m
	}
	return p, nil
}

// manual says why this CLI cannot replace itself, "" when it can.
func (c *CLI) manual() string {
	dir := filepath.Dir(c.Exe)
	probe, err := os.CreateTemp(dir, ".paddock-update-probe-")
	if err != nil {
		return fmt.Sprintf("Paddock is installed where this user cannot write (%s): someone at this machine updates it there.", dir)
	}
	probe.Close()
	os.Remove(probe.Name())
	for _, s := range Running(c.Home) {
		if !samePath(s.Exe, c.Exe) {
			return fmt.Sprintf("Paddock's %s runs from another file (%s): someone at this machine updates it there.", s.Name, s.Exe)
		}
	}
	return ""
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Step reports how far an update is: downloading (with a percentage),
// verifying, installing, restarting.
type Step func(step string, percent int)

// Download fetches the latest release's CLI next to the binary
// (<exe>.new) and checks it: SHA256SUMS signed with the release key, the
// CLI's SHA-256 the one it lists, and the CLI says it is that release. It
// returns the checked file's path.
func (c *CLI) Download(ctx context.Context, p Plan, step Step) (string, error) {
	c.defaults()
	if step == nil {
		step = func(string, int) {}
	}
	if !p.Available || p.Latest == "" {
		return "", errors.New("no newer release to update to")
	}
	if p.Manual != "" {
		return "", errors.New(p.Manual)
	}
	step("downloading", 0)
	sums, err := c.Source.ReleaseFile(ctx, p.Latest, "SHA256SUMS", 1<<20)
	if err != nil {
		return "", err
	}
	sig, err := c.Source.ReleaseFile(ctx, p.Latest, SigName, 4096)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("release %s: %w, so it cannot be checked; update this machine by hand", p.Latest, ErrUnsigned)
	}
	if err != nil {
		return "", err
	}
	if err := VerifySums(c.Key, sums, string(sig)); err != nil {
		return "", fmt.Errorf("release %s: %w", p.Latest, err)
	}
	asset := nodes.CLIAsset(p.Latest, c.GOOS, c.GOARCH)
	want, ok := SumFor(sums, asset)
	if !ok {
		return "", fmt.Errorf("release %s has no %s", p.Latest, asset)
	}
	dst := c.Exe + ".new"
	os.Remove(dst)
	err = c.Source.FetchCLI(p.Latest, c.GOOS, c.GOARCH, dst, func(msg string) {
		if i := strings.LastIndexByte(msg, ' '); i >= 0 && strings.HasSuffix(msg, "%") {
			if n, err := strconv.Atoi(strings.TrimSuffix(msg[i+1:], "%")); err == nil {
				step("downloading", n)
			}
		}
	})
	if err != nil {
		os.Remove(dst)
		return "", err
	}
	step("verifying", 0)
	if got, err := fileSum(dst); err != nil || got != want {
		os.Remove(dst)
		return "", fmt.Errorf("%s does not match the signed SHA256SUMS", asset)
	}
	if err := os.Chmod(dst, 0o755); err != nil {
		return "", err
	}
	if c.GOOS == runtime.GOOS && c.GOARCH == runtime.GOARCH {
		if v, err := binaryVersion(ctx, dst); err != nil || nodes.ReleaseName(v) != nodes.ReleaseName(p.Latest) {
			os.Remove(dst)
			return "", fmt.Errorf("the downloaded Paddock does not run here as %s (%q, %v)", p.Latest, v, err)
		}
	}
	return dst, nil
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// binaryVersion runs `<path> version` ("paddock 0.0.6").
func binaryVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, path, "version"))
	cmd.Env = append(os.Environ(), EnvFinish+"=")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	f := strings.Fields(string(out))
	if len(f) < 2 || f[0] != "paddock" {
		return "", fmt.Errorf("unexpected answer %q", strings.TrimSpace(string(out)))
	}
	return f[1], nil
}

// EnvFinish is set (to the plan file) for `paddock update --finish`.
const EnvFinish = "PADDOCK_UPDATE_FINISH"

// finishPlan is what the helper is handed.
type finishPlan struct {
	Home, Exe, Staged string
	From, To, By      string
	Services          []Service
	StartWait         time.Duration
}

func planPath(home string) string { return filepath.Join(home, "update-plan.json") }

// ResultPath is where the last update's outcome is kept.
func ResultPath(home string) string { return filepath.Join(home, "update-result.json") }

// Result is how the last update ended.
type Result struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
	By    string    `json:"by,omitempty"`
	At    time.Time `json:"at"`
}

// LastResult is the outcome of the last update, nil if none.
func LastResult(home string) *Result {
	b, err := os.ReadFile(ResultPath(home))
	if err != nil {
		return nil
	}
	var r Result
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

// Install puts the checked binary staged in place and restarts the
// services that run from this binary. With none running, it only replaces
// the binary. With some, it starts the helper and returns: the helper
// stops them (this process too, if it is one of them) and starts them on
// the new release, or rolls back.
func (c *CLI) Install(ctx context.Context, p Plan, staged, by string) (restarting bool, err error) {
	c.defaults()
	svcs := Running(c.Home)
	if len(svcs) == 0 {
		if err := swap(c.Exe, staged); err != nil {
			return false, err
		}
		writeResult(c.Home, Result{From: p.Current, To: p.Latest, OK: true, By: by, At: time.Now().UTC()})
		return false, nil
	}
	fp := c.finishPlan(p, staged, by, svcs)
	b, _ := json.Marshal(fp)
	if err := os.WriteFile(planPath(c.Home), b, 0o600); err != nil {
		return false, err
	}
	os.Remove(ResultPath(c.Home))
	// The helper is this release, which is known to run: a new one that
	// does not would never get to roll itself back.
	cmd := proc.Hide(exec.Command(c.Exe, "update", "--finish"))
	cmd.Dir = c.Home
	cmd.Env = append(os.Environ(), EnvFinish+"="+planPath(c.Home))
	applog.RotateFile(filepath.Join(c.Home, "update.log"), applog.PlainLogMost)
	if lf, err := os.OpenFile(filepath.Join(c.Home, "update.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		defer lf.Close()
		cmd.Stdout, cmd.Stderr = lf, lf
	}
	exited, err := startDetached(cmd)
	if err != nil {
		return false, fmt.Errorf("start the update: %w", err)
	}
	select {
	case <-exited:
		return false, fmt.Errorf("the update stopped as it started; see %s", filepath.Join(c.Home, "update.log"))
	case <-time.After(300 * time.Millisecond):
	}
	c.Log.Info("update: the new release takes over", "from", p.Current, "to", p.Latest, "services", len(svcs))
	return true, nil
}

func (c *CLI) finishPlan(p Plan, staged, by string, svcs []Service) finishPlan {
	return finishPlan{Home: c.Home, Exe: c.Exe, Staged: staged, From: p.Current, To: p.Latest, By: by, Services: svcs, StartWait: c.StartWait}
}

// swap puts staged in place of exe, keeping exe as exe.old. A running
// binary may be renamed, on Windows too.
func swap(exe, staged string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return fmt.Errorf("move the old Paddock aside: %w", err)
	}
	if err := os.Rename(staged, exe); err != nil {
		_ = os.Rename(old, exe)
		return fmt.Errorf("put the new Paddock in place: %w", err)
	}
	return nil
}

// unswap puts exe.old back.
func unswap(exe string) error {
	bad := exe + ".bad"
	os.Remove(bad)
	_ = os.Rename(exe, bad)
	return os.Rename(exe+".old", exe)
}

func writeResult(home string, r Result) {
	b, _ := json.Marshal(r)
	_ = os.WriteFile(ResultPath(home), b, 0o600)
}

// Finish is the helper's work (`paddock update --finish`), run from the
// new binary with the plan Install wrote.
func Finish(planFile string, log *slog.Logger) error {
	b, err := os.ReadFile(planFile)
	if err != nil {
		return err
	}
	var fp finishPlan
	if err := json.Unmarshal(b, &fp); err != nil {
		return err
	}
	os.Remove(planFile)
	return finish(fp, log)
}

func finish(fp finishPlan, log *slog.Logger) error {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	res := Result{From: fp.From, To: fp.To, By: fp.By}
	done := func(err error) error {
		res.At = time.Now().UTC()
		res.OK = err == nil
		if err != nil {
			res.Error = err.Error()
		}
		writeResult(fp.Home, res)
		log.Info("update finished", "from", fp.From, "to", fp.To, "ok", res.OK, "err", res.Error)
		return err
	}
	// Let the Hub answer the device that it is restarting.
	time.Sleep(700 * time.Millisecond)
	if err := swap(fp.Exe, fp.Staged); err != nil {
		return done(err)
	}
	began := time.Now()
	restart(fp, log, true)
	err := waitUp(fp, fp.To, began)
	if err == nil {
		return done(nil)
	}
	log.Warn("update: the new release did not come up; rolling back", "err", err)
	if uerr := unswap(fp.Exe); uerr != nil {
		return done(fmt.Errorf("%v; and the old release could not be put back: %v", err, uerr))
	}
	began = time.Now()
	restart(fp, log, false)
	if rerr := waitUp(fp, fp.From, began); rerr != nil {
		return done(fmt.Errorf("%v; rolled back to %s, which did not come back either: %v", err, fp.From, rerr))
	}
	return done(fmt.Errorf("%v; rolled back to %s", err, fp.From))
}

// restart stops the plan's services (the Hub first) and starts each one
// that does not serve again, from the binary now in place. The first time
// it stops the processes the plan names (checked as theirs when the plan
// was made); after that only those started since (a rollback), so that it
// never stops a process that took a number since freed.
func restart(fp finishPlan, log *slog.Logger, first bool) {
	for i := len(fp.Services) - 1; i >= 0; i-- {
		s := fp.Services[i]
		if cur, ok := readRecord(fp.Home, s.Name); ok && cur.PID != s.PID && cur.Started.After(s.Started) && alive(cur.PID) {
			stopProcess(cur.PID, 15*time.Second)
		}
		if first {
			stopProcess(s.PID, 15*time.Second)
		}
	}
	// Windows: the "Paddock Hub" task's launcher starts a service that
	// stopped within 10 seconds, from the same file; started here when
	// it has not.
	if runtime.GOOS == "windows" {
		for i := 0; i < 24 && !allServing(fp.Services); i++ {
			time.Sleep(500 * time.Millisecond)
		}
	}
	for _, s := range fp.Services {
		if serving(s.Port) {
			continue
		}
		cmd := proc.Hide(exec.Command(fp.Exe, s.Args...))
		cmd.Dir = s.Dir
		// `agentd --detach` would detach again: it is detached here
		cmd.Env = append(os.Environ(), nodes.EnvDetached+"=1", EnvFinish+"=")
		applog.RotateFile(logFor(fp.Home, s), applog.PlainLogMost)
		if lf, err := os.OpenFile(logFor(fp.Home, s), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			cmd.Stdout, cmd.Stderr = lf, lf
			defer lf.Close()
		}
		exited, err := startDetached(cmd)
		if err != nil {
			log.Warn("update: start a service", "service", s.Name, "err", err)
			continue
		}
		// in order: agentd needs the gateway, the Hub agentd
	wait:
		for i := 0; i < 40 && !serving(s.Port); i++ {
			select {
			case <-exited:
				log.Warn("update: a service exited as it started", "service", s.Name)
				break wait
			case <-time.After(250 * time.Millisecond):
			}
		}
	}
}

func allServing(svcs []Service) bool {
	for _, s := range svcs {
		if !serving(s.Port) {
			return false
		}
	}
	return true
}

// waitUp waits until every service runs release, recorded since began,
// and serves.
func waitUp(fp finishPlan, release string, began time.Time) error {
	wait := fp.StartWait
	if wait <= 0 {
		wait = 60 * time.Second
	}
	deadline := time.Now().Add(wait)
	for {
		var missing []string
		for _, s := range fp.Services {
			cur, ok := readRecord(fp.Home, s.Name)
			if !ok || cur.Started.Before(began.Add(-time.Second)) || nodes.ReleaseName(cur.Release) != nodes.ReleaseName(release) || !alive(cur.PID) || !serving(s.Port) {
				missing = append(missing, s.Name)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not start on %s within %v", strings.Join(missing, ", "), release, wait)
		}
		time.Sleep(250 * time.Millisecond)
	}
}
