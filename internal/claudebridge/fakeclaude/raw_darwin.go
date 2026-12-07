package fakeclaude

import "golang.org/x/sys/unix"

// raw puts the terminal in raw mode, as Claude Code's is: a paste comes
// whole and Enter is a key.
func raw() {
	if tio, err := unix.IoctlGetTermios(0, unix.TIOCGETA); err == nil {
		tio.Lflag &^= unix.ECHO | unix.ICANON
		tio.Iflag &^= unix.ICRNL
		_ = unix.IoctlSetTermios(0, unix.TIOCSETA, tio)
	}
}
