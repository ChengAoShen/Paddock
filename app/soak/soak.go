// Package soak is the client's resource-budget soak test (docs/archive/CONCEPTS-愿景-2026-11.md
// §13.5): it runs a built Paddock app of its own (own data directory, own
// automation socket, so it never touches the copy you use) on the sample
// workspace with N agents streaming without pause (PADDOCK_SOAK), drives
// its pages around, and samples every minute:
//
//   - the physical footprint and RSS of the app and of the helpers working
//     for it (WebKit's WebContent, GPU and Networking processes), read
//     with proc_pid_rusage, no sudo;
//   - the page: DOM nodes, conversation items, images, canvases, frames
//     (WebKit has no performance.memory; the WebContent footprint is the
//     page's real memory and the DOM counts say what holds it);
//   - bytes written to disk by each process.
//
// After the stream it leaves the app idle and measures what it writes.
// It fails on sustained growth (the slope of a least-squares line over
// the samples after warm-up), on a footprint over budget, and on disk
// writes while idle.
//
// Run it (builds the app, then runs; see run.sh for the knobs):
//
//	app/soak/run.sh                      # 30 min at 4× = 2 h of stream, then 5 min idle
//	SOAK_STREAM=2h SOAK_RATE=1 app/soak/run.sh
//
// go test -short ./soak runs the in-process part (the soak source and the
// counters); with PADDOCK_SOAK_APP set to a built app it runs a short
// version against the app.
package soak

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Config is one soak run.
type Config struct {
	// App is the app: a Paddock.app bundle or its executable.
	App string
	// Out is where samples.csv, summary.json and app.log go.
	Out string
	// Agents stream Rate events a second each for Stream, then the app
	// is left idle for Idle.
	Agents int
	Rate   float64
	Stream time.Duration
	Idle   time.Duration
	// Every is the sampling interval; Warmup is left out of the slope.
	Every  time.Duration
	Warmup time.Duration
	// Budgets: total footprint, growth after warm-up, bytes written by
	// all the app's processes over the idle phase.
	MaxFootprintMB float64
	MaxSlopeMBh    float64
	MaxIdleWriteKB float64
	// NoNav keeps the page on one session instead of going round the
	// pages between samples, to tell navigation from streaming.
	NoNav bool
	// HeapDir, if set, receives the app's Go heap profiles (every 10m).
	HeapDir string
	// Routes replaces the pages the soak goes round; NavEvery, if set, is
	// how often it moves (default: several times a sample), to bisect
	// what navigation leaks.
	Routes   []string
	NavEvery time.Duration
	// Park, if set, keeps the page on this route the whole stream and
	// samples it there (no going round, no going back to a session).
	Park string
	// Automation is the mygo-automation tool.
	Automation string
}

// Defaults fills what c leaves zero.
func (c *Config) Defaults() {
	home, _ := os.UserHomeDir()
	if c.Agents == 0 {
		c.Agents = 20
	}
	if c.Rate == 0 {
		c.Rate = 4
	}
	if c.Stream == 0 {
		c.Stream = 30 * time.Minute
	}
	if c.Idle == 0 {
		c.Idle = 5 * time.Minute
	}
	if c.Every == 0 {
		c.Every = time.Minute
	}
	if c.Warmup == 0 {
		// The windows fill in the first minutes; leave them out.
		c.Warmup = min(10*time.Minute, c.Stream/3)
	}
	if c.MaxFootprintMB == 0 {
		c.MaxFootprintMB = 300
	}
	if c.MaxSlopeMBh == 0 {
		c.MaxSlopeMBh = 10
	}
	if c.MaxIdleWriteKB == 0 {
		c.MaxIdleWriteKB = 64
	}
	if c.Automation == "" {
		c.Automation = filepath.Join(home, "go", "bin", "mygo-automation")
	}
}

// Sample is one reading.
type Sample struct {
	At    time.Duration    `json:"at"` // since launch
	Phase string           `json:"phase"`
	Procs map[string]Usage `json:"procs"` // by process name
	// CoreMB is the footprint of the app and its web view (WebKit's
	// WebContent, GPU and Networking processes): the client's memory, the
	// figure the budget is for. TotalMB adds every other helper launched
	// for it (Metal shader compiler, audio, speech), shared system services
	// that Activity Monitor files under the app too.
	CoreMB  float64 `json:"core_mb"`
	TotalMB float64 `json:"total_mb"`
	Page    Page    `json:"page"`
}

// Page is what the page holds.
type Page struct {
	Hash     string `json:"hash"`
	Nodes    int    `json:"nodes"`
	Items    int    `json:"items"`
	Images   int    `json:"images"`
	Canvases int    `json:"canvases"`
	Frames   int    `json:"frames"`
	// Away: the page's html.away (window hidden or not in front, vlist.tsx);
	// Focus: document.hasFocus().
	Away  bool `json:"away"`
	Focus bool `json:"focus"`
	// Canvas is the board canvas's own count (pages/canvas.tsx): nodes
	// rendered (culled to the viewport) of total, and layout time.
	Canvas *struct {
		Rendered int     `json:"rendered"`
		Total    int     `json:"total"`
		LayoutMs float64 `json:"layoutMs"`
	} `json:"canvas,omitempty"`
	PageErrors int    `json:"page_errors"`
	FirstError string `json:"first_error,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Result sums a run up.
type Result struct {
	Config           Config                `json:"config"`
	Samples          int                   `json:"samples"`
	StartMB          float64               `json:"start_mb"` // first sample after warm-up
	EndMB            float64               `json:"end_mb"`   // last streaming sample
	PeakMB           float64               `json:"peak_mb"`
	MeanMB           float64               `json:"mean_mb"`      // the stable value, which the budget is for
	AllStartMB       float64               `json:"all_start_mb"` // with every helper
	AllEndMB         float64               `json:"all_end_mb"`
	AllMeanMB        float64               `json:"all_mean_mb"`
	AllSlopeMBh      float64               `json:"all_slope_mb_per_h"`
	SlopeMBh         float64               `json:"slope_mb_per_h"`
	SlopeSE          float64               `json:"slope_se_mb_per_h"` // standard error: the samples are noisy (GC, GPU caches)
	ProcMB           map[string][2]float64 `json:"proc_mb"`           // name → [start, end]
	ProcSlope        map[string]float64    `json:"proc_slope_mb_per_h"`
	NodesStart       int                   `json:"nodes_start"`
	NodesEnd         int                   `json:"nodes_end"`
	NodesSlopeH      float64               `json:"nodes_slope_per_h"`
	IdleWritten      map[string]uint64     `json:"idle_written_bytes"` // by process, disk I/O
	IdleLogical      map[string]uint64     `json:"idle_logical_bytes"` // by process, incl. cache
	IdleWrittenTotal uint64                `json:"idle_written_total"`
	Events           float64               `json:"events_streamed"`
	Failures         []string              `json:"failures"`
	Inconclusive     []string              `json:"inconclusive,omitempty"`
}

const mb = 1 << 20

// Run runs the soak test. logf reports progress.
func Run(ctx context.Context, c Config, logf func(string, ...any)) (*Result, error) {
	c.Defaults()
	if err := os.MkdirAll(c.Out, 0o755); err != nil {
		return nil, err
	}
	in, err := launch(ctx, c, logf, "PADDOCK_SOAK="+strconv.Itoa(c.Agents), "PADDOCK_SOAK_RATE="+strconv.FormatFloat(c.Rate, 'f', -1, 64),
		"PADDOCK_SOAK_FOR="+c.Stream.String(), "PADDOCK_HEAPDIR="+c.HeapDir)
	if err != nil {
		return nil, err
	}
	defer in.stop()
	pid, page, start := in.pid, in.page, in.start

	csv, err := os.Create(filepath.Join(c.Out, "samples.csv"))
	if err != nil {
		return nil, err
	}
	defer csv.Close()
	fmt.Fprintln(csv, "minute,phase,core_mb,total_mb,app_mb,webcontent_mb,gpu_mb,networking_mb,app_written,webcontent_written,networking_written,dom_nodes,items,images,canvases,frames,hash")

	var samples []Sample
	take := func(phase string) Sample {
		s := Sample{At: time.Since(start), Phase: phase, Procs: map[string]Usage{}}
		for _, p := range Family(pid) {
			u, err := ReadUsage(p)
			if err != nil {
				continue
			}
			name := procName(u, pid)
			if o, ok := s.Procs[name]; ok { // several WebContent processes add up
				u.Footprint += o.Footprint
				u.Resident += o.Resident
				u.DiskWritten += o.DiskWritten
				u.LogicalWrites += o.LogicalWrites
			}
			s.Procs[name] = u
			s.TotalMB += float64(u.Footprint) / mb
		}
		for _, n := range coreProcs {
			s.CoreMB += float64(s.Procs[n].Footprint) / mb
		}
		s.Page = page.stats(ctx)
		samples = append(samples, s)
		p := s.Procs
		fmt.Fprintf(csv, "%.2f,%s,%.1f,%.1f,%.1f,%.1f,%.1f,%.1f,%d,%d,%d,%d,%d,%d,%d,%d,%s\n", s.At.Minutes(), phase, s.CoreMB, s.TotalMB,
			float64(p["app"].Footprint)/mb, float64(p["WebContent"].Footprint)/mb, float64(p["GPU"].Footprint)/mb, float64(p["Networking"].Footprint)/mb,
			p["app"].DiskWritten, p["WebContent"].DiskWritten, p["Networking"].DiskWritten,
			s.Page.Nodes, s.Page.Items, s.Page.Images, s.Page.Canvases, s.Page.Frames, s.Page.Hash)
		logf("soak: %5.1f min %-6s core %6.1f MB (app %5.1f, web %5.1f, gpu %5.1f)  all %6.1f  dom %5d  items %3d  errs %d %s",
			s.At.Minutes(), phase, s.CoreMB, float64(p["app"].Footprint)/mb, float64(p["WebContent"].Footprint)/mb, float64(p["GPU"].Footprint)/mb,
			s.TotalMB, s.Page.Nodes, s.Page.Items, s.Page.PageErrors, s.Page.Error+map[bool]string{true: " away"}[s.Page.Away])
		return s
	}

	// Streaming: between samples the pages go round (opening and closing
	// sessions, the board's canvas, the lists); each sample is taken on
	// the same page, a streaming session, so samples compare.
	routes := []string{"/board", "/session/a-soak2", "/board?view=timeline", "/session/a-soak7", "/routing", "/deliverables", "/board?view=columns", "/sessions", "/session/a-soak13", "/quotas"}
	if len(c.Routes) > 0 {
		routes = c.Routes
	}
	navEvery := c.Every / time.Duration(len(routes)/2+1)
	if c.NavEvery > 0 {
		navEvery = c.NavEvery
	}
	tick := time.NewTicker(c.Every)
	defer tick.Stop()
	home := "/session/a-soak1"
	if c.Park != "" {
		home = c.Park
	}
	page.go_(ctx, home)
	r := 0
	streamEnd := start.Add(c.Stream)
	for time.Now().Before(streamEnd) {
		step := time.NewTimer(navEvery)
	wait:
		for {
			select {
			case <-ctx.Done():
				step.Stop()
				return nil, ctx.Err()
			case <-tick.C:
				step.Stop()
				break wait
			case <-step.C:
				if !c.NoNav && c.Park == "" {
					page.go_(ctx, routes[r%len(routes)])
				}
				r++
				step.Reset(navEvery)
			}
		}
		if c.Park == "" {
			page.go_(ctx, home)
		}
		sleepCtx(ctx, 3*time.Second)
		take("stream")
	}

	// Idle: the stream has stopped (PADDOCK_SOAK_FOR); the page rests on
	// the board, nobody touches it. Let it settle, then count writes.
	page.go_(ctx, "/board")
	sleepCtx(ctx, min(time.Minute, c.Idle/3))
	idle0 := take("idle")
	idleEnd := time.Now().Add(c.Idle)
	for time.Now().Before(idleEnd) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
		take("idle")
	}
	idle1 := take("idle")

	res := summarize(c, samples, idle0, idle1)
	b, _ := json.MarshalIndent(res, "", "  ")
	_ = os.WriteFile(filepath.Join(c.Out, "summary.json"), b, 0o644)
	sb, _ := json.Marshal(samples)
	_ = os.WriteFile(filepath.Join(c.Out, "samples.json"), sb, 0o644)
	return res, nil
}

// instance is a running app of the soak's own.
type instance struct {
	pid   int
	page  *driver
	start time.Time
	stop  func()
}

// launch starts the app with a data directory and automation socket of
// its own, on the sample workspace, with env added, and waits for its
// page.
func launch(ctx context.Context, c Config, logf func(string, ...any), env ...string) (*instance, error) {
	exe := c.App
	if strings.HasSuffix(exe, ".app") {
		exe = filepath.Join(exe, "Contents", "MacOS", strings.TrimSuffix(filepath.Base(exe), ".app"))
	}
	if _, err := os.Stat(exe); err != nil {
		return nil, err
	}
	home, err := os.MkdirTemp("", "paddock-soak-home-")
	if err != nil {
		return nil, err
	}
	// The welcome flow done and background page updates off: the run
	// measures the app, not a download.
	settings := `{"source":"mock","theme":"system","onboarded":true,"pages_channel":"stable","auto_update_pages":false,"notify":{}}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o644); err != nil {
		return nil, err
	}
	sock := filepath.Join(home, "a.sock")
	logFile, err := os.Create(filepath.Join(c.Out, "app.log"))
	if err != nil {
		return nil, err
	}
	cmd := proc.Hide(exec.Command(exe))
	cmd.Env = append(append(os.Environ(), "PADDOCK_HOME="+home, "MYGO_AUTOMATION="+sock, "PADDOCK_SOURCE=mock"), env...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, err
	}
	in := &instance{pid: cmd.Process.Pid, start: time.Now()}
	in.page = &driver{tool: c.Automation, sock: sock, session: fmt.Sprintf("soak-%d", in.pid)}
	in.stop = func() {
		in.page.close()
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
		}
		logFile.Close()
		os.RemoveAll(home)
	}
	logf("soak: app pid %d, data %s", in.pid, home)
	if err := in.page.open(ctx, 30*time.Second); err != nil {
		in.stop()
		return nil, err
	}
	return in, nil
}

// CanvasReport is the board canvas measured with many agents.
type CanvasReport struct {
	Agents   int     `json:"agents"`
	Rendered int     `json:"rendered"` // nodes in the DOM after culling
	Total    int     `json:"total"`    // nodes laid out
	LayoutMs float64 `json:"layout_ms"`
	DOMNodes int     `json:"dom_nodes"`
	WebMB    float64 `json:"webcontent_mb"`
	TotalMB  float64 `json:"total_mb"`
	ZoomedIn Page    `json:"zoomed_in"`
}

// MeasureCanvas opens the board canvas with about agents agents
// (PADDOCK_MOCK_AGENTS) and reads what it renders, at the first view
// (fit to all) and zoomed in, where culling should leave most out.
func MeasureCanvas(ctx context.Context, c Config, agents int, logf func(string, ...any)) (*CanvasReport, error) {
	c.Defaults()
	if err := os.MkdirAll(c.Out, 0o755); err != nil {
		return nil, err
	}
	in, err := launch(ctx, c, logf, "PADDOCK_MOCK_AGENTS="+strconv.Itoa(agents))
	if err != nil {
		return nil, err
	}
	defer in.stop()
	in.page.go_(ctx, "/board")
	sleepCtx(ctx, 4*time.Second)
	p := in.page.stats(ctx)
	r := &CanvasReport{Agents: agents, DOMNodes: p.Nodes}
	if p.Canvas != nil {
		r.Rendered, r.Total, r.LayoutMs = p.Canvas.Rendered, p.Canvas.Total, p.Canvas.LayoutMs
	}
	for _, pid := range Family(in.pid) {
		if u, err := ReadUsage(pid); err == nil {
			r.TotalMB += float64(u.Footprint) / mb
			if procName(u, in.pid) == "WebContent" {
				r.WebMB += float64(u.Footprint) / mb
			}
		}
	}
	// Zoom in with the wheel (ctrl+wheel pinches) over the canvas.
	for range 6 {
		_, _ = in.page.run(ctx, "eval", `(() => { const el = document.querySelector(".cv"); if (!el) return 0; const r = el.getBoundingClientRect();
  el.dispatchEvent(new WheelEvent("wheel", { deltaY: -300, ctrlKey: true, clientX: r.left + r.width / 2, clientY: r.top + r.height / 2, bubbles: true, cancelable: true })); return 1 })()`)
		sleepCtx(ctx, 300*time.Millisecond)
	}
	sleepCtx(ctx, 2*time.Second)
	r.ZoomedIn = in.page.stats(ctx)
	return r, nil
}

var coreProcs = []string{"app", "WebContent", "GPU", "Networking"}

// procName files a process under a short name.
func procName(u Usage, app int) string {
	if u.PID == app {
		return "app"
	}
	for _, k := range []string{"WebContent", "GPU", "Networking"} {
		if strings.Contains(u.Name, k) {
			return k
		}
	}
	return u.Name
}

func summarize(c Config, samples []Sample, idle0, idle1 Sample) *Result {
	res := &Result{Config: c, Samples: len(samples), ProcMB: map[string][2]float64{}, ProcSlope: map[string]float64{},
		IdleWritten: map[string]uint64{}, IdleLogical: map[string]uint64{}, Events: float64(c.Agents) * c.Rate * c.Stream.Seconds()}
	var xs, ys, as, ns []float64
	var warm []Sample
	for _, s := range samples {
		res.PeakMB = max(res.PeakMB, s.CoreMB)
		if s.Phase == "stream" && s.At >= c.Warmup {
			warm = append(warm, s)
			xs = append(xs, s.At.Hours())
			ys = append(ys, s.CoreMB)
			as = append(as, s.TotalMB)
			ns = append(ns, float64(s.Page.Nodes))
		}
	}
	if len(warm) >= 3 {
		res.StartMB, res.EndMB = warm[0].CoreMB, warm[len(warm)-1].CoreMB
		res.SlopeMBh, res.SlopeSE = SlopeSE(xs, ys)
		res.AllStartMB, res.AllEndMB = warm[0].TotalMB, warm[len(warm)-1].TotalMB
		res.AllSlopeMBh = Slope(xs, as)
		for i := range ys {
			res.MeanMB += ys[i] / float64(len(ys))
			res.AllMeanMB += as[i] / float64(len(as))
		}
		res.NodesStart, res.NodesEnd = warm[0].Page.Nodes, warm[len(warm)-1].Page.Nodes
		res.NodesSlopeH = Slope(xs, ns)
		names := map[string]bool{}
		for _, s := range warm {
			for n := range s.Procs {
				names[n] = true
			}
		}
		for n := range names {
			var py []float64
			var px []float64
			for _, s := range warm {
				if u, ok := s.Procs[n]; ok {
					px = append(px, s.At.Hours())
					py = append(py, float64(u.Footprint)/mb)
				}
			}
			if len(py) >= 3 {
				res.ProcMB[n] = [2]float64{py[0], py[len(py)-1]}
				res.ProcSlope[n] = Slope(px, py)
			}
		}
	} else {
		res.Failures = append(res.Failures, fmt.Sprintf("only %d samples after warm-up: run longer", len(warm)))
	}
	for n, u := range idle1.Procs {
		o := idle0.Procs[n]
		if u.DiskWritten >= o.DiskWritten {
			res.IdleWritten[n] = u.DiskWritten - o.DiskWritten
			res.IdleWrittenTotal += u.DiskWritten - o.DiskWritten
		}
		if u.LogicalWrites >= o.LogicalWrites {
			res.IdleLogical[n] = u.LogicalWrites - o.LogicalWrites
		}
	}
	if res.MeanMB > c.MaxFootprintMB {
		res.Failures = append(res.Failures, fmt.Sprintf("footprint %.1f MB (mean after warm-up) over the %.0f MB budget", res.MeanMB, c.MaxFootprintMB))
	}
	// Growth fails when it is over budget beyond the noise (two standard
	// errors); a run too short or noisy to tell says so instead of passing.
	switch {
	case res.SlopeMBh-2*res.SlopeSE > c.MaxSlopeMBh:
		res.Failures = append(res.Failures, fmt.Sprintf("footprint grows %.1f ± %.1f MB/h after warm-up (budget %.1f)", res.SlopeMBh, res.SlopeSE, c.MaxSlopeMBh))
	case res.SlopeMBh+2*res.SlopeSE > c.MaxSlopeMBh:
		res.Inconclusive = append(res.Inconclusive, fmt.Sprintf("slope %.1f ± %.1f MB/h cannot rule out growth over %.1f MB/h: run longer", res.SlopeMBh, res.SlopeSE, c.MaxSlopeMBh))
	}
	if kb := float64(res.IdleWrittenTotal) / 1024; kb > c.MaxIdleWriteKB {
		res.Failures = append(res.Failures, fmt.Sprintf("%.0f KB written while idle for %v (budget %.0f KB)", kb, c.Idle, c.MaxIdleWriteKB))
	}
	return res
}

// SlopeSE is the least-squares slope of y over x and its standard error.
func SlopeSE(x, y []float64) (slope, se float64) {
	n := float64(len(x))
	if n < 3 {
		return Slope(x, y), math.Inf(1)
	}
	slope = Slope(x, y)
	var mx, my float64
	for i := range x {
		mx += x[i] / n
		my += y[i] / n
	}
	var sxx, ss float64
	for i := range x {
		sxx += (x[i] - mx) * (x[i] - mx)
	}
	for i := range x {
		e := y[i] - (my + slope*(x[i]-mx))
		ss += e * e
	}
	if sxx == 0 {
		return slope, math.Inf(1)
	}
	return slope, math.Sqrt(ss / (n - 2) / sxx)
}

// Slope is the least-squares slope of y over x.
func Slope(x, y []float64) float64 {
	n := float64(len(x))
	if n < 2 {
		return 0
	}
	var sx, sy, sxx, sxy float64
	for i := range x {
		sx += x[i]
		sy += y[i]
		sxx += x[i] * x[i]
		sxy += x[i] * y[i]
	}
	d := n*sxx - sx*sx
	if d == 0 {
		return 0
	}
	return (n*sxy - sx*sy) / d
}

// Report formats a result for people.
func (r *Result) Report() string {
	var b strings.Builder
	c := r.Config
	fmt.Fprintf(&b, "%d agents × %.1f events/s for %v (%.0f events, = %.1f h at 1/s), then %v idle; %d samples\n",
		c.Agents, c.Rate, c.Stream, r.Events, r.Events/float64(c.Agents)/3600, c.Idle, r.Samples)
	fmt.Fprintf(&b, "footprint, app + web view: start %.1f MB, end %.1f MB, mean %.1f MB, peak %.1f MB, slope %+.1f ± %.1f MB/h after %v warm-up\n",
		r.StartMB, r.EndMB, r.MeanMB, r.PeakMB, r.SlopeMBh, r.SlopeSE, c.Warmup)
	fmt.Fprintf(&b, "footprint, with every helper: start %.1f MB, end %.1f MB, mean %.1f MB, slope %+.2f MB/h\n",
		r.AllStartMB, r.AllEndMB, r.AllMeanMB, r.AllSlopeMBh)
	names := make([]string, 0, len(r.ProcMB))
	for n := range r.ProcMB {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(&b, "  %-28s %6.1f → %6.1f MB  (%+.2f MB/h)\n", n, r.ProcMB[n][0], r.ProcMB[n][1], r.ProcSlope[n])
	}
	fmt.Fprintf(&b, "page DOM nodes: %d → %d (%+.0f/h)\n", r.NodesStart, r.NodesEnd, r.NodesSlopeH)
	fmt.Fprintf(&b, "idle disk writes over %v: %d bytes total", c.Idle, r.IdleWrittenTotal)
	for n, v := range r.IdleWritten {
		if v > 0 || r.IdleLogical[n] > 0 {
			fmt.Fprintf(&b, "; %s %d (logical %d)", n, v, r.IdleLogical[n])
		}
	}
	b.WriteString("\n")
	for _, s := range r.Inconclusive {
		b.WriteString("INCONCLUSIVE: " + s + "\n")
	}
	if len(r.Failures) == 0 && len(r.Inconclusive) > 0 {
		b.WriteString("NO FAILURE, NOT PROVEN\n")
	} else if len(r.Failures) == 0 {
		b.WriteString("PASS\n")
	} else {
		b.WriteString("FAIL: " + strings.Join(r.Failures, "; ") + "\n")
	}
	return b.String()
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// driver drives the page through mygo-automation.
type driver struct{ tool, sock, session string }

func (d *driver) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, d.tool, append(args, "--session", d.session)...))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %v: %s", filepath.Base(d.tool), args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func (d *driver) open(ctx context.Context, wait time.Duration) error {
	end := time.Now().Add(wait)
	for {
		_, err := d.run(ctx, "open", "--socket", d.sock)
		if err == nil {
			// The page is up once it answers.
			if _, err = d.run(ctx, "eval", "1"); err == nil {
				return nil
			}
		}
		if time.Now().After(end) {
			return errors.New("soak: the app's automation socket never answered: " + err.Error())
		}
		sleepCtx(ctx, time.Second)
	}
}

func (d *driver) close() { _, _ = d.run(context.Background(), "close") }

func (d *driver) go_(ctx context.Context, route string) {
	_, _ = d.run(ctx, "eval", fmt.Sprintf("(() => { location.hash = %q; return 1 })()", "#"+route))
}

// pageProbe reads the page; the first call also starts counting the
// page's uncaught errors, which a sample reports (a page that throws
// leaves the soak measuring something else).
const pageProbe = `(() => {
  if (!globalThis.__soakErrs) {
    const errs = globalThis.__soakErrs = [];
    addEventListener("error", (e) => errs.push(String(e.message)));
    addEventListener("unhandledrejection", (e) => errs.push(String(e.reason)));
  }
  return {
  hash: location.hash,
  nodes: document.getElementsByTagName("*").length,
  items: document.querySelectorAll(".items > *").length,
  images: document.images.length,
  canvases: document.getElementsByTagName("canvas").length,
  frames: document.getElementsByTagName("iframe").length,
  away: document.documentElement.classList.contains("away"),
  focus: document.hasFocus(),
  canvas: globalThis.__paddockCanvas,
  page_errors: globalThis.__soakErrs.length,
  first_error: globalThis.__soakErrs[0] || "",
}})()`

func (d *driver) stats(ctx context.Context) Page {
	out, err := d.run(ctx, "eval", pageProbe)
	var p Page
	if err != nil {
		p.Error = err.Error()
		return p
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		p.Error = "page: " + out
	}
	return p
}

// Resummarize reads a finished run's samples.json and summary.json from
// dir and sums it up again, with warm-up and budgets from c where set
// (to look at a run with another warm-up, say).
func Resummarize(dir string, c Config) (*Result, error) {
	var old Result
	b, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &old); err != nil {
		return nil, err
	}
	var samples []Sample
	if b, err = os.ReadFile(filepath.Join(dir, "samples.json")); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &samples); err != nil {
		return nil, err
	}
	cfg := old.Config
	if c.Warmup != 0 {
		cfg.Warmup = c.Warmup
	}
	if c.MaxSlopeMBh != 0 {
		cfg.MaxSlopeMBh = c.MaxSlopeMBh
	}
	var idle []Sample
	for _, s := range samples {
		if s.Phase == "idle" {
			idle = append(idle, s)
		}
	}
	if len(idle) < 2 {
		return nil, errors.New("soak: the run has no idle phase")
	}
	return summarize(cfg, samples, idle[0], idle[len(idle)-1]), nil
}
