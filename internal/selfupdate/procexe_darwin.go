package selfupdate

import (
	"bytes"
	"errors"

	"golang.org/x/sys/unix"
)

// procExe is the executable process pid runs (kern.procargs2: argc, then
// the executable's path).
func procExe(pid int) (string, error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return "", err
	}
	if len(b) < 5 {
		return "", errors.New("no process arguments")
	}
	b = b[4:]
	if i := bytes.IndexByte(b, 0); i > 0 {
		return string(b[:i]), nil
	}
	return "", errors.New("no executable path")
}
