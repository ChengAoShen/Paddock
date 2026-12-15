package claude

import "golang.org/x/sys/unix"

// ioctls for the fake's terminal mode
var (
	ioctlGet = uint(unix.TIOCGETA)
	ioctlSet = uint(unix.TIOCSETA)
)
