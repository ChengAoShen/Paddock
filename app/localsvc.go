package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"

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
)

func ensureLocal() {
	localOnce.Do(func() {
		s, err := localhost.Start(localhost.Options{Log: slog.Default(), Version: mygo.App.Version(), BundledCLI: bundledCLI()})
		if err != nil {
			slog.Warn("local services", "err", err)
		}
		localSvc = s
	})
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

func stopLocal() {
	if localSvc != nil {
		localSvc.Close()
	}
}
