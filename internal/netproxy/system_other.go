//go:build !windows

package netproxy

import (
	"context"
	"os/exec"
	"paddock/internal/proc"
	"runtime"
	"time"
)

// readSystem reads macOS's proxy with scutil; elsewhere (Linux) the
// environment is the system's setting.
func readSystem() sysConf {
	if runtime.GOOS != "darwin" {
		return sysConf{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := proc.Hide(exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy")).Output()
	if err != nil {
		return sysConf{}
	}
	return parseScutil(string(out))
}
