//go:build !unix && !windows

package browser

import "errors"

var errNoProcesses = errors.New("browser: no processes here")

// Paddock's browser is only started on desktops (detach_other.go).
func processCommandLine(int) (string, error) { return "", errNoProcesses }
func terminate(int) error                    { return errNoProcesses }
func forceKill(int) error                    { return errNoProcesses }
