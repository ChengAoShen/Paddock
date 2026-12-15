//go:build !unix && !windows

package agentd

import "os"

// lockFile: no file locks here (js, wasip1); agentd does not run there.
func lockFile(*os.File, bool, bool) error { return nil }

func unlockFile(*os.File) {}
