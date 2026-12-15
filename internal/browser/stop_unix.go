//go:build unix

package browser

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"paddock/internal/proc"
)

// processCommandLine reads pid's command line: /proc on Linux, ps
// elsewhere (macOS, the BSDs).
func processCommandLine(pid int) (string, error) {
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		if err == nil {
			return string(bytes.ReplaceAll(bytes.TrimRight(data, "\x00"), []byte{0}, []byte{' '})), nil
		}
	}
	out, err := proc.Hide(exec.Command("ps", "-ww", "-o", "command=", "-p", strconv.Itoa(pid))).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// signalBrowser sends sig to pid, and to its process group when pid leads one
// (the browser is started in a group of its own: its helpers go too).
func signalBrowser(pid int, sig syscall.Signal) error {
	if pgid, err := syscall.Getpgid(pid); err == nil && pgid == pid {
		if syscall.Kill(-pid, sig) == nil {
			return nil
		}
	}
	return syscall.Kill(pid, sig)
}

func terminate(pid int) error { return signalBrowser(pid, syscall.SIGTERM) }

func forceKill(pid int) error { return signalBrowser(pid, syscall.SIGKILL) }
