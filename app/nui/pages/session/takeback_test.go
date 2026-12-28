package session

import (
	"context"
	"errors"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// slowBack answers a rewind and a Stop when it is told to, and counts them.
type slowBack struct {
	*sample.Mock
	idle         bool
	answer       chan error
	backs, stops chan struct{}
}

func (m slowBack) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	if m.idle {
		return idle(m.Mock).Session(ctx, id)
	}
	return m.Mock.Session(ctx, id)
}

func (m slowBack) RewindTo(ctx context.Context, id string, it client.Item) error {
	m.backs <- struct{}{}
	if err := <-m.answer; err != nil {
		return err
	}
	return m.Mock.RewindTo(ctx, id, it)
}

func (m slowBack) Control(ctx context.Context, id, action string) error {
	if action == "cancel" {
		m.stops <- struct{}{}
	}
	return m.Mock.Control(ctx, id, action)
}

func newSlowBack(idle bool) slowBack {
	return slowBack{sample.New(false), idle, make(chan error, 4), make(chan struct{}, 9), make(chan struct{}, 9)}
}

// Edit & resend shows at once: the message goes and its text is there to
// change, before the Hub has answered. A second time does nothing, nothing
// is sent meanwhile, and a refusal puts all back.
func TestTakeBackAtOnce(t *testing.T) {
	for _, refused := range []bool{false, true} {
		m := newSlowBack(true)
		a, tt, until := asyncApp(t, m, "/session/a-backend")
		until("the conversation", func() bool { return tt.HasText(userMsg) && showing(t, a, "a-backend").full })
		cv := showing(t, a, "a-backend")
		cp := cv.st.comp
		cp.text.Set("half typed")
		at := cv.d().Items[0]
		if at.Kind != "user" {
			t.Fatalf("first is %+v", at)
		}
		hover(t, tt, userMsg)
		nuitest.Click(t, tt, "Edit & resend", "Edit & resend")
		<-m.backs
		if cv.tl.Peek().at[at.ID] != 0 || len(cv.d().Items) != 0 {
			t.Fatalf("still shown while the Hub works: %d items", len(cv.d().Items))
		}
		if got := cp.text.Peek(); got != at.Text+"\n\nhalf typed" {
			t.Fatalf("draft %q", got)
		}
		cv.takeBack(at, true)
		if len(m.backs) != 0 || !cp.sending.Peek() {
			t.Fatal("taken back twice, or a message could go before the files are back")
		}
		if refused {
			m.answer <- errors.New("a turn is running; cancel it first")
			until("the message back", func() bool { return len(cv.d().Items) > 0 && tt.HasText(userMsg) })
			if got := cp.text.Peek(); got != "half typed" {
				t.Errorf("draft after a refusal %q", got)
			}
		} else {
			m.answer <- nil
			until("the line that says so", func() bool { it := cv.d().Items; return len(it) == 1 && it[0].Kind == "checkpoint" })
			cv.takeBack(at, false)
			if len(m.backs) != 0 {
				t.Error("a message taken back was taken back again")
			}
		}
		if cp.sending.Peek() {
			t.Error("Send stays off")
		}
	}
}

// Stop says it is stopping until the turn ends, and is not pressed twice.
func TestStopSaysSo(t *testing.T) {
	m := newSlowBack(false)
	a, tt, until := asyncApp(t, m, "/session/a-lead")
	until("a turn", func() bool { return tt.HasText("Stop") && showing(t, a, "a-lead").full })
	cv := showing(t, a, "a-lead")
	cv.st.stopping.Set(false)
	nuitest.Click(t, tt, "Stop")
	cv.stopTurn()
	<-m.stops
	until("its end", func() bool { return !cv.working() })
	if len(m.stops) != 0 || cv.st.stopping.Peek() {
		t.Errorf("%d more stops, stopping %v", len(m.stops), cv.st.stopping.Peek())
	}
}
