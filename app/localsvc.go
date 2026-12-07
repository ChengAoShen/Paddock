package main

import (
	"log/slog"
	"sync"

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
		s, err := localhost.Start(localhost.Options{Log: slog.Default()})
		if err != nil {
			slog.Warn("local services", "err", err)
		}
		localSvc = s
	})
}

func stopLocal() {
	if localSvc != nil {
		localSvc.Close()
	}
}
