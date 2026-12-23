package client

import "time"

// Two words for an agent that does nothing now (0.0.26). Idle: its last
// turn ended and it waits for the next message, whether or not its program
// still runs (the Hub stops the program of an idle one to free the
// machine). Stopped: it was cut off in the middle of a turn, by the person
// or as its program went away, so its work may be half done. Either goes
// on with a message.

// restingStop says a stopped agent only rests: the Hub put it to sleep, or
// nothing was under way when it stopped (Agent.Asleep).
func restingStop(st Status, reason string, h []StatusMark) bool {
	if st != StatusStopped {
		return false
	}
	if reason == "idle" {
		return true
	}
	for i := len(h) - 1; i >= 0; i-- {
		switch h[i].S {
		case StatusStopped, "exited":
			continue
		case StatusIdle, StatusDone:
			return true
		}
		return false
	}
	return false // not known: as it says
}

// TurnOver is when a's last turn ended, from its status history: later
// changes (put to sleep, its program stopped) are nothing new to read. Its
// last change when the history does not say.
func TurnOver(a Agent) time.Time {
	h := a.History
	for i := len(h) - 1; i > 0; i-- {
		switch h[i-1].S {
		case StatusRunning, StatusWaiting:
			if h[i].S != StatusRunning && h[i].S != StatusWaiting {
				return h[i].T
			}
		}
	}
	return a.Updated
}
