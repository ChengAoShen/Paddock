package team

import (
	"context"
	"testing"

	"paddock/internal/store"
)

func TestHubCloseEndsTeamEventStreams(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Dir: t.TempDir(), Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 0)
	e.h.teamEvent(ts.ID, "test", nil)
	var streams []<-chan store.TeamEvent
	for _, since := range []int64{0, 1 << 60} {
		out, err := e.h.TeamEvents(context.Background(), ts.ID, since)
		if err != nil {
			t.Fatal(err)
		}
		streams = append(streams, out)
	}
	e.m.Close()
	results := make(chan error, 2)
	for range cap(results) {
		go func() { results <- e.h.Close() }()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	for _, out := range streams {
		select {
		case _, ok := <-out:
			if ok {
				t.Error("stream still delivering events after Close")
			}
		default:
			t.Error("stream left open after Close")
		}
	}
	if _, err := e.h.TeamEvents(context.Background(), ts.ID, 0); err == nil {
		t.Error("subscription accepted after Close")
	}
}
