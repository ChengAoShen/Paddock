//go:build unix

package agentd

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// lockFile takes f's lock: shared or exclusive; without waiting when
// try (errLogBusy when another holds it).
func lockFile(f *os.File, exclusive, try bool) error {
	how := unix.LOCK_SH
	if exclusive {
		how = unix.LOCK_EX
	}
	if try {
		how |= unix.LOCK_NB
	}
	for {
		err := unix.Flock(int(f.Fd()), how)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, unix.EINTR):
			continue
		case errors.Is(err, unix.EWOULDBLOCK):
			return errLogBusy
		}
		return err
	}
}

func unlockFile(f *os.File) { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }
