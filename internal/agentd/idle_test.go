package agentd

import "testing"

func TestIdleStopRefusesActiveWork(t *testing.T) {
	for _, test := range []struct {
		name  string
		tasks []BackgroundTask
		terms map[string]*Term
	}{
		{name: "background task", tasks: []BackgroundTask{{Status: TaskRunning}}},
		{name: "terminal", terms: map[string]*Term{"member/shell": {}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := &Session{
				m:     &Manager{terms: test.terms},
				meta:  Meta{ID: "member", Status: StatusIdle},
				tasks: test.tasks,
			}
			if err := s.stopFor(StopIdle, false); err == nil {
				t.Fatal("idle stop accepted a session with active work")
			}
			if s.memberStop != nil || s.meta.StopReason != "" {
				t.Fatal("refused idle stop changed the session")
			}
		})
	}
}
