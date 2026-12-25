package main

// latest hands values to do one at a time, on a goroutine of its own: the
// last put wins, one replaced before its turn is dropped, and put never
// waits. It is for telling the system something from the main thread that
// needs the main thread itself: a lock held over that call froze the phone
// when a conversation opened (its bar was told twice in a row).
type latest[T any] struct{ next chan T }

func newLatest[T any](do func(T)) *latest[T] {
	l := &latest[T]{next: make(chan T, 1)}
	go func() {
		for v := range l.next {
			do(v)
		}
	}()
	return l
}

// put is called from one goroutine only (the main thread).
func (l *latest[T]) put(v T) {
	select {
	case <-l.next:
	default:
	}
	l.next <- v
}
