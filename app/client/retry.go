package client

// Retrier are sources that can be told to read their Hub again now: the
// "Cannot reach" notice's Try again, which also resets the watcher's
// back-off.
type Retrier interface {
	Retry()
}

var _ Retrier = (*Live)(nil)

// Retry reads the Hub again soon.
func (l *Live) Retry() { l.wake() }
