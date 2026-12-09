package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"paddock/internal/localhost"
)

// The desktop app runs this machine's gateway and agentd itself (in its
// own process) the first time it shows the live workspace, unless they
// already run (`paddock gateway`, `paddock agentd`). Agents stop with the
// app; `paddock agentd --detach` keeps them going without it.
var (
	localOnce sync.Once
	localSvc  *localhost.Services
	// localStop closes localSvc; the first closeLocal takes it.
	localMu   sync.Mutex
	localStop func()
)

func ensureLocal() {
	localOnce.Do(func() {
		s, err := localhost.Start(localhost.Options{Log: slog.Default(), Version: mygo.App.Version(), BundledCLI: bundledCLI()})
		if err != nil {
			slog.Warn("local services", "err", err)
		}
		localSvc = s
		if s != nil {
			localMu.Lock()
			localStop = s.Close
			localMu.Unlock()
		}
	})
}

// localCloseWait bounds closeLocal at quit: agentd's server gives the
// app's own event streams up to 3s before the agents are stopped.
const localCloseWait = 6 * time.Second

// closeLocal stops the services this app started, once: the agents get
// their stop (each conversation is recorded stopped, to resume at the
// next start, as after any Hub stop) and the databases close. It waits
// wait at most; what is still closing then ends with the process.
func closeLocal(wait time.Duration) {
	localMu.Lock()
	stop := localStop
	localStop = nil
	localMu.Unlock()
	if stop == nil {
		return
	}
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait):
		slog.Warn("local services still closing at quit", "waited", wait)
	}
}

// bundledCLI is the `paddock` CLI the release ships among the app's
// resources (bin/paddock), which the Hub puts on machines of this
// platform it adds over SSH; "" when it has none (a build from source).
// Never the app's own executable: that is the app, not the CLI.
func bundledCLI() string {
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil || dir == "" {
		return ""
	}
	name := "paddock"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(dir, "bin", name)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}
