package nui

import (
	"bytes"
	"runtime"
	"strconv"
)

// goid is the calling goroutine's number, read from its stack's first
// line ("goroutine 18 [running]:"). Only Options.Sync (view tests) asks
// it, to tell the frames' goroutine from the App's background work.
func goid() uint64 {
	var buf [64]byte
	b := buf[:runtime.Stack(buf[:], false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); i > 0 {
		b = b[:i]
	}
	n, _ := strconv.ParseUint(string(b), 10, 64)
	return n
}
