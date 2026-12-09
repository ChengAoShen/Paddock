package main

import (
	"log/slog"
	"os"
	"runtime"

	"github.com/egoist/mygo"

	"paddock/internal/applog"
	"paddock/internal/config"
)

// startLog sends the app's log, and that of the services it hosts, to
// Paddock's log on disk (internal/applog) as well as to stderr: opened
// from the Finder or a launcher, the app has no terminal, and what it
// logged went nowhere. A phone keeps its log in the app's own folder.
func startLog(appDir string) {
	home := config.Home()
	if isPhone() {
		home = appDir
	}
	applog.Start(home)
	stderr := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})
	slog.SetDefault(slog.New(applog.Tee(stderr)))
	slog.Info("Paddock started", "version", mygo.App.Version(), "os", runtime.GOOS+"/"+runtime.GOARCH, "pid", os.Getpid())
	if n := config.HomeNote(); n != "" {
		slog.Info(n) // the home moved (0.0.8), or why not yet
	}
}
