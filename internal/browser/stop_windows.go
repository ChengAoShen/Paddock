package browser

import (
	"os/exec"
	"strconv"
	"strings"

	"paddock/internal/proc"
)

// processCommandLine reads pid's command line through CIM.
func processCommandLine(pid int) (string, error) {
	out, err := proc.Hide(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"(Get-CimInstance Win32_Process -Filter \"ProcessId="+strconv.Itoa(pid)+"\").CommandLine")).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// terminate asks pid and its children to close.
func terminate(pid int) error {
	return proc.Hide(exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T")).Run()
}

// forceKill ends pid and its children.
func forceKill(pid int) error {
	return proc.Hide(exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid), "/T")).Run()
}
