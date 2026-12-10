package pool

import "time"

// onWall is t without its monotonic clock reading, so it is compared on
// the wall clock. Go's monotonic clock stops while a Mac sleeps: a rest
// set to end at the vendor's reset lasted as much longer as the machine
// had slept, the account kept out past its window's renewal (magpie's
// wall.go onWall, 8769a581).
func onWall(t time.Time) time.Time { return t.Round(0) }
