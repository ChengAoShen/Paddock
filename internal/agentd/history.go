package agentd

import "time"

// StatusMark is one change of a session's status in its History: from T
// on, the session was S (a session status: starting, running, waiting,
// idle, stopped…). The board's timeline draws a session's working,
// waiting and idle stretches from them.
type StatusMark struct {
	T time.Time `json:"t"`
	S string    `json:"s"`
}

// History bounds: the last historyMax changes, none older than
// historyAge (the change just marked always stays: it says what the
// session is now).
const (
	historyMax = 240
	historyAge = 8 * 24 * time.Hour
)

// markStatus adds a status change to the meta's History, bounded. The
// slice is always a new one: copies of the meta handed out earlier keep
// theirs untouched.
func (meta *Meta) markStatus(status string, at time.Time) {
	if status == "" {
		return
	}
	if n := len(meta.History); n > 0 && meta.History[n-1].S == status {
		return
	}
	cut := at.Add(-historyAge)
	start := 0
	for start < len(meta.History) && meta.History[start].T.Before(cut) {
		start++
	}
	if over := len(meta.History) - start + 1 - historyMax; over > 0 {
		start += over
	}
	h := make([]StatusMark, 0, len(meta.History)-start+1)
	h = append(h, meta.History[start:]...)
	meta.History = append(h, StatusMark{T: at.UTC().Truncate(time.Second), S: status})
}

// historySince is the part of h a reader asked for: nothing when it did
// not ask (want false), else the changes from since on, with the one
// before them (what the session was at since).
func historySince(h []StatusMark, since time.Time, want bool) []StatusMark {
	if !want || len(h) == 0 {
		return nil
	}
	i := len(h)
	for i > 0 && !h[i-1].T.Before(since) {
		i--
	}
	if i > 0 {
		i-- // the status it was in at since
	}
	return h[i:]
}
