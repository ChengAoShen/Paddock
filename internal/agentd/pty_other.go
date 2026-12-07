//go:build !unix && !windows

package agentd

import "errors"

func startPTY(ptySpec) (ptyProc, error) {
	return nil, errors.New("terminals are not supported on this platform")
}

func defaultShell() (string, []string) { return "sh", nil }
