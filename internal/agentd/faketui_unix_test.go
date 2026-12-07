//go:build unix

package agentd

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/creack/pty"
)

func termSize() (int, int) {
	ws, err := pty.GetsizeFull(os.Stdin)
	if err != nil {
		return 0, 0
	}
	return int(ws.Cols), int(ws.Rows)
}

func watchSize(f func(cols, rows int)) {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGWINCH)
	go func() {
		for range ch {
			f(termSize())
		}
	}()
}
