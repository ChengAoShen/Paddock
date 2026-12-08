//go:build !darwin && !windows

package selfupdate

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
)

// procExe is the executable process pid runs.
func procExe(pid int) (string, error) {
	if p, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
		return p, nil
	}
	out, err := exec.Command("ps", "-o", "comm=", "-p", fmt.Sprint(pid)).Output()
	return string(bytes.TrimSpace(out)), err
}
