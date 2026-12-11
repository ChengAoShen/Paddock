package client

// Retry reads the Hub again soon.
func (l *Live) Retry() { l.wake() }
